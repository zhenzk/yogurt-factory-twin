package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestSceneAIWorkflow(t *testing.T) {
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
	t.Setenv("TWIN_ADMIN_TOKEN", "scene-ai-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "scene-ai-view")
	t.Setenv("RENDER", "")
	var calls atomic.Int32
	var mu sync.Mutex
	response := ""
	block := false
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var msg aiChatRequest
		if r.Header.Get("Authorization") != "Bearer fake-scene-ai-key" || json.NewDecoder(r.Body).Decode(&msg) != nil {
			t.Error("mock auth/request")
			w.WriteHeader(400)
			return
		}
		p := msg.Messages[len(msg.Messages)-1].Content
		content := "OK"
		if !strings.Contains(p, "Connection test") {
			for _, secret := range []string{"secret-factory-name", "factory-description-secret", "secret-device-name", "internal-device-id", "internal-building-id", "private-topic-secret", "fake-scene-ai-key", "secret-point-name", "actual-factory-uri"} {
				if strings.Contains(p, secret) {
					t.Errorf("outbound context leaked %s", secret)
				}
			}
			if !strings.Contains(p, "cellSize") || !strings.Contains(p, "widthMeters") || strings.Contains(p, "\"Points\"") {
				t.Error("invalid outbound context")
			}
			mu.Lock()
			content = response
			isBlocked := block
			mu.Unlock()
			if isBlocked {
				entered <- struct{}{}
				<-release
			}
			if strings.Contains(p, "second round") && !strings.Contains(p, "priorCandidate") {
				t.Error("revision lacks prior candidate")
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	defer provider.Close()
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "scene-ai.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: filepath.Join("..", "..")}
	s.ai = newStudioAI(s.root)
	defer s.ai.close()
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	req := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var data []byte
		if str, ok := body.(string); ok {
			data = []byte(str)
		} else if body != nil {
			data, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "/api/studio/"+path, bytes.NewReader(data))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		return w
	}
	check := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("want %d got %d %s", want, w.Code, w.Body.String())
		}
	}
	call := func(path string, body any) *httptest.ResponseRecorder {
		return req("POST", path, "scene-ai-admin", body)
	}
	var f StudioFactory
	w := call("factories", StudioFactory{Name: "secret-factory-name", Description: "factory-description-secret", GroundColor: "#112233", CellSize: 2, Workshops: []StudioTile{{ID: "internal-building-id", Name: "secret-building-name", Kind: "workshop", W: 15, D: 15, Color: "#667788", Devices: []StudioTile{{ID: "internal-device-id", Name: "secret-device-name", Kind: "equipment", W: 1, D: 1, Color: "#778899", Model: "builtin:agv", Points: []StudioPoint{{ID: "secret-point", Name: "secret-point-name", Source: "mqtt", Address: "private-topic-secret"}}}}}}})
	check(w, 201)
	if json.Unmarshal(w.Body.Bytes(), &f) != nil {
		t.Fatal("bad factory")
	}
	path := "scene-ai/" + f.ID
	draft := "factories/" + f.ID
	check(call("releases/"+f.ID, StudioReleaseRequest{Action: "publish", ExpectedRevision: 1}), 200)
	published := req("GET", "runtime/"+f.ID, "scene-ai-view", nil).Body.String()
	old := req("GET", draft, "scene-ai-admin", nil).Body.String()
	contextReq := sceneAIRequest{Revision: 1, Scope: "workshop", WorkshopID: "internal-building-id", SelectedID: "internal-device-id"}
	check(req("POST", path+"/context", "scene-ai-view", contextReq), 403)
	check(call("ai/config", map[string]any{"baseURL": provider.URL, "apiKey": "fake-scene-ai-key", "model": "mock"}), 200)
	getContext := func(i sceneAIRequest) (sceneAIRequest, []byte) {
		t.Helper()
		w := call(path+"/context", i)
		check(w, 200)
		var v struct {
			ContextHash string          `json:"contextHash"`
			Context     json.RawMessage `json:"context"`
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.ContextHash) != 64 {
			t.Fatal(w.Body.String())
		}
		i.ContextHash = v.ContextHash
		return i, v.Context
	}
	in, ctx := getContext(contextReq)
	var contextView sceneAIContext
	if json.Unmarshal(ctx, &contextView) != nil || contextView.CellSize != 1 || len(contextView.Templates) == 0 {
		t.Fatal("incorrect workshop grid")
	}
	for _, tpl := range contextView.Templates {
		if float64(tpl.W) < tpl.WidthMeters || float64(tpl.D) < tpl.DepthMeters {
			t.Fatal("workshop template footprint not in meters")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("context called external provider")
	}
	for _, secret := range []string{"secret-factory-name", "secret-device-name", "internal-device-id", "internal-building-id", "private-topic-secret", "secret-point-name"} {
		if bytes.Contains(ctx, []byte(secret)) {
			t.Fatalf("context secret %s", secret)
		}
	}
	in.Prompt = "move the selected device"
	in.ConfirmSend = true
	check(call(path+"/propose", in), 409)
	check(call("ai/test", nil), 200)
	in, _ = getContext(contextReq)
	in.Prompt = "move selected device"
	in.ConfirmSend = true
	unconfirmed := in
	unconfirmed.ConfirmSend = false
	check(call(path+"/propose", unconfirmed), 409)
	stale := in
	stale.ContextHash = strings.Repeat("0", 64)
	check(call(path+"/propose", stale), 409)
	if calls.Load() != 1 {
		t.Fatal("unconfirmed calls")
	}
	mu.Lock()
	response = `{"commands":[{"op":"setTransform","id":"o1","x":2}],"assumptions":["Generic geometry only"]}`
	mu.Unlock()
	w = call(path+"/propose", in)
	check(w, 200)
	var first sceneAIPreview
	if json.Unmarshal(w.Body.Bytes(), &first) != nil || first.PlanID == "" || first.Factory.Workshops[0].Devices[0].X != 2 {
		t.Fatal(w.Body.String())
	}
	priorReq := contextReq
	priorReq.PriorPlanID = first.PlanID
	second, ctx := getContext(priorReq)
	if !bytes.Contains(ctx, []byte("priorCandidate")) || bytes.Contains(ctx, []byte("internal-device-id")) {
		t.Fatal("prior candidate not safe")
	}
	second.Prompt = "second round move further"
	second.ConfirmSend = true
	mu.Lock()
	response = `{"commands":[{"op":"setTransform","id":"o1","x":3}],"assumptions":["Illustrative adjustment"]}`
	mu.Unlock()
	w = call(path+"/propose", second)
	check(w, 200)
	var final sceneAIPreview
	if json.Unmarshal(w.Body.Bytes(), &final) != nil || final.PlanID == first.PlanID || final.Factory.Workshops[0].Devices[0].X != 3 {
		t.Fatal(w.Body.String())
	}
	mu.Lock()
	response = `{"commands":[{"op":"addObject","template":"t1","x":0,"z":0}],"assumptions":[]}`
	mu.Unlock()
	check(call(path+"/propose", in), 400)
	mu.Lock()
	response = `{"commands":[{"op":"setTransform","id":"o1","x":0}],"assumptions":[]}`
	mu.Unlock()
	check(call(path+"/propose", in), 422)
	if req("GET", draft, "scene-ai-admin", nil).Body.String() != old {
		t.Fatal("proposal mutated saved draft")
	}
	check(call(path+"/apply", map[string]any{"planID": final.PlanID, "revision": 1, "previewHash": strings.Repeat("0", 64)}), 409)
	check(call(path+"/apply", map[string]any{"planID": final.PlanID, "revision": 1, "previewHash": final.PreviewHash}), 200)
	check(call(path+"/apply", map[string]any{"planID": final.PlanID, "revision": 1, "previewHash": final.PreviewHash}), 409)
	check(call(path+"/undo", map[string]any{"planID": final.PlanID, "revision": 2}), 200)
	check(call(path+"/undo", map[string]any{"planID": final.PlanID, "revision": 2}), 409)
	if req("GET", "runtime/"+f.ID, "scene-ai-view", nil).Body.String() != published {
		t.Fatal("publication changed")
	}
	check(call(path+"/apply", map[string]any{"planID": first.PlanID, "revision": 1, "previewHash": first.PreviewHash}), 409)
	contextReq.Revision = 3
	in, _ = getContext(contextReq)
	in.Prompt = "move again"
	in.ConfirmSend = true
	mu.Lock()
	response = `{"commands":[{"op":"setTransform","id":"o1","x":5}],"assumptions":[]}`
	block = true
	mu.Unlock()
	pending := make(chan *httptest.ResponseRecorder, 1)
	go func() { pending <- call(path+"/propose", in) }()
	<-entered
	check(call(path+"/propose", in), 429)
	// Verify provider wait does not hold DB lock; independent manual edit allowed.
	draftGet := req("GET", draft, "scene-ai-admin", nil)
	if json.Unmarshal(draftGet.Body.Bytes(), &f) != nil {
		t.Fatal("draft parse")
	}
	f.Workshops[0].Devices[0].X = 4
	check(req("PUT", draft, "scene-ai-admin", f), 200)
	close(release)
	check(<-pending, 409)
}

func TestSceneAIResponseWhitelist(t *testing.T) {
	input := sceneAIInput{targets: map[string]StudioTile{"o1": {ID: "private-id", Kind: "equipment", Points: []StudioPoint{{ID: "point"}}}}, templates: map[string]StudioTile{"t1": {ID: "prototype", Kind: "equipment", Model: "builtin:agv", Name: "AGV", Color: "#889999", W: 2, D: 2}}}
	in := sceneAIRequest{Scope: "workshop", WorkshopID: "private-building"}
	bad := []string{
		`{"op":"publish","id":"o1"}`, `{"op":"setTransform","id":"private-id","x":1}`, `{"op":"setTransform","id":"o2","x":1}`, `{"op":"setTransform","id":"o1","x":null}`, `{"op":"setTransform","id":"o1","modelScale":0}`, `{"op":"setAppearance","id":"o1","model":"builtin:agv"}`, `{"op":"setAppearance","id":"o1","texture":"https://example.test/a"}`, `{"op":"setAppearance","id":"o1","name":"https://example.test"}`, `{"op":"setAppearance","id":"o1","roughness":5}`, `{"op":"addObject","template":"t1","x":0,"z":0,"points":[]}`, `{"op":"addObject","template":"t1","x":0,"z":0,"parentID":"outside"}`, `{"op":"removeObject","id":"o1"}`, `{"op":"setGround","groundColor":"#112233"}`, `{"op":"setTransform","id":"o1","x":1,"X":2}`, `{"op":"execute","code":"python"}`,
	}
	for _, c := range bad {
		if _, _, e := sceneAINormalize(input, in, `{"commands":[`+c+`],"assumptions":[]}`); e == nil {
			t.Errorf("accepted %s", c)
		}
	}
	good := `{"commands":[{"op":"addObject","template":"t1","x":2,"z":3,"name":"New AGV"}],"assumptions":["Generic"]}`
	_, commands, e := sceneAINormalize(input, in, good)
	if e != nil || len(commands) != 1 {
		t.Fatal(e)
	}
	var out struct {
		ParentID string
		Tile     StudioTile
	}
	if json.Unmarshal(commands[0], &out) != nil || out.ParentID != "private-building" || out.Tile.ID == "prototype" || out.Tile.Model != "builtin:agv" || len(out.Tile.Points) != 0 {
		t.Fatal(string(commands[0]))
	}
	if _, _, e = sceneAINormalize(input, in, `{"commands":[{"op":"setTransform","id":"o1","x":1}],"assumptions":[],"tool":"shell"}`); e == nil {
		t.Fatal("unknown response field accepted")
	}
	many := strings.Repeat(`{"op":"setTransform","id":"o1","x":1},`, 100) + `{"op":"setTransform","id":"o1","x":1}`
	if _, _, e = sceneAINormalize(input, in, `{"commands":[`+many+`],"assumptions":[]}`); e == nil {
		t.Fatal("101 commands accepted")
	}
}

// Material alias resolves only to the reviewed local builtin. Test actual
// installed metadata, both set and clear, and reject private/remote references.
func TestSceneAIGroundMaterial(t *testing.T) {
	root := filepath.Join("..", "..")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "ground.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: root, ai: newStudioAI(root)}
	defer s.ai.close()
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	if m, ok := s.studioBuiltinMeta(studioConcreteTexture); !ok || m.Size == 0 {
		t.Fatal("reviewed texture absent")
	}
	f := StudioFactory{ID: "ground-test", Name: "Ground test", Revision: 1, CellSize: 10, GroundColor: "#aabbcc", GroundTexture: "private-texture-id"}
	raw, _ := json.Marshal(f)
	if _, e = db.Exec("INSERT INTO studio_factories(id,name,revision,document,updated_at) VALUES(?,?,?,?,?)", f.ID, f.Name, 1, string(raw), "2026-12-26T00:00:00Z"); e != nil {
		t.Fatal(e)
	}
	in := sceneAIRequest{Revision: 1, Scope: "factory"}
	input, problem := s.sceneAIContextFor(f.ID, in)
	if problem != nil {
		t.Fatal(problem)
	}
	ctx, _ := json.Marshal(input.context)
	if input.context.GroundTexture != "custom" || len(input.context.GroundMaterials) != 1 || bytes.Contains(ctx, []byte("private-texture-id")) {
		t.Fatal(string(ctx))
	}
	for _, alias := range []string{"g1", ""} {
		b, _ := json.Marshal(sceneAIOutput{Commands: []json.RawMessage{json.RawMessage(`{"op":"setGround","groundTexture":"` + alias + `"}`)}, Assumptions: []string{}})
		_, cmds, e := sceneAINormalize(input, in, string(b))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = applySceneCommand(&f, cmds[0]); e != nil {
			t.Fatal(e)
		}
		want := ""
		if alias == "g1" {
			want = studioConcreteTexture
		}
		if f.GroundTexture != want || s.validateStudio(&f) != nil {
			t.Fatalf("ground not applied: %q", f.GroundTexture)
		}
	}
	for _, v := range []string{"https://example.invalid/texture", "builtin:concrete048-color", "private-texture-id", "t1", "g2", "file:///C:/private.png"} {
		b, _ := json.Marshal(sceneAIOutput{Commands: []json.RawMessage{json.RawMessage(`{"op":"setGround","groundTexture":"` + v + `"}`)}, Assumptions: []string{}})
		if _, _, e = sceneAINormalize(input, in, string(b)); e == nil {
			t.Errorf("accepted %q", v)
		}
	}
	for _, scope := range []string{"workshop", "factory"} {
		input.context.GroundMaterials = nil
		in.Scope = scope
		if _, _, e := sceneAINormalize(input, in, `{"commands":[{"op":"setGround","groundTexture":"g1"}],"assumptions":[]}`); e == nil {
			t.Errorf("accepted unavailable texture in %s", scope)
		}
	}
}
