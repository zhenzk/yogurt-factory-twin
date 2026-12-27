package main

// studioCheckGLB implements the bounded static-model profile accepted by
// Studio: core glTF 2.0, one embedded BIN buffer, embedded PNG/JPEG materials,
// static scenes, no extensions or external resources. It is not a general
// glTF validator; unsupported advanced features fail closed.
import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	glbMaxJSON          = 4 << 20
	glbMaxAccessorCount = 1000000
	glbMaxAccessorTotal = 3000000
	glbMaxComponents    = 12000000
	glbMaxDraw          = 6000000
	glbMaxPrimitive     = 2000
)

type glbMeta struct {
	Name       string                     `json:"name"`
	Extras     json.RawMessage            `json:"extras"`
	Extensions map[string]json.RawMessage `json:"extensions"`
}
type glbAsset struct {
	glbMeta
	Version    string
	MinVersion string
	Generator  string
	Copyright  string
}
type glbBuffer struct {
	glbMeta
	URI        *string
	ByteLength *int64
}
type glbView struct {
	glbMeta
	Buffer     *int64
	ByteOffset int64
	ByteLength *int64
	ByteStride *int64
	Target     *int64
}
type glbAccessor struct {
	glbMeta
	BufferView    *int64
	ByteOffset    int64
	Count         *int64
	ComponentType *int64
	Type          string
	Normalized    bool
	Min, Max      []float64
	Sparse        json.RawMessage
}
type glbScene struct {
	glbMeta
	Nodes []int64
}
type glbNode struct {
	glbMeta
	Mesh, Camera, Skin                            *int64
	Children                                      []int64
	Matrix, Translation, Rotation, Scale, Weights []float64
}
type glbMesh struct {
	glbMeta
	Primitives []glbPrimitive
	Weights    []float64
}
type glbPrimitive struct {
	glbMeta
	Attributes              map[string]int64
	Indices, Material, Mode *int64
	Targets                 []json.RawMessage
}
type glbTexture struct {
	glbMeta
	Source, Sampler *int64
}
type glbImage struct {
	glbMeta
	URI        *string
	BufferView *int64
	MimeType   string
}
type glbSampler struct {
	glbMeta
	MagFilter, MinFilter, WrapS, WrapT *int64
}
type glbTexInfo struct {
	glbMeta
	Index           *int64
	TexCoord        *int64
	Scale, Strength *float64
}
type glbPBR struct {
	glbMeta
	BaseColorFactor                            []float64
	MetallicFactor, RoughnessFactor            *float64
	BaseColorTexture, MetallicRoughnessTexture *glbTexInfo
}
type glbMaterial struct {
	glbMeta
	PBRMetallicRoughness                             *glbPBR
	NormalTexture, OcclusionTexture, EmissiveTexture *glbTexInfo
	EmissiveFactor                                   []float64
	AlphaMode                                        string
	AlphaCutoff                                      *float64
	DoubleSided                                      bool
}
type glbDocument struct {
	glbMeta
	Asset                              *glbAsset
	Scene                              *int64
	Scenes                             []glbScene
	Nodes                              []glbNode
	Meshes                             []glbMesh
	Accessors                          []glbAccessor
	BufferViews                        []glbView
	Buffers                            []glbBuffer
	Materials                          []glbMaterial
	Textures                           []glbTexture
	Images                             []glbImage
	Samplers                           []glbSampler
	ExtensionsUsed, ExtensionsRequired []string
	Animations, Skins, Cameras         []json.RawMessage
}

// Scan JSON before typed decoding: duplicate object keys, excessive nesting,
// null typed properties, and extension payloads are rejected. extras is inert
// metadata; it remains subject to depth/token limits but may contain null.
var glbCanonicalFields = func() map[string]string {
	out := map[string]string{}
	for _, k := range strings.Fields("asset version minVersion generator copyright scene scenes nodes meshes accessors bufferViews buffers materials textures images samplers extensionsUsed extensionsRequired animations skins cameras name extras extensions uri byteLength buffer byteOffset byteStride target bufferView count componentType type normalized min max sparse mesh camera skin children matrix translation rotation scale weights primitives attributes indices material mode targets source sampler mimeType magFilter minFilter wrapS wrapT index texCoord strength baseColorFactor metallicFactor roughnessFactor baseColorTexture metallicRoughnessTexture pbrMetallicRoughness normalTexture occlusionTexture emissiveTexture emissiveFactor alphaMode alphaCutoff doubleSided") {
		out[strings.ToLower(k)] = k
	}
	return out
}()

