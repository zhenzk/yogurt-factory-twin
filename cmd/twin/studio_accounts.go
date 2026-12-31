package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const studioAccountMaxActive = 3
const studioAccountMaxTotal = 20
const studioAccountIterations = 600000
const studioAccountCookie = "studio_maintenance_session"
const studioAccountTTL = 12 * time.Hour

// Demo-only built-in maintenance account, chosen by the owner for the public
// teaching instance. Seeded on every demo startup; production never seeds it.
const studioDemoAdminUsername = "admin"
const studioDemoAdminPassword = "admin123"

func studioDemoMode() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("TWIN_STUDIO_MODE")), "demo")
}

// ensureStudioDemoAdmin idempotently creates/resets the demo admin account.
// Caller must hold writeMu (seed path) or be in single-threaded startup.
func (s *Server) ensureStudioDemoAdmin() error {
	salt, hash, e := studioNewAccountHash(studioDemoAdminPassword)
	if e != nil {
		return e
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, e = s.db.Exec("INSERT INTO studio_accounts VALUES(?,?,?,?,1,?,?) ON CONFLICT(username) DO UPDATE SET display_name=excluded.display_name,salt=excluded.salt,password_hash=excluded.password_hash,enabled=1,updated_at=excluded.updated_at",
		studioDemoAdminUsername, "管理员", salt, hash, now, now)
	return e
}

func studioAccountManager(r *http.Request) bool {
	if studioRecovery(r) {
		return true
	}
	who, personal := studioAccountWho(r)
	return personal && who.Username == studioDemoAdminUsername
}

const studioAccountLoginLimit = 6

var studioSchemaAccounts = studioSchemaTable{"studio_accounts", "CREATE TABLE IF NOT EXISTS studio_accounts(username TEXT PRIMARY KEY,display_name TEXT NOT NULL,salt TEXT NOT NULL,password_hash TEXT NOT NULL,enabled INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL)", []studioSchemaColumn{
	{"username", "TEXT", 0, 1}, {"display_name", "TEXT", 1, 0}, {"salt", "TEXT", 1, 0}, {"password_hash", "TEXT", 1, 0}, {"enabled", "INTEGER", 1, 0}, {"created_at", "TEXT", 1, 0}, {"updated_at", "TEXT", 1, 0},
}}
var studioSchemaCreation = studioSchemaTable{"studio_creation", "CREATE TABLE IF NOT EXISTS studio_creation(factory_id TEXT NOT NULL,object_id TEXT NOT NULL,creator TEXT NOT NULL,created_at TEXT NOT NULL,PRIMARY KEY(factory_id,object_id))", []studioSchemaColumn{
	{"factory_id", "TEXT", 1, 1}, {"object_id", "TEXT", 1, 2}, {"creator", "TEXT", 1, 0}, {"created_at", "TEXT", 1, 0},
}}
var studioSchemaAccountTables = []studioSchemaTable{studioSchemaAccounts, studioSchemaCreation}

type studioAccountIdentity struct{ Username, Name string }
type studioAccountSession struct {
	Who     studioAccountIdentity
	Expires time.Time
	Ctx     context.Context
	Cancel  context.CancelFunc
}
type studioAccountContextKey struct{}
type studioAccountGuardKey struct{}
type studioAccountGuard struct {
	State   *studioAccountState
	Digest  [32]byte
	Context context.Context
}

var errStudioAccountRevoked = errors.New("维护会话已失效，请重新登录")

func (state *studioAccountState) revokeLocked(k [32]byte) {
	if session, ok := state.sessions[k]; ok {
		if session.Cancel != nil {
			session.Cancel()
		}
		delete(state.sessions, k)
	}
}

// Retain a short state lock only across an actual local mutation. Never wait
// for request bytes, provider IO, large validation or response writing here.
func studioAccountAction(r *http.Request) (func(), bool) {
	g, ok := r.Context().Value(studioAccountGuardKey{}).(studioAccountGuard)
	if !ok {
		return func() {}, true
	}
	g.State.mu.Lock()
	s, present := g.State.sessions[g.Digest]
	if !present || !time.Now().Before(s.Expires) || g.Context.Err() != nil || r.Context().Err() != nil {
		g.State.mu.Unlock()
		return func() {}, false
	}
	return g.State.mu.Unlock, true
}
func studioAccountActive(r *http.Request) bool {
	unlock, ok := studioAccountAction(r)
	unlock()
	return ok
}
func studioAccountRecheck(w http.ResponseWriter, r *http.Request) bool {
	if !studioAccountActive(r) {
		errJSON(w, 403, errStudioAccountRevoked.Error())
		return false
	}
	return true
}
func studioAccountJobContext(r *http.Request) context.Context {
	if g, ok := r.Context().Value(studioAccountGuardKey{}).(studioAccountGuard); ok {
		return g.Context
	}
	return context.Background()
}

type studioAccountState struct {
	mu       sync.Mutex
	sessions map[[32]byte]studioAccountSession
	slot     chan struct{}
	failed   int
	window   time.Time
}

func (s *Server) accountState() *studioAccountState {
	s.accountsOnce.Do(func() {
		s.accounts = &studioAccountState{sessions: map[[32]byte]studioAccountSession{}, slot: make(chan struct{}, 1)}
	})
	return s.accounts
}

var studioAccountName = regexp.MustCompile("^[a-z][a-z0-9_-]{2,31}$")

func studioAccountValidDisplay(s string) bool {
	if s != strings.TrimSpace(s) || !studioName(s, 48) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func studioAccountPassword(s string) bool {
	return utf8.ValidString(s) && len(s) <= 128 && utf8.RuneCountInString(s) >= 12 && s == strings.TrimSpace(s) && !strings.ContainsAny(s, "\x00\r\n")
}
func studioAccountHash(password string, salt []byte, iterations int) []byte {
	// PBKDF2-HMAC-SHA256, RFC 8018, one 32-byte block, no unreviewed dependency.
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write(salt)
	mac.Write([]byte{0, 0, 0, 1})
	u := mac.Sum(nil)
	out := append([]byte(nil), u...)
	for i := 1; i < iterations; i++ {
		mac.Reset()
		mac.Write(u)
		u = mac.Sum(u[:0])
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}
func studioNewAccountHash(password string) (string, string, error) {
	salt := make([]byte, 16)
	if _, e := rand.Read(salt); e != nil {
		return "", "", e
	}
	return hex.EncodeToString(salt), hex.EncodeToString(studioAccountHash(password, salt, studioAccountIterations)), nil
}
func studioAccountWho(r *http.Request) (studioAccountIdentity, bool) {
	a, ok := r.Context().Value(studioAccountContextKey{}).(studioAccountIdentity)
	return a, ok && studioAccountActive(r)
}
func studioRecovery(r *http.Request) bool {
	return adminToken() != "" && match(extractToken(r), adminToken())
}
func studioNamedOrRecovery(r *http.Request) bool {
	_, personal := studioAccountWho(r)
	if adminToken() == "" {
		// The local development mode already permits anonymous writes through the
		// loopback boundary. Keep AI and scene composition consistent with that
		// mode, while refusing the same shortcut for Render or any remote client.
		return !isRender() && studioDirectLoopback(r)
	}
	return personal || studioRecovery(r)
}
func studioApprovedAccountTransport(r *http.Request) bool {
	if studioDirectLoopback(r) || r.TLS != nil {
		return true
	}
	// Opt in only when an approved TLS reverse proxy sanitizes forwarded headers.
	return (adminToken() != "" || studioDemoMode()) && os.Getenv("TWIN_ACCOUNT_TRUST_HTTPS_PROXY") == "1" && len(r.Header.Values("X-Forwarded-Proto")) == 1 && r.Header.Get("X-Forwarded-Proto") == "https"
}
func studioAccountAuthenticatedProxy(r *http.Request) bool {
	_, ok := studioAccountWho(r)
	return ok && studioApprovedAccountTransport(r)
}
func (s *Server) studioAccountContext(r *http.Request) (*http.Request, func()) {
	noop := func() {}
	if extractToken(r) != "" || !studioApprovedAccountTransport(r) {
		return r, noop
	}
	c, e := r.Cookie(studioAccountCookie)
	if e != nil || len(c.Value) != 64 {
		return r, noop
	}
	if _, e = hex.DecodeString(c.Value); e != nil {
		return r, noop
	}
	state := s.accountState()
	h := sha256.Sum256([]byte(c.Value))
	state.mu.Lock()
	a, ok := state.sessions[h]
	if ok && (!time.Now().Before(a.Expires) || a.Ctx.Err() != nil) {
		state.revokeLocked(h)
		ok = false
	}
	state.mu.Unlock()
	if !ok {
		return r, noop
	}
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(a.Ctx, cancel)
	ctx = context.WithValue(ctx, studioAccountGuardKey{}, studioAccountGuard{state, h, a.Ctx})
	ctx = context.WithValue(ctx, studioAccountContextKey{}, a.Who)
	return r.WithContext(ctx), func() { stop(); cancel() }
}
func studioAccountCookieSet(w http.ResponseWriter, r *http.Request, value string, max int) {
	http.SetCookie(w, &http.Cookie{Name: studioAccountCookie, Value: value, Path: "/", HttpOnly: true, Secure: r.TLS != nil || !studioDirectLoopback(r), SameSite: http.SameSiteStrictMode, MaxAge: max})
}
func (s *Server) studioAccountLogout(w http.ResponseWriter, r *http.Request) {
	s.writeMu.Lock()
	state := s.accountState()
	c, e := r.Cookie(studioAccountCookie)
	if e == nil {
		state.mu.Lock()
		state.revokeLocked(sha256.Sum256([]byte(c.Value)))
		state.mu.Unlock()
	}
	s.writeMu.Unlock()
	studioAccountCookieSet(w, r, "", -1)
	writeJSON(w, 200, map[string]any{"ok": true})
}
func studioAccountAdminLabel(r *http.Request) string {
	if a, ok := studioAccountWho(r); ok {
		return a.Name + "（" + a.Username + "）"
	}
	if studioRecovery(r) {
		return "恢复口令维护（未署名）"
	}
	return "本机维护（未署名）"
}
func (s *Server) studioAccountRoute(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "no-store")
	if p == "account/session" && r.Method == http.MethodGet {
		who, personal := studioAccountWho(r)
		writeJSON(w, 200, map[string]any{"Enabled": adminToken() != "" || studioDemoMode(), "Personal": personal, "Username": who.Username, "Name": who.Name, "Recovery": studioRecovery(r), "CanManageAccounts": studioAccountManager(r), "SecureTransport": studioApprovedAccountTransport(r)})
		return
	}
	if adminToken() == "" && !studioDemoMode() {
		errJSON(w, 403, "先配置独立管理员恢复口令，再启用维护账号")
		return
	}
	if !studioApprovedAccountTransport(r) {
		errJSON(w, 403, "维护账号仅允许本机直连或经批准的 HTTPS")
		return
	}
	if p == "account/login" && r.Method == http.MethodPost {
		s.studioAccountLogin(w, r)
		return
	}
	if p == "account/logout" && r.Method == http.MethodPost {
		s.studioAccountLogout(w, r)
		return
	}
	if !studioAccountManager(r) {
		errJSON(w, 403, "账号管理需管理员账号或实例恢复口令")
		return
	}
	if p != "account/users" {
		errJSON(w, 404, "未知账号操作")
		return
	}
	if r.Method == http.MethodGet {
		rows, e := s.db.QueryContext(r.Context(), "SELECT username,display_name,enabled,created_at,updated_at FROM studio_accounts ORDER BY username")
		if e != nil {
			errJSON(w, 500, "账号列表读取失败")
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var u, n, c, m string
			var enabled int
			if rows.Scan(&u, &n, &enabled, &c, &m) != nil {
				errJSON(w, 500, "账号读取失败")
				return
			}
			out = append(out, map[string]any{"Username": u, "Name": n, "Enabled": enabled == 1, "CreatedAt": c, "UpdatedAt": m})
		}
		if rows.Err() != nil {
			errJSON(w, 500, "账号读取失败")
			return
		}
		writeJSON(w, 200, map[string]any{"Users": out, "MaxActive": studioAccountMaxActive, "MaxTotal": studioAccountMaxTotal})
		return
	}
	if r.Method != http.MethodPost {
		errJSON(w, 405, "不支持的账号操作")
		return
	}
	var req struct {
		Action, Username, Name, Password string
		Enabled                          *bool
	}
	if e := studioReadTinyAccountJSON(w, r, &req); e != nil {
		errJSON(w, 400, "无效账号请求")
		return
	}
	if !studioAccountName.MatchString(req.Username) {
		errJSON(w, 400, "账号须小写英文开头，3–32位英文数字、下划线或连字符")
		return
	}
	state := s.accountState()
	select {
	case state.slot <- struct{}{}:
		defer func() { <-state.slot }()
	default:
		w.Header().Set("Retry-After", "1")
		errJSON(w, 429, "账号服务忙，请稍后重试")
		return
	}
	var salt, hash string
	if req.Action == "create" || req.Action == "reset" {
		if !studioAccountPassword(req.Password) || match(req.Password, adminToken()) || match(req.Password, viewToken()) {
			errJSON(w, 400, "使用独立密码，至少12字符（最多128字节），不能与恢复/查看口令相同")
			return
		}
		var e error
		salt, hash, e = studioNewAccountHash(req.Password)
		if e != nil {
			errJSON(w, 500, "无法生成密码验证器")
			return
		}
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, e := s.db.BeginTx(r.Context(), nil)
	if e != nil {
		errJSON(w, 500, "账号事务失败")
		return
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	switch req.Action {
	case "create":
		if !studioAccountValidDisplay(req.Name) {
			errJSON(w, 400, "姓名需为1–48字符，不含控制符")
			return
		}
		var total, active, exists int
		if tx.QueryRow("SELECT count(*),coalesce(sum(enabled),0),coalesce(sum(CASE WHEN username=? THEN 1 ELSE 0 END),0) FROM studio_accounts", req.Username).Scan(&total, &active, &exists) != nil {
			errJSON(w, 500, "账号检查失败")
			return
		}
		if exists > 0 || total >= studioAccountMaxTotal || active >= studioAccountMaxActive {
			errJSON(w, 409, "账号已存在、累计20个或启用3个上限")
			return
		}
		_, e = tx.Exec("INSERT INTO studio_accounts VALUES(?,?,?,?,1,?,?)", req.Username, req.Name, salt, hash, now, now)
	case "reset":
		var res sql.Result
		res, e = tx.Exec("UPDATE studio_accounts SET salt=?,password_hash=?,updated_at=? WHERE username=?", salt, hash, now, req.Username)
		if e == nil {
			n, _ := res.RowsAffected()
			if n != 1 {
				errJSON(w, 404, "账号不存在")
				return
			}
		}
	case "enable":
		if req.Enabled == nil {
			errJSON(w, 400, "需明确启停账号")
			return
		}
		var active int
		if tx.QueryRow("SELECT count(*) FROM studio_accounts WHERE enabled=1 AND username<>?", req.Username).Scan(&active) != nil {
			errJSON(w, 500, "账号检查失败")
			return
		}
		if *req.Enabled && active >= studioAccountMaxActive {
			errJSON(w, 409, "最多启用3个维护账号")
			return
		}
		enabled := 0
		if *req.Enabled {
			enabled = 1
		}
		var res sql.Result
		res, e = tx.Exec("UPDATE studio_accounts SET enabled=?,updated_at=? WHERE username=?", enabled, now, req.Username)
		if e == nil {
			n, _ := res.RowsAffected()
			if n != 1 {
				errJSON(w, 404, "账号不存在")
				return
			}
		}
	default:
		errJSON(w, 400, "未知账号操作")
		return
	}
	if e != nil || studioAudit(tx, r, "account-"+req.Action, req.Username, 0, 0) != nil || tx.Commit() != nil {
		errJSON(w, 500, "账号操作未提交")
		return
	}
	state.mu.Lock()
	for k, v := range state.sessions {
		if v.Who.Username == req.Username {
			state.revokeLocked(k)
		}
	}
	state.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}
func studioReadTinyAccountJSON(w http.ResponseWriter, r *http.Request, d any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	return studioReadJSON(w, r, d)
}
func (s *Server) studioAccountLogin(w http.ResponseWriter, r *http.Request) {
	var req struct{ Username, Password string }
	if e := studioReadTinyAccountJSON(w, r, &req); e != nil || !studioAccountName.MatchString(req.Username) || len(req.Password) > 128 {
		errJSON(w, 400, "账号或密码无效")
		return
	}
	state := s.accountState()
	select {
	case state.slot <- struct{}{}:
		defer func() { <-state.slot }()
	default:
		w.Header().Set("Retry-After", "1")
		errJSON(w, 429, "账号服务忙，请稍后重试")
		return
	}
	state.mu.Lock()
	if time.Since(state.window) >= time.Minute {
		state.window = time.Now()
		state.failed = 0
	}
	blocked := state.failed >= studioAccountLoginLimit
	state.mu.Unlock()
	if blocked {
		w.Header().Set("Retry-After", "60")
		errJSON(w, 429, "登录尝试过多，请一分钟后重试")
		return
	}
	var name, saltHex, hashHex string
	var enabled int
	e := s.db.QueryRowContext(r.Context(), "SELECT display_name,salt,password_hash,enabled FROM studio_accounts WHERE username=?", req.Username).Scan(&name, &saltHex, &hashHex, &enabled)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		errJSON(w, 503, "账号服务暂不可用")
		return
	}
	salt, es := hex.DecodeString(saltHex)
	expected, eh := hex.DecodeString(hashHex)
	valid := e == nil && es == nil && eh == nil && len(salt) == 16 && len(expected) == 32
	if !valid {
		salt = make([]byte, 16)
		expected = make([]byte, 32)
	}
	actual := studioAccountHash(req.Password, salt, studioAccountIterations)
	if subtle.ConstantTimeCompare(actual, expected) != 1 || !valid || enabled != 1 {
		state.mu.Lock()
		state.failed++
		state.mu.Unlock()
		errJSON(w, 403, "账号或密码不正确，或账号已停用")
		return
	}
	token := make([]byte, 32)
	if _, e = rand.Read(token); e != nil {
		errJSON(w, 500, "无法建立登录会话")
		return
	}
	value := hex.EncodeToString(token)
	h := sha256.Sum256([]byte(value))
	now := time.Now()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	state.mu.Lock()
	for k, v := range state.sessions {
		if now.After(v.Expires) {
			state.revokeLocked(k)
		}
	}
	if c, ce := r.Cookie(studioAccountCookie); ce == nil {
		state.revokeLocked(sha256.Sum256([]byte(c.Value)))
	}
	if len(state.sessions) >= 32 {
		state.mu.Unlock()
		errJSON(w, 429, "登录会话已满，请退出其他会话")
		return
	}
	expiry := now.Add(studioAccountTTL)
	sessionCtx, cancel := context.WithDeadline(context.Background(), expiry)
	state.sessions[h] = studioAccountSession{Who: studioAccountIdentity{req.Username, name}, Expires: expiry, Ctx: sessionCtx, Cancel: cancel}
	state.mu.Unlock()
	studioAccountCookieSet(w, r, value, int(studioAccountTTL.Seconds()))
	writeJSON(w, 200, map[string]any{"ok": true, "Name": name, "Username": req.Username})
}

// Creation attribution is separate from editable scene/runtime/visitor/portable
// documents. Only the authenticated request determines identity. Historical
// objects have no fabricated creator/time; preserve identity even across undo.
func studioRecordCreation(tx *sql.Tx, r *http.Request, f StudioFactory, prior *StudioFactory) error {
	priorIDs := map[string]bool{}
	if prior != nil {
		priorIDs["@factory"] = true
		for _, t := range prior.Workshops {
			priorIDs[t.ID] = true
			for _, d := range t.Devices {
				priorIDs[d.ID] = true
			}
		}
	}
	ids := map[string]bool{"@factory": true}
	for _, t := range f.Workshops {
		ids[t.ID] = true
		for _, d := range t.Devices {
			ids[d.ID] = true
		}
	}
	// Capture removed legacy identities too: later undo or ID reuse must not assign
	// a made-up creator to an object that had already existed before this migration.
	for id := range priorIDs {
		ids[id] = true
	}
	rows, e := tx.Query("SELECT object_id FROM studio_creation WHERE factory_id=?", f.ID)
	if e != nil {
		return e
	}
	seen := map[string]bool{}
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return e
		}
		seen[id] = true
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	missing := 0
	for id := range ids {
		if !seen[id] {
			missing++
		}
	}
	if len(seen)+missing > 50000 {
		return errors.New("对象身份历史达上限")
	}
	if missing == 0 {
		return nil
	}
	stmt, e := tx.Prepare("INSERT INTO studio_creation(factory_id,object_id,creator,created_at) VALUES(?,?,?,?)")
	if e != nil {
		return e
	}
	defer stmt.Close()
	creator := studioAccountAdminLabel(r)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for id := range ids {
		if seen[id] {
			continue
		}
		a, at := creator, now
		if priorIDs[id] {
			a = "历史记录 · 创建人未知"
			at = ""
		}
		if _, e = stmt.Exec(f.ID, id, a, at); e != nil {
			return e
		}
	}
	return nil
}
func (s *Server) studioCreationRoute(w http.ResponseWriter, r *http.Request, p string) {
	if e := studioWriteAccess(r); e != nil {
		deny(w, e)
		return
	}
	if r.Method != http.MethodGet {
		errJSON(w, 405, "创建归属只读")
		return
	}
	id := strings.TrimPrefix(p, "creation/")
	if !studioIDPattern.MatchString(id) {
		errJSON(w, 404, "无效项目")
		return
	}
	var raw string
	e := s.db.QueryRowContext(r.Context(), "SELECT document FROM studio_factories WHERE id=?", id).Scan(&raw)
	if errors.Is(e, sql.ErrNoRows) {
		errJSON(w, 404, "工厂不存在")
		return
	}
	if e != nil {
		errJSON(w, 500, "归属读取失败")
		return
	}
	var f StudioFactory
	if json.Unmarshal([]byte(raw), &f) != nil {
		errJSON(w, 500, "工厂文档无效")
		return
	}
	rows, e := s.db.QueryContext(r.Context(), "SELECT object_id,creator,created_at FROM studio_creation WHERE factory_id=?", id)
	if e != nil {
		errJSON(w, 500, "归属读取失败")
		return
	}
	defer rows.Close()
	type attribution struct{ Creator, CreatedAt string }
	known := map[string]attribution{}
	for rows.Next() {
		var i string
		var v attribution
		if rows.Scan(&i, &v.Creator, &v.CreatedAt) != nil {
			errJSON(w, 500, "归属读取失败")
			return
		}
		known[i] = v
	}
	if rows.Err() != nil {
		errJSON(w, 500, "归属读取失败")
		return
	}
	out := map[string]attribution{}
	add := func(i string) {
		if a, ok := known[i]; ok {
			out[i] = a
		} else {
			out[i] = attribution{Creator: "历史记录 · 创建人未知"}
		}
	}
	add("@factory")
	for _, t := range f.Workshops {
		add(t.ID)
		for _, d := range t.Devices {
			add(d.ID)
		}
	}
	writeJSON(w, 200, map[string]any{"Records": out})
}

func studioRequireRecoveryForExistingAccounts(q studioSchemaQuery) error {
	if adminToken() != "" || studioDemoMode() {
		return nil
	}
	ok, e := studioSchemaHasTable(q, studioSchemaAccounts.name)
	if e != nil || !ok {
		return e
	}
	var n int
	if e = q.QueryRow("SELECT count(*) FROM studio_accounts").Scan(&n); e != nil {
		return e
	}
	if n != 0 {
		return errors.New("现有维护账号数据库必须配置 TWIN_ADMIN_TOKEN 恢复口令，拒绝无口令启动")
	}
	return nil
}
