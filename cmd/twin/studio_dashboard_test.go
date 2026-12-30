package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func dashboardTestFactory() StudioFactory {
	return StudioFactory{Name: "private-factory-name", Description: "private-note", CellSize: 1, GroundColor: "#82959b", Workshops: []StudioTile{{ID: "private-area-id", Name: "private-area-name", Kind: "workshop", W: 20, D: 20, Color: "#82959b", Devices: []StudioTile{{ID: "private-tile-id", Name: "private-device-name", Kind: "equipment", W: 1, D: 1, X: 1, Z: 1, Color: "#82959b", Points: []StudioPoint{{ID: "private-point-id", Name: "private-point-name", Unit: "bar", Source: "mqtt", SourceID: "main", Topic: "private-topic", ClientID: "private-client", Group: "private-group", Key: " private-key"}, {ID: "point2", Name: "Second", Unit: "privateUnit", Source: "mqtt", Address: "private-address"}}}}}}}
}
func dashboardTestLayout() StudioDashboard {
	return StudioDashboard{Title: "合成看板", Theme: "industrial", LeftWidth: 24, RightWidth: 24, Widgets: []StudioDashboardWidget{{ID: "point", Title: "压力", Zone: "left", Type: "point", Refs: []StudioDashboardRef{{"private-tile-id", "private-point-id"}}}, {ID: "summary", Title: "概览", Zone: "right", Type: "summary"}}}
}
func TestStudioDashboardValidation(t *testing.T) {
	f := dashboardTestFactory()
	valid := dashboardTestLayout()
	f.Dashboard = &valid
	if e := validateStudioDashboard(f); e != nil {
		t.Fatal(e)
	}
	tests := []struct {
		name   string
		change func(*StudioDashboard)
	}{
		{"theme", func(d *StudioDashboard) { d.Theme = "remote" }},
		{"width", func(d *StudioDashboard) { d.LeftWidth = 37 }},
		{"title", func(d *StudioDashboard) { d.Title = "<script>" }},
		{"url", func(d *StudioDashboard) { d.Title = "https://example.invalid" }},
		{"missingref", func(d *StudioDashboard) { d.Widgets[0].Refs[0].PointID = "not-found" }},
		{"duplicate", func(d *StudioDashboard) { d.Widgets[1] = d.Widgets[0]; d.Widgets[1].ID = "another" }},
		{"duplicateid", func(d *StudioDashboard) { d.Widgets[1].ID = d.Widgets[0].ID }},
		{"wrongtype", func(d *StudioDashboard) { d.Widgets[0].Type = "html" }},
		{"wrongzone", func(d *StudioDashboard) { d.Widgets[0].Zone = "middle" }},
		{"too-many", func(d *StudioDashboard) { d.Widgets = make([]StudioDashboardWidget, 13) }},
		{"fake-text", func(d *StudioDashboard) { d.Widgets[1].Text = "假数字" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := dashboardTestLayout()
			tt.change(&d)
			f.Dashboard = &d
			if validateStudioDashboard(f) == nil {
				t.Fatal("accepted invalid dashboard")
			}
		})
	}
	var d StudioDashboard
	for _, bad := range []string{`{"Title":"x","Title":"y","Theme":"dark","LeftWidth":24,"RightWidth":24,"Widgets":[]}`, `{"Title":"x","Theme":"dark","LeftWidth":24,"RightWidth":24,"Widgets":[{"ID":"x","Title":"x","Zone":"left","Type":"summary","Script":"ignored"}]}`} {
		if json.Unmarshal([]byte(bad), &d) == nil {
			t.Fatal("duplicate or unknown field accepted")
		}
	}
	if dashboardUnit("bar") != "bar" || dashboardUnit("private-unit") != "" {
		t.Fatal("unit privacy")
	}
}

