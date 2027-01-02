package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"time"
)

// AI settings persist in SQLite so a service restart reloads them instead of
// dropping back to local rules. The API key is AES-GCM encrypted at rest and
// never returned by any HTTP response (only keyConfigured). The encryption
// key comes from TWIN_AI_SETTINGS_SECRET, falling back to TWIN_ADMIN_TOKEN;
// with neither set (public demo) it is obfuscation only, not real secrecy.
//
// Note: on hosts with an ephemeral filesystem (Render free tier) the SQLite
// file itself is wiped on redeploy/restart, so database persistence alone
// cannot survive there. TWIN_AI_API_KEY (+ TWIN_AI_BASE_URL / TWIN_AI_MODEL)
// environment variables are therefore honoured at startup and take
// precedence over the database; they survive restarts on such hosts.

func aiSettingsCipherKey() []byte {
	secret := strings.TrimSpace(os.Getenv("TWIN_AI_SETTINGS_SECRET"))
	if secret == "" {
		secret = strings.TrimSpace(os.Getenv("TWIN_ADMIN_TOKEN"))
	}
	if secret == "" {
		secret = "twin-demo-settings-obfuscation"
	}
	sum := sha256.Sum256([]byte("twin-ai-settings:" + secret))
	return sum[:]
}

func aiEncryptKey(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	block, err := aes.NewCipher(aiSettingsCipherKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func aiDecryptKey(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(aiSettingsCipherKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("ai settings cipher too short")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func aiSettingsEnsureTable(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS studio_ai_settings (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		base_url TEXT NOT NULL DEFAULT '',
		model TEXT NOT NULL DEFAULT '',
		key_cipher TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	)`)
	return err
}

func aiSettingsSaveDB(db *sql.DB, cfg aiConfig) error {
	if db == nil {
		return nil
	}
	if err := aiSettingsEnsureTable(db); err != nil {
		return err
	}
	cipherText, err := aiEncryptKey(cfg.APIKey)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO studio_ai_settings (id, base_url, model, key_cipher, updated_at)
		VALUES (1, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET base_url=excluded.base_url, model=excluded.model,
			key_cipher=excluded.key_cipher, updated_at=excluded.updated_at`,
		cfg.BaseURL, cfg.Model, cipherText, time.Now().UTC().Format(time.RFC3339))
	return err
}

func aiSettingsLoadDB(db *sql.DB) (aiConfig, bool, error) {
	if db == nil {
		return aiConfig{}, false, nil
	}
	if err := aiSettingsEnsureTable(db); err != nil {
		return aiConfig{}, false, err
	}
	var baseURL, model, cipherText string
	err := db.QueryRow(`SELECT base_url, model, key_cipher FROM studio_ai_settings WHERE id = 1`).
		Scan(&baseURL, &model, &cipherText)
	if errors.Is(err, sql.ErrNoRows) {
		return aiConfig{}, false, nil
	}
	if err != nil {
		return aiConfig{}, false, err
	}
	key, err := aiDecryptKey(cipherText)
	if err != nil {
		return aiConfig{}, false, err
	}
	cfg, err := normalizeAIConfig(baseURL, key, model)
	if err != nil {
		return aiConfig{}, false, err
	}
	return cfg, true, nil
}

// restorePersistedConfig loads AI settings at startup: environment first
// (survives ephemeral-disk restarts), then the SQLite record.
func (a *studioAI) restorePersistedConfig(db *sql.DB) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.db = db
	if envKey := strings.TrimSpace(os.Getenv("TWIN_AI_API_KEY")); envKey != "" {
		baseURL := strings.TrimSpace(os.Getenv("TWIN_AI_BASE_URL"))
		if baseURL == "" {
			baseURL = "https://api-a6api.asia/v1"
		}
		model := strings.TrimSpace(os.Getenv("TWIN_AI_MODEL"))
		if model == "" {
			model = "gpt-6.2-sol"
		}
		if cfg, err := normalizeAIConfig(baseURL, envKey, model); err == nil {
			a.cfg = cfg
			a.envConfigured = true
			a.tested = false
			return
		}
		a.persistenceError = "环境变量 AI 设置无效，未加载；请检查 TWIN_AI_API_KEY / TWIN_AI_BASE_URL / TWIN_AI_MODEL。"
	}
	cfg, found, err := aiSettingsLoadDB(db)
	if err != nil {
		a.persistenceError = "数据库中的 AI 设置无法恢复；请重新配置。"
		return
	}
	if found {
		a.cfg = cfg
		a.tested = false
	}
}
