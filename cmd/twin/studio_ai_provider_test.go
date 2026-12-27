package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const testStudioAIKey = "fictitious-test-provider-key-only"

func TestAIConfigURLPolicy(t *testing.T) {
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
	for _, in := range []string{
		"http://api.example.com/v1", "https://192.168.1.10", "https://8.8.8.8",
		"http://127.0.0.1:8080", "https://localhost", "https://[::1]", "https://127.1",
		"https://169.254.169.254", "https://100.100.100.200", "https://metadata.google.internal",
		"https://foo.local", "https://foo.internal", "https://myhost",
		"https://user:pass@api.example.com", "https://api.example.com/v1?key=x",
		"https://api.example.com/v1#", "https://api.example.com/v1/../x",
		"https://api.example.com/v1/%2e%2e/x", "https://api.example.com/v1/%2f/x",
		"https://api.example.com/v1//x", "file:///tmp/a", "https://api.example.com:",
		"https://api.example.com:0", "https://api.example.com:65536", "https://api.example.com.",
	} {
		if _, e := normalizeAIConfig(in, "", ""); e == nil {
			t.Errorf("expected policy rejection for %q", in)
		}
	}
	for in, want := range map[string]string{
		"https://API.example.com/":                   "https://api.example.com/v1",
		"https://api.example.com:443/custom/prefix/": "https://api.example.com/custom/prefix",
		"https://api.example.com:8443/custom":        "https://api.example.com:8443/custom",
	} {
		cfg, e := normalizeAIConfig(in, "", "")
		if e != nil || cfg.BaseURL != want {
			t.Errorf("%q got %+v, %v; want %q", in, cfg, e, want)
		}
	}
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	for _, u := range []string{"http://localhost:7777", "http://127.0.0.1:9999/v1", "http://[::1]:8080/v1"} {
		if _, e := normalizeAIConfig(u, "", ""); e != nil {
			t.Errorf("explicit local allow %q: %v", u, e)
		}
	}
	// Only exact local hosts and exact explicitly listed origins may bypass
	// the default public HTTPS domain policy, never cloud metadata/link-local.
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "http://10.10.1.2:8000, http://modelbox.local:8787, http://169.254.169.254, http://168.63.129.16, http://metadata.google.internal, http://100.100.100.200, https://[fd00:ec2::254], https://[fc00::1]:8443")
	for _, u := range []string{"http://10.10.1.2:8000/sample/v1", "http://modelbox.local:8787", "https://[fc00::1]:8443"} {
		if _, e := normalizeAIConfig(u, "", ""); e != nil {
			t.Errorf("explicit origin allow %q: %v", u, e)
		}
	}
	for _, u := range []string{"http://10.10.1.2:8001", "http://modelbox.local:8788", "http://169.254.169.254", "http://168.63.129.16", "http://metadata.google.internal", "http://100.100.100.200", "https://[fd00:ec2::254]"} {
		if _, e := normalizeAIConfig(u, "", ""); e == nil {
			t.Errorf("expected rejection for %q", u)
		}
	}
	if _, e := normalizeAIConfig("https://api.example.com", "a\r\nb", ""); e == nil {
		t.Fatal("accepted control in key")
	}
	if _, e := normalizeAIConfig("https://api.example.com/path/"+testStudioAIKey, testStudioAIKey, ""); e == nil {
		t.Fatal("accepted visible key in URL")
	}
	if _, e := normalizeAIConfig("https://api.example.com", testStudioAIKey, testStudioAIKey); e == nil {
		t.Fatal("accepted visible key in model")
	}
	cfg, _ := normalizeAIConfig("https://api.example.com", testStudioAIKey, "x")
	b, e := json.Marshal(cfg)
	if e != nil || strings.Contains(string(b), testStudioAIKey) {
		t.Fatal("key not write-only")
	}
}

func TestAIDialIPPolicy(t *testing.T) {
	public := aiEndpoint{}
	private := aiEndpoint{allowPrivate: true}
	loop := aiEndpoint{loopback: true}
	cases := []struct {
		addr             string
		pub, priv, local bool
	}{
		{"8.8.8.8", true, true, false}, {"2606:4700:4700::1111", true, true, false},
		{"10.0.0.1", false, true, false}, {"172.16.0.1", false, true, false}, {"192.168.0.1", false, true, false}, {"fc00::1", false, true, false},
		{"127.0.0.1", false, false, true}, {"::1", false, false, true}, {"127.0.0.2", false, false, false},
		{"::ffff:127.0.0.1", false, false, true},
		{"169.254.169.254", false, false, false}, {"100.100.100.200", false, false, false}, {"168.63.129.16", false, false, false}, {"fd00:ec2::254", false, false, false},
		{"0.0.0.0", false, false, false}, {"::", false, false, false}, {"fe80::1", false, false, false}, {"224.0.0.1", false, false, false},
		{"255.255.255.255", false, false, false}, {"198.18.0.1", false, false, false}, {"192.0.2.1", false, false, false},
		{"2001:db8::1", false, false, false}, {"2002::1", false, false, false}, {"64:ff9b::a00:1", false, false, false},
	}
	for _, c := range cases {
		a := netip.MustParseAddr(c.addr)
		if aiAllowedIP(a, public) != c.pub || aiAllowedIP(a, private) != c.priv || aiAllowedIP(a, loop) != c.local {
			t.Errorf("policy mismatch on %s", c.addr)
		}
	}
}

