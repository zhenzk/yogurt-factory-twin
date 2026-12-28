package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func portableHTTP(s *Server, method, path, token, key, digest string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, bytes.NewReader(body))
	r.RemoteAddr = "192.0.2.100:1234"
	r.Header.Set("X-Twin-Token", token)
	if len(body) > 0 {
		if strings.Contains(path, "/portable/preflight") || strings.Contains(path, "/portable/import") {
			r.Header.Set("Content-Type", "application/zip")
		} else if strings.HasPrefix(path, "/api/studio/assets") {
			r.Header.Set("Content-Type", "application/octet-stream")
		} else {
			r.Header.Set("Content-Type", "application/json")
		}
	}
	if key != "" {
		r.Header.Set("X-Studio-Import-Request-ID", key)
	}
	if digest != "" {
		r.Header.Set("X-Studio-Package-SHA256", digest)
	}
	w := httptest.NewRecorder()
	s.route(w, r)
	return w
}
func portableCall(t *testing.T, s *Server, method, path, token, key, digest string, body []byte, want int, dst any) *httptest.ResponseRecorder {
	t.Helper()
	w := portableHTTP(s, method, path, token, key, digest, body)
	if w.Code != want {
		msg := w.Body.String()
		if len(msg) > 500 {
			msg = msg[:500]
		}
		t.Fatalf("%s %s expected %d got %d: %s", method, path, want, w.Code, msg)
	}
	if dst != nil {
		if e := json.Unmarshal(w.Body.Bytes(), dst); e != nil {
			t.Fatal(e)
		}
	}
	return w
}
func portableSmallPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	i := image.NewRGBA(image.Rect(0, 0, 2, 2))
	i.Set(0, 0, color.RGBA{100, 100, 100, 255})
	if e := png.Encode(&b, i); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func portableBlankPack(t *testing.T) []byte {
	t.Helper()
	p := portablePackage{Manifest: portableManifest{Format: portableFormat, PackageVersion: 1, Factory: portableFactory{Name: "虚构测试", GroundColor: "#778899", CellSize: 10, Workshops: []portableTile{}}, Assets: []portableAsset{}}, Data: map[string][]byte{}}
	b, e := portableEncode(p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = portableDecode(b); e != nil {
		t.Fatalf("writer did not produce accepted package: %v", e)
	}
	return b
}
func TestPortableProjectTwoInstances(t *testing.T) {
	source := onboardingFixture(t)
	target := onboardingFixture(t)
	admin := "onboard-admin"
	viewer := "onboard-view"
	var created studioOnboardingResponse
	onboardCall(t, source, "POST", "/api/studio/onboarding", admin, studioOnboardingRequest{Mode: "sample", Name: "虚构可复制试点", CellSize: 10, RequestID: strings.Repeat("a", 32)}, 201, &created)
	f := created.Factory
	glb, e := os.ReadFile(filepath.Join("..", "..", "assets", "glb", "agv.glb"))
	if e != nil {
		t.Fatal(e)
	}
	pic := portableSmallPNG(t)
	for _, a := range []struct {
		id, kind, mime, name string
		b                    []byte
	}{{"private-model-id", "model", "model/gltf-binary", "internal-private-model.glb", glb}, {"private-photo-id", "texture", "image/png", "internal-private-photo.png", pic}} {
		if _, e = source.db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", a.id, a.name, a.kind, a.mime, a.b, len(a.b), "now"); e != nil {
			t.Fatal(e)
		}
	}
	f.Workshops[0].Devices[0].Model = "private-model-id"
	f.Workshops[0].Devices[0].Texture = "private-photo-id"
	f.Workshops[0].Devices[0].Points = []StudioPoint{{ID: "secret-point", Name: "secret-point-name", Source: "mqtt", Address: "secret-topic"}}
	f.Workshops[0].Devices[0].SimMode = "alarm"
	f.Workshops[0].Devices[0].SimSeed = 321
	f.GroundTexture = studioConcreteTexture
	onboardCall(t, source, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	onboardCall(t, source, "POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 0, Note: "secret-release-note"}, 200, nil)
	cfgPath := "/api/studio/visit-config/" + f.ID
	var cfg studioVisitAdminResponse
	onboardCall(t, source, "GET", cfgPath, admin, nil, 200, &cfg)
	c := cfg.Config
	c.ReleaseVersion = 1
	c.ReleaseGeneration = 1
	c.Photo = "private-photo-id"
	c.GroundTexture = true
	c.Stops[0].Photo = "private-photo-id"
	onboardCall(t, source, "PUT", cfgPath, admin, c, 200, &cfg)
	c = cfg.Config
	onboardCall(t, source, "POST", cfgPath+"/publish", admin, map[string]any{"Revision": c.Revision, "ReleaseVersion": 1, "ReleaseGeneration": 1, "ApproveAssets": true}, 200, &cfg)
	if !cfg.Published.Enabled {
		t.Fatal("source visit not open")
	}
	pp := "/api/studio/portable/" + f.ID
	var preview portableSummary
	portableCall(t, source, "GET", pp+"/preview", viewer, "", "", nil, 403, nil)
	portableCall(t, source, "GET", pp+"/preview", admin, "", "", nil, 200, &preview)
	if preview.PackageVersion != 1 || preview.Revision != f.Revision || preview.VisitRevision != c.Revision || !preview.Sample || preview.WorkshopCount != 3 || preview.DeviceCount != 6 || preview.VisitRouteCount != 3 || !preview.VisitDraft || preview.AssetCount < 10 {
		t.Fatalf("preview wrong %+v", preview)
	}
	portableCall(t, source, "GET", pp+"/export", admin, "", "", nil, 400, nil)
	portableCall(t, source, "GET", pp+"/export?revision=1&visitRevision=1", admin, "", "", nil, 409, nil)
	raw := portableCall(t, source, "GET", pp+"/export?revision=2&visitRevision=2", admin, "", "", nil, 200, nil).Body.Bytes()
	pkg, e := portableDecode(raw)
	if e != nil {
		t.Fatal(e)
	}
	doc, _ := json.Marshal(pkg.Manifest)
	for _, secret := range []string{"secret-topic", "secret-point-name", "secret-release-note", "private-model-id", "private-photo-id", "internal-private-", "sample-fermenter", "ReleaseVersion", "ReleaseGeneration", "Points", "SimMode", "Source", "Address", "Approval", "PublishedDocument"} {
		if bytes.Contains(doc, []byte(secret)) {
			t.Fatalf("archive manifest leaked %s", secret)
		}
	}
	if !pkg.Manifest.Sample || pkg.Manifest.VisitDraft == nil || len(pkg.Manifest.Assets) != len(pkg.Data) {
		t.Fatal("package data missing")
	}
	digest := portableSHA(raw)
	var pre portableSummary
	portableCall(t, target, "POST", "/api/studio/portable/preflight", viewer, "", "", raw, 403, nil)
	portableCall(t, target, "POST", "/api/studio/portable/preflight", admin, "", "", raw, 200, &pre)
	if pre.SHA256 != digest || !pre.Sample || pre.ImportAssetCount != 2 || pre.ImportAssetBytes != int64(len(glb)+len(pic)) || pre.Name != f.Name {
		t.Fatalf("preflight wrong %+v", pre)
	}
	for _, tab := range []string{"studio_factories", "studio_assets", "studio_visits", "studio_audit", "studio_portable_imports"} {
		if onboardCount(t, target, "SELECT count(*) FROM "+tab) != 0 {
			t.Fatalf("preflight wrote %s", tab)
		}
	}
	key := strings.Repeat("b", 32)
	path := "/api/studio/portable/import"
	var result portableResult
	portableCall(t, target, "POST", path, admin, "", "", raw, 400, nil)
	portableCall(t, target, "POST", path, admin, key, strings.Repeat("0", 64), raw, 409, nil)
	portableCall(t, target, "POST", path, admin, key, digest, raw, 201, &result)
	if result.Existing || result.FactoryID == f.ID || !strings.HasPrefix(result.FactoryID, "sample-") || result.Summary.SHA256 != digest {
		t.Fatal("created result wrong", result)
	}
	id := result.FactoryID
	var dest StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+id, admin, nil, 200, &dest)
	if dest.Revision != 1 || dest.Name != f.Name || dest.GroundTexture != studioConcreteTexture || len(dest.Workshops) != 3 {
		t.Fatal("target factory incorrect", dest)
	}
	for i, w := range dest.Workshops {
		if w.ID == f.Workshops[i].ID || len(w.Devices) != len(f.Workshops[i].Devices) || len(w.Points) != 0 {
			t.Fatal("workshop ID/structure not remapped")
		}
		for j, d := range w.Devices {
			if d.ID == f.Workshops[i].Devices[j].ID || len(d.Points) != 0 || d.SimMode != "" || d.SimSeed != 0 {
				t.Fatal("device ID/private telemetry copied")
			}
		}
	}
	d := dest.Workshops[0].Devices[0]
	if d.Model == "private-model-id" || d.Model == "" || d.Texture == "private-photo-id" || d.Texture == "" {
		t.Fatal("dynamic assets not remapped", d)
	}
	var stored []byte
	if e = target.db.QueryRow("SELECT body FROM studio_assets WHERE id=?", d.Model).Scan(&stored); e != nil || !bytes.Equal(stored, glb) {
		t.Fatal("actual model bytes not portable", e)
	}
	if e = target.db.QueryRow("SELECT body FROM studio_assets WHERE id=?", d.Texture).Scan(&stored); e != nil || !bytes.Equal(stored, pic) {
		t.Fatal("actual picture bytes not portable", e)
	}
	var destCfg studioVisitAdminResponse
	onboardCall(t, target, "GET", "/api/studio/visit-config/"+id, admin, nil, 200, &destCfg)
	if destCfg.Config.Revision != 1 || destCfg.Config.ReleaseVersion != 0 || destCfg.Config.ReleaseGeneration != 0 || destCfg.Published.Enabled || destCfg.Config.Photo != d.Texture || destCfg.Config.Route[0] != dest.Workshops[0].ID {
		t.Fatal("visit binding/route/photo wrong", destCfg)
	}
	for _, table := range []string{"studio_releases", "studio_release_heads"} {
		if n := onboardCount(t, target, "SELECT count(*) FROM "+table); n != 0 {
			t.Fatal("import automatically published", table, n)
		}
	}
	onboardCall(t, target, "GET", "/api/studio/visit/"+id, "", nil, 404, nil)
	onboardCall(t, target, "GET", "/api/studio/runtime/"+id, viewer, nil, 404, nil)
	// Re-instantiating Server drops all in-memory cache; receipt remains durable.
	target = &Server{db: target.db, root: target.root}
	portableCall(t, target, "POST", path, admin, key, digest, raw, 200, &result)
	if !result.Existing || result.FactoryID != id || onboardCount(t, target, "SELECT count(*) FROM studio_assets") != 2 {
		t.Fatal("duplicate import")
	}
	dest.Name = "已编辑目标"
	onboardCall(t, target, "PUT", "/api/studio/factories/"+id, admin, dest, 200, &dest)
	portableCall(t, target, "GET", "/api/studio/portable/request/"+key, viewer, "", "", nil, 403, nil)
	portableCall(t, target, "GET", "/api/studio/portable/request/"+key, admin, "", "", nil, 200, &result)
	if result.FactoryID != id || result.Summary.Name != "已编辑目标" {
		t.Fatal("recovery did not reflect existing project")
	}
	other := portableBlankPack(t)
	portableCall(t, target, "POST", path, admin, key, portableSHA(other), other, 409, nil)
	portableCall(t, target, "POST", path, admin, strings.Repeat("c", 32), digest, raw, 201, &result)
	if result.FactoryID == id || onboardCount(t, target, "SELECT count(*) FROM studio_factories") != 2 {
		t.Fatal("explicit second copy failed")
	}
}
func TestPortableAtomicRollback(t *testing.T) {
	s := onboardingFixture(t)
	raw := portableDevicePack(t, false)
	digest := portableSHA(raw)
	key := strings.Repeat("d", 32)
	path := "/api/studio/portable/import"
	if _, e := s.db.Exec("CREATE TRIGGER reject_receipt BEFORE INSERT ON studio_portable_imports BEGIN SELECT RAISE(ABORT,'fixture'); END"); e != nil {
		t.Fatal(e)
	}
	portableCall(t, s, "POST", path, "onboard-admin", key, digest, raw, 500, nil)
	for _, tab := range []string{"studio_factories", "studio_assets", "studio_visits", "studio_audit", "studio_portable_imports"} {
		if onboardCount(t, s, "SELECT count(*) FROM "+tab) != 0 {
			t.Fatalf("failed import left %s", tab)
		}
	}
	if _, e := s.db.Exec("DROP TRIGGER reject_receipt"); e != nil {
		t.Fatal(e)
	}
	portableCall(t, s, "POST", path, "onboard-admin", key, digest, raw, 201, nil)
}
func TestPortableRejectMaliciousArchives(t *testing.T) {
	good := portableBlankPack(t)
	pkg, e := portableDecode(good)
	if e != nil {
		t.Fatal(e)
	}
	m, _ := json.Marshal(pkg.Manifest)
	type item struct {
		name   string
		b      []byte
		mode   os.FileMode
		method uint16
		extra  []byte
	}
	makezip := func(items []item) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, i := range items {
			h := &zip.FileHeader{Name: i.name, Method: i.method, Extra: i.extra}
			h.SetMode(i.mode)
			w, e := z.CreateHeader(h)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write(i.b); e != nil {
				t.Fatal(e)
			}
		}
		if e = z.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	manifest := item{"manifest.json", m, 0600, zip.Store, nil}
	missingSample := map[string]any{}
	_ = json.Unmarshal(m, &missingSample)
	delete(missingSample, "Sample")
	missingRaw, _ := json.Marshal(missingSample)
	wrong := func(field string, value any) []byte {
		var x map[string]any
		_ = json.Unmarshal(m, &x)
		x[field] = value
		b, _ := json.Marshal(x)
		return b
	}
	cases := map[string][]byte{
		"traversal":        makezip([]item{manifest, {"../secret.txt", []byte("private"), 0600, zip.Store, nil}}),
		"absolute":         makezip([]item{manifest, {"/absolute", []byte("x"), 0600, zip.Store, nil}}),
		"duplicate":        makezip([]item{manifest, manifest}),
		"symlink":          makezip([]item{{"manifest.json", m, os.ModeSymlink | 0777, zip.Store, nil}}),
		"unlisted asset":   makezip([]item{manifest, {"assets/a0001.png", []byte("bad"), 0600, zip.Store, nil}}),
		"unknown field":    makezip([]item{{"manifest.json", wrong("Points", []any{}), 0600, zip.Store, nil}}),
		"unknown version":  makezip([]item{{"manifest.json", wrong("PackageVersion", 999), 0600, zip.Store, nil}}),
		"missing sample":   makezip([]item{{"manifest.json", missingRaw, 0600, zip.Store, nil}}),
		"duplicate JSON":   makezip([]item{{"manifest.json", bytes.Replace(m, []byte(`"Sample":false`), []byte(`"Sample":false,"Sample":true`), 1), 0600, zip.Store, nil}}),
		"zip extra":        makezip([]item{{"manifest.json", m, 0600, zip.Store, []byte{0xfe, 0xca, 1, 0, 0}}}),
		"compression bomb": makezip([]item{{"manifest.json", bytes.Repeat([]byte(" "), 2<<20), 0600, zip.Deflate, nil}}),
		"trailing junk":    append(append([]byte(nil), good...), []byte("junk")...),
	}
	local := append([]byte(nil), good...)
	copy(local[30:43], "../unsafe.txt")
	cases["local central mismatch"] = local
	for name, b := range cases {
		t.Run(name, func(t *testing.T) {
			if _, e := portableDecode(b); e == nil {
				t.Fatal("accepted malformed archive")
			}
		})
	}
	// Actual malformed model hash matches the supplied payload; quality gate
	// still rejects it. Also verify wrong manifest hash rejects valid geometry.
	bad := studioTestGLBPacked([]byte(`{"asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"mesh":999}],"meshes":[]}`), nil)
	modelManifest := pkg.Manifest
	modelManifest.Factory.Workshops = []portableTile{{Key: "o0001", Name: "示意设备", Kind: "equipment", W: 1, D: 1, Color: "#778899", Model: "a0001", Devices: []portableTile{}}}
	modelManifest.Assets = []portableAsset{{Ref: "a0001", Kind: "model", MIME: "model/gltf-binary", Entry: "assets/a0001.glb", Size: len(bad), SHA256: portableSHA(bad)}}
	badPack, e := portableEncode(portablePackage{Manifest: modelManifest, Data: map[string][]byte{"a0001": bad}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = portableDecode(badPack); e == nil {
		t.Fatal("accepted structurally invalid GLB with valid SHA")
	}
	d, bin := studioTestGLBDoc()
	valid := studioTestGLBFromDoc(d, bin)
	modelManifest.Assets[0].Size = len(valid)
	modelManifest.Assets[0].SHA256 = strings.Repeat("0", 64)
	badPack, e = portableEncode(portablePackage{Manifest: modelManifest, Data: map[string][]byte{"a0001": valid}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = portableDecode(badPack); e == nil {
		t.Fatal("accepted asset SHA mismatch")
	}
}

// A real model/PNG and unbound visit draft make a failed late receipt
// insertion prove that every independently written row is rolled back.
func portableDevicePack(t *testing.T, builtinHint bool) []byte {
	t.Helper()
	model, e := os.ReadFile(filepath.Join("..", "..", "assets", "glb", "agv.glb"))
	if e != nil {
		t.Fatal(e)
	}
	pic := portableSmallPNG(t)
	a := portableAsset{Ref: "a0001", Kind: "model", MIME: "model/gltf-binary", Entry: "assets/a0001.glb", SHA256: portableSHA(model), Size: len(model)}
	if builtinHint {
		a.Builtin = "builtin:agv"
	}
	b := portableAsset{Ref: "a0002", Kind: "texture", MIME: "image/png", Entry: "assets/a0002.png", SHA256: portableSHA(pic), Size: len(pic)}
	p := portablePackage{Manifest: portableManifest{Format: portableFormat, PackageVersion: 1, Sample: false, Factory: portableFactory{Name: "虚构设备包", GroundColor: "#778899", CellSize: 10, Workshops: []portableTile{{Key: "o0001", Name: "示意设备", Kind: "equipment", W: 2, D: 2, Color: "#abcdef", Model: "a0001", Devices: []portableTile{}}}}, VisitDraft: &portableVisit{Title: "候选导览", Photo: "a0002", Illustrative: true, Stops: []portableVisitStop{{Key: "o0001", Name: "示意设备", Illustrative: true}}, Route: []string{"o0001"}}, Assets: []portableAsset{a, b}}, Data: map[string][]byte{"a0001": model, "a0002": pic}}
	raw, e := portableEncode(p)
	if e != nil {
		t.Fatal(e)
	}
	return raw
}
func TestPortableMissingBuiltinBecomesDynamic(t *testing.T) {
	s := onboardingFixture(t)
	// An isolated target installation without the source's shipped AGV proves
	// original bytes are included rather than requiring matching built-ins.
	s.root = t.TempDir()
	raw := portableDevicePack(t, true)
	digest := portableSHA(raw)
	var sm portableSummary
	portableCall(t, s, "POST", "/api/studio/portable/preflight", "onboard-admin", "", "", raw, 200, &sm)
	if sm.ImportAssetCount != 2 {
		t.Fatalf("missing builtin was not planned as a new dynamic asset: %+v", sm)
	}
	var result portableResult
	portableCall(t, s, "POST", "/api/studio/portable/import", "onboard-admin", strings.Repeat("e", 32), digest, raw, 201, &result)
	if strings.HasPrefix(result.FactoryID, "sample-") || !strings.HasPrefix(result.FactoryID, "import-") {
		t.Fatal("non-sample origin incorrect")
	}
	var f StudioFactory
	onboardCall(t, s, "GET", "/api/studio/factories/"+result.FactoryID, "onboard-admin", nil, 200, &f)
	if f.Workshops[0].Model == "" || f.Workshops[0].Model == "builtin:agv" {
		t.Fatal("missing builtin did not become dynamic")
	}
	var model []byte
	if e := s.db.QueryRow("SELECT body FROM studio_assets WHERE id=?", f.Workshops[0].Model).Scan(&model); e != nil {
		t.Fatal(e)
	}
	original, e := os.ReadFile(filepath.Join("..", "..", "assets", "glb", "agv.glb"))
	if e != nil || !bytes.Equal(model, original) {
		t.Fatal("fallback dynamic asset lost source bytes")
	}
}

func TestPortableV2GeometryAndScopedLinks(t *testing.T) {
	source, target := onboardingFixture(t), onboardingFixture(t)
	admin := "onboard-admin"
	var created studioOnboardingResponse
	onboardCall(t, source, "POST", "/api/studio/onboarding", admin, studioOnboardingRequest{Mode: "sample", Name: "Geometry transfer", CellSize: 10, RequestID: strings.Repeat("7", 32)}, 201, &created)
	f := created.Factory
	w := &f.Workshops[0]
	w.CenterOffsetX = 0.25
	w.CenterOffsetZ = -0.25
	d := &w.Devices[0]
	d.NativeModel = true
	d.CenterOffsetX = -0.125
	d.CenterOffsetZ = 0.125
	d.Points = []StudioPoint{{ID: "private-point-v2", Name: "private-marker-v2", Source: "mqtt", Address: "private-topic-v2"}}
	w.Connections = []StudioConnection{{From: w.Devices[0].ID, To: w.Devices[1].ID, Kind: "pipe"}}
	f.Connections = []StudioConnection{{From: f.Workshops[0].ID, To: f.Workshops[1].ID, Kind: "utility"}}
	onboardCall(t, source, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	pp := "/api/studio/portable/" + f.ID
	var preview portableSummary
	portableCall(t, source, "GET", pp+"/preview", admin, "", "", nil, 200, &preview)
	if preview.PackageVersion != 2 || !preview.Sample {
		t.Fatalf("not v2 sample %+v", preview)
	}
	raw := portableCall(t, source, "GET", pp+"/export?revision=2&visitRevision=1", admin, "", "", nil, 200, nil).Body.Bytes()
	p, e := portableDecode(raw)
	if e != nil {
		t.Fatal(e)
	}
	m := p.Manifest
	doc, _ := json.Marshal(m)
	for _, private := range []string{f.ID, f.Workshops[0].ID, f.Workshops[0].Devices[0].ID, "private-point-v2", "private-marker-v2", "private-topic-v2", "LegacyDeviceID", "LegacyPointID", "LegacyBehavior", "Points"} {
		if bytes.Contains(doc, []byte(private)) {
			t.Fatalf("manifest leaks %s", private)
		}
	}
	if len(m.Factory.Connections) != 1 || len(m.Factory.Workshops[0].Connections) != 1 {
		t.Fatal("missing graph")
	}
	var result portableResult
	portableCall(t, target, "POST", "/api/studio/portable/import", admin, strings.Repeat("8", 32), portableSHA(raw), raw, 201, &result)
	var dest StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+result.FactoryID, admin, nil, 200, &dest)
	nw := dest.Workshops[0]
	nd := nw.Devices[0]
	if !strings.HasPrefix(dest.ID, "sample-") || nw.ID == f.Workshops[0].ID || nd.ID == f.Workshops[0].Devices[0].ID ||
		nw.CenterOffsetX != 0.25 || nw.CenterOffsetZ != -0.25 || !nd.NativeModel || nd.CenterOffsetX != -0.125 || nd.CenterOffsetZ != 0.125 || len(nd.Points) != 0 || nd.LegacyDeviceID != "" {
		t.Fatalf("geometry/privacy/provenance invalid: %+v %+v", nw, nd)
	}
	if len(nw.Connections) != 1 || nw.Connections[0] != (StudioConnection{From: nd.ID, To: nw.Devices[1].ID, Kind: "pipe"}) ||
		len(dest.Connections) != 1 || dest.Connections[0] != (StudioConnection{From: nw.ID, To: dest.Workshops[1].ID, Kind: "utility"}) {
		t.Fatal("connections not scope-remapped")
	}
	bad := m
	bad.PackageVersion = 1
	if portableValidateManifest(bad) == nil {
		t.Fatal("downgrade accepted")
	}
	wrong := m.Factory.Workshops[0].Connections[0].To
	m.Factory.Workshops[0].Connections[0].To = m.Factory.Workshops[1].Devices[0].Key
	if portableValidateManifest(m) == nil {
		t.Fatal("cross-workshop connection accepted")
	}
	m.Factory.Workshops[0].Connections[0].To = wrong
	m.Factory.Connections[0].To = m.Factory.Workshops[0].Devices[0].Key
	if portableValidateManifest(m) == nil {
		t.Fatal("factory edge to a nested device accepted")
	}
}

func TestSceneCommandRemovesIncidentLinksOnly(t *testing.T) {
	f := StudioFactory{Workshops: []StudioTile{
		{ID: "work-a", Devices: []StudioTile{{ID: "dev-a"}, {ID: "dev-b"}, {ID: "dev-c"}}, Connections: []StudioConnection{{From: "dev-a", To: "dev-b", Kind: "pipe"}, {From: "dev-b", To: "dev-c", Kind: "pipe"}, {From: "dev-a", To: "dev-c", Kind: "utility"}}},
		{ID: "work-b"}, {ID: "work-c"},
	}, Connections: []StudioConnection{{From: "work-a", To: "work-b", Kind: "utility"}, {From: "work-a", To: "work-c", Kind: "utility"}}}
	msg, e := applySceneCommand(&f, []byte("{\"op\":\"removeObject\",\"id\":\"dev-b\"}"))
	if e != nil || !strings.Contains(msg, "2") || len(f.Workshops[0].Connections) != 1 || f.Workshops[0].Connections[0].To != "dev-c" || len(f.Connections) != 2 {
		t.Fatalf("device removal %q %v %+v", msg, e, f)
	}
	msg, e = applySceneCommand(&f, []byte("{\"op\":\"removeObject\",\"id\":\"work-b\"}"))
	if e != nil || len(f.Connections) != 1 || f.Connections[0].To != "work-c" || len(f.Workshops[0].Connections) != 1 {
		t.Fatalf("workshop removal %q %v %+v", msg, e, f)
	}
}

func TestPortableCanonicalExampleAsOrdinarySample(t *testing.T) {
	source, target := onboardingFixture(t), onboardingFixture(t)
	if err := source.seedStudioDemo(); err != nil {
		t.Fatal(err)
	}
	admin := "onboard-admin"
	pp := "/api/studio/portable/" + studioExampleID
	var preview portableSummary
	portableCall(t, source, "GET", pp+"/preview", admin, "", "", nil, 200, &preview)
	if preview.PackageVersion != 3 || !preview.Sample || preview.WorkshopCount != 6 || preview.DeviceCount != 27 {
		t.Fatal(preview)
	}
	raw := portableCall(t, source, "GET", fmt.Sprintf("%s/export?revision=%d&visitRevision=%d", pp, preview.Revision, preview.VisitRevision), admin, "", "", nil, 200, nil).Body.Bytes()
	p, e := portableDecode(raw)
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Manifest.Factory.Connections) == 0 {
		t.Fatal("missing example factory schematic connections")
	}
	doc, _ := json.Marshal(p.Manifest)
	for _, private := range []string{"LegacyDeviceID", "LegacyPointID", "LegacyBehavior", "Points", "Address", "Source", "SimMode", "SimSeed", studioExampleID} {
		if bytes.Contains(doc, []byte(private)) {
			t.Fatalf("canonical package leaks %s", private)
		}
	}
	var result portableResult
	portableCall(t, target, "POST", "/api/studio/portable/import", admin, strings.Repeat("9", 32), portableSHA(raw), raw, 201, &result)
	if result.FactoryID == studioExampleID || !strings.HasPrefix(result.FactoryID, "sample-") {
		t.Fatalf("example overwritten/provenance lost: %s", result.FactoryID)
	}
	var dest StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+result.FactoryID, admin, nil, 200, &dest)
	count := 0
	for _, ws := range dest.Workshops {
		if ws.AreaKind == "office" {
			if ws.OccupancyHeight != 12 || len(ws.Floors) != 3 || len(ws.Devices) != 3 || ws.Model == "" {
				t.Fatal("administrative building geometry/floors missing after copy")
			}
			for i, floor := range ws.Floors {
				if floor.Elevation != float64(i*4) || floor.Height != 4 || ws.Devices[i].FloorID != floor.ID {
					t.Fatal("administrative floor membership or datum lost")
				}
			}
		}
		for _, d := range ws.Devices {
			count++
			if len(d.Points) > 0 || d.LegacyDeviceID != "" || (ws.AreaKind != "office" && !d.NativeModel) {
				t.Fatal("unexpected original identifiers or missing geometry")
			}
		}
	}
	if count != 27 || len(dest.Workshops) != 6 || len(dest.Connections) != len(p.Manifest.Factory.Connections) {
		t.Fatal("canonical geometry lost")
	}
	if onboardCount(t, target, "SELECT count(*) FROM studio_release_heads") != 0 {
		t.Fatal("import unexpectedly published")
	}
}
