package main

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func studioTestGLBPacked(raw, bin []byte) []byte {
	raw = append([]byte(nil), raw...)
	for len(raw)%4 != 0 {
		raw = append(raw, ' ')
	}
	if bin != nil {
		bin = append([]byte(nil), bin...)
		for len(bin)%4 != 0 {
			bin = append(bin, 0)
		}
	}
	n := 20 + len(raw)
	if bin != nil {
		n += 8 + len(bin)
	}
	out := make([]byte, n)
	copy(out, "glTF")
	binary.LittleEndian.PutUint32(out[4:8], 2)
	binary.LittleEndian.PutUint32(out[8:12], uint32(n))
	binary.LittleEndian.PutUint32(out[12:16], uint32(len(raw)))
	copy(out[16:20], "JSON")
	copy(out[20:], raw)
	if bin != nil {
		off := 20 + len(raw)
		binary.LittleEndian.PutUint32(out[off:off+4], uint32(len(bin)))
		copy(out[off+4:off+8], "BIN\x00")
		copy(out[off+8:], bin)
	}
	return out
}
func studioTestGLBDoc() (map[string]any, []byte) {
	data := make([]byte, 42)
	vals := []float32{0, 0, 0, 1, 0, 0, 0, 1, 0}
	for i, x := range vals {
		binary.LittleEndian.PutUint32(data[i*4:i*4+4], math.Float32bits(x))
	}
	for i, x := range []uint16{0, 1, 2} {
		binary.LittleEndian.PutUint16(data[36+i*2:38+i*2], x)
	}
	d := map[string]any{
		"asset": map[string]any{"version": "2.0"},
		"scene": 0, "scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes":       []any{map[string]any{"mesh": 0}},
		"meshes":      []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]any{"POSITION": 0}, "indices": 1}}}},
		"buffers":     []any{map[string]any{"byteLength": len(data)}},
		"bufferViews": []any{map[string]any{"buffer": 0, "byteLength": 36, "target": 34962}, map[string]any{"buffer": 0, "byteOffset": 36, "byteLength": 6, "target": 34963}},
		"accessors":   []any{map[string]any{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3", "min": []float64{0, 0, 0}, "max": []float64{1, 1, 0}}, map[string]any{"bufferView": 1, "componentType": 5123, "count": 3, "type": "SCALAR"}},
	}
	return d, data
}
func studioTestGLBFromDoc(d map[string]any, bin []byte) []byte {
	r, e := json.Marshal(d)
	if e != nil {
		panic(e)
	}
	return studioTestGLBPacked(r, bin)
}
func glbTestObj(d map[string]any, k string, i int) map[string]any {
	return d[k].([]any)[i].(map[string]any)
}
func glbTestPrim(d map[string]any) map[string]any {
	return glbTestObj(d, "meshes", 0)["primitives"].([]any)[0].(map[string]any)
}
func TestStudioGLBAllBuiltins(t *testing.T) {
	for _, stem := range studioBuiltins {
		t.Run(stem, func(t *testing.T) {
			b, e := os.ReadFile(filepath.Join("..", "..", "assets", "glb", stem+".glb"))
			if e != nil {
				t.Fatal(e)
			}
			if e = studioCheckGLB(b); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestStudioGLBStrictStructure(t *testing.T) {
	// Exact QA-002 fixture: 120-byte GLB with nodes[0].mesh=999, meshes=[],
	// previously accepted by production uploader even without BIN.
	qa := studioTestGLBPacked([]byte(`{"asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"mesh":999}],"meshes":[]}`), nil)
	if len(qa) != 120 {
		t.Fatalf("QA fixture length %d != 120", len(qa))
	}
	if studioCheckGLB(qa) == nil {
		t.Fatal("accepted QA-002 120B corrupt mesh")
	}
	valid, bin := studioTestGLBDoc()
	if e := studioCheckGLB(studioTestGLBFromDoc(valid, bin)); e != nil {
		t.Fatalf("valid triangle rejected: %v", e)
	}
	cases := map[string]func(map[string]any, []byte){
		"mesh-index":       func(d map[string]any, b []byte) { glbTestObj(d, "nodes", 0)["mesh"] = 999 },
		"scene-index":      func(d map[string]any, b []byte) { d["scene"] = 999 },
		"scene-node-index": func(d map[string]any, b []byte) { glbTestObj(d, "scenes", 0)["nodes"] = []int{999} },
		"node-cycle":       func(d map[string]any, b []byte) { glbTestObj(d, "nodes", 0)["children"] = []int{0} },
		"node-multi-parent": func(d map[string]any, b []byte) {
			d["nodes"] = []any{map[string]any{"children": []int{2}}, map[string]any{"children": []int{2}}, map[string]any{"mesh": 0}}
			glbTestObj(d, "scenes", 0)["nodes"] = []int{0, 1}
		},
		"node-transform":        func(d map[string]any, b []byte) { glbTestObj(d, "nodes", 0)["translation"] = []float64{0, 1} },
		"accessor-index":        func(d map[string]any, b []byte) { glbTestObj(d, "accessors", 0)["bufferView"] = 999 },
		"bufferView-buffer":     func(d map[string]any, b []byte) { glbTestObj(d, "bufferViews", 0)["buffer"] = 999 },
		"bufferView-range":      func(d map[string]any, b []byte) { glbTestObj(d, "bufferViews", 0)["byteLength"] = 9223372036854775807 },
		"declared-buffer-short": func(d map[string]any, b []byte) { glbTestObj(d, "buffers", 0)["byteLength"] = 39 },
		"external-buffer": func(d map[string]any, b []byte) {
			glbTestObj(d, "buffers", 0)["uri"] = "https://untrusted.invalid/a.bin"
		},
		"external-image": func(d map[string]any, b []byte) {
			d["images"] = []any{map[string]any{"uri": "https://untrusted.invalid/a.png", "mimeType": "image/png"}}
		},
		"external-extension": func(d map[string]any, b []byte) {
			d["extensions"] = map[string]any{"EXT_test": map[string]any{"uri": "https://untrusted.invalid"}}
		},
		"bufferStride":          func(d map[string]any, b []byte) { glbTestObj(d, "bufferViews", 0)["byteStride"] = 8 },
		"accessor-count":        func(d map[string]any, b []byte) { glbTestObj(d, "accessors", 0)["count"] = 1000000 },
		"fractional-accessor":   func(d map[string]any, b []byte) { glbTestObj(d, "accessors", 0)["count"] = 1.5 },
		"accessor-offset":       func(d map[string]any, b []byte) { glbTestObj(d, "accessors", 0)["byteOffset"] = 4 },
		"accessor-type":         func(d map[string]any, b []byte) { glbTestObj(d, "accessors", 0)["type"] = "WRONG" },
		"accessor-sparse":       func(d map[string]any, b []byte) { glbTestObj(d, "accessors", 0)["sparse"] = map[string]any{"count": 1} },
		"missing-position":      func(d map[string]any, b []byte) { glbTestPrim(d)["attributes"] = map[string]any{"NORMAL": 0} },
		"primitive-index-ref":   func(d map[string]any, b []byte) { glbTestPrim(d)["indices"] = 999 },
		"primitive-index-value": func(d map[string]any, b []byte) { binary.LittleEndian.PutUint16(b[36:38], 3) },
		"primitive-mode":        func(d map[string]any, b []byte) { glbTestPrim(d)["mode"] = 100 },
		"material-ref":          func(d map[string]any, b []byte) { glbTestPrim(d)["material"] = 999 },
		"texture-ref": func(d map[string]any, b []byte) {
			d["materials"] = []any{map[string]any{"normalTexture": map[string]any{"index": 999}}}
		},
		"texture-image-ref": func(d map[string]any, b []byte) { d["textures"] = []any{map[string]any{"source": 999}} },
		"nan-binary": func(d map[string]any, b []byte) {
			binary.LittleEndian.PutUint32(b[:4], math.Float32bits(float32(math.NaN())))
		},
		"fake-minmax": func(d map[string]any, b []byte) { glbTestObj(d, "accessors", 0)["max"] = []float64{.1, .1, 0} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d, b := studioTestGLBDoc()
			mutate(d, b)
			if e := studioCheckGLB(studioTestGLBFromDoc(d, b)); e == nil {
				t.Fatal("accepted invalid GLB")
			}
		})
	}
	raw, _ := json.Marshal(valid)
	duplicate := bytes.Replace(raw, []byte(`"scene":0`), []byte(`"scene":0,"scene":0`), 1)
	if e := studioCheckGLB(studioTestGLBPacked(duplicate, bin)); e == nil {
		t.Fatal("accepted duplicate JSON property")
	}
	wrongCase := bytes.Replace(raw, []byte(`"mesh":0`), []byte(`"MESH":0`), 1)
	if studioCheckGLB(studioTestGLBPacked(wrongCase, bin)) == nil {
		t.Fatal("accepted wrong case glTF property")
	}
	d, badBounds := studioTestGLBDoc()
	glbTestObj(d, "accessors", 0)["max"] = []float64{100000, 100000, 100000}
	if studioCheckGLB(studioTestGLBFromDoc(d, badBounds)) == nil {
		t.Fatal("accepted inaccurate expanded geometry bounds")
	}
	d, badBounds = studioTestGLBDoc()
	glbTestObj(d, "nodes", 0)["extras"] = map[string]any{"__proto__": map[string]any{"unsafe": true}}
	if studioCheckGLB(studioTestGLBFromDoc(d, badBounds)) == nil {
		t.Fatal("accepted unsafe extras object property")
	}
	b := studioTestGLBFromDoc(valid, bin)
	binary.LittleEndian.PutUint32(b[12:16], binary.LittleEndian.Uint32(b[12:16])-1)
	if studioCheckGLB(b) == nil {
		t.Fatal("accepted misaligned JSON chunk")
	}
	b = studioTestGLBFromDoc(valid, bin)
	b[len(b)-1] = 1
	if studioCheckGLB(b) == nil {
		t.Fatal("accepted nonzero BIN padding")
	}
}
func TestStudioGLBEmbeddedImage(t *testing.T) {
	d, bin := studioTestGLBDoc()
	for len(bin)%4 != 0 {
		bin = append(bin, 0)
	}
	uvOffset := len(bin)
	bin = append(bin, make([]byte, 24)...)
	var pic bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 2, 2))
	im.Set(0, 0, color.RGBA{100, 100, 100, 255})
	if e := png.Encode(&pic, im); e != nil {
		t.Fatal(e)
	}
	imageOffset := len(bin)
	bin = append(bin, pic.Bytes()...)
	glbTestObj(d, "buffers", 0)["byteLength"] = len(bin)
	d["bufferViews"] = append(d["bufferViews"].([]any), map[string]any{"buffer": 0, "byteOffset": uvOffset, "byteLength": 24, "target": 34962}, map[string]any{"buffer": 0, "byteOffset": imageOffset, "byteLength": pic.Len()})
	d["accessors"] = append(d["accessors"].([]any), map[string]any{"bufferView": 2, "componentType": 5126, "count": 3, "type": "VEC2"})
	glbTestPrim(d)["attributes"].(map[string]any)["TEXCOORD_0"] = 2
	glbTestPrim(d)["material"] = 0
	d["images"] = []any{map[string]any{"bufferView": 3, "mimeType": "image/png"}}
	d["textures"] = []any{map[string]any{"source": 0}}
	d["materials"] = []any{map[string]any{"pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": 0}}}}
	if e := studioCheckGLB(studioTestGLBFromDoc(d, bin)); e != nil {
		t.Fatalf("valid embedded image rejected: %v", e)
	}
	glbTestObj(d, "images", 0)["mimeType"] = "image/jpeg"
	if studioCheckGLB(studioTestGLBFromDoc(d, bin)) == nil {
		t.Fatal("wrong image mime accepted")
	}
	glbTestObj(d, "images", 0)["mimeType"] = "image/png"
	bin[imageOffset] = 0
	if studioCheckGLB(studioTestGLBFromDoc(d, bin)) == nil {
		t.Fatal("corrupt embedded image accepted")
	}
}
func TestStudioGLBUploadAndLegacyGet(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "test-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "test-view")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "glb-test.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: filepath.Join("..", "..")}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	request := func(method, path, token string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/studio/"+path, bytes.NewReader(body))
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		return w
	}
	bad := studioTestGLBPacked([]byte(`{"asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"mesh":999}],"meshes":[]}`), nil)
	w := request("POST", "assets?kind=model&name=bad.glb", "test-admin", bad)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "GLB") {
		t.Fatalf("bad upload: %d %s", w.Code, w.Body.String())
	}
	var count int
	if e = db.QueryRow("SELECT count(*) FROM studio_assets").Scan(&count); e != nil || count != 0 {
		t.Fatal("bad upload stored", e, count)
	}
	if _, e = db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "legacy-bad", "bad.glb", "model", "model/gltf-binary", bad, len(bad), "now"); e != nil {
		t.Fatal(e)
	}
	w = request("GET", "assets/legacy-bad", "test-admin", nil)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "模型结构校验") {
		t.Fatalf("legacy preview: %d %s", w.Code, w.Body.String())
	}
	if e = db.QueryRow("SELECT count(*) FROM studio_assets WHERE id='legacy-bad'").Scan(&count); e != nil || count != 1 {
		t.Fatal("legacy record deleted", e, count)
	}
	d, bin := studioTestGLBDoc()
	w = request("POST", "assets?kind=model&name=ok.glb", "test-admin", studioTestGLBFromDoc(d, bin))
	if w.Code != 201 {
		t.Fatalf("valid upload: %d %s", w.Code, w.Body.String())
	}
}