func TestStudioDashboardAIAndPublication(t *testing.T) {
	s := onboardingFixture(t)
	s.ai = newStudioAI(s.root)
	defer s.ai.close()
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
	var calls atomic.Int32
	answer := `{"Title":"教学看板","Theme":"industrial","LeftWidth":24,"RightWidth":24,"Widgets":[{"ID":"w1","Title":"压力","Zone":"left","Type":"point","Refs":[{"Alias":"p1"}]},{"ID":"w2","Title":"概览","Zone":"right","Type":"summary"}]}`
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var msg aiChatRequest
		if r.Header.Get("Authorization") != "Bearer fake-dashboard-ai-key" || json.NewDecoder(r.Body).Decode(&msg) != nil {
			t.Error("mock request invalid")
			w.WriteHeader(400)
			return
		}
		p := msg.Messages[len(msg.Messages)-1].Content
		content := "OK"
		if !strings.Contains(p, "Connection test") {
			for _, private := range []string{"private-factory-name", "private-note", "private-area-id", "private-device-name", "private-tile-id", "private-point-id", "private-point-name", "private-topic", "private-client", "private-group", " private-key", "privateUnit", "private-address", "fake-dashboard-ai-key"} {
				if strings.Contains(p, private) {
					t.Error("private context exposed")
				}
			}
			if !strings.Contains(p, "\"Alias\":\"p1\"") || !strings.Contains(p, "\"Unit\":\"bar\"") || !strings.Contains(p, "\"Alias\":\"p2\",\"Unit\":\"\"") {
				t.Error("wrong anonymous context")
			}
			content = answer
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	defer provider.Close()
	admin, viewer := "onboard-admin", "onboard-view"
	var f StudioFactory
	onboardCall(t, s, "POST", "/api/studio/factories", admin, dashboardTestFactory(), 201, &f)
	draft := "/api/studio/factories/" + f.ID
	rel := "/api/studio/releases/" + f.ID
	runtime := "/api/studio/runtime/" + f.ID
	proposal := "/api/studio/dashboard-ai/" + f.ID
	onboardCall(t, s, "POST", rel, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision}, 200, nil)
	onboardCall(t, s, "GET", runtime+"/dashboard?version=1", viewer, nil, 404, nil)
	in := dashboardAIReq{Revision: f.Revision, Prompt: "p1在左侧显示", Consent: false, Refs: []StudioDashboardRef{{"private-tile-id", "private-point-id"}, {"private-tile-id", "point2"}}}
	onboardCall(t, s, "POST", proposal, viewer, in, 403, nil)
	onboardCall(t, s, "POST", proposal, admin, in, 400, nil)
	if calls.Load() != 0 {
		t.Fatal("AI called without consent")
	}
	// Explicit synthetic provider setup is intentionally local-only over HTTP.
	configRaw, _ := json.Marshal(map[string]any{"baseURL": provider.URL, "apiKey": "fake-dashboard-ai-key", "model": "mock"})
	configReq := httptest.NewRequest("POST", "/api/studio/ai/config", bytes.NewReader(configRaw))
	configReq.RemoteAddr = "127.0.0.1:1234"
	configReq.Header.Set("X-Twin-Token", admin)
	configReq.Header.Set("Content-Type", "application/json")
	configResp := httptest.NewRecorder()
	s.studioRoute(configResp, configReq)
	if configResp.Code != 200 {
		t.Fatalf("synthetic local config: %d %s", configResp.Code, configResp.Body.String())
	}
	onboardCall(t, s, "POST", "/api/studio/ai/test", admin, nil, 200, nil)
	in.Consent = true
	var preview struct {
		Dashboard StudioDashboard
		Revision  int
	}
	before := onboardCall(t, s, "GET", draft, admin, nil, 200, nil).Body.Bytes()
	onboardCall(t, s, "POST", proposal, admin, in, 200, &preview)
	after := onboardCall(t, s, "GET", draft, admin, nil, 200, nil).Body.Bytes()
	if !bytes.Equal(before, after) || preview.Revision != f.Revision || preview.Dashboard.Widgets[0].Refs[0] != in.Refs[0] {
		t.Fatal("proposal mutated draft or mismatched alias")
	}
	for _, raw := range []string{strings.Replace(answer, "p1", "p99", 1), strings.Replace(answer, "教学看板", "fake\\u002ddashboard-ai-key", 1), strings.Replace(answer, "point", "javascript", 1)} {
		if _, e := normalizeDashboardAI(raw, "fake-dashboard-ai-key", f, in.Refs); e == nil {
			t.Fatal("invalid provider output accepted")
		}
	}
	f.Dashboard = &preview.Dashboard
	onboardCall(t, s, "PUT", draft, admin, f, 200, &f)
	onboardCall(t, s, "GET", runtime+"/dashboard?version=1", viewer, nil, 404, nil)
	onboardCall(t, s, "POST", proposal, admin, in, 409, nil)
	onboardCall(t, s, "POST", rel, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 1}, 200, nil)
	onboardCall(t, s, "GET", runtime+"/dashboard?version=1", viewer, nil, 409, nil)
	var v dashboardRuntime
	w := onboardCall(t, s, "GET", runtime+"/dashboard?version=2", viewer, nil, 200, &v)
	if len(v.Readings) != 1 || v.Readings[0].Value != nil || v.Readings[0].Alarm || v.Summary.PointCount != 2 || v.Summary.ObjectCount != 2 || v.Mode != "production" || strings.Contains(w.Body.String(), "private-topic") || strings.Contains(w.Body.String(), "private-address") {
		t.Fatal("runtime leaked or invented data", w.Body.String())
	}
	onboardCall(t, s, "GET", runtime+"/dashboard?version=2", "", nil, 403, nil)
	var compact struct{ Factory StudioFactory }
	onboardCall(t, s, "GET", runtime+"?compact=1", viewer, nil, 200, &compact)
	if compact.Factory.Dashboard == nil || compact.Factory.Dashboard.Title != preview.Dashboard.Title {
		t.Fatal("compact dashboard missing")
	}
	// Evict the in-memory parsed snapshot, proving a cold read from published DB.
	s.runtimeCache = studioRuntimeCache{}
	onboardCall(t, s, "GET", runtime+"/dashboard?version=2", viewer, nil, 200, &v)
	if v.Dashboard.Title != preview.Dashboard.Title {
		t.Fatal("cold runtime lost dashboard")
	}
	if !strings.Contains(strings.Join(portableWarnings(), " "), "大屏布局及绑定") {
		t.Fatal("portable omission not disclosed")
	}
}

