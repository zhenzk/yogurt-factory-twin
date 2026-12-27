package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Actual factory credentials never use the public teaching template.
// The process capability is neither persisted nor an accepted public recovery token.
var renderDemoAccountGate string
var renderDemoAccountPassword string
var renderDemoShared bool
var renderDemoWrites struct {
	mu    sync.Mutex
	start time.Time
	count int
}

func renderDemoStrongPassword(p string) bool {
	if !studioAccountPassword(p) || len(p) < 24 || match(p, strings.TrimSpace(os.Getenv("TWIN_ADMIN_TOKEN"))) || match(p, strings.TrimSpace(os.Getenv("TWIN_VIEW_TOKEN"))) {
		return false
	}
	var lower, upper, digit, symbol bool
	chars := map[rune]bool{}
	for _, r := range p {
		if r < 33 || r > 126 {
			return false
		}
		chars[r] = true
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		default:
			symbol = true
		}
	}
	return lower && upper && digit && symbol && len(chars) >= 12
}

// Only this exact public template is read; never read a general .env or instance credentials.
func renderDemoTemplate(root string) (string, error) {
	raw, e := os.ReadFile(filepath.Join(root, ".env.demo.example"))
	if e != nil || len(raw) > 4096 {
		return "", errors.New("public demo template unavailable")
	}
	vals := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || (k != "TWIN_DEMO_ADMIN_USERNAME" && k != "TWIN_DEMO_ADMIN_PASSWORD") {
			return "", errors.New("invalid public demo template")
		}
		if _, ok = vals[k]; ok {
			return "", errors.New("duplicate public demo field")
		}
		vals[k] = v
	}
	password := vals["TWIN_DEMO_ADMIN_PASSWORD"]
	if vals["TWIN_DEMO_ADMIN_USERNAME"] != "admin" || len(password) < 8 || len(password) > 128 || strings.TrimSpace(password) != password {
		return "", errors.New("invalid shared demo verifier source")
	}
	return password, nil
}
func configureRenderDemoAccount(root string) error {
	if !isRender() {
		return nil
	}
	renderDemoAccountGate = ""
	renderDemoAccountPassword = ""
	renderDemoShared = false
	p := os.Getenv("TWIN_DEMO_ADMIN_PASSWORD")
	if p == "" {
		// Shared credentials are intentionally accepted only for this disposable Render demo.
		if !strings.EqualFold(strings.TrimSpace(os.Getenv("TWIN_STUDIO_MODE")), "demo") {
			return nil
		}
		var e error
		p, e = renderDemoTemplate(root)
		if e != nil {
			return e
		}
		renderDemoShared = true
	} else if !renderDemoStrongPassword(p) {
		return errors.New("private demo password does not satisfy minimum strength")
	}
	raw := make([]byte, 32)
	if _, e := rand.Read(raw); e != nil {
		return errors.New("cannot initialize private account capability")
	}
	renderDemoAccountGate = hex.EncodeToString(raw)
	renderDemoAccountPassword = p
	return nil
}
func (s *Server) seedRenderDemoAccount() error {
	if !isRender() || renderDemoAccountGate == "" {
		return nil
	}
	defer func() { renderDemoAccountPassword = "" }()
	salt, hash, e := studioNewAccountHash(renderDemoAccountPassword)
	if e != nil {
		return e
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	// Only on the isolated public teaching DB. No existing factory database is opened.
	_, e = s.db.Exec(`INSERT INTO studio_accounts (username,display_name,salt,password_hash,enabled,created_at,updated_at) VALUES ('admin','演示管理员',?,?,1,?,?) ON CONFLICT(username) DO UPDATE SET display_name=excluded.display_name,salt=excluded.salt,password_hash=excluded.password_hash,enabled=1,updated_at=excluded.updated_at`, salt, hash, now, now)
	return e
}

// The intentionally shared account has one global mutation budget, in addition to existing object, release and asset limits.
func renderDemoAllowWrite(now time.Time) bool {
	renderDemoWrites.mu.Lock()
	defer renderDemoWrites.mu.Unlock()
	if now.Sub(renderDemoWrites.start) >= time.Minute {
		renderDemoWrites.start = now
		renderDemoWrites.count = 0
	}
	if renderDemoWrites.count >= 120 {
		return false
	}
	renderDemoWrites.count++
	return true
}
