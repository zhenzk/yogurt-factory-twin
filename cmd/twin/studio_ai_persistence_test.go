package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const aiPersistenceFakeKey = "fictitious-local-config-test-key"

func aiPersistenceEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("RENDER", "")
	t.Setenv("TWIN_ADMIN_TOKEN", "fictitious-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "fictitious-viewer")
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
}

// Exercise the normal authenticated API boundary, never serialize credentials
// in a response, and run any explicit provider test against a loopback mock.
func aiPersistenceRequest(t *testing.T, a *studioAI, token, endpoint, method string, data any, want int) map[string]any {
	t.Helper()
	var body []byte
	if data != nil {
		body, _ = json.Marshal(data)
	}
	s := &Server{ai: a}
	r := httptest.NewRequest(method, "http://127.0.0.1/api/studio/ai/"+endpoint, bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("X-Twin-Token", token)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.route(w, r)
	if strings.Contains(w.Body.String(), aiPersistenceFakeKey) {
		t.Fatal("API response exposed key")
	}
	if w.Code != want {
		t.Fatalf("%s %s: got %d want %d", method, endpoint, w.Code, want)
	}
	if w.Header().Get("Cache-Control") != "no-store" && want < 400 {
		t.Fatal("credential settings response is cacheable")
	}
	out := make(map[string]any)
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal("non-JSON response")
	}
	return out
}

func TestStudioAILocalPersistence(t *testing.T) {
	aiPersistenceEnvironment(t)
	var calls atomic.Int32
	var authorized atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		authorized.Store(r.Header.Get("Authorization") == "Bearer "+aiPersistenceFakeKey)
		if r.URL.Path != "/v1/chat/completions" || !authorized.Load() {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer provider.Close()

	dbPath := filepath.Join(t.TempDir(), "synthetic.db")
	newLocal := func() *studioAI {
		a := newStudioAI(t.TempDir())
		a.restoreLocalConfig(newStudioLocalConfigStore(dbPath))
		t.Cleanup(a.close)
		return a
	}
	a := newLocal()
	call := func(endpoint, method string, data any, want int) map[string]any {
		return aiPersistenceRequest(t, a, "fictitious-admin", endpoint, method, data, want)
	}
	aiPersistenceRequest(t, a, "fictitious-viewer", "config", "GET", nil, 403)
	form := map[string]any{"baseURL": provider.URL, "apiKey": aiPersistenceFakeKey, "model": "synthetic-model"}
	aiPersistenceRequest(t, a, "fictitious-viewer", "config", "POST", form, 403)
	out := call("config", "POST", form, 200)
	if out["persistence"] != "local-encrypted" || out["credentialStorage"] != "local-encrypted" || out["keyConfigured"] != true || out["providerTested"] != false {
		t.Fatal("settings not reported as persisted untested")
	}
	if calls.Load() != 0 {
		t.Fatal("implicit provider call while saving")
	}
	// Explicit test uses the key; reopening with a new storage and AI object
	// restores configuration but must not restore test status or call provider.
	call("test", "POST", map[string]any{}, 200)
	if call("config", "GET", nil, 200)["providerTested"] != true || !authorized.Load() || calls.Load() != 1 {
		t.Fatal("explicit mock test did not use correct authorization")
	}
	a.close()
	a = newLocal()
	out = call("config", "GET", nil, 200)
	if out["baseURL"] != provider.URL+"/v1" || out["model"] != "synthetic-model" || out["keyConfigured"] != true || out["providerTested"] != false || out["persistenceError"] != "" || calls.Load() != 1 {
		t.Fatal("restart did not recover settings without external calls")
	}
	form["apiKey"] = ""
	form["model"] = "changed-synthetic-model"
	out = call("config", "POST", form, 200)
	if out["keyConfigured"] != true || out["model"] != form["model"] {
		t.Fatal("editing with blank key failed to retain key")
	}
	// Refuse forwarding existing key to another provider.
	call("config", "POST", map[string]any{"baseURL": "https://api.example.com", "model": "synthetic-model"}, 400)
	a.close()
	a = newLocal()
	out = call("config", "GET", nil, 200)
	if out["baseURL"] != provider.URL+"/v1" || out["model"] != form["model"] || out["keyConfigured"] != true {
		t.Fatal("rejected update modified stored settings")
	}
	call("test", "POST", map[string]any{}, 200)
	if !authorized.Load() || calls.Load() != 2 {
		t.Fatal("restored key not passed to explicitly requested mock provider")
	}
	form["clearKey"] = true
	out = call("config", "POST", form, 200)
	if out["keyConfigured"] != false {
		t.Fatal("explicit clear failed")
	}
	a.close()
	a = newLocal()
	out = call("config", "GET", nil, 200)
	if out["model"] != form["model"] || out["keyConfigured"] != false || out["providerTested"] != false || calls.Load() != 2 {
		t.Fatal("clear was not durable or introduced implicit call")
	}
}

func TestStudioAILocalRestoreBlockedByPolicy(t *testing.T) {
	aiPersistenceEnvironment(t)
	dbPath := filepath.Join(t.TempDir(), "synthetic.db")
	store := newStudioLocalConfigStore(dbPath)
	// Previously allowed loopback must not survive current disabled allowlist.
	record := localAIConfigRecord{BaseURL: "http://127.0.0.1:1/v1", APIKey: aiPersistenceFakeKey, Model: "synthetic-old-model"}
	if err := store.Save("ai", record); err != nil {
		t.Fatal("unable to stage synthetic settings")
	}
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "")
	a := newStudioAI(t.TempDir())
	defer a.close()
	a.restoreLocalConfig(newStudioLocalConfigStore(dbPath))
	call := func(endpoint, method string, data any, want int) map[string]any {
		return aiPersistenceRequest(t, a, "fictitious-admin", endpoint, method, data, want)
	}
	out := call("config", http.MethodGet, nil, 200)
	if out["persistenceError"] == "" || out["keyConfigured"] != false || out["providerTested"] != false {
		t.Fatal("current provider policy did not fail closed")
	}
	form := map[string]any{"baseURL": "https://api.example.com", "model": "synthetic-replacement"}
	call("config", http.MethodPost, form, 409)
	var after localAIConfigRecord
	if found, err := store.Load("ai", &after); err != nil || !found || after != record {
		t.Fatal("failed restore was silently overwritten")
	}
	form["clearKey"] = true
	out = call("config", http.MethodPost, form, 200)
	if out["persistenceError"] != "" || out["keyConfigured"] != false {
		t.Fatal("explicit clear did not recover settings under new policy")
	}
	// Session-scoped cloud/demo object must not touch the private local store.
	session := newStudioAI(t.TempDir())
	defer session.close()
	session.sessionScoped = true
	session.restoreLocalConfig(store)
	out = aiPersistenceRequest(t, session, "fictitious-admin", "config", "GET", nil, 200)
	if out["persistence"] != "session" || out["credentialStorage"] != "memory" || out["baseURL"] != "" {
		t.Fatal("session scoped config accessed private record")
	}
}

