package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStudioGLB(t *testing.T) {
	b, e := os.ReadFile(filepath.Join("..", "..", "assets", "glb", "agv.glb"))
	if e != nil {
		t.Fatal(e)
	}
	if e = studioCheckGLB(b); e != nil {
		t.Fatal(e)
	}
	if studioCheckGLB([]byte("glTF")) == nil {
		t.Fatal("accepted truncated GLB")
	}
	b[4] = 1
	if studioCheckGLB(b) == nil {
		t.Fatal("accepted unsupported GLB")
	}
}
func TestStudioLifecycle(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	t.Setenv("TWIN_VIEW_TOKEN", "")
	t.Setenv("RENDER", "")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Server{db: db, root: filepath.Join("..", "..")}
	if e = s.initStudio(); e != nil {
		t.Fatal(e)
	}
	request := func(method, path string, b any, remote string) *httptest.ResponseRecorder {
		var raw []byte
		if b != nil {
			raw, _ = json.Marshal(b)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		s.studioRoute(w, r)
		return w
	}
	f := StudioFactory{Name: "试验工厂", CellSize: 10, GroundColor: "#667788", Workshops: []StudioTile{}}
	w := request("POST", "/api/studio/factories", f, "192.168.1.5:1234")
	if w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request("POST", "/api/studio/factories", f, "127.0.0.1:1234")
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body.String())
	}
	if e = json.Unmarshal(w.Body.Bytes(), &f); e != nil {
		t.Fatal(e)
	}
	f.Workshops = []StudioTile{{ID: "workshop", Name: "车间", X: -3, Z: 2, W: 3, D: 4, Color: "#112233", Devices: []StudioTile{{ID: "device", Name: "设备", X: 0, Z: 0, W: 1, D: 1, Color: "#334455", Model: "builtin:agv"}}}}
	path := "/api/studio/factories/" + f.ID
	w = request("PUT", path, f, "127.0.0.1:1234")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request("PUT", path, f, "127.0.0.1:1234")
	if w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request("GET", path, nil, "127.0.0.1:1234")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var saved StudioFactory
	if e = json.Unmarshal(w.Body.Bytes(), &saved); e != nil {
		t.Fatal(e)
	}
	if saved.Revision != 2 || saved.Workshops[0].X != -3 || len(saved.Workshops[0].Devices) != 1 {
		t.Fatal(saved)
	}
	saved.Workshops = append(saved.Workshops, StudioTile{ID: "overlap", Name: "重叠", X: -2, Z: 2, W: 1, D: 1, Color: "#111111"})
	w = request("PUT", path, saved, "127.0.0.1:1234")
	if w.Code != 400 {
		t.Fatal(w.Code, w.Body.String())
	}
	t.Setenv("TWIN_ADMIN_TOKEN", "test-token")
	w = request("POST", "/api/studio/factories", f, "127.0.0.1:1234")
	if w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
}