func TestStudioDashboardBounded50kAndCache(t *testing.T) {
	f := StudioFactory{ID: "capacity", Revision: 1, Name: "合成大厂", CellSize: 1, GroundColor: "#82959b", Workshops: []StudioTile{{ID: "w", Name: "区域", Kind: "workshop", W: 40, D: 40, Color: "#82959b"}}}
	d := StudioDashboard{Title: "看板", Theme: "dark", LeftWidth: 24, RightWidth: 24, Widgets: []StudioDashboardWidget{{ID: "alarms", Title: "告警", Zone: "right", Type: "alarms"}}}
	for i := 0; i < 50; i++ {
		tile := StudioTile{ID: fmt.Sprintf("d%d", i), Name: fmt.Sprintf("设备%d", i), Kind: "equipment", Color: "#82959b", W: 1, D: 1}
		for j := 0; j < 1000; j++ {
			tile.Points = append(tile.Points, StudioPoint{ID: fmt.Sprintf("p%d", j), Name: "合成读数", Source: "simulate", Min: 0, Max: 100, Base: 50, PeriodSec: 10})
		}
		if i >= 39 {
			tile.SimMode = "alarm"
		}
		f.Workshops[0].Devices = append(f.Workshops[0].Devices, tile)
	}
	for i := 0; i < 3; i++ {
		widget := StudioDashboardWidget{ID: fmt.Sprintf("points%d", i), Title: "点位", Zone: "left", Type: "points"}
		for j := 0; j < 8; j++ {
			widget.Refs = append(widget.Refs, StudioDashboardRef{"d0", fmt.Sprintf("p%d", i*8+j)})
		}
		d.Widgets = append(d.Widgets, widget)
	}
	f.Dashboard = &d
	if e := validateStudioDashboard(f); e != nil {
		t.Fatal(e)
	}
	s := &Server{studioDemo: true}
	h := StudioHead{ActiveVersion: 1, Generation: 1}
	rel := StudioRelease{Version: 1}
	s.runtimeCache.id = f.ID
	s.runtimeCache.head = h
	out, e := s.cachedDashboard(f.ID, h, f, rel)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.AlarmCounts) != 51 || len(out.Readings) != 24 || len(out.Alarms) != 10 || out.Summary.PointCount != 50000 || out.Summary.ObjectCount != 51 || out.Summary.AlarmCount != 11000 || out.Summary.AlarmObjectCount != 11 {
		t.Fatal("incorrect bounds or hidden alarm aggregation", out.Summary, len(out.Readings), len(out.Alarms))
	}
	stamp := s.runtimeCache.dashboard.at
	next, e := s.cachedDashboard(f.ID, h, f, rel)
	if e != nil || !stamp.Equal(s.runtimeCache.dashboard.at) || len(next.Readings) != 24 {
		t.Fatal("cache not reused")
	}
	raw, _ := json.Marshal(out)
	if len(raw) > 64<<10 || strings.Contains(string(raw), "SourceID") || strings.Contains(string(raw), "Address") {
		t.Fatal("unbounded response or unsafe raw metadata", len(raw))
	}
	// A production instance never presents the synthetic values.
	prod := (&Server{}).sampleDashboard(f, 1, time.Now())
	for _, r := range prod.Readings {
		if r.Value != nil || r.Alarm {
			t.Fatal("fabricated production point")
		}
	}
	t.Logf("50k configured points, 24 readings, 10 alarm objects, %d bytes, warm cache", len(raw))
}

