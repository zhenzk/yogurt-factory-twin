package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRenderDemoAuthBoundary(t *testing.T) {
	t.Setenv("RENDER", "true")
	t.Setenv("TWIN_ADMIN_TOKEN", "fixture-former-shared-token")
	t.Setenv("TWIN_VIEW_TOKEN", "")
	root := t.TempDir()
	template, e := os.ReadFile(filepath.Join("..", "..", ".env.demo.example"))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, ".env.demo.example"), template, 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("TWIN_STUDIO_MODE", "demo")
	t.Cleanup(func() { renderDemoAccountGate = ""; renderDemoAccountPassword = "" })
	t.Setenv("TWIN_DEMO_ADMIN_PASSWORD", "")
	if e := configureRenderDemoAccount(root); e != nil || authMode() != "demo-account" {
		t.Fatal("public demo template should enable account login")
	}
	t.Setenv("TWIN_STUDIO_MODE", "production")
	if e := configureRenderDemoAccount(root); e != nil || authMode() != "readonly-public" {
		t.Fatal("production must not use the public template")
	}
	t.Setenv("TWIN_STUDIO_MODE", "demo")
	t.Setenv("TWIN_DEMO_ADMIN_PASSWORD", "admin123")
	if e := configureRenderDemoAccount(root); e == nil || adminToken() != "" {
		t.Fatal("weak public password accepted")
	}
	b := make([]byte, 24)
	if _, e := rand.Read(b); e != nil {
		t.Fatal(e)
	}
	strong := "Aa!7" + hex.EncodeToString(b)
	t.Setenv("TWIN_DEMO_ADMIN_PASSWORD", strong)
	if e := configureRenderDemoAccount(root); e != nil || authMode() != "demo-account" || adminToken() == strong {
		t.Fatal("private account not independently gated")
	}
	q := httptest.NewRequest("POST", "http://yogurt-factory-twin.onrender.com/api/studio/account/login", nil)
	q.RemoteAddr = "10.0.0.2:12345"
	q.Header.Set("X-Forwarded-Proto", "https")
	q.Header.Set("Origin", "https://yogurt-factory-twin.onrender.com")
	q.Header.Set("Sec-Fetch-Site", "same-origin")
	if !studioApprovedAccountTransport(q) || !studioSameBrowserOrigin(q) {
		t.Fatal("approved HTTPS normal origin rejected")
	}
	q.Header.Set("X-Forwarded-Proto", "http")
	if studioApprovedAccountTransport(q) || studioSameBrowserOrigin(q) {
		t.Fatal("plaintext transport accepted")
	}
	q.Header.Set("X-Forwarded-Proto", "https")
	q.Host = "unrelated.example.com"
	if studioApprovedAccountTransport(q) {
		t.Fatal("foreign proxy host accepted")
	}
	q.Host = "yogurt-factory-twin.onrender.com"
	q.Header.Set("X-Twin-Token", strong)
	if _, err := checkWrite(q); err == nil || studioRecovery(q) {
		t.Fatal("private login password cannot be a bearer token")
	}
	q.Header.Set("X-Twin-Token", adminToken())
	if _, err := checkWrite(q); err == nil || studioRecovery(q) {
		t.Fatal("opaque capability cannot be public recovery credential")
	}
}

func TestRenderSharedWriteBudget(t *testing.T) {
	now := time.Now()
	renderDemoWrites.mu.Lock()
	renderDemoWrites.start = time.Time{}
	renderDemoWrites.count = 0
	renderDemoWrites.mu.Unlock()
	for i := 0; i < 120; i++ {
		if !renderDemoAllowWrite(now) {
			t.Fatal("premature write budget rejection")
		}
	}
	if renderDemoAllowWrite(now) {
		t.Fatal("shared budget exceeded")
	}
	if !renderDemoAllowWrite(now.Add(time.Minute)) {
		t.Fatal("budget did not recover")
	}
}