func TestStudioAILocalTamperedRecordRecovery(t *testing.T) {
	aiPersistenceEnvironment(t)
	dbPath := filepath.Join(t.TempDir(), "synthetic.db")
	a := newStudioAI(t.TempDir())
	defer a.close()
	a.restoreLocalConfig(newStudioLocalConfigStore(dbPath))
	call := func(endpoint, method string, data any, want int) map[string]any {
		return aiPersistenceRequest(t, a, "fictitious-admin", endpoint, method, data, want)
	}
	form := map[string]any{"baseURL": "https://api.example.com", "apiKey": aiPersistenceFakeKey, "model": "synthetic-model"}
	call("config", http.MethodPost, form, 200)
	// Corruption occurs *after* initial restore (synthetic directory only).
	recordPath := filepath.Join(dbPath+".settings", "ai.enc")
	tampered := []byte("damaged-storage-record")
	if err := os.WriteFile(recordPath, tampered, 0600); err != nil {
		t.Fatal("cannot create synthetic corrupt record")
	}
	form["apiKey"] = ""
	form["model"] = "synthetic-new-model"
	call("config", http.MethodPost, form, 409)
	out := call("config", http.MethodGet, nil, 200)
	if out["model"] != "synthetic-model" || out["persistenceError"] == "" {
		t.Fatal("failed write did not retain previous settings / disclose error")
	}
	if b, err := os.ReadFile(recordPath); err != nil || !bytes.Equal(b, tampered) {
		t.Fatal("unreadable record was silently overwritten")
	}
	a.close()
	a = newStudioAI(t.TempDir())
	defer a.close()
	a.restoreLocalConfig(newStudioLocalConfigStore(dbPath))
	out = call("config", http.MethodGet, nil, 200)
	if out["keyConfigured"] != false || out["providerTested"] != false || out["persistenceError"] == "" {
		t.Fatal("restart did not fail safely for corrupt store")
	}
	call("config", http.MethodPost, form, 409)
	form["clearKey"] = true
	out = call("config", http.MethodPost, form, 200)
	if out["persistenceError"] != "" || out["keyConfigured"] != false || out["model"] != form["model"] {
		t.Fatal("explicit clear did not recover damaged AI record")
	}
}
