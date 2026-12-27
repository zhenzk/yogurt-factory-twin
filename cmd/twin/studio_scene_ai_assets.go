package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
)

const sceneAIMaxUploadedModels = 8
const sceneAIMaxModelBytes = 64 << 20
const sceneAIMaxSelection = 32

var sceneAIContextSlots = make(chan struct{}, 2)

func sceneAIIDSet(ids []string, max int) (map[string]bool, string, error) {
	if len(ids) > max {
		return nil, "", errors.New("too many ids")
	}
	seen := map[string]bool{}
	sorted := append([]string(nil), ids...)
	for _, id := range sorted {
		if !studioIDPattern.MatchString(id) || seen[id] {
			return nil, "", errors.New("invalid/duplicate id")
		}
		seen[id] = true
	}
	sort.Strings(sorted)
	return seen, strings.Join(sorted, ","), nil
}

type sceneAIMatrix [16]float64

func sceneAIIdentity() sceneAIMatrix { return sceneAIMatrix{0: 1, 5: 1, 10: 1, 15: 1} }
func sceneAIMul(a, b sceneAIMatrix) (c sceneAIMatrix) {
	for col := 0; col < 4; col++ {
		for row := 0; row < 4; row++ {
			for k := 0; k < 4; k++ {
				c[col*4+row] += a[k*4+row] * b[col*4+k]
			}
		}
	}
	return
}
func sceneAINodeMatrix(n glbNode) sceneAIMatrix {
	if n.Matrix != nil {
		var m sceneAIMatrix
		copy(m[:], n.Matrix)
		return m
	}
	m := sceneAIIdentity()
	if n.Rotation != nil {
		x, y, z, w := n.Rotation[0], n.Rotation[1], n.Rotation[2], n.Rotation[3]
		m[0] = 1 - 2*y*y - 2*z*z
		m[1] = 2*x*y + 2*w*z
		m[2] = 2*x*z - 2*w*y
		m[4] = 2*x*y - 2*w*z
		m[5] = 1 - 2*x*x - 2*z*z
		m[6] = 2*y*z + 2*w*x
		m[8] = 2*x*z + 2*w*y
		m[9] = 2*y*z - 2*w*x
		m[10] = 1 - 2*x*x - 2*y*y
	}
	if n.Scale != nil {
		for col := 0; col < 3; col++ {
			for row := 0; row < 3; row++ {
				m[col*4+row] *= n.Scale[col]
			}
		}
	}
	if n.Translation != nil {
		copy(m[12:15], n.Translation)
	}
	return m
}

