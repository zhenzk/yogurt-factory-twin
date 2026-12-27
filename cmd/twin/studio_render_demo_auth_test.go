package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http/httptest"
	"testing"
)

func TestRenderDemoAuthBoundary(t *testing.T) {
	t.Setenv("RENDER", "true")
	t.Setenv("TWIN_ADMIN_TOKEN", "fixture-former-shared-token")
	t.Setenv("TWIN_VIEW_TOKEN", "")
	t.Cleanup(func() { renderDemoAccountGate = ""; renderDemoAccountPassword = "" })
	t.Setenv("TWIN_DEMO_ADMIN_PASSWORD", "")
	if e := configureRenderDemoAccount(); e != nil || authMode() != "demo-account" {
		t.Fatal("fixed high-entropy verifier should enable account login")
	}
	t.Setenv("TWIN_DEMO_ADMIN_PASSWORD", "admin123")
	if e := configureRenderDemoAccount(); e == nil || adminToken() != "" {
		t.Fatal("weak public password accepted")
	}
	b := make([]byte, 24)
	if _, e := rand.Read(b); e != nil {
		t.Fatal(e)
	}
	strong := "Aa!7" + hex.EncodeToString(b)
	t.Setenv("TWIN_DEMO_ADMIN_PASSWORD", strong)
	if e := configureRenderDemoAccount(); e != nil || authMode() != "demo-account" || adminToken() == strong {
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
