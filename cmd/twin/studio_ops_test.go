package main

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStudioTemplatesSemanticAssets(t *testing.T) {
	root := filepath.Join("..", "..")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "templates.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: root}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	templates := standardStudioTemplates()
	if len(templates) != 20 {
		t.Fatal(len(templates))
	}
	for _, v := range templates {
		if !s.templateAvailable(v) {
			t.Fatal(v.Name, "asset missing")
		}
		name := v.Tile.Model[len("builtin:"):]
		b, e := os.ReadFile(filepath.Join(root, "assets", "glb", name+".glb"))
		if e != nil {
			t.Fatal(e)
		}
		n := int(binary.LittleEndian.Uint32(b[12:16]))
		var doc struct{ Nodes []struct{ Name string } }
		if e = json.Unmarshal(b[20:20+n], &doc); e != nil {
			t.Fatal(e)
		}
		names := map[string]bool{}
		for _, node := range doc.Nodes {
			names[node.Name] = true
		}
		for _, p := range v.Tile.Points {
			if !names[p.Node] || p.Source != "simulate" {
				t.Fatalf("%s: invalid point node %s", v.Name, p.Node)
			}
		}
	}
}
func TestStudioAuditAtomicAndRole(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "admin")
	t.Setenv("TWIN_VIEW_TOKEN", "view")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "ops.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	req := func(method, path, token string, f any) *httptest.ResponseRecorder {
		body, _ := json.Marshal(f)
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.RemoteAddr = "192.168.1.5:1234"
		r.Header.Set("X-Twin-Token", token)
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		return w
	}
	f := StudioFactory{Name: "审计", CellSize: 1, GroundColor: "#123456"}
	w := req("POST", "/api/studio/factories", "admin", f)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if e = json.Unmarshal(w.Body.Bytes(), &f); e != nil {
		t.Fatal(e)
	}
	w = req("GET", "/api/studio/ops", "view", nil)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = req("GET", "/api/studio/ops", "admin", nil)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var op struct {
		Audit []struct{ Action, Actor string }
	}
	if e = json.Unmarshal(w.Body.Bytes(), &op); e != nil || len(op.Audit) != 1 || op.Audit[0].Actor != "administrator" || op.Audit[0].Action != "create-factory" {
		t.Fatal(op, e)
	}
	if _, e = db.Exec("CREATE TRIGGER audit_fail BEFORE INSERT ON studio_audit BEGIN SELECT RAISE(ABORT,'test audit error'); END"); e != nil {
		t.Fatal(e)
	}
	f.Name = "should not commit"
	w = req("PUT", "/api/studio/factories/"+f.ID, "admin", f)
	if w.Code != 500 {
		t.Fatal(w.Code, w.Body.String())
	}
	var rev int
	var name string
	if e = db.QueryRow("SELECT revision,name FROM studio_factories WHERE id=?", f.ID).Scan(&rev, &name); e != nil || rev != 1 || name != "审计" {
		t.Fatal(rev, name, e)
	}
}
