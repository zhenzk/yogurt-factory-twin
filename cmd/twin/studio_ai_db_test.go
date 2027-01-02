package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestAISettingsPersistAcrossRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "twin.db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	const fakeKey = "sk-test-persistence-0001"
	db := open()
	ai := newStudioAI(t.TempDir())
	ai.restorePersistedConfig(db)
	cfg, err := normalizeAIConfig("https://api-a6api.asia/v1", fakeKey, "gpt-6.2-sol")
	if err != nil {
		t.Fatal(err)
	}
	ai.mu.Lock()
	err = ai.persistConfigLocked(cfg, false)
	ai.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// Ciphertext at rest: the raw key must not appear in the table.
	var cipherText string
	if err := db.QueryRow(`SELECT key_cipher FROM studio_ai_settings WHERE id=1`).Scan(&cipherText); err != nil {
		t.Fatal(err)
	}
	if cipherText == "" || strings.Contains(cipherText, fakeKey) {
		t.Fatal("key stored in plaintext or missing")
	}
	db.Close()

	// Simulated restart: fresh process state, same database file.
	db2 := open()
	defer db2.Close()
	ai2 := newStudioAI(t.TempDir())
	ai2.restorePersistedConfig(db2)
	if ai2.cfg.APIKey != fakeKey || ai2.cfg.Model != "gpt-6.2-sol" {
		t.Fatal("AI settings did not survive restart")
	}
	ai2.mu.Lock()
	view := ai2.configViewLocked()
	ai2.mu.Unlock()
	if view["keyConfigured"] != true || view["persistence"] != "database" {
		t.Fatalf("unexpected config view: %v", view)
	}
	for _, v := range view {
		if s, ok := v.(string); ok && strings.Contains(s, fakeKey) {
			t.Fatal("config view leaks the key")
		}
	}
}