func TestAIProviderMock(t *testing.T) {
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
	var lists, tests, plans atomic.Int32
	valid := `{"name":"Industrial skid","description":"A visual platform","components":[{"name":"base_frame","shape":"box","size":[2,1,0.3],"position":[0,0,0.15],"rotationZ":0,"color":"#657880","roughness":0.7,"metalness":0.3}]}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testStudioAIKey {
			t.Error("incorrect authorization")
			w.WriteHeader(401)
			return
		}
		if r.URL.RawQuery != "" {
			t.Error("credential/request in URL")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/custom/v2/models":
			lists.Add(1)
			if r.Method != "GET" {
				t.Error("expected GET")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "z-model"}, {"id": "mock-geometry"}, {"id": "mock-geometry"}, {"id": testStudioAIKey}, {"id": "\ninvalid"}}})
		case "/custom/v2/chat/completions":
			if r.Method != "POST" {
				t.Error("expected POST")
			}
			var q aiChatRequest
			if json.NewDecoder(r.Body).Decode(&q) != nil {
				t.Error("expected JSON body")
				w.WriteHeader(400)
				return
			}
			if q.Model != "mock-geometry" || q.Stream || len(q.Messages) != 2 || q.Messages[0].Role != "system" || q.Messages[1].Role != "user" {
				t.Errorf("incorrect request %+v", q)
				w.WriteHeader(400)
				return
			}
			content := "OK"
			if q.MaxTokens <= 16 {
				tests.Add(1)
				if q.Messages[1].Content != "Connection test: reply OK." {
					t.Error("unexpected test prompt")
				}
			} else {
				plans.Add(1)
				content = valid
				if !strings.Contains(q.Messages[0].Content, "Schema:") || q.Messages[1].Content != "Create a skid" || strings.Contains(q.Messages[0].Content+q.Messages[1].Content, testStudioAIKey) {
					t.Error("unexpected modeling request")
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": content}, "finish_reason": "stop"}}})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	cfg, e := normalizeAIConfig(s.URL+"/custom/v2/", testStudioAIKey, "")
	if e != nil {
		t.Fatal(e)
	}
	models, e := aiModels(context.Background(), cfg)
	if e != nil || !reflect.DeepEqual(models, []string{"mock-geometry", "z-model"}) {
		t.Fatalf("models=%v err=%v", models, e)
	}
	if e := aiTest(context.Background(), cfg); e == nil {
		t.Fatal("accepted test without selecting model")
	}
	cfg.Model = "mock-geometry"
	if e := aiTest(context.Background(), cfg); e != nil {
		t.Fatal(e)
	}
	p, e := aiPlan(context.Background(), cfg, "Create a skid")
	if e != nil || p.Name != "Industrial skid" || len(p.Components) != 1 {
		t.Fatalf("unexpected plan %+v error %v", p, e)
	}
	if lists.Load() != 1 || tests.Load() != 1 || plans.Load() != 1 {
		t.Fatalf("calls models=%d test=%d plan=%d", lists.Load(), tests.Load(), plans.Load())
	}
	if _, e := aiPlan(context.Background(), cfg, testStudioAIKey); e == nil {
		t.Fatal("accepted prompt containing provider key")
	}
}

func TestAIProviderErrorsAndRedirectsAreSafe(t *testing.T) {
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("TWIN_AI_ALLOWED_ORIGINS", "")
	var sink atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect/models":
			http.Redirect(w, r, "/sink", http.StatusTemporaryRedirect)
		case "/sink":
			sink.Add(1)
			w.Write([]byte("secret"))
		case "/error/models":
			w.WriteHeader(401)
			fmt.Fprint(w, testStudioAIKey)
		case "/malformed/models":
			fmt.Fprint(w, "not JSON "+testStudioAIKey)
		case "/oversize/models":
			fmt.Fprint(w, strings.Repeat("x", aiMaxResponse+1))
		case "/badplan/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "import os; os.system('whoami')"}, "finish_reason": "stop"}}})
		case "/tool/chat/completions":
			fmt.Fprint(w, `{"choices":[{"message":{"content":"OK","tool_calls":[{"id":"x"}]}}]}`)
		case "/blank/chat/completions":
			fmt.Fprint(w, `{"choices":[{"message":{"content":""}}]}`)
		case "/leak/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": testStudioAIKey}, "finish_reason": "stop"}}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer s.Close()
	cfg := aiConfig{BaseURL: s.URL, APIKey: testStudioAIKey, Model: "mock-model"}
	check := func(err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error(), testStudioAIKey) {
			t.Fatalf("missing/sensitive error: %v", err)
		}
	}
	for _, suffix := range []string{"/redirect", "/error", "/malformed", "/oversize"} {
		cfg.BaseURL = s.URL + suffix
		_, e := aiModels(context.Background(), cfg)
		check(e)
	}
	if sink.Load() != 0 {
		t.Fatal("redirect was followed")
	}
	cfg.BaseURL = s.URL + "/badplan"
	_, e := aiPlan(context.Background(), cfg, "Make a skid")
	check(e)
	for _, suffix := range []string{"/tool", "/blank", "/leak"} {
		cfg.BaseURL = s.URL + suffix
		check(aiTest(context.Background(), cfg))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	check(aiTest(ctx, cfg))
}
