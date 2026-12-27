package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func onboardingFixture(t *testing.T) *Server {
	t.Helper()
	t.Setenv("TWIN_ADMIN_TOKEN", "onboard-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "onboard-view")
	t.Setenv("RENDER", "")
	db := schemaTestDB(t)
	db.SetMaxOpenConns(1)
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	return &Server{db: db, root: filepath.Join("..", "..")}
}
func onboardRequest(s *Server, method, path, token string, body any) *httptest.ResponseRecorder {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.RemoteAddr = "192.0.2.100:1234"
	req.Header.Set("X-Twin-Token", token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.route(w, req)
	return w
}
func onboardCall(t *testing.T, s *Server, method, path, token string, body any, want int, dst any) *httptest.ResponseRecorder {
	t.Helper()
	w := onboardRequest(s, method, path, token, body)
	if w.Code != want {
		t.Fatalf("%s %s expected HTTP %d got %d: %s", method, path, want, w.Code, w.Body.String())
	}
	if dst != nil {
		if e := json.Unmarshal(w.Body.Bytes(), dst); e != nil {
			t.Fatal(e)
		}
	}
	return w
}
func onboardCount(t *testing.T, s *Server, query string, args ...any) int {
	t.Helper()
	var n int
	if e := s.db.QueryRow(query, args...).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}
func TestStudioOnboardingSampleLifecycle(t *testing.T) {
	s := onboardingFixture(t)
	admin := "onboard-admin"
	viewer := "onboard-view"
	path := "/api/studio/onboarding"
	key := strings.Repeat("1", 32)
	req := studioOnboardingRequest{Mode: "sample", Name: "虚构试点", Description: "不应保留的私有说明", CellSize: 10, RequestID: key}
	onboardCall(t, s, "POST", path, viewer, req, 403, nil)
	onboardCall(t, s, "GET", path+"/request/"+key, viewer, nil, 403, nil)
	onboardCall(t, s, "GET", path+"/request/"+key, admin, nil, 404, nil)
	var out studioOnboardingResponse
	onboardCall(t, s, "POST", path, admin, req, 201, &out)
	f := out.Factory
	p := out.Progress
	if out.Existing || f.ID != "sample-"+key || f.Name != req.Name || f.Revision != 1 || f.Description != onboardingSampleDescription || strings.Contains(f.Description, req.Description) {
		t.Fatalf("incorrect sample provenance %+v", f)
	}
	if p.Mode != "sample" || p.WorkshopCount != 3 || p.DeviceCount != 6 || p.WorkshopDeviceCount != 6 || p.ObjectCount != 9 || p.ModelCount != 9 || p.ConfiguredModelCount != 9 || p.ModelReadyCount != 9 || p.UniqueModelCount != 9 || p.ThumbnailCount != 9 || !p.LayoutReady || !p.ModelsReady || p.Next != "publish" || p.ActiveVersion != 0 || p.ReleaseCurrent || p.VisitDraftRevision != 1 || p.VisitRouteCount != 3 || p.VisitStopCount != 9 || p.VisitBound || p.VisitState != "off" || !p.VisitAccessReady || p.UploadedAssetCount != 0 || p.UploadedModelCount != 0 || p.UploadedModelsUsed != 0 {
		t.Fatalf("incorrect initial actual progress %+v", p)
	}
	seen := map[string]bool{}
	for _, w := range f.Workshops {
		if len(w.Points) != 0 || w.SimMode != "" || w.Model == "" {
			t.Fatal("sample workspace has fake data")
		}
		seen[w.Model] = true
		for _, d := range w.Devices {
			if len(d.Points) != 0 || d.SimMode != "" || d.SimCycleSec != 0 || d.SimSeed != 0 || d.Model == "" || !strings.Contains(d.Name, "示意") {
				t.Fatalf("sample has nonillustrative or simulated device %+v", d)
			}
			seen[d.Model] = true
		}
	}
	if len(seen) != 9 {
		t.Fatalf("sample models not unique %d", len(seen))
	}
	if n := onboardCount(t, s, "SELECT count(*) FROM studio_releases"); n != 0 {
		t.Fatal("auto published", n)
	}
	if n := onboardCount(t, s, "SELECT count(*) FROM studio_release_heads"); n != 0 {
		t.Fatal("auto active head", n)
	}
	if n := onboardCount(t, s, "SELECT count(*) FROM studio_visits WHERE factory_id=? AND enabled=0 AND release_version=0 AND release_generation=0 AND draft_revision=1", f.ID); n != 1 {
		t.Fatal("initial visit draft not unbound", n)
	}
	onboardCall(t, s, "GET", path+"/"+f.ID, viewer, nil, 403, nil)
	onboardCall(t, s, "GET", "/api/studio/runtime/"+f.ID, viewer, nil, 404, nil)
	onboardCall(t, s, "GET", "/api/studio/visit/"+f.ID, "", nil, 404, nil)
	// Replays with modified mode/fields cannot create another row or update the first.
	req.Mode = "blank"
	req.Name = "different"
	req.CellSize = 1
	var replay studioOnboardingResponse
	onboardCall(t, s, "POST", path, admin, req, 200, &replay)
	if !replay.Existing || replay.Factory.ID != f.ID || replay.Factory.Name != f.Name || replay.Progress.Mode != "sample" {
		t.Fatal("replay mutated origin or fields", replay)
	}
	onboardCall(t, s, "GET", path+"/request/"+key, admin, nil, 200, &replay)
	if !replay.Existing || replay.Factory.ID != f.ID {
		t.Fatal("recovery failed", replay)
	}
	if onboardCount(t, s, "SELECT count(*) FROM studio_factories") != 1 || onboardCount(t, s, "SELECT count(*) FROM studio_audit") != 2 {
		t.Fatal("idempotent replay wrote extra rows")
	}
	// Existing business publish and explicit visitor rebind/save/approve paths.
	onboardCall(t, s, "POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: 1, ExpectedGeneration: 0}, 200, nil)
	onboardCall(t, s, "GET", path+"/"+f.ID, admin, nil, 200, &p)
	if p.ActiveVersion != 1 || p.Generation != 1 || p.PublishedRevision != 1 || !p.ReleaseCurrent || p.Next != "visit" || p.VisitBound || p.VisitState != "off" {
		t.Fatal("publish progress wrong", p)
	}
	onboardCall(t, s, "GET", "/api/studio/visit/"+f.ID, "", nil, 404, nil)
	cfgPath := "/api/studio/visit-config/" + f.ID
	var cfg studioVisitAdminResponse
	onboardCall(t, s, "GET", cfgPath, admin, nil, 200, &cfg)
	if cfg.Config.Revision != 1 || cfg.Config.ReleaseVersion != 0 || cfg.Config.ReleaseGeneration != 0 || cfg.Published.Enabled {
		t.Fatal("unexpected sample visit draft", cfg.Config)
	}
	c := cfg.Config
	c.ReleaseVersion = p.ActiveVersion
	c.ReleaseGeneration = p.Generation
	onboardCall(t, s, "POST", cfgPath+"/preview", admin, c, 200, nil)
	onboardCall(t, s, "PUT", cfgPath, admin, c, 200, &cfg)
	c = cfg.Config
	onboardCall(t, s, "GET", path+"/"+f.ID, admin, nil, 200, &p)
	if !p.VisitBound || p.VisitState != "off" || p.Next != "visit" {
		t.Fatal("save implicitly published or wrong progress", p)
	}
	reqPub := map[string]any{"Revision": c.Revision, "ReleaseVersion": c.ReleaseVersion, "ReleaseGeneration": c.ReleaseGeneration, "ApproveAssets": true}
	onboardCall(t, s, "POST", cfgPath+"/publish", admin, reqPub, 200, &cfg)
	onboardCall(t, s, "GET", path+"/"+f.ID, admin, nil, 200, &p)
	if p.Next != "done" || p.VisitState != "open" || !p.VisitConfigCurrent {
		t.Fatal("completion missing", p)
	}
	onboardCall(t, s, "GET", "/api/studio/visit/"+f.ID, "", nil, 200, nil)
	// New draft revision does not mutate the active/visitor snapshot; replay
	// returns edited current draft, not a stale copy of first creation.
	f.Name = "样板修改后"
	onboardCall(t, s, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	onboardCall(t, s, "GET", path+"/request/"+key, admin, nil, 200, &replay)
	if replay.Factory.Name != "样板修改后" || replay.Factory.Revision != 2 || replay.Progress.ReleaseCurrent || replay.Progress.Next != "publish" || replay.Progress.Mode != "sample" || replay.Progress.VisitState != "open" {
		t.Fatal("after draft edit wrong progress", replay.Progress)
	}
}
func TestStudioOnboardingBlankAndExisting(t *testing.T) {
	s := onboardingFixture(t)
	admin := "onboard-admin"
	path := "/api/studio/onboarding"
	key := strings.Repeat("2", 32)
	req := studioOnboardingRequest{Mode: "blank", Name: "空白试点", Description: "只在管理端读取的真实草稿说明", CellSize: 10, RequestID: key}
	var out studioOnboardingResponse
	invalid := req
	invalid.RequestID = "abc"
	onboardCall(t, s, "POST", path, admin, invalid, 400, nil)
	invalid = req
	invalid.Mode = "demo"
	onboardCall(t, s, "POST", path, admin, invalid, 400, nil)
	invalid = req
	invalid.CellSize = 0
	onboardCall(t, s, "POST", path, admin, invalid, 400, nil)
	onboardCall(t, s, "POST", path, admin, req, 201, &out)
	f := out.Factory
	p := out.Progress
	if f.ID != "blank-"+key || f.Description != req.Description || len(f.Workshops) != 0 || p.Next != "layout" || p.LayoutReady || p.ObjectCount != 0 || p.VisitDraftRevision != 0 || p.Mode != "blank" {
		t.Fatal("blank project not blank", out)
	}
	if onboardCount(t, s, "SELECT count(*) FROM studio_visits") != 0 {
		t.Fatal("blank wizard created visit draft")
	}
	f.Workshops = []StudioTile{{ID: "top-d", Name: "独立设备", Kind: "equipment", X: 0, Z: 0, W: 2, D: 2, Color: "#abcdef", Model: "builtin:agv"}}
	onboardCall(t, s, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	onboardCall(t, s, "GET", path+"/"+f.ID, admin, nil, 200, &p)
	if p.LayoutReady || p.DeviceCount != 1 || p.WorkshopCount != 0 || p.Next != "layout" {
		t.Fatal("top-only object mistaken for first workshop flow", p)
	}
	f.Workshops = append(f.Workshops, StudioTile{ID: "w1", Name: "车间", Kind: "workshop", X: 5, Z: 5, W: 4, D: 4, Color: "#334455", Devices: []StudioTile{{ID: "d1", Name: "待建模设备", Kind: "equipment", W: 2, D: 2, Color: "#123456"}}})
	onboardCall(t, s, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	onboardCall(t, s, "GET", path+"/"+f.ID, admin, nil, 200, &p)
	if !p.LayoutReady || p.ModelsReady || p.WorkshopDeviceCount != 1 || p.Next != "models" || p.ModelReadyCount != 2 || p.ObjectCount != 3 {
		t.Fatal("model progress incorrect", p)
	}
	f.Workshops[1].Devices[0].Model = "builtin:boiler"
	onboardCall(t, s, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	onboardCall(t, s, "GET", path+"/"+f.ID, admin, nil, 200, &p)
	if !p.ModelsReady || p.Next != "publish" || p.ModelReadyCount != 3 || p.ConfiguredModelCount != 2 {
		t.Fatal("implicit building model not counted separately", p)
	}
	// Legacy bad uploaded model remains stored but cannot be marked ready.
	bad := studioTestGLBPacked([]byte(`{"asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"mesh":999}],"meshes":[]}`), nil)
	if _, e := s.db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "legacy-bad-onboard", "bad.glb", "model", "model/gltf-binary", bad, len(bad), "now"); e != nil {
		t.Fatal(e)
	}
	f.Workshops[1].Devices[0].Model = "legacy-bad-onboard"
	onboardCall(t, s, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	onboardCall(t, s, "GET", path+"/"+f.ID, admin, nil, 200, &p)
	if p.ModelsReady || p.ModelReadyCount != 2 || p.UploadedModelCount != 1 || p.UploadedModelsUsed != 1 || p.Next != "models" {
		t.Fatal("legacy invalid model readiness misreported", p)
	}
	onboardCall(t, s, "POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 0}, 422, nil)
	if onboardCount(t, s, "SELECT count(*) FROM studio_assets WHERE id='legacy-bad-onboard'") != 1 {
		t.Fatal("legacy invalid asset modified")
	}
	old := StudioFactory{Name: "历史项目", CellSize: 10, GroundColor: "#888888", Workshops: []StudioTile{}}
	onboardCall(t, s, "POST", "/api/studio/factories", admin, old, 201, &old)
	before := onboardCount(t, s, "SELECT count(*) FROM studio_audit")
	onboardCall(t, s, "GET", path+"/"+old.ID, admin, nil, 200, &p)
	if p.Mode != "existing" || p.Next != "layout" || p.Revision != old.Revision || before != onboardCount(t, s, "SELECT count(*) FROM studio_audit") {
		t.Fatal("existing project progress mutated history", p)
	}
	// No configured credentials: exact local admin fallback remains restricted.
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	t.Setenv("TWIN_VIEW_TOKEN", "")
	onboardCall(t, s, "GET", path+"/"+old.ID, "", nil, 403, nil)
}
func TestStudioOnboardingAtomicRollback(t *testing.T) {
	s := onboardingFixture(t)
	admin := "onboard-admin"
	path := "/api/studio/onboarding"
	key := strings.Repeat("3", 32)
	req := studioOnboardingRequest{Mode: "sample", Name: "事务回滚试点", CellSize: 10, RequestID: key}
	if _, e := s.db.Exec("CREATE TRIGGER rollback_visit BEFORE INSERT ON studio_visits BEGIN SELECT RAISE(ABORT,'fixture'); END"); e != nil {
		t.Fatal(e)
	}
	onboardCall(t, s, "POST", path, admin, req, 500, nil)
	for _, table := range []string{"studio_factories", "studio_visits", "studio_audit", "studio_releases", "studio_release_heads"} {
		if n := onboardCount(t, s, "SELECT count(*) FROM "+table); n != 0 {
			t.Fatalf("partial transaction persisted: %s=%d", table, n)
		}
	}
	if _, e := s.db.Exec("DROP TRIGGER rollback_visit"); e != nil {
		t.Fatal(e)
	}
	// Failure late in transaction, after factory and sample visit draft entered.
	if _, e := s.db.Exec("CREATE TRIGGER rollback_audit BEFORE INSERT ON studio_audit WHEN new.action='visit-save' BEGIN SELECT RAISE(ABORT,'fixture'); END"); e != nil {
		t.Fatal(e)
	}
	onboardCall(t, s, "POST", path, admin, req, 500, nil)
	for _, table := range []string{"studio_factories", "studio_visits", "studio_audit"} {
		if n := onboardCount(t, s, "SELECT count(*) FROM "+table); n != 0 {
			t.Fatalf("late audit rollback failed: %s=%d", table, n)
		}
	}
	if _, e := s.db.Exec("DROP TRIGGER rollback_audit"); e != nil {
		t.Fatal(e)
	}
	onboardCall(t, s, "POST", path, admin, req, 201, nil)
	onboardCall(t, s, "POST", path, admin, req, 200, nil)
}
func TestStudioOnboardingConcurrentRequest(t *testing.T) {
	s := onboardingFixture(t)
	path := "/api/studio/onboarding"
	key := strings.Repeat("4", 32)
	type result struct {
		status int
		out    studioOnboardingResponse
		err    error
	}
	ch := make(chan result, 12)
	for i := 0; i < 12; i++ {
		go func(i int) {
			mode := "blank"
			if i%2 == 1 {
				mode = "sample"
			}
			w := onboardRequest(s, "POST", path, "onboard-admin", studioOnboardingRequest{Mode: mode, Name: fmt.Sprintf("并发请求%d", i), CellSize: 10, RequestID: key})
			var out studioOnboardingResponse
			e := json.Unmarshal(w.Body.Bytes(), &out)
			ch <- result{w.Code, out, e}
		}(i)
	}
	id := ""
	created := 0
	for i := 0; i < 12; i++ {
		select {
		case r := <-ch:
			if r.err != nil || r.status != 200 && r.status != 201 || r.out.Factory.ID == "" {
				t.Fatalf("invalid concurrent result %+v", r)
			}
			if id == "" {
				id = r.out.Factory.ID
			}
			if r.out.Factory.ID != id {
				t.Fatal("same key created two different mode IDs")
			}
			if r.status == 201 {
				created++
			}
		case <-time.After(20 * time.Second):
			t.Fatal("concurrent requests deadlocked")
		}
	}
	if created != 1 || onboardCount(t, s, "SELECT count(*) FROM studio_factories") != 1 {
		t.Fatal("concurrent request duplicated", created)
	}
}

func TestStudioOnboardingCapacityIdempotency(t *testing.T) {
	s := onboardingFixture(t)
	path := "/api/studio/onboarding"
	admin := "onboard-admin"
	req := studioOnboardingRequest{Mode: "blank", Name: "先建立", CellSize: 10, RequestID: strings.Repeat("5", 32)}
	var original studioOnboardingResponse
	onboardCall(t, s, "POST", path, admin, req, 201, &original)
	tx, e := s.db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	for i := 0; i < 199; i++ {
		f := StudioFactory{ID: fmt.Sprintf("legacy-%03d", i), Name: "已有项目", Revision: 1, CellSize: 10, GroundColor: "#123456", Workshops: []StudioTile{}}
		raw, _ := json.Marshal(f)
		if _, e = tx.Exec("INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, 1, string(raw), "now"); e != nil {
			t.Fatal(e)
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	var replay studioOnboardingResponse
	onboardCall(t, s, "POST", path, admin, req, 200, &replay)
	if !replay.Existing || replay.Factory.ID != original.Factory.ID {
		t.Fatal("replay failed at capacity")
	}
	req.RequestID = strings.Repeat("6", 32)
	onboardCall(t, s, "POST", path, admin, req, 409, nil)
	if onboardCount(t, s, "SELECT count(*) FROM studio_factories") != 200 {
		t.Fatal("capacity exceeded")
	}
}
