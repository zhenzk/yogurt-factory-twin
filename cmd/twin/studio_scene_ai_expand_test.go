package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Mock upstream (httptest chat/completions, fake key only) returns composite
// structured commands; the server must validate, expand and apply them.
func TestSceneAIExpandedCommandsMockUpstream(t *testing.T) {
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
	t.Setenv("TWIN_ADMIN_TOKEN", "expand-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "expand-view")
	t.Setenv("RENDER", "")
	var mu sync.Mutex
	response := ""
	var systemPrompt, userPrompt string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake-expand-key" {
			t.Error("mock auth")
			w.WriteHeader(400)
			return
		}
		var msg aiChatRequest
		if json.NewDecoder(r.Body).Decode(&msg) != nil || len(msg.Messages) < 2 {
			t.Error("mock request")
			w.WriteHeader(400)
			return
		}
		content := "OK"
		if !strings.Contains(msg.Messages[len(msg.Messages)-1].Content, "Connection test") {
			mu.Lock()
			systemPrompt = msg.Messages[0].Content
			userPrompt = msg.Messages[len(msg.Messages)-1].Content
			content = response
			mu.Unlock()
			for _, secret := range []string{"fake-expand-key", "secret-topic", "ws-ferment", "fer-1", "cold-1"} {
				if strings.Contains(systemPrompt+userPrompt, secret) {
					t.Errorf("outbound prompt leaked %s", secret)
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	defer provider.Close()
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "expand.db"))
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
	call := func(path string, body any) *httptest.ResponseRecorder {
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		r := httptest.NewRequest("POST", "/api/studio/"+path, bytes.NewReader(data))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Twin-Token", "expand-admin")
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
	fer := func(id string, x int) StudioTile {
		return StudioTile{ID: id, Name: "发酵罐", Kind: "equipment", X: x, Z: 0, W: 3, D: 3, Color: "#84959b", Model: "builtin:fermenter", ModelScale: 1}
	}
	fer1 := fer("fer-1", 0)
	fer1.Points = []StudioPoint{{ID: "real-1", Name: "真实温度", Unit: "℃", Source: "mqtt", Address: "secret-topic"}}
	factory := StudioFactory{Name: "扩容测试厂", GroundColor: "#112233", CellSize: 5, Workshops: []StudioTile{
		{ID: "ws-ferment", Name: "发酵车间", Kind: "workshop", X: 0, Z: 0, W: 6, D: 4, Color: "#7d94a6", Model: "builtin:factorybuilding", ModelScale: 1, LocalBounds: true,
			Devices:     []StudioTile{fer1, fer("fer-2", 4), {ID: "cold-1", Name: "冷库", Kind: "equipment", X: 10, Z: 0, W: 8, D: 6, Color: "#6f8fa3", Model: "builtin:coldstore", ModelScale: 1, Points: []StudioPoint{{ID: "cold-temp", Name: "库温", Unit: "℃", Source: "simulate", Min: 2, Max: 6, Base: 4, PeriodSec: 5, AlarmEnabled: true, AlarmLow: 2, AlarmHigh: 5}}}},
			Connections: []StudioConnection{{From: "fer-1", To: "fer-2", Kind: "pipe"}}},
		{ID: "ws-fill", Name: "灌装车间", Kind: "workshop", X: 8, Z: 0, W: 6, D: 4, Color: "#7d94a6", Model: "builtin:factorybuilding", ModelScale: 1, LocalBounds: true},
	}, Connections: []StudioConnection{{From: "ws-ferment", To: "ws-fill", Kind: "pipe"}}}
	w := call("factories", factory)
	check(w, 201)
	var created StudioFactory
	if json.Unmarshal(w.Body.Bytes(), &created) != nil {
		t.Fatal("bad factory")
	}
	check(call("ai/config", map[string]any{"baseURL": provider.URL, "apiKey": "fake-expand-key", "model": "mock"}), 200)
	check(call("ai/test", nil), 200)
	path := "scene-ai/" + created.ID
	getContext := func(rev int) (sceneAIRequest, sceneAIContext) {
		t.Helper()
		in := sceneAIRequest{Revision: rev, Scope: "workshop", WorkshopID: "ws-ferment"}
		w := call(path+"/context", in)
		check(w, 200)
		var v struct {
			ContextHash string         `json:"contextHash"`
			Context     sceneAIContext `json:"context"`
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(w.Body.String())
		}
		in.ContextHash = v.ContextHash
		in.ConfirmSend = true
		return in, v.Context
	}
	in, ctx := getContext(1)
	ferTpl := ""
	for _, tpl := range ctx.Templates {
		if strings.Contains(tpl.Name, "发酵罐") {
			ferTpl = tpl.Alias
		}
	}
	if ferTpl == "" || len(ctx.Objects) != 3 {
		t.Fatalf("context templates/objects: %+v", ctx)
	}
	// Composite: batch-add 2 numbered fermenters with points, bind the
	// existing fermenter class, raise cold-store alarm high to 6, renumber
	// existing fermenters 01-02, connect fermenter -> cold store.
	mu.Lock()
	response = fmt.Sprintf(`{"commands":[
		{"op":"addObjects","template":%q,"count":2,"namePrefix":"发酵罐","startNumber":3,"x":0,"z":5,"bindPoints":true},
		{"op":"bindPoints","template":%q},
		{"op":"setAlarmLimits","ids":["o3"],"alarmHigh":6},
		{"op":"renumberObjects","ids":["o1","o2"],"namePrefix":"发酵罐","start":1,"width":2},
		{"op":"connectObjects","ids":["o2","o3"],"kind":"pipe"}
	],"assumptions":["generic"]}`, ferTpl, ferTpl)
	mu.Unlock()
	in.Prompt = "加2台发酵罐并绑点位，再把冷库报警上限改6，发酵罐编号01-02"
	w = call(path+"/propose", in)
	check(w, 200)
	var plan sceneAIPreview
	if json.Unmarshal(w.Body.Bytes(), &plan) != nil {
		t.Fatal(w.Body.String())
	}
	mu.Lock()
	for _, op := range []string{"addObjects", "duplicateObject", "duplicateWorkshop", "bindPoints", "setAlarmLimits", "renumberObjects", "connectObjects"} {
		if !strings.Contains(systemPrompt, op) {
			t.Errorf("system preset missing %s", op)
		}
	}
	mu.Unlock()
	devices := plan.Factory.Workshops[0].Devices
	if len(devices) != 5 {
		t.Fatalf("devices=%d %s", len(devices), w.Body.String())
	}
	byName := map[string]StudioTile{}
	for _, d := range devices {
		byName[d.Name] = d
	}
	for _, name := range []string{"发酵罐01", "发酵罐02", "发酵罐03", "发酵罐04"} {
		d, ok := byName[name]
		if !ok || len(d.Points) < 6 {
			t.Fatalf("missing numbered/bound %s: %+v", name, byName)
		}
	}
	cold := byName["冷库"]
	if len(cold.Points) != 1 || cold.Points[0].AlarmHigh != 6 || cold.Points[0].AlarmLow != 2 {
		t.Fatalf("cold alarm not applied: %+v", cold.Points)
	}
	if len(plan.Factory.Workshops[0].Connections) != 2 {
		t.Fatalf("connections=%+v", plan.Factory.Workshops[0].Connections)
	}
	check(call(path+"/apply", map[string]any{"planID": plan.PlanID, "revision": 1, "previewHash": plan.PreviewHash}), 200)
	check(call(path+"/undo", map[string]any{"planID": plan.PlanID, "revision": 2}), 200)

	// Copy the current line/workshop from inside it, with a new name.
	in, _ = getContext(3)
	mu.Lock()
	response = `{"commands":[{"op":"duplicateWorkshop","name":"发酵二车间","x":0,"z":6}],"assumptions":[]}`
	mu.Unlock()
	in.Prompt = "复制这条产线，改名叫发酵二车间"
	w = call(path+"/propose", in)
	check(w, 200)
	if json.Unmarshal(w.Body.Bytes(), &plan) != nil {
		t.Fatal(w.Body.String())
	}
	if len(plan.Factory.Workshops) != 3 {
		t.Fatalf("workshops=%d", len(plan.Factory.Workshops))
	}
	copyWs := plan.Factory.Workshops[2]
	if copyWs.Name != "发酵二车间" || len(copyWs.Devices) != 3 || len(copyWs.Connections) != 1 {
		t.Fatalf("copy workshop: %+v", copyWs)
	}
	origIDs := map[string]bool{"ws-ferment": true, "fer-1": true, "fer-2": true, "cold-1": true}
	for _, d := range copyWs.Devices {
		if origIDs[d.ID] {
			t.Fatal("copy kept original device id")
		}
		for _, p := range d.Points {
			if strings.Contains(p.Address, "secret") {
				t.Fatal("copy kept real point source")
			}
		}
	}
	if copyWs.Connections[0].From != copyWs.Devices[0].ID || copyWs.Connections[0].To != copyWs.Devices[1].ID {
		t.Fatalf("copy connections not remapped: %+v", copyWs.Connections)
	}
	check(call(path+"/apply", map[string]any{"planID": plan.PlanID, "revision": 3, "previewHash": plan.PreviewHash}), 200)
}

func TestSceneAIExpandedWhitelist(t *testing.T) {
	input := sceneAIInput{
		targets: map[string]StudioTile{
			"o1": {ID: "dev-1", Name: "发酵罐", Kind: "equipment", Model: "builtin:fermenter", X: 4, Z: 0},
			"o2": {ID: "dev-2", Name: "发酵罐", Kind: "equipment", Model: "builtin:fermenter", X: 0, Z: 0},
			"o3": {ID: "dev-3", Name: "冷库", Kind: "equipment", Model: "builtin:coldstore", X: 10, Z: 0},
		},
		templates: map[string]StudioTile{"t1": {ID: "prototype", Kind: "equipment", Model: "builtin:fermenter", Name: "不锈钢发酵罐", Color: "#84959b", W: 3, D: 3}},
	}
	input.context.Objects = []sceneAIObject{{Alias: "o1"}, {Alias: "o2"}, {Alias: "o3"}}
	in := sceneAIRequest{Scope: "workshop", WorkshopID: "ws-1"}
	bad := []string{
		`{"op":"addObjects","template":"t1","count":0,"x":0,"z":0}`,
		`{"op":"addObjects","template":"t1","count":25,"x":0,"z":0}`,
		`{"op":"addObjects","template":"t1","count":2,"x":0,"z":0,"dx":0,"dz":0}`,
		`{"op":"addObjects","template":"t1","count":2,"x":0,"z":0,"alarmLow":40,"alarmHigh":35}`,
		`{"op":"addObjects","template":"t9","count":2,"x":0,"z":0}`,
		`{"op":"bindPoints","ids":["o1"],"template":"t1"}`,
		`{"op":"bindPoints","template":"t9"}`,
		`{"op":"bindPoints","ids":["o9"]}`,
		`{"op":"bindPoints"}`,
		`{"op":"setAlarmLimits","ids":["o3"]}`,
		`{"op":"setAlarmLimits","ids":["o3"],"alarmLow":6,"alarmHigh":6}`,
		`{"op":"setAlarmLimits","all":true,"template":"t1","alarmHigh":6}`,
		`{"op":"renumberObjects","ids":["o1"],"namePrefix":"发酵罐","start":-1}`,
		`{"op":"renumberObjects","ids":["o1"],"namePrefix":"https://x"}`,
		`{"op":"duplicateObject","id":"o9","x":0,"z":9}`,
		`{"op":"duplicateWorkshop","x":0,"z":9,"id":"o1"}`,
		`{"op":"connectObjects","ids":["o1"],"kind":"pipe"}`,
		`{"op":"connectObjects","ids":["o1","o2"],"kind":"wire"}`,
		`{"op":"connectObjects","ids":["o1","o1"]}`,
		`{"op":"aiBindPoints","id":"o1","points":[]}`,
	}
	for _, c := range bad {
		if _, _, e := sceneAINormalize(input, in, `{"commands":[`+c+`],"assumptions":[]}`); e == nil {
			t.Errorf("accepted %s", c)
		}
	}
	// duplicateWorkshop is workshop-scope only.
	if _, _, e := sceneAINormalize(input, sceneAIRequest{Scope: "factory"}, `{"commands":[{"op":"duplicateWorkshop","x":0,"z":9}],"assumptions":[]}`); e == nil {
		t.Error("accepted duplicateWorkshop in factory scope")
	}
	// Expanded batch total stays within the canonical command cap.
	many := strings.Repeat(`{"op":"addObjects","template":"t1","count":24,"x":0,"z":0},`, 4) + `{"op":"addObjects","template":"t1","count":24,"x":0,"z":0}`
	if _, _, e := sceneAINormalize(input, in, `{"commands":[`+many+`],"assumptions":[]}`); e == nil {
		t.Error("accepted expanded batch over cap")
	}
	// Selection-only scope keeps rejecting batch/point/alarm ops.
	sel := input
	sel.context.SelectionOnly = true
	for _, c := range []string{`{"op":"bindPoints","ids":["o1"]}`, `{"op":"setAlarmLimits","ids":["o1"],"alarmHigh":42}`, `{"op":"addObjects","template":"t1","count":2,"x":0,"z":0}`, `{"op":"duplicateObject","id":"o1","x":0,"z":9}`} {
		if _, _, e := sceneAINormalize(sel, in, `{"commands":[`+c+`],"assumptions":[]}`); e == nil {
			t.Errorf("selectionOnly accepted %s", c)
		}
	}
	// Class renumber follows layout order (o2 at x=0 before o1 at x=4).
	_, cmds, e := sceneAINormalize(input, in, `{"commands":[{"op":"renumberObjects","template":"t1","namePrefix":"发酵罐","start":1,"width":2}],"assumptions":[]}`)
	if e != nil || len(cmds) != 2 {
		t.Fatal(e, cmds)
	}
	if !strings.Contains(string(cmds[0]), `"id":"dev-2"`) || !strings.Contains(string(cmds[0]), "发酵罐01") ||
		!strings.Contains(string(cmds[1]), `"id":"dev-1"`) || !strings.Contains(string(cmds[1]), "发酵罐02") {
		t.Fatalf("renumber order: %s %s", cmds[0], cmds[1])
	}
	// Alarm on a class without points binds presets first, then sets limits.
	_, cmds, e = sceneAINormalize(input, in, `{"commands":[{"op":"setAlarmLimits","template":"t1","alarmLow":34,"alarmHigh":42}],"assumptions":[]}`)
	if e != nil || len(cmds) != 4 {
		t.Fatal(e, cmds)
	}
	f := StudioFactory{Name: "厂", GroundColor: "#aabbcc", CellSize: 5, Workshops: []StudioTile{{ID: "ws-1", Name: "发酵车间", Kind: "workshop", W: 6, D: 4, Color: "#7d94a6", ModelScale: 1, LocalBounds: true, Devices: []StudioTile{
		{ID: "dev-1", Name: "发酵罐", Kind: "equipment", X: 4, W: 3, D: 3, Color: "#84959b", Model: "builtin:fermenter", ModelScale: 1},
		{ID: "dev-2", Name: "发酵罐", Kind: "equipment", X: 0, W: 3, D: 3, Color: "#84959b", Model: "builtin:fermenter", ModelScale: 1},
	}}}}
	for _, c := range cmds {
		if _, e := applySceneAICommand(&f, c); e != nil {
			t.Fatal(e)
		}
	}
	for _, d := range f.Workshops[0].Devices {
		found := false
		for _, p := range d.Points {
			if p.Name == "罐温" && p.AlarmEnabled && p.AlarmLow == 34 && p.AlarmHigh == 42 && p.Source == "simulate" {
				found = true
			}
		}
		if !found {
			t.Fatalf("alarm class not applied: %+v", d.Points)
		}
	}
	if e := (&Server{}).validateStudio(&f); e != nil {
		t.Fatal(e)
	}
}
