package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRenderSessionAIIsolatedAndExpires(t *testing.T) {
	t.Setenv("RENDER", "true")
	state := &studioAccountState{sessions: map[[32]byte]studioAccountSession{}}
	s := &Server{root: t.TempDir()}
	makeSession := func(i byte, ttl time.Duration) (*studioAI, context.CancelFunc) {
		var d [32]byte
		d[0] = i
		d[9] = i
		ctx, cancel := context.WithTimeout(context.Background(), ttl)
		expiry := time.Now().Add(ttl)
		state.sessions[d] = studioAccountSession{Who: studioAccountIdentity{"admin", "共享演示"}, Expires: expiry, Ctx: ctx, Cancel: cancel}
		r := httptest.NewRequest("GET", "http://127.0.0.1/api/studio/ai/config", nil)
		r = r.WithContext(context.WithValue(r.Context(), studioAccountGuardKey{}, studioAccountGuard{state, d, ctx}))
		return s.studioAIForRequest(r), cancel
	}
	a, ca := makeSession(1, 150*time.Millisecond)
	defer ca()
	b, cb := makeSession(2, time.Second)
	defer cb()
	if a == nil || b == nil || a == b || a.generation == b.generation {
		t.Fatal("AI state or confirmation generation shared across login sessions")
	}
	a.mu.Lock()
	a.cfg = aiConfig{BaseURL: "https://fixture.example.com/v1", APIKey: "synthetic-fixture-key-a", Model: "fixture-a"}
	a.mu.Unlock()
	b.mu.Lock()
	b.cfg = aiConfig{BaseURL: "https://fixture2.example.com/v1", APIKey: "synthetic-fixture-key-b", Model: "fixture-b"}
	b.mu.Unlock()
	until := time.Now().Add(700 * time.Millisecond)
	for {
		a.mu.Lock()
		cleared := a.closed && a.cfg.APIKey == ""
		a.mu.Unlock()
		if cleared {
			break
		}
		if time.Now().After(until) {
			t.Fatal("idle session expiry did not clear AI credential")
		}
		time.Sleep(15 * time.Millisecond)
	}
	b.mu.Lock()
	stillPrivate := !b.closed && b.cfg.APIKey == "synthetic-fixture-key-b"
	b.mu.Unlock()
	if !stillPrivate {
		t.Fatal("other session affected by expiration")
	}
}
func TestRenderAIRejectsPrivateProviderEvenWithAllowlist(t *testing.T) {
	t.Setenv("RENDER", "true")
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "https://10.0.0.1,http://127.0.0.1:9002,https://service.internal")
	old := renderAIAllowLoopbackForTest
	renderAIAllowLoopbackForTest = false
	defer func() { renderAIAllowLoopbackForTest = old }()
	for _, u := range []string{"http://127.0.0.1:9002/v1", "https://10.0.0.1/v1", "https://service.internal/v1", "https://metadata.google.internal/v1", "https://api.example.com:8443/v1"} {
		if _, e := normalizeAIConfig(u, "fixture-key-a", "fixture-model"); e == nil {
			t.Fatal("public demo accepted unsafe provider address")
		}
	}
	if _, e := normalizeAIConfig("https://api.example.com/v1", "fixture-key-a", "fixture-model"); e != nil {
		t.Fatal("valid HTTPS provider did not pass syntax; no external request made", e)
	}
}

func TestSceneAIResultDecodedCredentialNotReturned(t *testing.T) {
	input := sceneAIInput{cfg: aiConfig{APIKey: "fixture-secret-value"}}
	in := sceneAIRequest{Scope: "factory"}
	good := `{"commands":[{"op":"setGround","groundColor":"#445566"}],"assumptions":["普通教学说明"]}`
	if _, _, e := sceneAINormalize(input, in, good); e != nil {
		t.Fatal("normal synthetic command rejected", e)
	}
	// A compatible JSON emitter can use Unicode escapes for ordinary strings.
	// This fixture carries a dummy credential, not any actual provider value.
	echoed := `{"commands":[{"op":"setGround","groundColor":"#445566"}],"assumptions":["\u0066ixture-secret-value"]}`
	if _, _, e := sceneAINormalize(input, in, echoed); e == nil {
		t.Fatal("decoded dummy credential should not be returned as a scene assumption")
	}
}
