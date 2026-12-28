package main

import (
	"bytes"
	"encoding/json"
	"image"
	"strings"
	"testing"
	"unicode"
)

func TestStudioBuiltinChineseNamesAndMaterials(t *testing.T) {
	s := onboardingFixture(t)
	const admin = "onboard-admin"
	var response struct{ Assets []StudioAsset }
	onboardCall(t, s, "GET", "/api/studio/assets", admin, nil, 200, &response)
	got := map[string]StudioAsset{}
	for _, a := range response.Assets {
		got[a.ID] = a
	}
	for _, n := range studioBuiltins {
		a := got["builtin:"+n]
		chinese := strings.ContainsFunc(a.Name, func(r rune) bool { return unicode.Is(unicode.Han, r) })
		if a.ID == "" || !chinese || a.Kind != "model" || a.URL != "/assets/glb/"+n+".glb" {
			t.Fatalf("missing or invalid Chinese model metadata: %+v", a)
		}
	}
	if len(studioBuiltinTextures) != 9 {
		t.Fatal("expected eight new plus one existing material")
	}
	for _, m := range studioBuiltinTextures {
		id := "builtin:" + m.Stem
		a := got[id]
		if a.ID == "" || !strings.ContainsFunc(a.Name, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || a.Kind != "texture" || a.Size <= 0 || a.URL != "/assets/textures/"+m.Stem+".jpg" || studioBuiltinKind(id) != "texture" || !studioStaticFiles[a.URL] || !studioBuiltinPublic(a.URL) || studioBuiltinPublic(a.URL+".b64") {
			t.Fatalf("bad material metadata or allowlist: %+v", a)
		}
		_, mime, b, e := s.portableBuiltinBytes(id)
		if e != nil || mime != "image/jpeg" || len(b) != a.Size {
			t.Fatalf("material bytes %s %s %v", id, mime, e)
		}
		cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
		if e != nil || format != "jpeg" || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1024 || cfg.Height > 1024 {
			t.Fatalf("unexpected JPEG %s %+v %s %v", id, cfg, format, e)
		}
	}
	for _, bad := range []string{"builtin:epoxy", "builtin:unknown", "builtin:epoxy-gray.jpg", "builtin:Epoxy-gray"} {
		if _, ok := s.studioBuiltinMeta(bad); ok || studioBuiltinKind(bad) != "invalid" {
			t.Fatal("unknown texture accepted", bad)
		}
	}
	for _, p := range []string{"/assets/textures/unknown.jpg", "/assets/textures/epoxy-gray.jpg.b64", "/assets/textures/Epoxy-gray.jpg", "/assets/textures/../textures/epoxy-gray.jpg"} {
		if studioBuiltinPublic(p) || studioStaticFiles[p] {
			t.Fatal("unexpected public path", p)
		}
	}
}

func TestStudioMaterialPortableAndVisitIsolation(t *testing.T) {
	source, target := onboardingFixture(t), onboardingFixture(t)
	const admin, viewer = "onboard-admin", "onboard-view"
	f := StudioFactory{Name: "Synthetic material test", CellSize: 1, GroundColor: "#223344", GroundTexture: "builtin:epoxy-green",
		Workshops: []StudioTile{
			{ID: "visible", Name: "Approved hall", Kind: "workshop", W: 8, D: 8, Model: "builtin:factorybuilding", Texture: "builtin:brushed-steel", Color: "#789abc", ModelScale: 1},
			{ID: "hidden", Name: "Unapproved hall", Kind: "workshop", X: 20, W: 8, D: 8, Model: "builtin:factorybuilding", Texture: "builtin:industrial-brick", Color: "#789abc", ModelScale: 1},
		},
		BaseMap: &StudioBaseMap{Asset: "builtin:asphalt-industrial", X: -3, Z: -3, W: 40, D: 20, Opacity: .5},
	}
	onboardCall(t, source, "POST", "/api/studio/factories", admin, f, 201, &f)
	onboardCall(t, source, "POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision}, 200, nil)
	var runtime StudioRuntime
	onboardCall(t, source, "GET", "/api/studio/runtime/"+f.ID, viewer, nil, 200, &runtime)
	if runtime.Factory.BaseMap != nil || runtime.Factory.GroundTexture != f.GroundTexture || runtime.Factory.Workshops[0].Texture != f.Workshops[0].Texture {
		t.Fatal("published texture mismatch or unapproved map exposed")
	}
	assets := map[string]bool{}
	for _, a := range runtime.Assets {
		assets[a.ID] = true
	}
	if !assets["builtin:epoxy-green"] || !assets["builtin:brushed-steel"] || !assets["builtin:industrial-brick"] || assets["builtin:asphalt-industrial"] {
		t.Fatal("release resource isolation failed")
	}
	config := StudioVisitConfig{Title: "Synthetic approved visit", Stops: []StudioVisitStop{{ID: "visible", Name: "Approved hall"}}}
	proj, e := source.visitProject(source.db, f, config, "", true, false)
	if e != nil {
		t.Fatal(e)
	}
	public, _ := json.Marshal(proj)
	for _, hidden := range []string{"epoxy-green", "industrial-brick", "asphalt-industrial"} {
		if bytes.Contains(public, []byte(hidden)) {
			t.Fatal("unapproved material disclosed", hidden)
		}
	}
	if !bytes.Contains(public, []byte("brushed-steel")) {
		t.Fatal("approved object's material missing")
	}
	config.GroundTexture = true
	proj, e = source.visitProject(source.db, f, config, "", true, false)
	if e != nil || proj.Factory.GroundTexture != "builtin:epoxy-green" {
		t.Fatal("explicit ground approval lost", e)
	}
	pp := "/api/studio/portable/" + f.ID
	var preview portableSummary
	portableCall(t, source, "GET", pp+"/preview", admin, "", "", nil, 200, &preview)
	raw := portableCall(t, source, "GET", pp+"/export?revision=1&visitRevision=0", admin, "", "", nil, 200, nil).Body.Bytes()
	var result portableResult
	portableCall(t, target, "POST", "/api/studio/portable/import", admin, strings.Repeat("8", 32), portableSHA(raw), raw, 201, &result)
	var imported StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+result.FactoryID, admin, nil, 200, &imported)
	if imported.GroundTexture != "builtin:epoxy-green" || imported.BaseMap == nil || imported.BaseMap.Asset != "builtin:asphalt-industrial" || imported.Workshops[0].Texture != "builtin:brushed-steel" || imported.Workshops[1].Texture != "builtin:industrial-brick" {
		t.Fatalf("material references lost %+v", imported)
	}
	if onboardCount(t, target, "SELECT count(*) FROM studio_release_heads") != 0 {
		t.Fatal("import published automatically")
	}
}