func glbScanJSON(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	count := 0
	var scan func(int, bool) error
	scan = func(depth int, extra bool) error {
		if depth > 64 {
			return errors.New("GLB JSON 嵌套层级超限")
		}
		tok, e := d.Token()
		if e != nil {
			return errors.New("GLB JSON 解析失败")
		}
		count++
		if count > 1800000 {
			return errors.New("GLB JSON 结构复杂度超限")
		}
		if tok == nil && !extra {
			return errors.New("GLB JSON 属性不能为 null")
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return errors.New("GLB JSON 对象无效")
				}
				key, ok := k.(string)
				if !ok || seen[key] {
					return errors.New("GLB JSON 对象包含重复字段")
				}
				seen[key] = true
				if key == "__proto__" || key == "constructor" || key == "prototype" {
					return errors.New("GLB JSON 属性含不安全的对象键")
				}
				if !extra {
					if canonical, known := glbCanonicalFields[strings.ToLower(key)]; known && key != canonical {
						return errors.New("GLB JSON 字段大小写不符合 glTF 规范")
					}
				}
				if !extra && key == "extensions" {
					v, e := d.Token()
					if e != nil || v != json.Delim('{') || d.More() {
						return errors.New("GLB 不支持非空扩展对象")
					}
					v, e = d.Token()
					if e != nil || v != json.Delim('}') {
						return errors.New("GLB 扩展结构无效")
					}
					continue
				}
				if e = scan(depth+1, extra || key == "extras"); e != nil {
					return e
				}
			}
			x, e := d.Token()
			if e != nil || x != json.Delim('}') {
				return errors.New("GLB JSON 对象无效")
			}
		case '[':
			for d.More() {
				if e = scan(depth+1, extra); e != nil {
					return e
				}
			}
			x, e := d.Token()
			if e != nil || x != json.Delim(']') {
				return errors.New("GLB JSON 数组无效")
			}
		default:
			return errors.New("GLB JSON 结构无效")
		}
		return nil
	}
	if !utf8.Valid(raw) {
		return errors.New("GLB JSON UTF-8 编码无效")
	}
	if e := scan(0, false); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return errors.New("GLB JSON 含多余内容")
	}
	return nil
}
func glbIndex(i *int64, n int) bool    { return i != nil && *i >= 0 && *i < int64(n) }
func glbOptIndex(i *int64, n int) bool { return i == nil || glbIndex(i, n) }
func glbInt(i *int64, v int64) int64 {
	if i == nil {
		return v
	}
	return *i
}
func glbNum(v float64, lo, hi float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= lo && v <= hi
}
func glbVector(v []float64, n int, lo, hi float64) bool {
	if v == nil {
		return true
	}
	if len(v) != n {
		return false
	}
	for _, x := range v {
		if !glbNum(x, lo, hi) {
			return false
		}
	}
	return true
}
func glbOptNumber(v *float64, lo, hi float64) bool { return v == nil || glbNum(*v, lo, hi) }
func glbOneOf(v int64, w ...int64) bool {
	for _, x := range w {
		if v == x {
			return true
		}
	}
	return false
}

