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

func TestStudioAIConfirmedDraftUndo(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "scene-ai-local-test")
	t.Setenv("TWIN_VIEW_TOKEN", "scene-ai-view-test")
	t.Setenv("RENDER", "")
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "studio-ai-undo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Server{db: db, root: filepath.Join("..", "..")}
	if err = s.initStudio(); err != nil {
		t.Fatal(err)
	}
	api := func(method, path, token string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		data, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.RemoteAddr = "127.0.0.1:8088"
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	admin, view := "scene-ai-local-test", "scene-ai-view-test"
	f := StudioFactory{Name: "撤销虚构案例", CellSize: 10, GroundColor: "#112233", Workshops: []StudioTile{{ID: "shop", Name: "车间", Kind: "workshop", W: 5, D: 5, Color: "#223344", Devices: []StudioTile{{ID: "device", Name: "设备", Kind: "equipment", W: 1, D: 1, Color: "#334455", Points: []StudioPoint{{ID: "fictitious", Name: "测试点", Source: "simulate", Min: 0, Max: 20, Base: 10, PeriodSec: 30}}}}}}}
	created := api("POST", "/api/studio/factories", admin, f, 201)
	if err = json.Unmarshal(created.Body.Bytes(), &f); err != nil {
		t.Fatal(err)
	}
	draftPath, releasePath, runtimePath := "/api/studio/factories/"+f.ID, "/api/studio/releases/"+f.ID, "/api/studio/runtime/"+f.ID
	api("POST", releasePath, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: 1}, 200)
	beforeRuntime := api("GET", runtimePath, view, nil, 200).Body.String()
	readDraft := func() StudioFactory {
		t.Helper()
		var d StudioFactory
		w := api("GET", draftPath, admin, nil, 200)
		if e := json.Unmarshal(w.Body.Bytes(), &d); e != nil {
			t.Fatal(e)
		}
		return d
	}
	audits := func(action string) int {
		t.Helper()
		var n int
		if e := db.QueryRow("SELECT count(*) FROM studio_audit WHERE action=?", action).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	apply := func(req studioSceneRequest) (studioSceneResult, *studioAIUndoReceipt, *studioDraftError) {
		r := httptest.NewRequest("POST", "/api/studio/scene-ai/"+f.ID+"/apply", nil)
		r.Header.Set("X-Twin-Token", admin)
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		planID, e := studioID()
		if e != nil {
			t.Fatal(e)
		}
		return s.commitStudioAIPlanLocked(r, f.ID, planID, req)
	}
	undo := func(id string, rc *studioAIUndoReceipt) (StudioFactory, *studioDraftError) {
		r := httptest.NewRequest("POST", "/api/studio/scene-ai/"+f.ID+"/undo", nil)
		r.Header.Set("X-Twin-Token", admin)
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		return s.undoStudioAIPlanLocked(r, id, rc)
	}
	plan := func(rev int, commands ...string) studioSceneRequest {
		t.Helper()
		req := studioSceneRequest{Revision: rev}
		for _, c := range commands {
			req.Commands = append(req.Commands, json.RawMessage(c))
		}
		p, e := s.sceneProposal(f.ID, req)
		if e != nil {
			t.Fatal(e)
		}
		req.PreviewHash = p.PreviewHash
		return req
	}
	expect := func(e *studioDraftError, status int) {
		t.Helper()
		if e == nil || e.status != status {
			t.Fatalf("expected status %d; got %#v", status, e)
		}
	}
	initial := readDraft()
	req := plan(1, `{"op":"setTransform","id":"device","x":2}`, `{"op":"setAppearance","id":"device","name":"改名设备","customMaterial":true,"roughness":0.35}`, `{"op":"setGround","groundColor":"#445566"}`)
	bad := req
	bad.PreviewHash = strings.Repeat("0", 64)
	_, rc, e := apply(bad)
	expect(e, 409)
	if rc != nil {
		t.Fatal("failed commit must not create receipt")
	}
	_, e = undo(f.ID, nil)
	expect(e, 409)
	noop := plan(1, `{"op":"setGround","groundColor":"#112233"}`)
	_, rc, e = apply(noop)
	expect(e, 400)
	if rc != nil {
		t.Fatal("no-op receipt")
	}
	if !reflect.DeepEqual(initial, readDraft()) || audits("scene-ai-apply") != 0 {
		t.Fatal("preview/failure wrote draft or audit")
	}
	if _, err = db.Exec("CREATE TRIGGER fail_ai_apply BEFORE INSERT ON studio_audit WHEN NEW.action='scene-ai-apply' BEGIN SELECT RAISE(ABORT,'failure'); END"); err != nil {
		t.Fatal(err)
	}
	_, rc, e = apply(req)
	expect(e, 500)
	if rc != nil || !reflect.DeepEqual(initial, readDraft()) {
		t.Fatal("audit failure compromised apply")
	}
	if _, err = db.Exec("DROP TRIGGER fail_ai_apply"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TRIGGER fail_ai_receipt_insert BEFORE INSERT ON studio_scene_ai_receipts BEGIN SELECT RAISE(ABORT,'failure'); END"); err != nil {
		t.Fatal(err)
	}
	_, rc, e = apply(req)
	expect(e, 500)
	if rc != nil || !reflect.DeepEqual(initial, readDraft()) || audits("scene-ai-apply") != 0 {
		t.Fatal("receipt insert failure did not roll back draft and audit")
	}
	if _, err = db.Exec("DROP TRIGGER fail_ai_receipt_insert"); err != nil {
		t.Fatal(err)
	}
	applied, rc, e := apply(req)
	if e != nil || rc == nil || rc.AppliedRevision != 2 || applied.Revision != 2 {
		t.Fatal(applied, rc, e)
	}
	if applied.Factory.Workshops[0].Devices[0].X != 2 || applied.Factory.GroundColor != "#445566" || audits("scene-ai-apply") != 1 {
		t.Fatal("application missing or audit wrong")
	}
	if api("GET", runtimePath, view, nil, 200).Body.String() != beforeRuntime {
		t.Fatal("application changed published snapshot")
	}
	receiptJSON, _ := json.Marshal(rc)
	if string(receiptJSON) != "{}" {
		t.Fatalf("private receipt escaped: %s", receiptJSON)
	}
	_, e = undo("another-factory", rc)
	expect(e, 409)
	_, _, e = apply(req)
	expect(e, 409)
	// Deliberate same-revision tampering, only in this temporary DB, must
	// fail the digest check even if the revision column has not advanced.
	var raw string
	if err = db.QueryRow("SELECT document FROM studio_factories WHERE id=?", f.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	tampered := applied.Factory
	tampered.Description = "temporary-test-digest-tamper"
	changed, _ := json.Marshal(tampered)
	if _, err = db.Exec("UPDATE studio_factories SET document=? WHERE id=?", string(changed), f.ID); err != nil {
		t.Fatal(err)
	}
	_, e = undo(f.ID, rc)
	expect(e, 409)
	if _, err = db.Exec("UPDATE studio_factories SET document=? WHERE id=?", raw, f.ID); err != nil {
		t.Fatal(err)
	}
	// Even if a user explicitly publishes after apply, undo is DRAFT ONLY.
	api("POST", releasePath, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: 2, ExpectedGeneration: 1}, 200)
	afterPublish := api("GET", runtimePath, view, nil, 200).Body.String()
	if _, err = db.Exec("CREATE TRIGGER fail_ai_undo BEFORE INSERT ON studio_audit WHEN NEW.action='scene-ai-undo' BEGIN SELECT RAISE(ABORT,'failure'); END"); err != nil {
		t.Fatal(err)
	}
	_, e = undo(f.ID, rc)
	expect(e, 500)
	if rc.used || readDraft().Revision != 2 || audits("scene-ai-undo") != 0 {
		t.Fatal("failed undo consumed receipt or changed draft")
	}
	if _, err = db.Exec("DROP TRIGGER fail_ai_undo"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TRIGGER fail_ai_receipt_update BEFORE UPDATE ON studio_scene_ai_receipts BEGIN SELECT RAISE(ABORT,'failure'); END"); err != nil {
		t.Fatal(err)
	}
	_, e = undo(f.ID, rc)
	expect(e, 500)
	var durableState string
	if err = db.QueryRow("SELECT state FROM studio_scene_ai_receipts WHERE plan_id=?", rc.planID).Scan(&durableState); err != nil || durableState != "applied" || rc.used || readDraft().Revision != 2 || audits("scene-ai-undo") != 0 {
		t.Fatal("receipt update failure did not roll back undo", durableState, err)
	}
	if _, err = db.Exec("DROP TRIGGER fail_ai_receipt_update"); err != nil {
		t.Fatal(err)
	}
	restored, e := undo(f.ID, rc)
	if e != nil {
		t.Fatal(e)
	}
	want := initial
	want.Revision = 3
	if !reflect.DeepEqual(want, restored) || !reflect.DeepEqual(want, readDraft()) || audits("scene-ai-undo") != 1 {
		t.Fatal("undo must restore full draft as a new revision")
	}
	if api("GET", runtimePath, view, nil, 200).Body.String() != afterPublish {
		t.Fatal("undo modified explicitly published v2")
	}
	_, e = undo(f.ID, rc)
	expect(e, 409)
	// Two simultaneous confirmations of drafts from the same revision
	// serialize under writeMu; exactly one may commit.
	p1 := plan(3, `{"op":"setGround","description":"first"}`)
	p2 := plan(3, `{"op":"setGround","description":"second"}`)
	type answer struct {
		receipt *studioAIUndoReceipt
		problem *studioDraftError
	}
	ch := make(chan answer, 2)
	for _, p := range []studioSceneRequest{p1, p2} {
		go func(p studioSceneRequest) { _, receipt, problem := apply(p); ch <- answer{receipt, problem} }(p)
	}
	var latest *studioAIUndoReceipt
	for i := 0; i < 2; i++ {
		a := <-ch
		if a.problem == nil {
			if latest != nil || a.receipt == nil {
				t.Fatal("multiple successful concurrent confirmations")
			}
			latest = a.receipt
		} else {
			expect(a.problem, 409)
		}
	}
	if latest == nil || readDraft().Revision != 4 || audits("scene-ai-apply") != 2 {
		t.Fatal("concurrency CAS failed")
	}
	manual := readDraft()
	manual.Description = "后续人工编辑"
	api("PUT", draftPath, admin, manual, 200)
	_, e = undo(f.ID, latest)
	expect(e, 409)
	if d := readDraft(); d.Revision != 5 || d.Description != "后续人工编辑" {
		t.Fatal("stale undo changed manual edit")
	}
	if api("GET", runtimePath, view, nil, 200).Body.String() != afterPublish {
		t.Fatal("subsequent draft changes affected runtime")
	}
}
