package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"time"
)

// Process-only capability used to enable the existing named account machinery.
// Never returned, persisted, or accepted as a Render public recovery credential.
var renderDemoAccountGate string
var renderDemoAccountPassword string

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
func configureRenderDemoAccount() error {
	if !isRender() {
		return nil
	}
	renderDemoAccountGate = ""
	renderDemoAccountPassword = ""
	p := os.Getenv("TWIN_DEMO_ADMIN_PASSWORD")
	if p == "" {
		return nil
	}
	if !renderDemoStrongPassword(p) {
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
	// Only on the isolated public teaching DB, explicitly configured by the deployment owner.
	_, e = s.db.Exec(`INSERT INTO studio_accounts (username,display_name,salt,password_hash,enabled,created_at,updated_at) VALUES ('admin','演示管理员',?,?,1,?,?) ON CONFLICT(username) DO UPDATE SET display_name=excluded.display_name,salt=excluded.salt,password_hash=excluded.password_hash,enabled=1,updated_at=excluded.updated_at`, salt, hash, now, now)
	return e
}
