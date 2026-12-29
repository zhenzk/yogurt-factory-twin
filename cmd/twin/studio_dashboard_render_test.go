package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRenderDashboardUsesOwnSessionAndRevocation(t *testing.T) {
	s := onboardingFixture(t)
	var f StudioFactory
	onboardCall(t, s, "POST", "/api/studio/factories", "onboard-admin", dashboardTestFactory(), 201, &f)
	t.Setenv("RENDER", "true")
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	oldGate := renderDemoAccountGate
	renderDemoAccountGate = "fixture-only-gate"
	oldLoop := renderAIAllowLoopbackForTest
	renderAIAllowLoopbackForTest = true
	defer func() { renderDemoAccountGate = oldGate; renderAIAllowLoopbackForTest = oldLoop }()
	renderAISupply.mu.Lock()
	oldTimes := renderAISupply.timestamps
	renderAISupply.timestamps = nil
	renderAISupply.mu.Unlock()
	defer func() { renderAISupply.mu.Lock(); renderAISupply.timestamps = oldTimes; renderAISupply.mu.Unlock() }()
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer synthetic-dash-A" {
			t.Error("wrong session provider key")
			w.WriteHeader(401)
			return
		}
		var msg aiChatRequest
		if json.NewDecoder(r.Body).Decode(&msg) != nil || msg.Model != "fixture-model-A" {
			t.Error("wrong session model")
		}
		content := "{\"Title\":\"Fixture\",\"Theme\":\"industrial\",\"LeftWidth\":24,\"RightWidth\":24,\"Widgets\":[{\"ID\":\"x\",\"Title\":\"Status\",\"Zone\":\"left\",\"Type\":\"distribution\"}]}"
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": content}}}})
	}))
	defer provider.Close()
	state := &studioAccountState{sessions: map[[32]byte]studioAccountSession{}}
	who := studioAccountIdentity{"admin", "共享演示"}
	makeSession := func(i byte) (*http.Request, context.CancelFunc) {
		var d [32]byte
		d[0] = i
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		state.mu.Lock()
		state.sessions[d] = studioAccountSession{Who: who, Expires: time.Now().Add(time.Minute), Ctx: ctx, Cancel: cancel}
		state.mu.Unlock()
		body, _ := json.Marshal(dashboardAIReq{Revision: f.Revision, Prompt: "Fixture dashboard", Consent: true, Refs: []StudioDashboardRef{}})
		req := httptest.NewRequest("POST", "http://127.0.0.1/api/studio/dashboard-ai/"+f.ID, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(context.WithValue(req.Context(), studioAccountContextKey{}, who), studioAccountGuardKey{}, studioAccountGuard{state, d, ctx}))
		return req, cancel
	}
	a, ca := makeSession(1)
	defer ca()
	b, cb := makeSession(2)
	defer cb()
	aState := s.studioAIForRequest(a)
	bState := s.studioAIForRequest(b)
	aState.mu.Lock()
	aState.cfg = aiConfig{BaseURL: provider.URL, APIKey: "synthetic-dash-A", Model: "fixture-model-A"}
	aState.tested = true
	aState.mu.Unlock()
	call := func(req *http.Request, want int) {
		w := httptest.NewRecorder()
		s.studioDashboardAIRoute(w, req, "dashboard-ai/"+f.ID)
		if w.Code != want {
			t.Fatalf("expected %d got %d: %s", want, w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "synthetic-dash-A") {
			t.Fatal("credential leaked")
		}
	}
	if aState == bState {
		t.Fatal("shared session state")
	}
	call(b, 409)
	if calls.Load() != 0 {
		t.Fatal("unconfigured session used another provider")
	}
	call(a, 200)
	if calls.Load() != 1 {
		t.Fatal("configured session did not use own provider")
	}
	// Revocation must block the same route without a new external call.
	ca()
	body, _ := json.Marshal(dashboardAIReq{Revision: f.Revision, Prompt: "Fixture dashboard", Consent: true, Refs: []StudioDashboardRef{}})
	a.Body = io.NopCloser(bytes.NewReader(body))
	call(a, 403)
	if calls.Load() != 1 {
		t.Fatal("revoked session made a provider call")
	}
}
