package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStudioAccountPBKDF2KnownVector(t *testing.T) {
	v := hex.EncodeToString(studioAccountHash("password", []byte("salt"), 2))
	if v != "ae4d0c95af6b46d32d0adff928f06dd02a303f8ef3c251dfd6e2d85a95474c43" {
		t.Fatal(v)
	}
}

func TestStudioNamedOrRecoveryAllowsOnlyLocalOpenMode(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	t.Setenv("RENDER", "")
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/studio/ai", bytes.NewReader([]byte(`{}`)))
	r.RemoteAddr = "127.0.0.1:12345"
	if !studioNamedOrRecovery(r) {
		t.Fatal("direct loopback open-local request should be allowed")
	}
	r.Host = "plant.internal"
	if studioNamedOrRecovery(r) {
		t.Fatal("remote hostname must not inherit open-local authority")
	}
	t.Setenv("RENDER", "1")
	r.Host = "127.0.0.1:8080"
	if studioNamedOrRecovery(r) {
		t.Fatal("Render must not allow anonymous local composition")
	}
}

func TestStudioCreationHistoricAndAtomic(t *testing.T) {
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "creation.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	f := StudioFactory{ID: "historic", Name: "historical", Revision: 1, CellSize: 10, GroundColor: "#123456", Workshops: []StudioTile{{ID: "old-workshop", Name: "old", Kind: "workshop", Color: "#123456", W: 1, D: 1}}}
	raw, _ := json.Marshal(f)
	_, e = db.Exec("INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, 1, string(raw), "legacy")
	if e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("PUT", "/api/studio/factories/historic", nil)
	r = r.WithContext(context.WithValue(r.Context(), studioAccountContextKey{}, studioAccountIdentity{"worker-a", "甲"}))
	// Saving a legacy edit must not reattribute the original factory or device;
	// remove it on first edit, then undo/reinsert same ID.
	f.Workshops = nil
	if p := s.saveStudioDraftLocked(r, &f, "save-draft"); p != nil {
		t.Fatal(p)
	}
	f.Workshops = []StudioTile{{ID: "old-workshop", Name: "old", Kind: "workshop", Color: "#123456", W: 1, D: 1}, {ID: "new-workshop", Name: "new", Kind: "workshop", Color: "#123456", X: 2, W: 1, D: 1}}
	if p := s.saveStudioDraftLocked(r, &f, "save-draft"); p != nil {
		t.Fatal(p)
	}
	var creator, at string
	for _, id := range []string{"@factory", "old-workshop"} {
		if e = db.QueryRow("SELECT creator,created_at FROM studio_creation WHERE factory_id=? AND object_id=?", f.ID, id).Scan(&creator, &at); e != nil || !strings.Contains(creator, "未知") || at != "" {
			t.Fatal(id, creator, at, e)
		}
	}
	if e = db.QueryRow("SELECT creator,created_at FROM studio_creation WHERE factory_id=? AND object_id=?", f.ID, "new-workshop").Scan(&creator, &at); e != nil || !strings.Contains(creator, "worker-a") || at == "" {
		t.Fatal(creator, at, e)
	}
	if _, e = db.Exec("CREATE TRIGGER creation_fail BEFORE INSERT ON studio_creation BEGIN SELECT RAISE(ABORT,'test creation'); END"); e != nil {
		t.Fatal(e)
	}
	f.Workshops = append(f.Workshops, StudioTile{ID: "broken", Name: "bad", Kind: "equipment", Color: "#123456", X: 5, W: 1, D: 1})
	old := f.Revision
	if p := s.saveStudioDraftLocked(r, &f, "save-draft"); p == nil || p.status != 500 {
		t.Fatal(p)
	}
	var rev, count int
	db.QueryRow("SELECT revision FROM studio_factories WHERE id=?", f.ID).Scan(&rev)
	db.QueryRow("SELECT count(*) FROM studio_creation WHERE object_id='broken'").Scan(&count)
	if rev != old || count != 0 {
		t.Fatal(rev, count)
	}
}
func TestStudioAccountsScopeAndRevocation(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "fixture-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "fixture-view")
	t.Setenv("TWIN_ACCOUNT_TRUST_HTTPS_PROXY", "")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "account.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	call := func(method, path, token, cookie, addr, origin string, data any) *httptest.ResponseRecorder {
		var b []byte
		if data != nil {
			b, _ = json.Marshal(data)
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, bytes.NewReader(b))
		r.RemoteAddr = addr
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("X-Twin-Token", token)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		return w
	}
	local := "127.0.0.1:44444"
	create := map[string]any{"Action": "create", "Username": "worker-one", "Name": "甲", "Password": "fixture-test-password-X1"}
	if w := call("POST", "/api/studio/account/users", "fixture-admin", "", local, "", create); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Passwords are independently salted; no plaintext verifier or account session stored.
	var salt, h string
	if e = db.QueryRow("SELECT salt,password_hash FROM studio_accounts").Scan(&salt, &h); e != nil || len(salt) != 32 || len(h) != 64 || strings.Contains(h, "fixture") {
		t.Fatal(e)
	}
	login := map[string]string{"Username": "worker-one", "Password": "fixture-test-password-X1"}
	if w := call("POST", "/api/studio/account/login", "", "", "192.168.2.2:12345", "", login); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := call("POST", "/api/studio/account/login", "", "", local, "http://evil.example", login); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w := call("POST", "/api/studio/account/login", "", "", local, "http://127.0.0.1:8080", login)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure {
		t.Fatal("cookie flags")
	}
	cookie := c.Name + "=" + c.Value
	if w = call("GET", "/api/studio/factories", "", cookie, local, "", nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = call("GET", "/api/studio/account/users", "", cookie, local, "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w = call("POST", "/api/studio/account/logout", "", cookie, local, "", map[string]string{}); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w = call("GET", "/api/studio/factories", "", cookie, local, "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = call("POST", "/api/studio/account/login", "", "", local, "", login)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	c = w.Result().Cookies()[0]
	cookie = c.Name + "=" + c.Value
	state := s.accountState()
	key := sha256.Sum256([]byte(c.Value))
	state.mu.Lock()
	a := state.sessions[key]
	a.Expires = time.Now().Add(-time.Second)
	state.sessions[key] = a
	state.mu.Unlock()
	if w = call("GET", "/api/studio/factories", "", cookie, local, "", nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	login["Password"] = "incorrect"
	for i := 0; i < studioAccountLoginLimit; i++ {
		if w = call("POST", "/api/studio/account/login", "", "", local, "", login); w.Code != 403 {
			t.Fatal(i, w.Code)
		}
	}
	if w = call("POST", "/api/studio/account/login", "", "", local, "", login); w.Code != 429 {
		t.Fatal(w.Code)
	}
}

// Controlled ordinary handler body: represent a client whose form/asset read
// completes after auth. No real socket, external source or production database.
type studioPendingBusinessBody struct {
	data              *bytes.Reader
	entered, released chan struct{}
	once              sync.Once
}

func (b *studioPendingBusinessBody) Read(p []byte) (int, error) {
	b.once.Do(func() { close(b.entered); <-b.released })
	return b.data.Read(p)
}
func (b *studioPendingBusinessBody) Close() error { return nil }
func TestStudioAccountRevocationBusinessWriteOrdering(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "fixture-recovery")
	t.Setenv("TWIN_VIEW_TOKEN", "fixture-view")
	t.Setenv("TWIN_AI_ALLOW_LOOPBACK", "1")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "ordering.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	root, e := filepath.Abs("../..")
	if e != nil {
		t.Fatal(e)
	}
	s := &Server{db: db, root: root, ai: newStudioAI(root)}
	defer s.ai.close()
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	call := func(method, path, token, cookie string, data any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(data)
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, bytes.NewReader(raw))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("X-Twin-Token", token)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		return w
	}
	user := map[string]any{"Action": "create", "Username": "worker-one", "Name": "甲", "Password": "fixture-ordinary-password"}
	if w := call("POST", "/api/studio/account/users", "fixture-recovery", "", user); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	w := call("POST", "/api/studio/account/login", "", "", map[string]string{"Username": "worker-one", "Password": "fixture-ordinary-password"})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	c := w.Result().Cookies()[0]
	cookie := c.Name + "=" + c.Value
	f := StudioFactory{Name: "before", CellSize: 10, GroundColor: "#123456", Workshops: []StudioTile{}}
	w = call("POST", "/api/studio/factories", "", cookie, f)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if e = json.Unmarshal(w.Body.Bytes(), &f); e != nil {
		t.Fatal(e)
	}
	var creator string
	if e = db.QueryRow("SELECT creator FROM studio_creation WHERE factory_id=? AND object_id='@factory'", f.ID).Scan(&creator); e != nil || !strings.Contains(creator, "worker-one") {
		t.Fatal(creator, e)
	}
	// Startup has no unauthenticated fallback once any account has been established.
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	if studioRequireRecoveryForExistingAccounts(db) == nil {
		t.Fatal("existing account accepted missing recovery token")
	}
	fresh, _ := sql.Open("sqlite", filepath.Join(t.TempDir(), "fresh.db"))
	if e = studioMigrate(fresh); e != nil {
		t.Fatal(e)
	}
	if e = studioRequireRecoveryForExistingAccounts(fresh); e != nil {
		t.Fatal(e)
	}
	fresh.Close()
	t.Setenv("TWIN_ADMIN_TOKEN", "fixture-recovery")
	// All normal commands are accepted by the original form-entry authentication,
	// but no write lock may be held while their bodies are still pending.
	updated := f
	updated.Name = "not after revoke"
	sample := StudioFactory{Name: "late", CellSize: 10, GroundColor: "#123456"}
	var picture bytes.Buffer
	if e = png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	encode := func(x any) []byte { raw, _ := json.Marshal(x); return raw }
	cases := []struct {
		label, method, path, ct string
		raw                     []byte
	}{
		{"create", "POST", "/api/studio/factories", "application/json", encode(sample)},
		{"save", "PUT", "/api/studio/factories/" + f.ID, "application/json", encode(updated)},
		{"publish", "POST", "/api/studio/releases/" + f.ID, "application/json", encode(StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 0})},
		{"visit-save", "PUT", "/api/studio/visit-config/" + f.ID, "application/json", encode(StudioVisitConfig{})},
		{"visit-publish", "POST", "/api/studio/visit-config/" + f.ID + "/publish", "application/json", encode(map[string]any{"ApproveAssets": true})},
		{"visit-disable", "POST", "/api/studio/visit-config/" + f.ID + "/disable", "application/json", []byte("{}")},
		{"onboard", "POST", "/api/studio/onboarding", "application/json", encode(map[string]string{"RequestID": "0123456789abcdef0123456789abcdef", "Mode": "blank", "Name": "late"})},
		{"asset", "POST", "/api/studio/assets?kind=texture&name=fixture.png", "image/png", picture.Bytes()},
		{"template", "POST", "/api/studio/templates", "application/json", encode(StudioTemplate{Name: "late-template", Category: "fixture", WidthMeters: 1, DepthMeters: 1, Tile: StudioTile{Kind: "equipment", Model: "builtin:agv", Color: "#123456", W: 1, D: 1}})},
		{"portable", "POST", "/api/studio/portable/import", "application/zip", portableBlankPack(t)},
		{"AI-config", "POST", "/api/studio/ai/config", "application/json", encode(map[string]string{"baseURL": "http://127.0.0.1:19245/v1", "apiKey": "fixture-test", "model": "fixture"})},
		{"AI-test", "POST", "/api/studio/ai/test", "application/json", []byte("{}")},
		{"AI-apply", "POST", "/api/studio/scene-ai/" + f.ID + "/apply", "application/json", encode(map[string]any{"planID": "fixture", "revision": 1, "previewHash": "fixture"})},
	}
	type pending struct {
		label     string
		body      *studioPendingBusinessBody
		completed chan int
	}
	tasks := []pending{}
	defer func() {
		for _, v := range tasks {
			select {
			case <-v.body.released:
			default:
				close(v.body.released)
			}
		}
	}()
	for _, v := range cases {
		body := &studioPendingBusinessBody{data: bytes.NewReader(v.raw), entered: make(chan struct{}), released: make(chan struct{})}
		done := make(chan int, 1)
		tasks = append(tasks, pending{v.label, body, done})
		r := httptest.NewRequest(v.method, "http://127.0.0.1:8080"+v.path, body)
		r.ContentLength = int64(len(v.raw))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", v.ct)
		r.Header.Set("Cookie", cookie)
		if v.label == "portable" {
			r.Header.Set("X-Studio-Import-Request-ID", "9876543210abcdef9876543210abcdef")
			r.Header.Set("X-Studio-Package-SHA256", portableSHA(v.raw))
		}
		go func() { w := httptest.NewRecorder(); s.route(w, r); done <- w.Code }()
		select {
		case <-body.entered:
		case code := <-done:
			t.Fatalf("%s rejected before normal body read: %d", v.label, code)
		case <-time.After(2 * time.Second):
			t.Fatalf("%s did not read normal form", v.label)
		}
	}
	// Revocation is an ordinary administrator API call; it must finish while no
	// pending body holds writer/auth locks.
	revoked := make(chan int, 1)
	go func() {
		w := call("POST", "/api/studio/account/users", "fixture-recovery", "", map[string]any{"Action": "enable", "Username": "worker-one", "Enabled": false})
		revoked <- w.Code
	}()
	select {
	case code := <-revoked:
		if code != 200 {
			t.Fatal("disable", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("disable blocked by ordinary pending forms")
	}
	for _, v := range tasks {
		close(v.body.released)
	}
	for _, v := range tasks {
		select {
		case code := <-v.completed:
			if code != 403 {
				t.Errorf("%s after disable: %d", v.label, code)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("%s timeout", v.label)
		}
	}
	if w = call("GET", "/api/studio/factories", "", cookie, nil); w.Code != 403 {
		t.Fatal("revoked new request", w.Code)
	}
	var n, rev int
	var name string
	db.QueryRow("SELECT count(*) FROM studio_factories").Scan(&n)
	db.QueryRow("SELECT name,revision FROM studio_factories WHERE id=?", f.ID).Scan(&name, &rev)
	if n != 1 || name != "before" || rev != 1 {
		t.Fatal("partial write", n, name, rev)
	}
	for _, table := range []string{"studio_releases", "studio_visits", "studio_assets", "studio_templates"} {
		if e = db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
	s.ai.mu.Lock()
	defer s.ai.mu.Unlock()
	if s.ai.cfg.BaseURL != "" || s.ai.providerBusy || len(s.ai.scenePlans) != 0 {
		t.Fatal("revoked AI mutated")
	}
}

func TestStudioAccountsNoNameBasedPrivileges(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "fixture-recovery-1")
	t.Setenv("TWIN_VIEW_TOKEN", "fixture-viewer-1")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "identity.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	call := func(method, path, token, cookie string, data any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(data)
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, bytes.NewReader(raw))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("X-Twin-Token", token)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		return w
	}
	user := map[string]any{"Action": "create", "Username": "matt", "Name": "fixture-maintainer", "Password": "fixture-not-a-default-secret"}
	if w := call("POST", "/api/studio/account/users", "fixture-recovery-1", "", user); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	w := call("POST", "/api/studio/account/login", "", "", map[string]string{"Username": "matt", "Password": "fixture-not-a-default-secret"})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	c := w.Result().Cookies()[0]
	cookie := c.Name + "=" + c.Value
	// A named maintainer can edit normally, but the username cannot grant recovery authority.
	if w = call("GET", "/api/studio/factories", "", cookie, nil); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w = call("GET", "/api/studio/account/users", "", cookie, nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w = call("POST", "/api/studio/account/users", "", cookie, map[string]any{"Action": "enable", "Username": "matt", "Enabled": false}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = call("GET", "/api/studio/account/session", "", cookie, nil)
	var ses map[string]any
	if e = json.Unmarshal(w.Body.Bytes(), &ses); e != nil || ses["Recovery"] != false || ses["Super"] == true {
		t.Fatal(w.Code, ses, e)
	}
	// Identity retention: even the recovery administrator disables, never deletes/reuses this account.
	if w = call("POST", "/api/studio/account/users", "fixture-recovery-1", "", map[string]any{"Action": "delete", "Username": "matt"}); w.Code != 400 {
		t.Fatal(w.Code)
	}
	var n int
	if e = db.QueryRow("SELECT count(*) FROM studio_accounts WHERE username='matt'").Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}
