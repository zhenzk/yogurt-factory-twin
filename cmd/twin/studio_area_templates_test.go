package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudioAreaTemplateMaintenanceAPI(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "area-template-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "area-template-view")
	t.Setenv("TWIN_ACCOUNT_TRUST_HTTPS_PROXY", "")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "area.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: filepath.Join("..", "..")}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	req := func(method, path, token, cookie string, body any) *httptest.ResponseRecorder {
		var b []byte
		if raw, ok := body.([]byte); ok {
			b = raw
		} else if body != nil {
			b, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, bytes.NewReader(b))
		r.RemoteAddr = "127.0.0.1:44444"
		r.Header.Set("Content-Type", "application/json")
		if _, ok := body.([]byte); ok {
			r.Header.Set("Content-Type", "application/octet-stream")
		}
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		if token != "" {
			r.Header.Set("X-Twin-Token", token)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("want %d got %d: %s", want, w.Code, w.Body.String())
		}
	}
	read := func(w *httptest.ResponseRecorder, d any) {
		t.Helper()
		if e := json.Unmarshal(w.Body.Bytes(), d); e != nil {
			t.Fatal(e)
		}
	}
	w := req("POST", "/api/studio/account/users", "area-template-admin", "", map[string]any{"Action": "create", "Username": "worker-area", "Name": "Area Worker", "Password": "fixture-area-password-X1"})
	check(w, 200)
	w = req("POST", "/api/studio/account/login", "", "", map[string]string{"Username": "worker-area", "Password": "fixture-area-password-X1"})
	check(w, 200)
	c := w.Result().Cookies()[0]
	cookie := c.Name + "=" + c.Value
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		return req(method, path, "", cookie, body)
	}
	doc, bin := studioTestGLBDoc()
	glb := studioTestGLBFromDoc(doc, bin)
	w = call("POST", "/api/studio/assets?kind=model&name=fixture-area.glb", glb)
	check(w, 201)
	var asset StudioAsset
	read(w, &asset)
	if _, e = db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "legacy-bad-area", "bad.glb", "model", "model/gltf-binary", []byte("invalid fake GLB data"), 21, "now"); e != nil {
		t.Fatal(e)
	}
	tpl := StudioTemplate{Area: true, Name: "Pipe rack", Category: "Infrastructure", WidthMeters: 512, DepthMeters: 64, Tile: StudioTile{ID: "old", Name: "old", Kind: "workshop", AreaKind: "piperack", X: 5, Z: 4, W: 32, D: 4, Color: "#778899", Model: asset.ID}}
	path := "/api/studio/templates"
	check(req("GET", path, "area-template-view", "", nil), 403)
	check(req("POST", path, "area-template-view", "", tpl), 403)
	w = call("POST", path, tpl)
	check(w, 201)
	var rack StudioTemplate
	read(w, &rack)
	if !rack.Area || rack.Tile.Kind != "workshop" || rack.Tile.AreaKind != "piperack" || rack.Tile.W != 1 || rack.Tile.D != 1 || rack.Tile.X != 0 || rack.Tile.Z != 0 || rack.WidthMeters != 512 || rack.DepthMeters != 64 || !rack.Available || rack.Origin != "custom" || !strings.HasPrefix(rack.ID, "custom-") {
		t.Fatal(rack)
	}
	building := tpl
	building.Name = "Production building"
	building.WidthMeters = 100
	building.DepthMeters = 80
	building.Tile.AreaKind = "workshop"
	building.Tile.LocalBounds = true
	w = call("POST", path, building)
	check(w, 201)
	var buildingOut StudioTemplate
	read(w, &buildingOut)
	if !buildingOut.Tile.LocalBounds || !buildingOut.Area {
		t.Fatal(buildingOut)
	}
	equipment := tpl
	equipment.Area = false
	equipment.Name = "Equipment"
	equipment.Tile.Kind = "equipment"
	equipment.Tile.AreaKind = ""
	equipment.WidthMeters = 4
	equipment.DepthMeters = 2
	w = call("POST", path, equipment)
	check(w, 201)
	var eq StudioTemplate
	read(w, &eq)
	if eq.Area || eq.Tile.Kind != "equipment" || !eq.Available || bytes.Contains(w.Body.Bytes(), []byte("\"Area\"")) {
		t.Fatal(w.Body.String())
	}
	cases := []struct {
		name   string
		mutate func(*StudioTemplate)
		status int
	}{
		{"unknown-area", func(a *StudioTemplate) { a.Tile.AreaKind = "parking" }, 400},
		{"missing-kind", func(a *StudioTemplate) { a.Tile.AreaKind = "" }, 400},
		{"wrong-kind", func(a *StudioTemplate) { a.Tile.Kind = "equipment" }, 400},
		{"legacy-workshop", func(a *StudioTemplate) { a.Area = false }, 400},
		{"missing-model", func(a *StudioTemplate) { a.Tile.Model = "" }, 400},
		{"unknown-model", func(a *StudioTemplate) { a.Tile.Model = "missing" }, 400},
		{"invalid-legacy-model", func(a *StudioTemplate) { a.Tile.Model = "legacy-bad-area" }, 422},
		{"nested-device", func(a *StudioTemplate) { a.Tile.Devices = []StudioTile{{ID: "x"}} }, 400},
		{"points", func(a *StudioTemplate) { a.Tile.Points = []StudioPoint{{ID: "x"}} }, 400},
		{"connections", func(a *StudioTemplate) { a.Tile.Connections = []StudioConnection{{From: "x", To: "y", Kind: "pipe"}} }, 400},
		{"tag", func(a *StudioTemplate) { a.Tile.DataTag = &StudioDataTag{} }, 400},
		{"flat", func(a *StudioTemplate) { a.Tile.Flat = true }, 400},
		{"native", func(a *StudioTemplate) { a.Tile.NativeModel = true }, 400},
		{"legacy-id", func(a *StudioTemplate) { a.Tile.LegacyDeviceID = "legacy-x" }, 400},
		{"simulation", func(a *StudioTemplate) { a.Tile.SimMode = "online" }, 400},
		{"bounds-linear", func(a *StudioTemplate) { a.Tile.LocalBounds = true }, 400},
		{"too-long", func(a *StudioTemplate) { a.WidthMeters = 512.1 }, 400},
		{"too-wide", func(a *StudioTemplate) { a.DepthMeters = 64.1 }, 400},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) { bad := tpl; item.mutate(&bad); w := call("POST", path, bad); check(w, item.status) })
	}
	swapped := tpl
	swapped.Name = "Rotated linear"
	swapped.WidthMeters = 64
	swapped.DepthMeters = 512
	w = call("POST", path, swapped)
	check(w, 201)
	w = call("GET", path, nil)
	check(w, 200)
	var out struct{ Templates []StudioTemplate }
	read(w, &out)
	areas, customEquip, builtin := 0, 0, 0
	for _, a := range out.Templates {
		if a.Origin == "builtin" {
			if a.Area {
				t.Fatal("builtin equipment mixed into area")
			}
			builtin++
			continue
		}
		if a.Area {
			areas++
			if !a.Available || a.Tile.Kind != "workshop" {
				t.Fatal(a)
			}
		} else {
			customEquip++
			if a.Tile.Kind != "equipment" {
				t.Fatal(a)
			}
		}
	}
	if areas != 3 || customEquip != 1 || builtin == 0 {
		t.Fatal(areas, customEquip, builtin)
	}
	var count, audit int
	if e = db.QueryRow("SELECT count(*) FROM studio_templates").Scan(&count); e != nil || count != 4 {
		t.Fatal(count, e)
	}
	if e = db.QueryRow("SELECT count(*) FROM studio_audit WHERE action='create-template'").Scan(&audit); e != nil || audit != 4 {
		t.Fatal(audit, e)
	}
}
