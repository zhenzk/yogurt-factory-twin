package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudioVisitIsolationAndLifecycle(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "admin-fixture-only")
	t.Setenv("TWIN_VIEW_TOKEN", "view-fixture-only")
	t.Setenv("RENDER", "")
	db := schemaTestDB(t)
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	root := t.TempDir()
	if e := os.WriteFile(filepath.Join(root, "studio-visit-page.html"), []byte("<html>visit fixture</html>"), 0600); e != nil {
		t.Fatal(e)
	}
	s := &Server{db: db, root: root}
	const now = "2026-12-26T12:00:00Z"
	model, e := os.ReadFile(filepath.Join("..", "..", "assets", "glb", "agv.glb"))
	if e != nil {
		t.Fatal(e)
	}
	photo := []byte("fixture-opaque-image-bytes")
	for _, id := range []string{"approved-model", "hidden-model"} {
		schemaExec(t, db, "INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", id, "internal-secret-"+id, "model", "model/gltf-binary", model, len(model), now)
	}
	for _, id := range []string{"cover-photo", "station-photo", "hidden-photo", "ground-private"} {
		schemaExec(t, db, "INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", id, "internal-secret-"+id, "texture", "image/png", photo, len(photo), now)
	}
	testPoint := []StudioPoint{{ID: "private-point", Name: "secret-pressure", Address: "secret-topic", Source: "mqtt", Node: "secret-node"}}
	approvedDevice := StudioTile{ID: "w-approved-d", Name: "secret-device-public", Kind: "equipment", X: 1, Z: 1, W: 1, D: 1, Color: "#aabbcc", Model: "approved-model", Points: testPoint, SimMode: "alarm", SimSeed: 5}
	hiddenDevice := StudioTile{ID: "w-hidden-d", Name: "secret-device-hidden", Kind: "equipment", X: 3, Z: 3, W: 1, D: 1, Color: "#112233", Model: "hidden-model", Points: testPoint}
	f := StudioFactory{ID: "f1", Name: "secret-factory", Description: "secret-detail", Revision: 4, CellSize: 10, GroundColor: "#8899aa", GroundTexture: "ground-private", Workshops: []StudioTile{
		{ID: "w-public", Name: "secret-workshop-public", Kind: "workshop", X: 0, Z: 0, W: 4, D: 4, Color: "#778899", Devices: []StudioTile{approvedDevice, hiddenDevice}, Points: testPoint},
		{ID: "w-hidden", Name: "secret-workshop-hidden", Kind: "workshop", X: 8, Z: 0, W: 4, D: 4, Color: "#778899", Texture: "hidden-photo", Model: "hidden-model", Points: testPoint},
		{ID: "top-e", Name: "secret-top", Kind: "equipment", X: 15, Z: 0, W: 1, D: 1, Color: "#778899", Model: "builtin:agv", Points: testPoint},
	}}
	raw, _ := json.Marshal(f)
	schemaExec(t, db, "INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, f.Revision, string(raw), now)
	schemaExec(t, db, "INSERT INTO studio_releases VALUES(?,?,?,?,?,?)", f.ID, 1, f.Revision, string(raw), now, "secret-release-note")
	schemaExec(t, db, "INSERT INTO studio_release_heads VALUES(?,?,?,?)", f.ID, 1, 1, now)
	request := func(method, path, token string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(b))
		r.RemoteAddr = "192.0.2.10:5432"
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			r.Header.Set("X-Twin-Token", token)
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: expected %d got %d: %s", method, path, want, w.Code, w.Body.String())
		}
		return w
	}
	admin := "admin-fixture-only"
	viewer := "view-fixture-only"
	cfgPath := "/api/studio/visit-config/f1"
	visitPath := "/api/studio/visit/f1"
	request("GET", visitPath, "", nil, 404)
	{
		unavailable := request("GET", "/visit/f1.html", "", nil, 404)
		if !strings.Contains(unavailable.Header().Get("Content-Type"), "text/html") || !strings.Contains(unavailable.Body.String(), "访客展示暂不可用") {
			t.Fatal("missing friendly error page")
		}
	}
	request("GET", cfgPath, "", nil, 403)
	request("GET", cfgPath, viewer, nil, 403)
	request("GET", "/api/studio/runtime/f1", "", nil, 403)
	manage := func(w *httptest.ResponseRecorder) studioVisitAdminResponse {
		t.Helper()
		var d studioVisitAdminResponse
		if e = json.Unmarshal(w.Body.Bytes(), &d); e != nil {
			t.Fatal(e)
		}
		return d
	}
	init := manage(request("GET", cfgPath, admin, nil, 200))
	if !init.AccessReady || init.Config.Revision != 0 || init.Published.Enabled || init.Config.Stops == nil || init.Config.Route == nil || len(init.Candidates) != 5 || len(init.Photos) != 4 {
		t.Fatalf("unexpected admin init %+v", init)
	}
	c := StudioVisitConfig{Revision: 0, ReleaseVersion: 1, ReleaseGeneration: 1, Title: "Public tour", Intro: "public intro", Photo: "cover-photo", Illustrative: true,
		Stops: []StudioVisitStop{
			{ID: "w-public", Name: "Public hall", Purpose: "public purpose", Intro: "public hall intro"},
			{ID: "w-approved-d", Name: "Public model", Purpose: "approved device", Photo: "station-photo"},
			{ID: "top-e", Name: "Public outdoor equipment", Illustrative: true},
		}, Route: []string{"top-e", "w-public"}}
	invalid := c
	invalid.Stops = []StudioVisitStop{c.Stops[1]}
	invalid.Route = nil
	request("PUT", cfgPath, admin, invalid, 400)
	invalid = c
	invalid.Route = []string{"w-hidden"}
	request("PUT", cfgPath, admin, invalid, 400)
	invalid = c
	invalid.Route = []string{"w-public", "w-public"}
	request("PUT", cfgPath, admin, invalid, 400)
	invalid = c
	invalid.Photo = "approved-model"
	request("PUT", cfgPath, admin, invalid, 400)
	invalid = c
	invalid.ReleaseGeneration = 99
	request("PUT", cfgPath, admin, invalid, 409)
	preview := request("POST", cfgPath+"/preview", admin, c, 200)
	if !strings.Contains(preview.Body.String(), "/api/studio/assets/approved-model") {
		t.Fatal("preview model URL did not use admin asset route")
	}
	state := manage(request("PUT", cfgPath, admin, c, 200))
	c = state.Config
	if c.Revision != 1 || state.Published.Enabled {
		t.Fatal("save implicitly published or wrong revision")
	}
	request("PUT", cfgPath, admin, invalid, 409)
	request("GET", visitPath, "", nil, 404)
	pub := map[string]any{"Revision": 1, "ReleaseVersion": 1, "ReleaseGeneration": 1}
	request("POST", cfgPath+"/publish", admin, pub, 400)
	pub["ApproveAssets"] = true
	t.Setenv("TWIN_VIEW_TOKEN", "")
	state = manage(request("GET", cfgPath, admin, nil, 200))
	if state.AccessReady {
		t.Fatal("missing distinct business token allowed access")
	}
	request("POST", cfgPath+"/publish", admin, pub, 409)
	t.Setenv("TWIN_VIEW_TOKEN", admin)
	request("POST", cfgPath+"/publish", admin, pub, 409)
	t.Setenv("TWIN_VIEW_TOKEN", viewer)
	state = manage(request("POST", cfgPath+"/publish", admin, pub, 200))
	if !state.Published.Enabled || state.Published.ConfigRevision != 1 {
		t.Fatal("guest not published")
	}
	resp := request("GET", visitPath, "", nil, 200)
	// Assert serialized data contains no internal names, telemetry fields, hidden
	// IDs, secret release metadata or internal asset URLs.
	for _, forbidden := range []string{"secret-", "internal-", "w-hidden", "hidden-model", "hidden-photo", "ground-private", "Points", "Address", "Source", "SimMode", "SimSeed", "/api/studio/runtime", "/api/studio/assets/", "ReleaseVersion", "Generation"} {
		if strings.Contains(resp.Body.String(), forbidden) {
			t.Fatalf("visitor payload leaks %s: %s", forbidden, resp.Body.String())
		}
	}
	if !strings.Contains(resp.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("visitor response cacheable")
	}
	var p studioVisitProjection
	if e = json.Unmarshal(resp.Body.Bytes(), &p); e != nil {
		t.Fatal(e)
	}
	if p.Factory.Name != "Public tour" || len(p.Factory.Workshops) != 2 || len(p.Factory.Workshops[0].Devices) != 1 || p.Factory.Workshops[0].Devices[0].Name != "Public model" || len(p.Visit.Stops) != 3 || len(p.Visit.Route) != 2 || p.Visit.Route[0] != "top-e" {
		t.Fatalf("unexpected projection: %+v", p)
	}
	if p.Factory.GroundTexture != "" || p.Visit.Photo != "cover-photo" {
		t.Fatal("photo/ground approval incorrect")
	}
	wresp := request("GET", visitPath+"/workshops/w-public", "", nil, 200)
	var wproj studioVisitProjection
	if e = json.Unmarshal(wresp.Body.Bytes(), &wproj); e != nil {
		t.Fatal(e)
	}
	if len(wproj.Factory.Workshops) != 1 || len(wproj.Visit.Stops) != 2 || len(wproj.Visit.Route) != 1 || wproj.Visit.Route[0] != "w-public" {
		t.Fatal("workshop projection or route not scoped")
	}
	request("GET", visitPath+"/workshops/w-hidden", "", nil, 404)
	request("GET", visitPath+"/workshops/top-e", "", nil, 404)
	request("GET", "/visit/f1.html", "", nil, 200)
	request("GET", "/visit/workshops/f1/w-public.html", "", nil, 200)
	request("GET", "/visit/workshops/f1/w-hidden.html", "", nil, 404)
	request("GET", visitPath+"/assets/hidden-model", "", nil, 404)
	request("GET", visitPath+"/assets/hidden-photo", "", nil, 404)
	request("GET", visitPath+"/assets/ground-private", "", nil, 404)
	mresp := request("GET", visitPath+"/assets/approved-model", "", nil, 200)
	if !bytes.Equal(mresp.Body.Bytes(), model) || !strings.Contains(mresp.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("approved model not served correctly")
	}
	request("GET", visitPath+"/assets/cover-photo", "", nil, 200)
	request("GET", visitPath+"/assets/station-photo", "", nil, 200)
	request("GET", "/api/studio/assets/approved-model", "", nil, 403)
	request("GET", "/api/studio/runtime/f1/asset/approved-model?version=1", "", nil, 403)
	request("GET", "/api/studio/runtime/f1", viewer, nil, 200)
	request("POST", visitPath, "", nil, 405)
	// Removing the configured business token closes the guest projection, but
	// normal token-enabled publication remains available after it is restored.
	t.Setenv("TWIN_VIEW_TOKEN", "")
	request("GET", visitPath, "", nil, 404)
	request("GET", visitPath+"/assets/approved-model", "", nil, 404)
	t.Setenv("TWIN_VIEW_TOKEN", viewer)
	c.Title = "Changed draft only"
	state = manage(request("PUT", cfgPath, admin, c, 200))
	c = state.Config
	if c.Revision != 2 || state.Published.ConfigRevision != 1 || !state.Published.Enabled {
		t.Fatal("draft and publication coupled")
	}
	if strings.Contains(request("GET", visitPath, "", nil, 200).Body.String(), c.Title) {
		t.Fatal("unsaved guest draft leaked")
	}
	request("POST", cfgPath+"/publish", admin, pub, 409)
	pub["Revision"] = 2
	request("POST", cfgPath+"/publish", admin, pub, 200)
	if !strings.Contains(request("GET", visitPath, "", nil, 200).Body.String(), c.Title) {
		t.Fatal("reapproved draft not visible")
	}
	request("POST", cfgPath+"/disable", admin, map[string]any{}, 200)
	request("GET", visitPath, "", nil, 404)
	request("GET", visitPath+"/assets/approved-model", "", nil, 404)
	{
		unavailable := request("GET", "/visit/f1.html", "", nil, 404)
		if !strings.Contains(unavailable.Header().Get("Content-Type"), "text/html") || !strings.Contains(unavailable.Body.String(), "访客展示暂不可用") {
			t.Fatal("missing friendly error page")
		}
	}
	request("GET", "/api/studio/runtime/f1", viewer, nil, 200)
	request("POST", cfgPath+"/publish", admin, pub, 200)
	// A business release change and rollback to the old version increment the
	// generation. The old guest approval cannot reopen on either operation.
	request("POST", "/api/studio/releases/f1", admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: 4, ExpectedGeneration: 1}, 409)
	request("GET", visitPath, "", nil, 200)
	request("POST", "/api/studio/releases/f1", admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: 4, ExpectedGeneration: 1, ConfirmVisitInvalidation: true}, 200)
	request("GET", visitPath, "", nil, 404)
	request("POST", "/api/studio/releases/f1", admin, StudioReleaseRequest{Action: "rollback", Version: 1, ExpectedGeneration: 2}, 200)
	request("GET", visitPath, "", nil, 404)
	state = manage(request("GET", cfgPath, admin, nil, 200))
	if state.Published.Enabled || state.Config.ReleaseGeneration != 1 || state.Head.Generation != 3 {
		t.Fatal("visitor publication followed release generation automatically")
	}
	request("POST", cfgPath+"/publish", admin, pub, 409)
}

