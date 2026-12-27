package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestStudioReleaseIsolation(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "test-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "test-view")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "release.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: filepath.Join("..", ".."), studioDemo: true}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	req := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(b))
		r.RemoteAddr = "192.168.1.5:1234"
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		return w
	}
	status := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("want %d got %d: %s", want, w.Code, w.Body.String())
		}
	}
	read := func(w *httptest.ResponseRecorder, dst any) {
		t.Helper()
		if e := json.Unmarshal(w.Body.Bytes(), dst); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "img", "texture.png", "texture", "image/png", []byte{1, 2, 3}, 3, "now"); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "unused", "another.png", "texture", "image/png", []byte{4, 5, 6}, 3, "now"); e != nil {
		t.Fatal(e)
	}
	f := StudioFactory{Name: "工厂原发布", CellSize: 10, GroundColor: "#112233", GroundTexture: "img", Workshops: []StudioTile{{ID: "ws", Name: "车间", X: 0, Z: 0, W: 2, D: 2, Color: "#112233", Devices: []StudioTile{{ID: "d1", Name: "设备", X: 1, Z: 1, W: 1, D: 1, Rotation: 37, ModelScale: .7, ModelY: .2, CustomMaterial: true, Roughness: .3, Metalness: .7, Color: "#112233", Points: []StudioPoint{{ID: "temp", Name: "温度", Unit: "℃", Source: "simulate", Min: 0, Max: 100, Base: 50, PeriodSec: 10}, {ID: "pressure", Name: "压力", Source: "mqtt", Address: "private/pressure"}}}}}}}
	w := req("POST", "/api/studio/factories", "test-admin", f)
	status(w, 201)
	read(w, &f)
	draft := "/api/studio/factories/" + f.ID
	rel := "/api/studio/releases/" + f.ID
	runtime := "/api/studio/runtime/" + f.ID
	status(req("GET", runtime, "test-view", nil), 404)
	status(req("GET", draft, "test-view", nil), 403)
	status(req("GET", rel, "test-view", nil), 403)
	status(req("GET", "/api/studio/assets", "test-view", nil), 403)
	status(req("POST", rel, "test-view", StudioReleaseRequest{Action: "publish", ExpectedRevision: 1}), 403)
	status(req("POST", rel, "test-admin", StudioReleaseRequest{Action: "publish", ExpectedRevision: 2}), 409)
	status(req("POST", rel, "test-admin", StudioReleaseRequest{Action: "publish", ExpectedRevision: 1}), 200)
	var run StudioRuntime
	w = req("GET", runtime, "test-view", nil)
	status(w, 200)
	read(w, &run)
	if run.Release.Version != 1 || run.Factory.Name != f.Name || run.Head.Generation != 1 || len(run.Assets) != 2 || run.Factory.Workshops[0].Devices[0].Points[1].Address != "" {
		t.Fatal(run)
	}
	status(req("GET", runtime+"/asset/img?version=1", "test-view", nil), 200)
	status(req("GET", runtime+"/asset/unused?version=1", "test-view", nil), 404)
	status(req("GET", "/api/studio/assets/img", "test-view", nil), 403)
	w = req("GET", runtime+"/points?tile=d1&version=1", "test-view", nil)
	status(w, 200)
	var pts struct {
		Readings []struct {
			Quality string
			Value   *float64
		}
	}
	read(w, &pts)
	if len(pts.Readings) != 2 || pts.Readings[0].Quality != "模拟" || pts.Readings[0].Value == nil || pts.Readings[1].Value != nil || pts.Readings[1].Quality != "未连接" {
		t.Fatal(pts)
	}
	// Same stored release under production must not emit any simulated telemetry.
	s.studioDemo = false
	w = req("GET", runtime+"?mode=demo", "test-view", nil)
	status(w, 200)
	read(w, &run)
	publishedPoint := run.Factory.Workshops[0].Devices[0].Points[0]
	if run.Mode != "production" || publishedPoint.Source != "unconnected" || publishedPoint.Base != 0 || publishedPoint.AlarmEnabled {
		t.Fatal("production published setup leaked demo profile", run)
	}
	w = req("GET", runtime+"/points?tile=d1&version=1&mode=demo", "test-view", nil)
	status(w, 200)
	var prod struct {
		Mode     string
		At       string
		State    StudioState
		Readings []StudioReading
	}
	read(w, &prod)
	if prod.Mode != "production" || prod.At != "" || prod.State.State != "unconnected" || prod.State.AlarmCount != 0 || len(prod.Readings) != 2 {
		t.Fatal(prod)
	}
	for _, p := range prod.Readings {
		if p.Value != nil || p.Alarm || p.At != "" || p.Quality != "未接入" {
			t.Fatal("production fabricated telemetry", p)
		}
	}
	w = req("GET", runtime+"/summary?version=1&mode=demo", "test-view", nil)
	status(w, 200)
	var sum struct {
		Mode   string
		States []StudioState
	}
	read(w, &sum)
	if sum.Mode != "production" || len(sum.States) != 1 || sum.States[0].State != "unconnected" || sum.States[0].AlarmCount != 0 || sum.States[0].At != "" || sum.States[0].PointCount != 2 {
		t.Fatal(sum)
	}
	var preserved StudioFactory
	read(req("GET", draft, "test-admin", nil), &preserved)
	if preserved.Workshops[0].Devices[0].Points[0].Source != "simulate" || preserved.Workshops[0].Devices[0].Points[0].Base != 50 {
		t.Fatal("stored draft mutated")
	}
	bypass := httptest.NewRecorder()
	s.route(bypass, httptest.NewRequest("GET", "/mqtt-sim?mode=demo", nil))
	status(bypass, 404)
	s.studioDemo = true

	f.Name = "只更新草稿"
	w = req("PUT", draft, "test-admin", f)
	status(w, 200)
	read(w, &f)
	if f.Revision != 2 {
		t.Fatal(f)
	}
	w = req("GET", runtime, "test-view", nil)
	status(w, 200)
	read(w, &run)
	if run.Factory.Name != "工厂原发布" {
		t.Fatal("draft leaked")
	}
	status(req("POST", rel, "test-admin", StudioReleaseRequest{Action: "publish", ExpectedRevision: 2, ExpectedGeneration: 0}), 409)
	status(req("POST", rel, "test-admin", StudioReleaseRequest{Action: "publish", ExpectedRevision: 2, ExpectedGeneration: 1, Note: "第二版"}), 200)
	w = req("GET", runtime, "test-view", nil)
	status(w, 200)
	read(w, &run)
	if run.Release.Version != 2 || run.Factory.Name != f.Name {
		t.Fatal(run)
	}
	status(req("GET", runtime+"/asset/img?version=1", "test-view", nil), 409)
	status(req("POST", rel, "test-admin", StudioReleaseRequest{Action: "rollback", Version: 1, ExpectedGeneration: 2}), 200)
	w = req("GET", runtime, "test-view", nil)
	status(w, 200)
	read(w, &run)
	if run.Release.Version != 1 || run.Factory.Name != "工厂原发布" {
		t.Fatal(run)
	}
	var draftRead StudioFactory
	w = req("GET", draft, "test-admin", nil)
	status(w, 200)
	read(w, &draftRead)
	if draftRead.Name != "只更新草稿" || draftRead.Revision != 2 {
		t.Fatal("rollback changed draft")
	}
	status(req("POST", rel, "test-admin", StudioReleaseRequest{Action: "stop", ExpectedGeneration: 3}), 200)
	status(req("GET", runtime, "test-view", nil), 404)
	var head StudioHead
	w = req("GET", runtime+"/status", "test-view", nil)
	status(w, 200)
	read(w, &head)
	if head.ActiveVersion != 0 || head.Generation != 4 {
		t.Fatal(head)
	}
	status(req("POST", rel, "test-admin", StudioReleaseRequest{Action: "rollback", Version: 2, ExpectedGeneration: 4}), 200)
	w = req("GET", runtime, "test-view", nil)
	status(w, 200)
	read(w, &run)
	if run.Release.Version != 2 || run.Head.Generation != 5 {
		t.Fatal(run)
	}
	var history struct {
		Head     StudioHead
		Releases []StudioRelease
	}
	w = req("GET", rel, "test-admin", nil)
	status(w, 200)
	read(w, &history)
	if len(history.Releases) != 2 {
		t.Fatal(history)
	}
	f.Workshops[0].Devices[0].Points[0].Min = 1000
	status(req("PUT", draft, "test-admin", f), 400)
}
