package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yogurt-factory-twin/internal/studioai"
)

func aiIntegrationPlan() studioai.Plan {
	return studioai.Plan{Name: "Test industrial pump", Description: "Fictitious geometry only", Components: []studioai.Component{{Name: "Base", Shape: "box", Size: []float64{2, 1, .2}, Position: []float64{0, 0, .1}, Color: "#687C83", Roughness: .6, Metalness: .3}, {Name: "Motor", Shape: "cylinder", Size: []float64{.5, .5, .8}, Position: []float64{0, 0, .6}, Color: "#39555E", Roughness: .5, Metalness: .4}}}
}

func TestStudioAIOrchestration(t *testing.T) {
	root := filepath.Join("..", "..")
	paths := studioAIPaths(root)
	if paths.worker == "" || paths.blender == "" || paths.script == "" {
		t.Skip("local Blender MCP integration prerequisites unavailable")
	}
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
	t.Setenv("TWIN_ADMIN_TOKEN", "test-ai-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "test-ai-view")
	t.Setenv("RENDER", "")
	const fakeKey = "fictitious-integration-key"
	var calls atomic.Int32
	p := aiIntegrationPlan()
	planJSON, _ := json.Marshal(p)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+fakeKey {
			t.Errorf("missing mock authorization")
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			w.Write([]byte(`{"data":[{"id":"fake-industrial-model"}]}`))
		case "/v1/chat/completions":
			var in struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				w.WriteHeader(400)
				return
			}
			content := string(planJSON)
			if len(in.Messages) > 0 && strings.Contains(in.Messages[len(in.Messages)-1].Content, "Connection test") {
				content = "OK"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer provider.Close()
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "ai.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: root, ai: newStudioAI(root)}
	defer s.ai.close()
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	req := func(method, path, token, remote string, body any) *httptest.ResponseRecorder {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "/api/studio/"+path, bytes.NewReader(b))
		r.RemoteAddr = remote
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		if strings.Contains(w.Body.String(), fakeKey) {
			t.Fatal("credential leak")
		}
		return w
	}
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		return req(method, path, "test-ai-admin", "127.0.0.1:12345", body)
	}
	status := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("%d != %d: %s", w.Code, want, w.Body.String())
		}
	}
	read := func(w *httptest.ResponseRecorder, dst any) {
		t.Helper()
		if e := json.Unmarshal(w.Body.Bytes(), dst); e != nil {
			t.Fatal(e)
		}
	}
	status(req("GET", "ai/config", "test-ai-view", "127.0.0.1:12345", nil), 403)
	cfg := map[string]any{"baseURL": provider.URL, "apiKey": fakeKey, "model": "fake-industrial-model"}
	status(req("POST", "ai/config", "test-ai-admin", "192.168.1.5:12345", cfg), 403)
	status(call("POST", "ai/config", cfg), 200)
	if calls.Load() != 0 {
		t.Fatal("saving settings unexpectedly called provider")
	}
	cfg["apiKey"] = ""
	status(call("POST", "ai/config", cfg), 200)
	status(call("POST", "ai/config", map[string]any{"baseURL": "https://api.example.com", "model": "fake-industrial-model"}), 400)
	status(call("POST", "ai/plan", map[string]string{"prompt": "Fictional device"}), 409)
	w := call("POST", "ai/models", nil)
	status(w, 200)
	w = call("POST", "ai/test", nil)
	status(w, 200)
	var out struct {
		PlanID string        `json:"planID"`
		Plan   studioai.Plan `json:"plan"`
	}
	w = call("POST", "ai/plan", map[string]string{"prompt": "Fictional device"})
	status(w, 200)
	read(w, &out)
	if out.PlanID == "" {
		t.Fatal("no plan")
	}
	status(call("GET", "ai/plans/"+out.PlanID, nil), 200)
	prev := out.PlanID
	w = call("POST", "ai/plan", map[string]string{"prompt": "Make base wider", "previousPlanID": prev})
	status(w, 200)
	read(w, &out)
	if out.PlanID == prev {
		t.Fatal("revision reused plan ID")
	}
	w = call("POST", "ai/jobs", map[string]string{"planID": out.PlanID})
	status(w, 202)
	var job struct {
		ID, State, PreviewURL string
		Bytes, Triangles      int
		Asset                 StudioAsset
	}
	read(w, &job)
	jobURL := "ai/jobs/" + job.ID
	status(call("POST", "ai/jobs", map[string]string{"planID": out.PlanID}), 429)
	deadline := time.Now().Add(130 * time.Second)
	for time.Now().Before(deadline) {
		w = call("GET", jobURL, nil)
		status(w, 200)
		read(w, &job)
		if job.State != "running" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if job.State != "ready" || job.Bytes <= 20 || job.Triangles <= 0 {
		t.Fatalf("generation did not finish: %s", w.Body.String())
	}
	if job.PreviewURL != "/api/studio/"+jobURL+"/preview" {
		t.Fatalf("unexpected preview url")
	}
	status(req("GET", jobURL+"/preview", "test-ai-view", "127.0.0.1:12345", nil), 403)
	w = call("GET", jobURL+"/preview", nil)
	status(w, 200)
	if studioCheckGLB(w.Body.Bytes()) != nil {
		t.Fatal("invalid preview GLB")
	}
	var count int
	if e = db.QueryRow("SELECT COUNT(*) FROM studio_assets").Scan(&count); e != nil || count != 0 {
		t.Fatal("preview was auto-imported", e, count)
	}
	w = call("POST", jobURL+"/import", map[string]string{"name": "AI fictional device.glb"})
	status(w, 201)
	read(w, &job)
	if job.Asset.ID == "" || job.State != "imported" {
		t.Fatal("missing asset")
	}
	status(call("POST", jobURL+"/import", map[string]string{"name": "duplicate.glb"}), 200)
	if e = db.QueryRow("SELECT COUNT(*) FROM studio_assets").Scan(&count); e != nil || count != 1 {
		t.Fatal("duplicate import", e, count)
	}
	status(call("GET", jobURL+"/preview", nil), 409)
	status(call("GET", "assets/"+job.Asset.ID, nil), 200)
	// A cancelled job releases the generation slot only once worker execution
	// and its private-directory cleanup have actually terminated.
	w = call("POST", "ai/jobs", map[string]string{"planID": out.PlanID})
	status(w, 202)
	read(w, &job)
	status(call("POST", "ai/jobs/"+job.ID+"/cancel", nil), 200)
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		s.ai.mu.Lock()
		active := s.ai.active
		s.ai.mu.Unlock()
		if active == "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.ai.mu.Lock()
	active := s.ai.active
	s.ai.mu.Unlock()
	if active != "" {
		t.Fatal("cancel did not terminate worker")
	}
	status(call("GET", "ai/jobs/"+job.ID+"/preview", nil), 409)
}

func TestStudioAIEmptyAdminAndShutdown(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	t.Setenv("TWIN_VIEW_TOKEN", "")
	a := newStudioAI(filepath.Join("..", ".."))
	s := &Server{ai: a}
	r := httptest.NewRequest("GET", "/api/studio/ai/config", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	s.studioAIRoute(w, r, "ai/config")
	if w.Code != 403 {
		t.Fatal("AI allowed without configured admin token")
	}
	a.close()
	if a.ctx.Err() != context.Canceled {
		t.Fatal("not closed")
	}
}
