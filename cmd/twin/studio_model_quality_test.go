package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func qa081BadGLB() []byte {
	raw := []byte("{\"asset\":{\"version\":\"2.0\"},\"scenes\":[{\"nodes\":[0]}],\"nodes\":[{\"mesh\":999}],\"meshes\":[],\"scene\":0}")
	for len(raw)%4 != 0 {
		raw = append(raw, ' ')
	}
	b := make([]byte, 20+len(raw))
	copy(b[:4], []byte("glTF"))
	binary.LittleEndian.PutUint32(b[4:], 2)
	binary.LittleEndian.PutUint32(b[8:], uint32(len(b)))
	binary.LittleEndian.PutUint32(b[12:], uint32(len(raw)))
	copy(b[16:20], []byte("JSON"))
	copy(b[20:], raw)
	return b
}

func TestStudioLegacyBadModelPublicationAndReview(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "admin-fixture-only")
	t.Setenv("TWIN_VIEW_TOKEN", "view-fixture-only")
	t.Setenv("RENDER", "")
	db := schemaTestDB(t)
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	s := &Server{db: db, root: filepath.Join("..", "..")}
	const now = "2026-12-26T12:00:00Z"
	bad := qa081BadGLB()
	schemaExec(t, db, "INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "bad", "历史无效模型", "model", "model/gltf-binary", bad, len(bad), now)
	f := StudioFactory{ID: "old", Name: "Private old", CellSize: 10, GroundColor: "#aabbcc", Revision: 1, Workshops: []StudioTile{{ID: "legacy", Name: "old station", Kind: "equipment", X: 0, Z: 0, W: 1, D: 1, Color: "#aabbcc", Model: "bad"}}}
	raw, _ := json.Marshal(f)
	schemaExec(t, db, "INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, 1, string(raw), now)
	schemaExec(t, db, "INSERT INTO studio_releases VALUES(?,?,?,?,?,?)", f.ID, 1, 1, string(raw), now, "historical")
	schemaExec(t, db, "INSERT INTO studio_release_heads VALUES(?,?,?,?)", f.ID, 1, 1, now)
	c := StudioVisitConfig{Revision: 1, ReleaseVersion: 1, ReleaseGeneration: 1, Title: "Approved old guide", Stops: []StudioVisitStop{{ID: "legacy", Name: "old exhibit", Purpose: "Text remains available"}}, Route: []string{"legacy"}}
	vr, _ := json.Marshal(c)
	schemaExec(t, db, "INSERT INTO studio_visits VALUES(?,?,?,?,?,?,?,?)", f.ID, 1, string(vr), string(vr), 1, 1, 1, 1)
	req := func(m, p, token string, data any, status int) *httptest.ResponseRecorder {
		t.Helper()
		var raw []byte
		if data != nil {
			raw, _ = json.Marshal(data)
		}
		r := httptest.NewRequest(m, p, bytes.NewReader(raw))
		if data != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			r.Header.Set("X-Twin-Token", token)
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		if w.Code != status {
			t.Fatalf("%s %s got %d expected %d: %s", m, p, w.Code, status, w.Body.String())
		}
		return w
	}
	adm := "admin-fixture-only"
	viewer := "view-fixture-only"
	runtime := "/api/studio/runtime/old"
	visit := "/api/studio/visit/old"
	release := "/api/studio/releases/old"
	cfg := "/api/studio/visit-config/old"
	req("GET", runtime, viewer, nil, 200)
	req("GET", visit, "", nil, 200)
	req("GET", runtime+"/asset/bad?version=1", viewer, nil, 422)
	req("GET", visit+"/assets/bad", "", nil, 422)
	req("GET", "/api/studio/assets/bad", adm, nil, 422)
	assert := func(v bool, msg string) {
		t.Helper()
		if !v {
			t.Fatal(msg)
		}
	}
	assert(strings.Contains(req("POST", release, adm, StudioReleaseRequest{Action: "publish", ExpectedRevision: 1, ExpectedGeneration: 1}, 409).Body.String(), "visit_confirmation_required"), "missing explicit-confirmation error")
	req("POST", release, adm, StudioReleaseRequest{Action: "publish", ExpectedRevision: 1, ExpectedGeneration: 1, ConfirmVisitInvalidation: true}, 422)
	req("POST", release, adm, StudioReleaseRequest{Action: "rollback", Version: 1, ExpectedGeneration: 1, ConfirmVisitInvalidation: true}, 422)
	req("POST", cfg+"/preview", adm, c, 422)
	req("POST", cfg+"/publish", adm, map[string]any{"Revision": 1, "ReleaseVersion": 1, "ReleaseGeneration": 1, "ApproveAssets": true}, 422)
	req("GET", visit, "", nil, 200)
	var saved []byte
	var relDoc string
	if e := db.QueryRow("SELECT body FROM studio_assets WHERE id='bad'").Scan(&saved); e != nil {
		t.Fatal(e)
	}
	assert(bytes.Equal(saved, bad), "legacy asset mutated")
	if e := db.QueryRow("SELECT document FROM studio_releases WHERE factory_id='old' AND version=1").Scan(&relDoc); e != nil {
		t.Fatal(e)
	}
	assert(relDoc == string(raw), "legacy release mutated")
	// Replace only in a new draft: approved old publication is never silently
	// updated or resurrected, and review precisely detects the changes.
	f.Revision = 2
	f.GroundColor = "#334455"
	f.Workshops[0].Model = "builtin:agv"
	f.Workshops[0].X = 2
	f.Workshops = append(f.Workshops, StudioTile{ID: "new", Name: "new object", Kind: "equipment", X: 4, Z: 0, W: 1, D: 1, Color: "#889999", Model: "builtin:agv"})
	newer, _ := json.Marshal(f)
	schemaExec(t, db, "UPDATE studio_factories SET revision=2,document=? WHERE id='old'", string(newer))
	req("POST", release, adm, StudioReleaseRequest{Action: "publish", ExpectedRevision: 2, ExpectedGeneration: 1, ConfirmVisitInvalidation: true}, 200)
	req("GET", visit, "", nil, 404)
	var state studioVisitAdminResponse
	if e := json.Unmarshal(req("GET", cfg, adm, nil, 200).Body.Bytes(), &state); e != nil {
		t.Fatal(e)
	}
	assert(state.Review.Required && state.Review.Available && state.Review.GroundChanged && len(state.Review.Added) == 1 && len(state.Review.Changed) == 1, "review diff missed geometry/model/new/ground")
	assert(state.Review.Added[0].ID == "new" && state.Review.Changed[0].ID == "legacy" && len(state.Review.Changed[0].Changes) >= 2, "unexpected review differences")
	assert(len(state.Config.Stops) == 1 && state.Config.Stops[0].ID == "legacy" && !state.Published.Enabled, "review silently changed approval")
	req("POST", release, adm, StudioReleaseRequest{Action: "rollback", Version: 1, ExpectedGeneration: 2}, 422)
	req("GET", visit, "", nil, 404)
	var h StudioHead
	h, _ = studioReadHead(db, "old")
	assert(h.ActiveVersion == 2 && h.Generation == 2, "failed rollback changed active head")
}