func TestStudioVisitLegacyStaticIsolation(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "admin-fixture-only")
	t.Setenv("TWIN_VIEW_TOKEN", "view-fixture-only")
	root := t.TempDir()
	if e := os.MkdirAll(filepath.Join(root, "config"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "config", "datasource.json"), []byte("private legacy fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "config", "bindings.json"), []byte("private legacy bindings"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "studio-visit-page.html"), []byte("visitor shell fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	s := &Server{root: root}
	check := func(path, token string, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.route(w, r)
		if w.Code != want {
			t.Fatalf("%s expected %d got %d: %s", path, want, w.Code, w.Body.String())
		}
	}
	check("/config/datasource.json", "", 404)
	check("/config/bindings.json", "", 404)
	check("/%63onfig/datasource.json", "", 404)
	check("/%2563onfig/datasource.json", "", 404)
	check("/config%2e/datasource.json", "", 404)
	check("/config%5cdatasource.json", "", 404)
	check("/CONFIG/datasource.json", "", 404)
	check("/config./datasource.json", "", 404)
	check("/studio-visit-page.html", "", 404)
	check("/STUDIO-VISIT-PAGE.HTML", "", 404)
	s.studioDemo = true
	check("/config/datasource.json", "", 403)
	check("/config/datasource.json", "view-fixture-only", 200)
	t.Setenv("TWIN_VIEW_TOKEN", "")
	check("/config/datasource.json", "", 200)
}
