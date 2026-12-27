package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSceneAIV12SelectionModelReceipt(t *testing.T) {
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
	t.Setenv("TWIN_ADMIN_TOKEN", "v12-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "v12-view")
	t.Setenv("RENDER", "")
	root := filepath.Join("..", "..")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "v12.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: root, ai: newStudioAI(root)}
	defer s.ai.close()
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	reply := ""
	modelID := ""
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req aiChatRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			w.WriteHeader(400)
			return
		}
		p := req.Messages[len(req.Messages)-1].Content
		answer := "OK"
		if !strings.Contains(p, "Connection test") {
			mu.Lock()
			answer = reply
			id := modelID
			mu.Unlock()
			for _, secret := range []string{"private-asset-name", "device-000", "device-249", "private-neighbor", "secret-building-v12", id} {
				if secret != "" && strings.Contains(p, secret) {
					t.Errorf("provider leaked %s", secret)
				}
			}
			if !strings.Contains(p, "\"selectionOnly\":true") || !strings.Contains(p, "\"bounds\"") {
				t.Error("selection or bounds absent")
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
	}))
	defer provider.Close()
	req := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var b []byte
		if data, ok := body.([]byte); ok {
			b = data
		} else if body != nil {
			b, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "/api/studio/"+path, bytes.NewReader(b))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		return w
	}
	call := func(path string, body any) *httptest.ResponseRecorder { return req("POST", path, "v12-admin", body) }
	check := func(w *httptest.ResponseRecorder, n int) {
		t.Helper()
		if w.Code != n {
			t.Fatalf("want %d got %d: %s", n, w.Code, w.Body.String())
		}
	}
	parse := func(w *httptest.ResponseRecorder, d any) {
		t.Helper()
		if e := json.Unmarshal(w.Body.Bytes(), d); e != nil {
			t.Fatal(e)
		}
	}
	model, e := os.ReadFile(filepath.Join(root, "assets", "glb", "agv.glb"))
	if e != nil {
		t.Fatal(e)
	}
	var asset StudioAsset
	w := call("assets?kind=model&name=private-asset-name.glb", model)
	check(w, 201)
	parse(w, &asset)
	mu.Lock()
	modelID = asset.ID
	mu.Unlock()
	var tex StudioAsset
	w = call("assets?kind=texture&name=private-image.png", portableSmallPNG(t))
	check(w, 201)
	parse(w, &tex)
	if _, e = db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "legacy-invalid", "bad.glb", "model", "model/gltf-binary", []byte("bad invalid glb payload"), 23, "now"); e != nil {
		t.Fatal(e)
	}
	devices := make([]StudioTile, 250)
	for i := range devices {
		devices[i] = StudioTile{ID: fmt.Sprintf("device-%03d", i), Name: "private-neighbor", Kind: "equipment", X: 2 * i, W: 1, D: 1, Color: "#778899"}
	}
	devices[0].Model = "builtin:agv"
	devices[249].Model = asset.ID
	f := StudioFactory{Name: "secret-factory-v12", CellSize: 10, GroundColor: "#aabbcc", Workshops: []StudioTile{{ID: "secret-building-v12", Name: "private-building", Kind: "workshop", W: 60, D: 20, Color: "#334455", Devices: devices}, {ID: "other-workshop", Name: "Other", Kind: "workshop", X: 70, W: 1, D: 1, Color: "#334455", Devices: []StudioTile{{ID: "cross-scope", Name: "Other", Kind: "equipment", W: 1, D: 1, Color: "#aabbcc"}}}}}
	w = call("factories", f)
	check(w, 201)
	parse(w, &f)
	path := "scene-ai/" + f.ID
	check(call("ai/config", map[string]any{"baseURL": provider.URL, "apiKey": "fake-v12-key", "model": "mock"}), 200)
	check(call("ai/test", nil), 200)
	base := sceneAIRequest{Revision: 1, Scope: "workshop", WorkshopID: "secret-building-v12"}
	check(call(path+"/context", base), 422)
	for _, v := range []any{[]string{}, nil} {
		for _, action := range []string{"context", "propose"} {
			check(call(path+"/"+action, map[string]any{"revision": 1, "scope": "workshop", "workshopID": "secret-building-v12", "selectedIDs": v}), 400)
		}
	}
	empty := base
	empty.SelectedIDs = []string{}
	if _, p := s.sceneAIContextFor(f.ID, empty); p == nil || p.status != 400 {
		t.Fatal("explicit empty selection accepted")
	}
	in := base
	in.SelectedIDs = []string{"device-000", "device-249"}
	in.AllowedModelIDs = []string{asset.ID}
	w = call(path+"/context", in)
	check(w, 200)
	var ctx struct {
		ContextHash string         `json:"contextHash"`
		Context     sceneAIContext `json:"context"`
		Models      []sceneAIAlias `json:"models"`
		Aliases     []sceneAIAlias `json:"aliases"`
	}
	parse(w, &ctx)
	if !ctx.Context.SelectionOnly || len(ctx.Context.Objects) != 2 || len(ctx.Aliases) != 2 || len(ctx.Models) != 1 || ctx.Models[0].ID != asset.ID || ctx.Models[0].Alias != "m1" || ctx.Context.CellSize != 1 {
		t.Fatal(w.Body.String())
	}
	var custom sceneAITemplate
	for _, v := range ctx.Context.Templates {
		if v.Alias == "m1" {
			custom = v
		}
	}
	if ctx.Context.Objects[0].Bounds == nil || !ctx.Context.Objects[0].GeometryOnly || ctx.Context.Objects[249%2].Bounds == nil {
		t.Fatal("selected built-in or approved model geometric envelope missing")
	}
	if custom.Bounds == nil || custom.WidthMeters <= 0 || custom.HeightMeters <= 0 || custom.DepthMeters <= 0 || !custom.GeometryOnly || custom.Kind != "model" {
		t.Fatal(custom)
	}
	b, _ := json.Marshal(ctx.Context)
	for _, secret := range []string{asset.ID, asset.Name, "device-000", "device-249", "private-neighbor", "secret-building-v12"} {
		if bytes.Contains(b, []byte(secret)) {
			t.Errorf("outbound %s", secret)
		}
	}
	// Without explicit approval a current private uploaded model has no outbound envelope or alias.
	only := in
	only.AllowedModelIDs = nil
	ww := call(path+"/context", only)
	check(ww, 200)
	var safe struct {
		Context sceneAIContext `json:"context"`
	}
	parse(ww, &safe)
	if safe.Context.Objects[0].Bounds == nil || safe.Context.Objects[1].Bounds != nil || safe.Context.Objects[1].Template != "" {
		t.Fatal("unapproved private geometry exposed or built-in geometry absent")
	}
	// Exact selection and allowlist checked before provider requests.
	for _, ids := range [][]string{{"device-000", "device-000"}, {"cross-scope"}, {"unknown"}, {"secret-building-v12"}} {
		bad := in
		bad.SelectedIDs = ids
		check(call(path+"/context", bad), 400)
	}
	tooMany := in
	tooMany.SelectedIDs = nil
	for i := 0; i < 33; i++ {
		tooMany.SelectedIDs = append(tooMany.SelectedIDs, devices[i].ID)
	}
	check(call(path+"/context", tooMany), 400)
	for _, id := range []string{tex.ID, "legacy-invalid", "missing", "builtin:agv"} {
		bad := in
		bad.AllowedModelIDs = []string{id}
		w = call(path+"/context", bad)
		if w.Code != 400 && w.Code != 422 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	bad := in
	bad.AllowedModelIDs = []string{asset.ID, asset.ID}
	check(call(path+"/context", bad), 400)
	out, problem := s.sceneAIContextFor(f.ID, in)
	if problem != nil {
		t.Fatal(problem)
	}
	for _, cmd := range []string{`{"op":"addObject","template":"t1","x":1,"z":0}`, `{"op":"removeObject","id":"o1"}`, `{"op":"setGround","groundColor":"#112233"}`, `{"op":"setTransform","id":"o3","x":5}`, `{"op":"setAppearance","id":"o1","template":"m2"}`, `{"op":"setAppearance","id":"o1","model":"` + asset.ID + `"}`, `{"op":"setAppearance","id":"o1","template":"` + asset.ID + `"}`} {
		if _, _, e := sceneAINormalize(out, in, `{"commands":[`+cmd+`],"assumptions":[]}`); e == nil {
			t.Errorf("accepted %s", cmd)
		}
	}
	// Only selected context transmitted, but collision against UNSELECTED neighbor is rejected.
	in.ContextHash = ctx.ContextHash
	in.ConfirmSend = true
	in.Prompt = "move and change approved model"
	mu.Lock()
	reply = `{"commands":[{"op":"setTransform","id":"o1","x":2}],"assumptions":[]}`
	mu.Unlock()
	check(call(path+"/propose", in), 400)
	mu.Lock()
	reply = `{"commands":[{"op":"setTransform","id":"o1","x":1},{"op":"setAppearance","id":"o1","template":"m1"},{"op":"setTransform","id":"o2","z":1}],"assumptions":["generic dimensions"]}`
	mu.Unlock()
	w = call(path+"/propose", in)
	check(w, 200)
	var plan sceneAIPreview
	parse(w, &plan)
	if plan.Factory.Workshops[0].Devices[0].Model != asset.ID || plan.Factory.Workshops[0].Devices[249].Z != 1 || plan.Factory.Workshops[0].Devices[1].X != 2 {
		t.Fatal("wrong target")
	}
	receiptPath := path + "/receipt/" + plan.PlanID
	getReceipt := func() map[string]any {
		w := req("GET", receiptPath, "v12-admin", nil)
		check(w, 200)
		var v map[string]any
		parse(w, &v)
		return v
	}
	if v := getReceipt(); v["state"] != "pending" || v["canUndo"] != false {
		t.Fatal(v)
	}
	check(req("GET", receiptPath, "v12-view", nil), 403)
	check(req("POST", receiptPath, "v12-admin", nil), 405)
	check(call(path+"/apply", map[string]any{"planID": plan.PlanID, "revision": 1, "previewHash": plan.PreviewHash}), 200)
	// Pretend apply response was lost. Read the receipt twice: no writes, no retransmission.
	var auditBefore, auditAfter int
	if e = db.QueryRow("SELECT count(*) FROM studio_audit").Scan(&auditBefore); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		v := getReceipt()
		if v["state"] != "applied" || v["canUndo"] != true || v["appliedRevision"] != float64(2) {
			t.Fatal(v)
		}
	}
	if e = db.QueryRow("SELECT count(*) FROM studio_audit").Scan(&auditAfter); e != nil || auditAfter != auditBefore {
		t.Fatal("receipt wrote DB")
	}
	check(call(path+"/apply", map[string]any{"planID": plan.PlanID, "revision": 1, "previewHash": plan.PreviewHash}), 409)
	check(call(path+"/undo", map[string]any{"planID": plan.PlanID, "revision": 2}), 200)
	if v := getReceipt(); v["state"] != "undone" || v["canUndo"] != false {
		t.Fatal(v)
	}
	s.ai.mu.Lock()
	s.ai.scenePlans[plan.PlanID].expires = time.Now().Add(-time.Minute)
	s.ai.mu.Unlock()
	if v := getReceipt(); v["state"] != "undone" || v["durable"] != true || v["canUndo"] != false || v["undoneRevision"] != float64(3) {
		t.Fatal("durable undo disappeared after memory expiration", v)
	}
	if _, e = db.Exec("UPDATE studio_scene_ai_receipts SET expires_at=? WHERE plan_id=?", time.Now().Add(-time.Minute).Unix(), plan.PlanID); e != nil {
		t.Fatal(e)
	}
	check(req("GET", receiptPath, "v12-admin", nil), 404)
	// New candidate: validate approved asset digest at apply, then verify CAS receipt
	// after unrelated manual save. Never write over newer edits.
	in.Revision = 3
	in.ContextHash = ""
	in.Prompt = ""
	in.ConfirmSend = false
	w = call(path+"/context", in)
	check(w, 200)
	parse(w, &ctx)
	in.ContextHash = ctx.ContextHash
	in.ConfirmSend = true
	in.Prompt = "reuse model again"
	w = call(path+"/propose", in)
	check(w, 200)
	parse(w, &plan)
	other, e := os.ReadFile(filepath.Join(root, "assets", "glb", "car.glb"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("UPDATE studio_assets SET body=?,size=? WHERE id=?", other, len(other), asset.ID); e != nil {
		t.Fatal(e)
	}
	applyBody := map[string]any{"planID": plan.PlanID, "revision": 3, "previewHash": plan.PreviewHash}
	check(call(path+"/apply", applyBody), 409)
	if _, e = db.Exec("UPDATE studio_assets SET body=?,size=? WHERE id=?", model, len(model), asset.ID); e != nil {
		t.Fatal(e)
	}
	check(call(path+"/apply", applyBody), 200)
	receiptPath = path + "/receipt/" + plan.PlanID
	if v := getReceipt(); v["canUndo"] != true {
		t.Fatal(v)
	}
	current := req("GET", "factories/"+f.ID, "v12-admin", nil)
	check(current, 200)
	var latest StudioFactory
	parse(current, &latest)
	latest.Name = "manual change"
	check(req("PUT", "factories/"+f.ID, "v12-admin", latest), 200)
	if v := getReceipt(); v["canUndo"] != false || v["currentRevision"] != float64(5) {
		t.Fatal(v)
	}
	check(call(path+"/undo", map[string]any{"planID": plan.PlanID, "revision": 4}), 409)
	// A fresh in-memory Server reports only the committed durable outcome;
	// it cannot reconstruct the memory-only undo snapshot.
	fresh := &Server{db: db, root: root, ai: newStudioAI(root)}
	defer fresh.ai.close()
	rr := httptest.NewRecorder()
	rq := httptest.NewRequest("GET", "/api/studio/"+receiptPath, nil)
	rq.RemoteAddr = "127.0.0.1:12345"
	rq.Header.Set("X-Twin-Token", "v12-admin")
	fresh.studioRoute(rr, rq)
	check(rr, 200)
	var durable map[string]any
	parse(rr, &durable)
	if durable["state"] != "applied" || durable["durable"] != true || durable["canUndo"] != false || durable["currentRevision"] != float64(5) || durable["appliedRevision"] != float64(4) {
		t.Fatal("restarted durable receipt wrong", durable)
	}
	for _, action := range []string{"apply", "undo"} {
		reqBody := map[string]any{"planID": plan.PlanID, "revision": 4}
		if action == "apply" {
			reqBody["revision"] = 3
			reqBody["previewHash"] = plan.PreviewHash
		}
		b, _ := json.Marshal(reqBody)
		q := httptest.NewRequest("POST", "/api/studio/"+path+"/"+action, bytes.NewReader(b))
		q.RemoteAddr = "127.0.0.1:12345"
		q.Header.Set("X-Twin-Token", "v12-admin")
		rec := httptest.NewRecorder()
		fresh.studioRoute(rec, q)
		check(rec, 409)
	}

	// 121-device scope also honors the selected context without full export.
	f2 := f
	f2.ID = ""
	f2.Revision = 0
	f2.Workshops[0].Devices = append([]StudioTile(nil), devices[:121]...)
	w = call("factories", f2)
	check(w, 201)
	parse(w, &f2)
	base.Revision = 1
	check(call("scene-ai/"+f2.ID+"/context", base), 422)
	base.SelectedIDs = []string{"device-120"}
	w = call("scene-ai/"+f2.ID+"/context", base)
	check(w, 200)
	parse(w, &ctx)
	if len(ctx.Context.Objects) != 1 {
		t.Fatal("121 selected count")
	}
}
func TestSceneAIV12BoundingEnvelope(t *testing.T) {
	d, bin := studioTestGLBDoc()
	// Child scale (2,3,4), rotation about z 90 degrees, then parent x scale 2.
	glbTestObj(d, "nodes", 0)["scale"] = []float64{2, 3, 4}
	glbTestObj(d, "nodes", 0)["rotation"] = []float64{0, 0, 0.7071067811865476, 0.7071067811865476}
	d["nodes"] = append(d["nodes"].([]any), map[string]any{"children": []int{0}, "scale": []float64{2, 1, 1}, "translation": []float64{5, 2, 3}})
	d["scenes"] = []any{map[string]any{"nodes": []int{1}}}
	b := studioTestGLBFromDoc(d, bin)
	if e := studioCheckGLB(b); e != nil {
		t.Fatal(e)
	}
	bounds, e := sceneAIModelBounds(b)
	if e != nil {
		t.Fatal(e)
	}
	if bounds[0] < 6 || bounds[0] > 6.001 || bounds[1] < 2 || bounds[1] > 2.001 || bounds[2] != 0 {
		t.Fatal(bounds)
	}
}
