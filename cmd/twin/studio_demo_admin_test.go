package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestStudioDemoAdminSeedLoginAndManage(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	t.Setenv("TWIN_STUDIO_MODE", "demo")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "demo-admin.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, studioDemo: true}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	if e = s.seedStudioDemo(); e != nil {
		t.Fatal(e)
	}
	// Idempotent: second seed (restart) keeps the account usable.
	if e = s.seedStudioDemo(); e != nil {
		t.Fatal(e)
	}
	call := func(method, path, cookie string, data any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(data)
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, bytes.NewReader(raw))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		return w
	}
	w := call("POST", "/api/studio/account/login", "", map[string]string{"Username": "admin", "Password": "admin123"})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	c := w.Result().Cookies()[0]
	cookie := c.Name + "=" + c.Value
	w = call("GET", "/api/studio/account/session", cookie, nil)
	var ses map[string]any
	if e = json.Unmarshal(w.Body.Bytes(), &ses); e != nil || ses["Personal"] != true || ses["CanManageAccounts"] != true {
		t.Fatal(w.Code, ses, e)
	}
	if w = call("GET", "/api/studio/account/users", cookie, nil); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}