func TestStudioDashboardCharts(t *testing.T) {
	f := dashboardTestFactory()
	refs := []StudioDashboardRef{{"private-tile-id", "private-point-id"}, {"private-tile-id", "point2"}}
	d := dashboardTestLayout()
	d.Widgets[0].Type = "compare"
	d.Widgets[0].Refs = refs
	d.Widgets[1].Type = "distribution"
	f.Dashboard = &d
	if validateStudioDashboard(f) == nil {
		t.Fatal("mixed units accepted")
	}
	p := &f.Workshops[0].Devices[0].Points[1]
	p.Unit = " bar "
	if e := validateStudioDashboard(f); e != nil {
		t.Fatal(e)
	}
	// Mock provider JSON uses aliases only and must normalize to a valid comparison.
	answer := `{"Title":"Chart","Theme":"industrial","LeftWidth":24,"RightWidth":24,"Widgets":[{"ID":"w1","Title":"Comparison","Zone":"left","Type":"compare","Refs":[{"Alias":"p1"},{"Alias":"p2"}]},{"ID":"w2","Title":"Distribution","Zone":"right","Type":"distribution"}]}`
	out, e := normalizeDashboardAI(answer, "fake-key", f, refs)
	if e != nil || len(out.Widgets) != 2 || out.Widgets[0].Refs[1] != refs[1] || out.Widgets[1].Type != "distribution" {
		t.Fatal("valid mock chart rejected", e)
	}
	p.Unit = ""
	if validateStudioDashboard(f) == nil {
		t.Fatal("empty unit accepted")
	}
	p.Unit = "BAR"
	if validateStudioDashboard(f) == nil {
		t.Fatal("case-mismatched unit accepted")
	}
	if _, e := normalizeDashboardAI(answer, "fake-key", f, refs); e == nil {
		t.Fatal("mixed-unit mock chart accepted")
	}
	p.Unit = "bar"
	d.Widgets[0].Refs = refs[:1]
	if validateStudioDashboard(f) == nil {
		t.Fatal("single-ref comparison accepted")
	}
	d.Widgets[0].Refs = refs
	d.Widgets[1].Refs = refs[:1]
	if validateStudioDashboard(f) == nil {
		t.Fatal("distribution with ref accepted")
	}
}

