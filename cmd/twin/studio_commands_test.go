package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStudioSceneCommandProtocol(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "scene-admin-test")
	t.Setenv("TWIN_VIEW_TOKEN", "scene-view-test")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "scene.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: filepath.Join("..", "..")}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	req := func(method, path, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var data []byte
		switch v := body.(type) {
		case string:
			data = []byte(v)
		case nil:
		default:
			data, e = json.Marshal(v)
			if e != nil {
				t.Fatal(e)
			}
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.RemoteAddr = "127.0.0.1:8888"
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		return w
	}
	admin := "scene-admin-test"
	view := "scene-view-test"
	check := func(w *httptest.ResponseRecorder, want int) {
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
	f := StudioFactory{Name: "原工厂", CellSize: 10, GroundColor: "#112233", Workshops: []StudioTile{{ID: "building", Name: "车间", Kind: "workshop", W: 8, D: 8, Color: "#223344", Devices: []StudioTile{{ID: "device-a", Name: "设备A", Kind: "equipment", W: 1, D: 1, Model: "builtin:agv", Color: "#334455"}, {ID: "device-b", Name: "设备B", Kind: "equipment", X: 3, W: 1, D: 1, Color: "#445566"}}}}}
	w := req("POST", "/api/studio/factories", admin, f)
	check(w, 201)
	read(w, &f)
	scene := "/api/studio/scene/" + f.ID
	draft := "/api/studio/factories/" + f.ID
	runtime := "/api/studio/runtime/" + f.ID
	check(req("POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: 1}), 200)
	original := req("GET", draft, admin, nil)
	check(original, 200)
	published := req("GET", runtime, view, nil)
	check(published, 200)
	auditCount := func() int {
		t.Helper()
		var count int
		if e := db.QueryRow("SELECT count(*) FROM studio_audit").Scan(&count); e != nil {
			t.Fatal(e)
		}
		return count
	}
	oldAudit := auditCount()
	commands := []map[string]any{
		{"op": "setTransform", "id": "device-a", "x": 1, "rotation": 90, "modelScale": 1.25},
		{"op": "setAppearance", "id": "device-a", "name": "改名设备", "model": "builtin:agv", "customMaterial": true, "roughness": 0.2},
		{"op": "addObject", "parentID": "building", "tile": StudioTile{ID: "device-c", Kind: "equipment", Name: "新增件", Color: "#667788", X: 5, W: 2, D: 1}},
		{"op": "removeObject", "id": "device-b"},
		{"op": "setGround", "description": "试验描述", "groundColor": "#556677"},
	}
	body := map[string]any{"revision": 1, "commands": commands}
	check(req("POST", scene+"/preview", view, body), 403)
	check(req("GET", scene+"/preview", admin, nil), 405)
	check(req("POST", scene+"/unknown", admin, body), 404)
	w = req("POST", scene+"/preview", admin, body)
	check(w, 200)
	var proposed studioSceneResult
	read(w, &proposed)
	if proposed.ProtocolVersion != studioSceneProtocolVersion || proposed.Revision != 1 || proposed.Factory.Revision != 1 || proposed.CommandCount != 5 || len(proposed.Changes) != 5 || len(proposed.PreviewHash) != 64 {
		t.Fatal(proposed)
	}
	if f := proposed.Factory; f.Workshops[0].Devices[0].X != 1 || f.Workshops[0].Devices[0].Rotation != 90 || f.Workshops[0].Devices[0].Name != "改名设备" || len(f.Workshops[0].Devices) != 2 || f.Workshops[0].Devices[1].ID != "device-c" || f.GroundColor != "#556677" {
		t.Fatal(f)
	}
	var again studioSceneResult
	w = req("POST", scene+"/preview", admin, body)
	check(w, 200)
	read(w, &again)
	if !reflect.DeepEqual(proposed, again) {
		t.Fatal("not deterministic")
	}
	assertDraftUnchanged := func() {
		t.Helper()
		w := req("GET", draft, admin, nil)
		check(w, 200)
		if !bytes.Equal(w.Body.Bytes(), original.Body.Bytes()) {
			t.Fatal("draft changed despite no commit", w.Body.String())
		}
		if auditCount() != oldAudit {
			t.Fatal("audit changed after preview or failed commit")
		}
	}
	assertPublishedUnchanged := func() {
		t.Helper()
		w := req("GET", runtime, view, nil)
		check(w, 200)
		var before, after StudioRuntime
		read(published, &before)
		read(w, &after)
		if !reflect.DeepEqual(before, after) {
			t.Fatal("published snapshot changed", after)
		}
	}
	assertDraftUnchanged()
	assertPublishedUnchanged()

	bad := []string{
		`{"revision":1,"commands":[{"op":"setTransform","id":"device-a","x":3}]}`, // collision
		`{"protocolVersion":2,"revision":1,"commands":[{"op":"setTransform","id":"device-a","x":1}]}`,
		`{"revision":1,"commands":[{"op":"setTransform","id":"device-a","x":100001}]}`, // bound
		`{"revision":1,"commands":[{"op":"setTransform","id":"missing","x":1}]}`,       // ID
		`{"revision":1,"commands":[{"op":"setAppearance","id":"device-a","model":"bad-asset"}]}`,
		`{"revision":1,"commands":[{"op":"deleteSQL","id":"device-a"}]}`,
		`{"revision":1,"commands":[{"op":"removeObject","id":"building"}]}`,
		`{"revision":1,"commands":[{"op":"removeObject","id":"device-b","x":1}]}`,
		`{"revision":1,"commands":[{"op":"setGround","name":"未提交"},{"op":"setTransform","id":"missing","x":0}]}`,
		`{"revision":1,"commands":[{"op":"setTransform","id":"device-a","x":null}]}`,
		`{"revision":1,"commands":[{"op":"setTransform","id":"device-a","x":1,"x":2}]}`,
		`{"revision":1,"commands":[{"op":"setTransform","id":"device-a","X":1}]}`,
		`{"revision":1,"commands":[]}`,
		`{"revision":1,"commands":[{"op":"addObject","tile":{"ID":"device-a","Name":"重复","W":1,"D":1,"Color":"#667788"}}]}`,
		`{"revision":1,"commands":[{"op":"addObject","parentID":"device-a","tile":{"ID":"new-device","Name":"错误","W":1,"D":1,"Color":"#667788"}}]}`,
		`{"revision":1,"commands":[{"op":"addObject","tile":{"ID":"new-building","Name":"错误","X":30,"W":1,"D":1,"Color":"#667788","Devices":[{"ID":"nested-device","Name":"错误","W":1,"D":1,"Color":"#112233"}]}}]}`,
	}
	for i, b := range bad {
		t.Run("reject-"+string(rune('a'+i)), func(t *testing.T) { check(req("POST", scene+"/preview", admin, b), 400); assertDraftUnchanged() })
	}
	oversize := make([]map[string]any, 101)
	for i := range oversize {
		oversize[i] = map[string]any{"op": "setGround", "description": "too many"}
	}
	check(req("POST", scene+"/preview", admin, map[string]any{"revision": 1, "commands": oversize}), 400)
	check(req("POST", scene+"/preview", admin, map[string]any{"revision": 2, "commands": commands}), 409)
	check(req("POST", scene+"/commit", admin, body), 400)
	body["previewHash"] = strings.Repeat("0", 64)
	check(req("POST", scene+"/commit", admin, body), 409)
	body["previewHash"] = proposed.PreviewHash
	changed := map[string]any{"revision": 1, "commands": []map[string]any{{"op": "setTransform", "id": "device-a", "x": 2}}, "previewHash": proposed.PreviewHash}
	check(req("POST", scene+"/commit", admin, changed), 409)
	changed["commands"] = []map[string]any{{"op": "setGround", "description": "not persisted"}, {"op": "setTransform", "id": "device-a", "x": 3}}
	check(req("POST", scene+"/commit", admin, changed), 400)
	assertDraftUnchanged()
	assertPublishedUnchanged()

	// An audit insert failure must roll back the scene update itself.
	if _, e = db.Exec("CREATE TRIGGER fail_scene_audit BEFORE INSERT ON studio_audit WHEN NEW.action='scene-commit' BEGIN SELECT RAISE(ABORT,'test'); END"); e != nil {
		t.Fatal(e)
	}
	check(req("POST", scene+"/commit", admin, body), 500)
	assertDraftUnchanged()
	assertPublishedUnchanged()
	if _, e = db.Exec("DROP TRIGGER fail_scene_audit"); e != nil {
		t.Fatal(e)
	}

	w = req("POST", scene+"/commit", admin, body)
	check(w, 200)
	var committed studioSceneResult
	read(w, &committed)
	want := proposed.Factory
	want.Revision = 2
	if committed.Revision != 2 || !reflect.DeepEqual(want, committed.Factory) {
		t.Fatal(committed)
	}
	var count int
	if e = db.QueryRow("SELECT count(*) FROM studio_audit WHERE action='scene-commit' AND target=? AND revision=2", f.ID).Scan(&count); e != nil || count != 1 {
		t.Fatal(count, e)
	}
	if auditCount() != oldAudit+1 {
		t.Fatal("must write exactly one audit event")
	}
	assertPublishedUnchanged()
	check(req("POST", scene+"/commit", admin, body), 409)
	w = req("GET", draft, admin, nil)
	check(w, 200)
	var saved StudioFactory
	read(w, &saved)
	if !reflect.DeepEqual(saved, committed.Factory) {
		t.Fatal(saved)
	}
	// Manual PUT shares the same overlap/bounds checks and CAS revision.
	saved.Workshops[0].Devices[1].X = 1
	check(req("PUT", draft, admin, saved), 400)
	saved.Workshops[0].Devices[1].X = 5
	saved.Description = "手工更新"
	check(req("PUT", draft, admin, saved), 200)
	check(req("PUT", draft, admin, saved), 409)
	assertPublishedUnchanged()
}