func studioCheckGLB(b []byte) error {
	if len(b) < 20 || len(b) > studioMaxAsset || len(b)%4 != 0 || string(b[:4]) != "glTF" || binary.LittleEndian.Uint32(b[4:8]) != 2 || uint64(binary.LittleEndian.Uint32(b[8:12])) != uint64(len(b)) {
		return errors.New("必须是长度和对齐正确的 Blender glTF 2.0 二进制 .glb")
	}
	size := int64(binary.LittleEndian.Uint32(b[12:16]))
	if size < 4 || size%4 != 0 || size > glbMaxJSON || size > int64(len(b)-20) || string(b[16:20]) != "JSON" {
		return errors.New("GLB JSON 区块长度/对齐无效")
	}
	raw := b[20 : 20+int(size)]
	if e := glbScanJSON(raw); e != nil {
		return e
	}
	var d glbDocument
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&d); e != nil || d.Asset == nil || d.Asset.Version != "2.0" || (d.Asset.MinVersion != "" && d.Asset.MinVersion != "2.0") {
		return errors.New("GLB JSON 未通过 glTF 2.0 静态结构解析")
	}
	if len(d.Nodes) == 0 || len(d.Meshes) == 0 || len(d.Scenes) == 0 {
		return errors.New("GLB 必须包含有效场景、节点和网格")
	}
	if len(d.Nodes) > 1000 || len(d.Meshes) > 500 || len(d.Scenes) > 32 || len(d.Materials) > 500 || len(d.Textures) > 32 || len(d.Images) > 32 || len(d.Samplers) > 32 || len(d.Buffers) != 1 || len(d.BufferViews) > 4000 || len(d.Accessors) > 2000 || len(d.ExtensionsRequired) > 0 || len(d.ExtensionsUsed) > 0 || len(d.Animations) > 0 || len(d.Skins) > 0 || len(d.Cameras) > 0 {
		return errors.New("模型复杂度超限或使用不支持的扩展、动画、骨骼、相机；请导出标准静态 GLB")
	}
	off := 20 + int(size)
	if len(b)-off < 8 || string(b[off+4:off+8]) != "BIN\x00" {
		return errors.New("GLB 缺少有效 BIN 区块")
	}
	n := int64(binary.LittleEndian.Uint32(b[off : off+4]))
	if n <= 0 || n%4 != 0 || n != int64(len(b)-off-8) {
		return errors.New("GLB BIN 区块长度/对齐无效或存在额外区块")
	}
	bin := b[off+8:]
	buf := d.Buffers[0]
	if buf.URI != nil || buf.ByteLength == nil || *buf.ByteLength <= 0 || *buf.ByteLength > int64(len(bin)) || int64(len(bin))-*buf.ByteLength > 3 {
		return errors.New("GLB 缓冲区长度不正确或引用外链资源")
	}
	declared := *buf.ByteLength
	for _, x := range bin[int(declared):] {
		if x != 0 {
			return errors.New("GLB BIN 填充字节无效")
		}
	}
	for _, v := range d.BufferViews {
		if v.Buffer == nil || *v.Buffer != 0 || v.ByteLength == nil || *v.ByteLength <= 0 || v.ByteOffset < 0 || v.ByteOffset > declared || *v.ByteLength > declared-v.ByteOffset {
			return errors.New("GLB bufferView 缓冲区引用或字节范围越界")
		}
		if v.ByteStride != nil && (*v.ByteStride < 4 || *v.ByteStride > 252 || *v.ByteStride%4 != 0 || v.Target != nil && *v.Target == 34963) {
			return errors.New("GLB bufferView byteStride 无效")
		}
		if v.Target != nil && !glbOneOf(*v.Target, 34962, 34963) {
			return errors.New("GLB bufferView target 无效")
		}
	}
	access, e := glbValidateAccessors(&d, bin)
	if e != nil {
		return e
	}
	if e = glbValidateMaterials(&d, bin); e != nil {
		return e
	}
	draw, e := glbValidateMeshes(&d, access, bin)
	if e != nil {
		return e
	}
	return glbValidateScenes(&d, draw)
}

type glbAccInfo struct {
	count, component, size, stride, start, end, view int64
	typ                                              string
	normalized                                       bool
	components                                       int
}