func TestStudioDashboardAIStaticTextGuard(t *testing.T) {
	f := dashboardTestFactory()
	normalize := func(title, text string) (StudioDashboard, error) {
		wire := dashboardAIWire{Title: title, Theme: "industrial", LeftWidth: 24, RightWidth: 24, Widgets: []dashboardAIWidget{{ID: "note", Title: "班次说明", Zone: "right", Type: "text", Text: text}}}
		raw, _ := json.Marshal(wire)
		return normalizeDashboardAI(string(raw), "", f, nil)
	}
	for _, bad := range []string{"本班已产出 837 吨，合格率 99.97%", "今日产量 12345", "能耗１２３", "OEE 99.9", "瞬时压力 4.25 bar", "99％"} {
		if _, e := normalize("看板", bad); e == nil {
			t.Errorf("unsafe text: %s", bad)
		}
		if _, e := normalize(bad, "说明"); e == nil {
			t.Error("unsafe title")
		}
	}
	d, e := normalize("三楼 3F", "请检查 CIP-01 与泵 P-204 的设备铭牌")
	if e != nil || !d.Widgets[0].AIText {
		t.Fatal("model number blocked or AI marker lost", e)
	}
	d.Widgets[0].AIText = false
	d.Widgets[0].Text = "设计容量 2 吨，待人工复核"
	f.Dashboard = &d
	if e := validateStudioDashboard(f); e != nil {
		t.Fatal(e)
	}
}
func TestStudioDashboardAIContextWhitelist(t *testing.T) {
	in := dashboardAIReq{Zone: "right", Structure: []dashboardAISlot{{"left", "point"}, {"right", "alarms"}}}
	if text, e := dashboardAIStructure(in); e != nil || !strings.Contains(text, "ONLY for the right") {
		t.Fatal(text, e)
	}
	in.Structure[0].Type = "private-device"
	if _, e := dashboardAIStructure(in); e == nil {
		t.Fatal("free text in context")
	}
	in.Structure = nil
	in.Zone = "elsewhere"
	if _, e := dashboardAIStructure(in); e == nil {
		t.Fatal("unknown zone")
	}
}

func TestRuntimeSnapshotAlternatingFactories(t *testing.T) {
	s := onboardingFixture(t)
	const admin = "onboard-admin"
	const viewer = "onboard-view"
	create := func(title string) StudioFactory {
		f := dashboardTestFactory()
		d := dashboardTestLayout()
		d.Title = title
		f.Dashboard = &d
		f.Name = title
		var saved StudioFactory
		onboardCall(t, s, "POST", "/api/studio/factories", admin, f, 201, &saved)
		onboardCall(t, s, "POST", "/api/studio/releases/"+saved.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: saved.Revision}, 200, nil)
		return saved
	}
	a, b := create("A"), create("B")
	read := func(f StudioFactory) *StudioDashboard {
		snapshot, _, _, e := s.activeRuntimeSnapshot(f.ID)
		if e != nil || snapshot.ID != f.ID || snapshot.Dashboard == nil || snapshot.Dashboard.Title != f.Name {
			t.Fatal("wrong runtime", f.Name, e)
		}
		var d dashboardRuntime
		onboardCall(t, s, "GET", "/api/studio/runtime/"+f.ID+"/dashboard?version=1", viewer, nil, 200, &d)
		if d.Dashboard == nil || d.Dashboard.Title != f.Name {
			t.Fatal("cross-factory dashboard")
		}
		return snapshot.Dashboard
	}
	a1, b1 := read(a), read(b)
	if a1 != read(a) || b1 != read(b) {
		t.Error("alternating readers re-decoded active snapshots")
	}
	// Third distinct project must evict the least recently used entry.
	c := create("C")
	read(c)
	if b1 != read(b) || a1 == read(a) {
		t.Error("expected two bounded active slots")
	}
	a.Name = "A2"
	a.Dashboard.Title = a.Name
	var next StudioFactory
	onboardCall(t, s, "PUT", "/api/studio/factories/"+a.ID, admin, a, 200, &next)
	release := "/api/studio/releases/" + a.ID
	onboardCall(t, s, "POST", release, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: next.Revision, ExpectedGeneration: 1}, 200, nil)
	read(b)
	onboardCall(t, s, "GET", "/api/studio/runtime/"+a.ID+"/dashboard?version=1", viewer, nil, 409, nil)
	var latest dashboardRuntime
	onboardCall(t, s, "GET", "/api/studio/runtime/"+a.ID+"/dashboard?version=2", viewer, nil, 200, &latest)
	if latest.Dashboard.Title != "A2" {
		t.Fatal("old generation")
	}
	onboardCall(t, s, "POST", release, admin, StudioReleaseRequest{Action: "rollback", Version: 1, ExpectedRevision: next.Revision, ExpectedGeneration: 2}, 200, nil)
	back, _, h, e := s.activeRuntimeSnapshot(a.ID)
	if e != nil || back.Name != "A" || h.Generation != 3 || back.Dashboard == a1 {
		t.Fatal("rollback reused stale head")
	}
	onboardCall(t, s, "POST", release, admin, StudioReleaseRequest{Action: "stop", ExpectedRevision: next.Revision, ExpectedGeneration: 3}, 200, nil)
	onboardCall(t, s, "GET", "/api/studio/runtime/"+a.ID+"/dashboard?version=1", viewer, nil, 404, nil)
	read(b)
}