// Input has passed studioCheckGLB. Use actual min/max POSITION metadata
// verified against binary accessor values. Compose all default-scene node
// transforms and bound the eight corners (conservative world-space envelope,
// not claimed exact rotated surface/factory dimensions). glTF units metres,
// X width, Y height, Z depth.
func sceneAIModelBounds(b []byte) ([3]float64, error) {
	var out [3]float64
	fail := errors.New("invalid model bounding envelope")
	if len(b) < 20 {
		return out, fail
	}
	n := int(binary.LittleEndian.Uint32(b[12:16]))
	if n < 4 || n > len(b)-20 || n > glbMaxJSON {
		return out, fail
	}
	var d glbDocument
	if json.Unmarshal(b[20:20+n], &d) != nil || len(d.Scenes) == 0 {
		return out, fail
	}
	lo := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	scene := glbInt(d.Scene, 0)
	if scene < 0 || scene >= int64(len(d.Scenes)) {
		return out, fail
	}
	var walk func(int64, sceneAIMatrix, int) error
	walk = func(i int64, parent sceneAIMatrix, depth int) error {
		if depth > 64 || i < 0 || i >= int64(len(d.Nodes)) {
			return fail
		}
		n := d.Nodes[i]
		m := sceneAIMul(parent, sceneAINodeMatrix(n))
		if n.Mesh != nil {
			if !glbIndex(n.Mesh, len(d.Meshes)) {
				return fail
			}
			for _, p := range d.Meshes[*n.Mesh].Primitives {
				idx, ok := p.Attributes["POSITION"]
				if !ok || idx < 0 || idx >= int64(len(d.Accessors)) {
					return fail
				}
				a := d.Accessors[idx]
				if len(a.Min) != 3 || len(a.Max) != 3 {
					return fail
				}
				for mask := 0; mask < 8; mask++ {
					point := [3]float64{}
					for j := 0; j < 3; j++ {
						point[j] = a.Min[j]
						if mask&(1<<j) != 0 {
							point[j] = a.Max[j]
						}
					}
					for j := 0; j < 3; j++ {
						v := m[12+j] + m[j]*point[0] + m[4+j]*point[1] + m[8+j]*point[2]
						if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e9 {
							return fail
						}
						lo[j] = math.Min(lo[j], v)
						hi[j] = math.Max(hi[j], v)
					}
				}
			}
		}
		for _, child := range n.Children {
			if e := walk(child, m, depth+1); e != nil {
				return e
			}
		}
		return nil
	}
	for _, i := range d.Scenes[scene].Nodes {
		if e := walk(i, sceneAIIdentity(), 0); e != nil {
			return out, e
		}
	}
	for i := range out {
		v := hi[i] - lo[i]
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 6400 {
			return out, fail
		}
		out[i] = math.Ceil(v*1000) / 1000
	}
	if out[0] == 0 && out[1] == 0 && out[2] == 0 {
		return out, fail
	}
	return out, nil
}
func (s *Server) sceneAIUploadedAssets(ids []string, unit float64) ([]sceneAITemplate, []sceneAIAlias, map[string]StudioTile, map[string]string, *studioDraftError) {
	templates := []sceneAITemplate{}
	aliases := []sceneAIAlias{}
	tiles := map[string]StudioTile{}
	digests := map[string]string{}
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	total := 0
	for i, id := range sorted {
		var name, kind, mime string
		var size, actual int
		// Check metadata/length before materializing the byte buffer; never read
		// texture, invalid kind, or out-of-budget assets.
		if e := s.db.QueryRow("SELECT name,kind,mime,size,length(body) FROM studio_assets WHERE id=?", id).Scan(&name, &kind, &mime, &size, &actual); e != nil || kind != "model" || mime != "model/gltf-binary" || size < 20 || size > studioMaxAsset || size != actual || total+size > sceneAIMaxModelBytes {
			return nil, nil, nil, nil, draftError(422, "选定模型不存在、不是有效 GLB 或超出模型预算")
		}
		var body []byte
		if e := s.db.QueryRow("SELECT body FROM studio_assets WHERE id=? AND kind='model' AND mime='model/gltf-binary' AND size=? AND length(body)=?", id, size, size).Scan(&body); e != nil || len(body) != size || s.studioAssetQuality(id, body) != nil {
			return nil, nil, nil, nil, draftError(422, "选定模型未通过 GLB 质量校验")
		}
		bounds, e := sceneAIModelBounds(body)
		if e != nil {
			return nil, nil, nil, nil, draftError(422, "选定模型几何包络无效或超出尺度限制")
		}
		sum := sha256.Sum256(body)
		digests[id] = hex.EncodeToString(sum[:])
		total += size
		alias := "m" + string(rune('1'+i))
		w, d := int(math.Ceil(bounds[0]/unit)), int(math.Ceil(bounds[2]/unit))
		if w < 1 {
			w = 1
		}
		if d < 1 {
			d = 1
		}
		templates = append(templates, sceneAITemplate{Alias: alias, Kind: "model", Name: "自定义模型 " + alias, WidthMeters: bounds[0], DepthMeters: bounds[2], HeightMeters: bounds[1], W: w, D: d, Bounds: &bounds, GeometryOnly: true})
		aliases = append(aliases, sceneAIAlias{alias, id, name})
		tiles[alias] = StudioTile{Kind: "model", Model: id}
	}
	return templates, aliases, tiles, digests, nil
}
func (s *Server) sceneAICheckAssetDigests(digests map[string]string) bool {
	for id, want := range digests {
		var body []byte
		var size int
		if e := s.db.QueryRow("SELECT size,body FROM studio_assets WHERE id=? AND kind='model' AND mime='model/gltf-binary' AND size BETWEEN 20 AND ? AND length(body)=size", id, studioMaxAsset).Scan(&size, &body); e != nil || len(body) != size {
			return false
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != want {
			return false
		}
	}
	return true
}

// Built-in selected objects are already individually public assets. Compute
// actual geometric envelope once per distinct selected model per request,
// using the same safe static path and strict quality checks. Bounded aggregate
// bytes; missing/oversize/invalid models remain geometry-unavailable, not nominal.
func (s *Server) sceneAISelectedBuiltinBounds(tiles []StudioTile, focus string, selectionOnly bool) map[string]*[3]float64 {
	out := map[string]*[3]float64{}
	seen := map[string]bool{}
	total := 0
	for _, t := range tiles {
		if !selectionOnly && t.ID != focus {
			continue
		}
		id := t.Model
		if !s.studioAssetKindBuiltin(id) || seen[id] {
			continue
		}
		seen[id] = true
		if total >= sceneAIMaxModelBytes {
			break
		}
		meta, ok := s.studioBuiltinMeta(id)
		if !ok || meta.Kind != "model" || meta.Size > studioMaxAsset || meta.Size > sceneAIMaxModelBytes-total {
			continue
		}
		_, mime, body, e := s.portableBuiltinBytes(id)
		if e != nil || mime != "model/gltf-binary" || len(body) > studioMaxAsset || len(body) > sceneAIMaxModelBytes-total {
			continue
		}
		total += len(body)
		if s.studioAssetQuality(id, body) != nil {
			continue
		}
		bounds, e := sceneAIModelBounds(body)
		if e != nil {
			continue
		}
		out[id] = &bounds
	}
	return out
}