func glbComp(t int64) int64 {
	switch t {
	case 5120, 5121:
		return 1
	case 5122, 5123:
		return 2
	case 5125, 5126:
		return 4
	}
	return 0
}
func glbShape(t string) (rows, cols int) {
	switch t {
	case "SCALAR":
		return 1, 1
	case "VEC2":
		return 2, 1
	case "VEC3":
		return 3, 1
	case "VEC4":
		return 4, 1
	case "MAT2":
		return 2, 2
	case "MAT3":
		return 3, 3
	case "MAT4":
		return 4, 4
	}
	return 0, 0
}
func glbValidateAccessors(d *glbDocument, bin []byte) ([]glbAccInfo, error) {
	result := make([]glbAccInfo, len(d.Accessors))
	var total, comps int64
	for i, a := range d.Accessors {
		if !glbIndex(a.BufferView, len(d.BufferViews)) || a.Count == nil || *a.Count <= 0 || *a.Count > glbMaxAccessorCount || a.ComponentType == nil || len(a.Sparse) > 0 {
			return nil, errors.New("GLB accessor 引用越界、数量无效或使用不支持的稀疏访问器")
		}
		c := glbComp(*a.ComponentType)
		rows, cols := glbShape(a.Type)
		if c == 0 || rows == 0 || a.Normalized && !glbOneOf(*a.ComponentType, 5120, 5121, 5122, 5123) {
			return nil, errors.New("GLB accessor componentType/type/normalized 无效")
		}
		if a.ComponentType != nil && *a.ComponentType == 5125 && a.Type != "SCALAR" {
			return nil, errors.New("GLB UNSIGNED_INT 访问器仅支持 SCALAR")
		}
		num := rows * cols
		total += *a.Count
		comps += *a.Count * int64(num)
		if total > glbMaxAccessorTotal || comps > glbMaxComponents {
			return nil, errors.New("GLB 顶点/索引或访问器分量总量超限")
		}
		col := int64(rows) * c
		if cols > 1 {
			col = (col + 3) &^ 3
		}
		elem := col * int64(cols)
		v := d.BufferViews[*a.BufferView]
		stride := glbInt(v.ByteStride, elem)
		if a.ByteOffset < 0 || a.ByteOffset%c != 0 || a.ByteOffset > *v.ByteLength || (*v.ByteLength-a.ByteOffset) < elem || stride < elem || stride%c != 0 || (*a.Count-1) > (*v.ByteLength-a.ByteOffset-elem)/stride {
			return nil, errors.New("GLB accessor 字节范围、步幅或对齐越界")
		}
		start := v.ByteOffset + a.ByteOffset
		if start%c != 0 || cols > 1 && start%4 != 0 {
			return nil, errors.New("GLB accessor 起始地址未对齐")
		}
		if !glbVector(a.Min, num, -1e12, 1e12) || !glbVector(a.Max, num, -1e12, 1e12) {
			return nil, errors.New("GLB accessor min/max 结构或数值无效")
		}
		if a.Min != nil && a.Max != nil {
			for i := range a.Min {
				if a.Min[i] > a.Max[i] {
					return nil, errors.New("GLB accessor min 大于 max")
				}
			}
		}
		result[i] = glbAccInfo{count: *a.Count, component: *a.ComponentType, size: elem, stride: stride, start: start, end: start + (*a.Count-1)*stride + elem, view: *a.BufferView, typ: a.Type, normalized: a.Normalized, components: num}
		if *a.ComponentType == 5126 {
			// Floating-point binary data can contain NaN/Inf even when JSON is
			// perfectly valid; reject before it reaches geometry bounds or WebGL.
			lo, hi := make([]float64, num), make([]float64, num)
			for j := range lo {
				lo[j] = math.Inf(1)
				hi[j] = math.Inf(-1)
			}
			for item := int64(0); item < *a.Count; item++ {
				base := start + item*stride
				for co := 0; co < cols; co++ {
					for r := 0; r < rows; r++ {
						p := base + int64(co)*col + int64(r)*4
						val := float64(math.Float32frombits(binary.LittleEndian.Uint32(bin[p : p+4])))
						if !glbNum(val, -1e12, 1e12) {
							return nil, errors.New("GLB accessor 含非有限或异常浮点数据")
						}
						idx := co*rows + r
						lo[idx] = math.Min(lo[idx], val)
						hi[idx] = math.Max(hi[idx], val)
					}
				}
			}
			for j := 0; j < num; j++ {
				if a.Min != nil && math.Abs(lo[j]-a.Min[j]) > 1e-5*math.Max(1, math.Abs(a.Min[j])) || a.Max != nil && math.Abs(hi[j]-a.Max[j]) > 1e-5*math.Max(1, math.Abs(a.Max[j])) {
					return nil, errors.New("GLB accessor 声明范围与实际数据不符")
				}
			}
		}
	}
	return result, nil
}
func glbValidateMaterials(d *glbDocument, bin []byte) error {
	var pixels int64
	for i, im := range d.Images {
		_ = i
		if im.URI != nil || !glbIndex(im.BufferView, len(d.BufferViews)) || im.MimeType != "image/png" && im.MimeType != "image/jpeg" {
			return errors.New("GLB 图片必须为内嵌 PNG/JPEG，禁止外链资源")
		}
		v := d.BufferViews[*im.BufferView]
		if v.ByteStride != nil || v.Target != nil {
			return errors.New("GLB 图片 bufferView 不得是交错/顶点缓冲")
		}
		data := bin[v.ByteOffset : v.ByteOffset+*v.ByteLength]
		cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
		if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || "image/"+format != im.MimeType {
			return errors.New("GLB 图片格式/尺寸与声明不匹配，最大 4096×4096")
		}
		pixels += int64(cfg.Width) * int64(cfg.Height)
		if pixels > 32*1024*1024 {
			return errors.New("GLB 贴图像素总量超限")
		}
		if _, decoded, e := image.Decode(bytes.NewReader(data)); e != nil || decoded != format {
			return errors.New("GLB 内嵌图片损坏")
		}
	}
	for _, s := range d.Samplers {
		if s.MagFilter != nil && !glbOneOf(*s.MagFilter, 9728, 9729) || s.MinFilter != nil && !glbOneOf(*s.MinFilter, 9728, 9729, 9984, 9985, 9986, 9987) || s.WrapS != nil && !glbOneOf(*s.WrapS, 33071, 33648, 10497) || s.WrapT != nil && !glbOneOf(*s.WrapT, 33071, 33648, 10497) {
			return errors.New("GLB sampler 参数无效")
		}
	}
	for _, t := range d.Textures {
		if !glbIndex(t.Source, len(d.Images)) || !glbOptIndex(t.Sampler, len(d.Samplers)) {
			return errors.New("GLB texture 图片或 sampler 引用越界")
		}
	}
	checkTex := func(t *glbTexInfo) bool {
		return t == nil || glbIndex(t.Index, len(d.Textures)) && glbInt(t.TexCoord, 0) >= 0 && glbInt(t.TexCoord, 0) <= 7 && glbOptNumber(t.Scale, -100, 100) && glbOptNumber(t.Strength, 0, 1)
	}
	for _, m := range d.Materials {
		if !glbVector(m.EmissiveFactor, 3, 0, 1) || m.AlphaMode != "" && m.AlphaMode != "OPAQUE" && m.AlphaMode != "MASK" && m.AlphaMode != "BLEND" || !glbOptNumber(m.AlphaCutoff, 0, 1) || !checkTex(m.NormalTexture) || !checkTex(m.OcclusionTexture) || !checkTex(m.EmissiveTexture) {
			return errors.New("GLB material 参数或纹理引用无效")
		}
		if p := m.PBRMetallicRoughness; p != nil {
			if !glbVector(p.BaseColorFactor, 4, 0, 1) || !glbOptNumber(p.MetallicFactor, 0, 1) || !glbOptNumber(p.RoughnessFactor, 0, 1) || !checkTex(p.BaseColorTexture) || !checkTex(p.MetallicRoughnessTexture) {
				return errors.New("GLB PBR 材质参数或纹理引用无效")
			}
		}
	}
	return nil
}
func glbAttrsOK(name string, a glbAccInfo) bool {
	isFloat := a.component == 5126 && !a.normalized
	isNormUnsigned := glbOneOf(a.component, 5121, 5123) && a.normalized
	switch name {
	case "POSITION", "NORMAL":
		return a.typ == "VEC3" && isFloat
	case "TANGENT":
		return a.typ == "VEC4" && isFloat
	}
	if strings.HasPrefix(name, "TEXCOORD_") || strings.HasPrefix(name, "COLOR_") {
		parts := strings.Split(name, "_")
		if len(parts) != 2 {
			return false
		}
		n, e := strconv.Atoi(parts[1])
		if e != nil || n < 0 || n > 7 || strconv.Itoa(n) != parts[1] {
			return false
		}
		if parts[0] == "TEXCOORD" {
			return a.typ == "VEC2" && (isFloat || isNormUnsigned)
		}
		return (a.typ == "VEC3" || a.typ == "VEC4") && (isFloat || isNormUnsigned)
	}
	// Custom attributes are inert core vertex attributes, not skinning.
	return strings.HasPrefix(name, "_") && len(name) <= 64 && a.component != 5125 && a.typ != "MAT2" && a.typ != "MAT3" && a.typ != "MAT4"
}
func glbMaterialTex(m glbMaterial) []*glbTexInfo {
	out := []*glbTexInfo{m.NormalTexture, m.OcclusionTexture, m.EmissiveTexture}
	if p := m.PBRMetallicRoughness; p != nil {
		out = append(out, p.BaseColorTexture, p.MetallicRoughnessTexture)
	}
	return out
}
func glbValidateMeshes(d *glbDocument, access []glbAccInfo, bin []byte) ([]int64, error) {
	draws := make([]int64, len(d.Meshes))
	prims := 0
	var total int64
	for i, m := range d.Meshes {
		if len(m.Primitives) == 0 || len(m.Weights) > 0 {
			return nil, errors.New("GLB mesh 缺少 primitive 或使用不支持的形变目标")
		}
		for _, p := range m.Primitives {
			prims++
			if prims > glbMaxPrimitive || len(p.Attributes) > 32 || len(p.Targets) > 0 {
				return nil, errors.New("GLB primitive 总量或属性超限，或存在不支持的形变目标")
			}
			pos, ok := p.Attributes["POSITION"]
			if !ok || pos < 0 || pos >= int64(len(access)) {
				return nil, errors.New("GLB primitive POSITION 访问器缺失或越界")
			}
			vtx := access[pos]
			if !glbAttrsOK("POSITION", vtx) || d.Accessors[pos].Min == nil || d.Accessors[pos].Max == nil {
				return nil, errors.New("GLB POSITION 必须是含 min/max 的有限 FLOAT VEC3")
			}
			for k, j := range p.Attributes {
				if j < 0 || j >= int64(len(access)) {
					return nil, errors.New("GLB primitive 顶点访问器引用越界")
				}
				a := access[j]
				view := d.BufferViews[a.view]
				if !glbAttrsOK(k, a) || a.count != vtx.count || a.start%4 != 0 || d.Accessors[j].ByteOffset%4 != 0 || a.stride%4 != 0 && a.count > 1 || view.Target != nil && *view.Target != 34962 {
					return nil, errors.New("GLB primitive 顶点属性类型、数量或对齐无效")
				}
			}
			count := vtx.count
			if p.Indices != nil {
				if !glbIndex(p.Indices, len(access)) {
					return nil, errors.New("GLB primitive 索引访问器引用越界")
				}
				a := access[*p.Indices]
				view := d.BufferViews[a.view]
				if a.typ != "SCALAR" || !glbOneOf(a.component, 5121, 5123, 5125) || a.normalized || view.ByteStride != nil || view.Target != nil && *view.Target != 34963 {
					return nil, errors.New("GLB primitive 索引类型或步幅无效")
				}
				count = a.count
				for j := int64(0); j < a.count; j++ {
					off := a.start + j*a.stride
					var n uint64
					switch a.component {
					case 5121:
						n = uint64(bin[off])
					case 5123:
						n = uint64(binary.LittleEndian.Uint16(bin[off : off+2]))
					case 5125:
						n = uint64(binary.LittleEndian.Uint32(bin[off : off+4]))
					}
					if n >= uint64(vtx.count) {
						return nil, errors.New("GLB primitive 索引值超出顶点范围")
					}
				}
			}
			mode := glbInt(p.Mode, 4)
			valid := false
			switch mode {
			case 0:
				valid = count >= 1
			case 1:
				valid = count >= 2 && count%2 == 0
			case 2, 3:
				valid = count >= 2
			case 4:
				valid = count >= 3 && count%3 == 0
			case 5, 6:
				valid = count >= 3
			}
			if !valid {
				return nil, errors.New("GLB primitive mode 或顶点/索引数量无效")
			}
			if !glbOptIndex(p.Material, len(d.Materials)) {
				return nil, errors.New("GLB primitive material 引用越界")
			}
			if p.Material != nil {
				for _, tex := range glbMaterialTex(d.Materials[*p.Material]) {
					if tex != nil {
						if _, ok := p.Attributes["TEXCOORD_"+strconv.FormatInt(glbInt(tex.TexCoord, 0), 10)]; !ok {
							return nil, errors.New("GLB primitive 缺少材质使用的纹理坐标")
						}
					}
				}
			}
			total += count
			draws[i] += count
			if total > glbMaxDraw {
				return nil, errors.New("GLB 网格绘制顶点/索引总量超限")
			}
		}
	}
	return draws, nil
}
func glbValidateScenes(d *glbDocument, draw []int64) error {
	if !glbOptIndex(d.Scene, len(d.Scenes)) {
		return errors.New("GLB 默认 scene 引用越界")
	}
	parent := make([]int, len(d.Nodes))
	for i := range parent {
		parent[i] = -1
	}
	for i, n := range d.Nodes {
		if !glbOptIndex(n.Mesh, len(d.Meshes)) || n.Camera != nil || n.Skin != nil || len(n.Weights) > 0 {
			return fmt.Errorf("GLB node[%d] mesh 引用越界或使用不支持的相机/蒙皮", i)
		}
		if !glbVector(n.Matrix, 16, -1e6, 1e6) || !glbVector(n.Translation, 3, -1e6, 1e6) || !glbVector(n.Rotation, 4, -1, 1) || !glbVector(n.Scale, 3, -1e6, 1e6) || n.Matrix != nil && (n.Translation != nil || n.Rotation != nil || n.Scale != nil) {
			return errors.New("GLB 节点矩阵/TRS 结构或数值无效")
		}
		if n.Matrix != nil && (n.Matrix[3] != 0 || n.Matrix[7] != 0 || n.Matrix[11] != 0 || n.Matrix[15] != 1) {
			return errors.New("GLB 节点矩阵必须是仿射变换")
		}
		if n.Rotation != nil {
			length := 0.
			for _, v := range n.Rotation {
				length += v * v
			}
			if math.Abs(length-1) > 1e-3 {
				return errors.New("GLB 节点 quaternion 非单位旋转")
			}
		}
		for _, ch := range n.Children {
			if ch < 0 || ch >= int64(len(d.Nodes)) || parent[ch] != -1 {
				return errors.New("GLB node.children 引用越界、重复或具有多个父节点")
			}
			parent[ch] = i
		}
	}
	var walk func(int, int, float64, float64) (int64, error)
	state := make([]uint8, len(d.Nodes))
	cached := make([]int64, len(d.Nodes))
	walk = func(i, depth int, worldScale, worldPos float64) (int64, error) {
		if depth > 64 || state[i] == 1 {
			return 0, errors.New("GLB 节点图含循环或层级过深")
		}
		if state[i] == 2 {
			return cached[i], nil
		}
		state[i] = 1
		n := d.Nodes[i]
		localScale, localPos := 1., 0.
		if n.Matrix != nil {
			localScale = math.Max(math.Abs(n.Matrix[0])+math.Abs(n.Matrix[1])+math.Abs(n.Matrix[2]), math.Max(math.Abs(n.Matrix[4])+math.Abs(n.Matrix[5])+math.Abs(n.Matrix[6]), math.Abs(n.Matrix[8])+math.Abs(n.Matrix[9])+math.Abs(n.Matrix[10])))
			localPos = math.Max(math.Abs(n.Matrix[12]), math.Max(math.Abs(n.Matrix[13]), math.Abs(n.Matrix[14])))
		} else {
			if n.Scale != nil {
				localScale = math.Max(math.Abs(n.Scale[0]), math.Max(math.Abs(n.Scale[1]), math.Abs(n.Scale[2])))
			}
			if n.Translation != nil {
				for _, v := range n.Translation {
					localPos = math.Max(localPos, math.Abs(v))
				}
			}
		}
		worldPos += localPos * worldScale
		worldScale *= localScale
		if !glbNum(worldScale, 0, 1e12) || !glbNum(worldPos, 0, 1e12) {
			return 0, errors.New("GLB 节点累计变换超出安全范围")
		}
		var count int64
		if n.Mesh != nil {
			count = draw[*n.Mesh]
		}
		for _, ch := range n.Children {
			x, e := walk(int(ch), depth+1, worldScale, worldPos)
			if e != nil {
				return 0, e
			}
			count += x
			if count > glbMaxDraw {
				return 0, errors.New("GLB 节点实例化绘制量超限")
			}
		}
		state[i] = 2
		cached[i] = count
		return count, nil
	}
	for i, p := range parent {
		if p == -1 {
			if _, e := walk(i, 0, 1, 0); e != nil {
				return e
			}
		}
	}
	for _, s := range state {
		if s == 0 {
			return errors.New("GLB 节点图存在循环，无法连接到根节点")
		}
	}
	for i, s := range d.Scenes {
		seen := map[int64]bool{}
		var count int64
		for _, n := range s.Nodes {
			if n < 0 || n >= int64(len(d.Nodes)) || seen[n] || parent[n] != -1 {
				return errors.New("GLB scene 根节点引用越界、重复或非根节点")
			}
			seen[n] = true
			count += cached[n]
			if count > glbMaxDraw {
				return errors.New("GLB scene 绘制顶点/索引总量超限")
			}
		}
		if int64(i) == glbInt(d.Scene, 0) && count == 0 {
			return errors.New("GLB 默认场景无可渲染网格")
		}
	}
	return nil
}