func TestDashboardPointCheckIsReadOnlyAndPrivate(t *testing.T) {
	s := onboardingFixture(t)
	const admin = "onboard-admin"
	var f StudioFactory
	onboardCall(t, s, "POST", "/api/studio/factories", admin, dashboardTestFactory(), 201, &f)
	url := "/api/studio/dashboard-check/" + f.ID
	draft := "/api/studio/factories/" + f.ID
	before := onboardCall(t, s, "GET", draft, admin, nil, 200, nil).Body.String()
	a := StudioDashboardRef{"private-tile-id", "private-point-id"}
	b := StudioDashboardRef{"private-tile-id", "point2"}
	in := map[string]any{"Revision": f.Revision, "Refs": []StudioDashboardRef{a, b}}
	onboardCall(t, s, "POST", url, "onboard-view", in, 403, nil)
	onboardCall(t, s, "POST", url, "", in, 403, nil)
	var out struct {
		Revision, ValidCount int
		Rows                 []struct{ Alias, Quality, Unit string }
	}
	w := onboardCall(t, s, "POST", url, admin, in, 200, &out)
	if w.Header().Get("Cache-Control") != "no-store" || out.Revision != f.Revision || out.ValidCount != 0 || len(out.Rows) != 2 || out.Rows[0].Alias != "p1" || out.Rows[0].Unit != "bar" || out.Rows[1].Unit != "" || out.Rows[1].Quality != "unbound" {
		t.Fatal("wrong draft status", w.Body.String())
	}
	for _, k := range []string{"private", "Value", "point2", "SourceID", "ClientID", "Topic", "Address", "AlarmHigh", "Key", "Group", "Name"} {
		if strings.Contains(w.Body.String(), k) {
			t.Fatalf("not a quality-only response: %s", k)
		}
	}
	in["Prompt"] = "unnecessary"
	onboardCall(t, s, "POST", url, admin, in, 400, nil)
	delete(in, "Prompt")
	in["Revision"] = f.Revision + 1
	onboardCall(t, s, "POST", url, admin, in, 409, nil)
	in["Revision"] = f.Revision
	in["Refs"] = []StudioDashboardRef{a, a}
	onboardCall(t, s, "POST", url, admin, in, 422, nil)
	in["Refs"] = []StudioDashboardRef{{a.TileID, "missing"}}
	onboardCall(t, s, "POST", url, admin, in, 422, nil)
	in["Refs"] = make([]StudioDashboardRef, 25)
	onboardCall(t, s, "POST", url, admin, in, 400, nil)
	in["Refs"] = []StudioDashboardRef{}
	onboardCall(t, s, "POST", url, admin, in, 400, nil)
	after := onboardCall(t, s, "GET", draft, admin, nil, 200, nil).Body.String()
	if before != after {
		t.Fatal("local check changed draft")
	}
}
