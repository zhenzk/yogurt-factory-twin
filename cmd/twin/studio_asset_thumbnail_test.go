package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func thumbnailPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, width, height))
	im.Set(0, 0, color.RGBA{200, 100, 80, 255})
	var buf bytes.Buffer
	if e := png.Encode(&buf, im); e != nil {
		t.Fatal(e)
	}
	return buf.Bytes()
}

func TestStudioThumbnailAPIPrivatePersistence(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "fixture-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "fixture-view")
	t.Setenv("RENDER", "")
	t.Setenv("TWIN_ACCOUNT_TRUST_HTTPS_PROXY", "")
	dbPath := filepath.Join(t.TempDir(), "private-thumbnail.db")
	open := func() *Server {
		t.Helper()
		db, e := sql.Open("sqlite", dbPath)
		if e != nil {
			t.Fatal(e)
		}
		db.SetMaxOpenConns(1)
		s := &Server{db: db, root: filepath.Join("..", "..")}
		if e = s.initStudio(); e != nil {
			db.Close()
			t.Fatal(e)
		}
		return s
	}
	s := open()
	defer func() { _ = s.db.Close() }()
	call := func(method, path, token, kind string, body []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, bytes.NewReader(body))
		r.RemoteAddr = "127.0.0.1:44444"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		if kind != "" {
			r.Header.Set("Content-Type", kind)
		}
		if token != "" {
			r.Header.Set("X-Twin-Token", token)
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got HTTP %d, want %d (%s)", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	upload := func(kind, name, mime string, body []byte) string {
		t.Helper()
		w := call("POST", "/api/studio/assets?kind="+kind+"&name="+name, "fixture-admin", mime, body, 201)
		var a StudioAsset
		if e := json.Unmarshal(w.Body.Bytes(), &a); e != nil {
			t.Fatal(e)
		}
		return a.ID
	}
	doc, bin := studioTestGLBDoc()
	glb := studioTestGLBFromDoc(doc, bin)
	id := upload("model", "fixture.glb", "model/gltf-binary", glb)
	textureID := upload("texture", "fixture.png", "image/png", thumbnailPNG(t, 2, 2))
	path := "/api/studio/assets/" + id + "/thumbnail"
	imageBody := thumbnailPNG(t, 32, 24)
	call("GET", path, "fixture-admin", "", nil, 404)
	call("GET", path, "fixture-view", "", nil, 403)
	call("GET", path, "", "", nil, 403)
	call("PUT", path, "fixture-view", "image/png", imageBody, 403)
	call("PUT", path, "fixture-admin", "application/octet-stream", imageBody, 415)
	call("PUT", "/api/studio/assets/non-existent/thumbnail", "fixture-admin", "image/png", imageBody, 404)
	call("PUT", "/api/studio/assets/"+textureID+"/thumbnail", "fixture-admin", "image/png", imageBody, 404)
	call("PUT", path, "fixture-admin", "image/jpeg", imageBody, 400)
	call("PUT", path, "fixture-admin", "image/png", []byte("not an image"), 400)
	call("PUT", path, "fixture-admin", "image/png", thumbnailPNG(t, 513, 1), 400)
	call("PUT", path, "fixture-admin", "image/png", bytes.Repeat([]byte{1}, studioThumbnailMax+1), 413)
	marker := []byte("REMOVE_EMBEDDED_TRAILING_FIXTURE")
	w := call("PUT", path, "fixture-admin", "image/png", append(imageBody, marker...), 200)
	var saved struct {
		OK                  bool
		MIME                string
		Size, Width, Height int
	}
	if e := json.Unmarshal(w.Body.Bytes(), &saved); e != nil || !saved.OK || saved.MIME != "image/png" || saved.Width != 32 || saved.Height != 24 || saved.Size <= 0 || saved.Size > studioThumbnailMax {
		t.Fatalf("invalid thumbnail response %+v %v", saved, e)
	}
	w = call("GET", path, "fixture-admin", "", nil, 200)
	if w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Cache-Control") != "private,no-store" || bytes.Contains(w.Body.Bytes(), marker) {
		t.Fatal("incorrect media/privacy response")
	}
	canonical := append([]byte(nil), w.Body.Bytes()...)
	// An ordinary maintenance account uses the same private asset permission.
	call("POST", "/api/studio/account/users", "fixture-admin", "application/json", []byte(`{"Action":"create","Username":"thumb-worker","Name":"Thumbnail worker","Password":"fixture-password-thumb-X1"}`), 200)
	login := call("POST", "/api/studio/account/login", "", "application/json", []byte(`{"Username":"thumb-worker","Password":"fixture-password-thumb-X1"}`), 200)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("expected maintenance session cookie")
	}
	for _, method := range []string{"GET", "PUT"} {
		var payload []byte
		if method == "PUT" {
			payload = imageBody
		}
		r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, bytes.NewReader(payload))
		r.RemoteAddr = "127.0.0.1:44444"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		r.AddCookie(cookies[0])
		if method == "PUT" {
			r.Header.Set("Content-Type", "image/png")
		}
		w := httptest.NewRecorder()
		s.route(w, r)
		if w.Code != 200 {
			t.Fatalf("maintenance thumbnail %s denied: %d %s", method, w.Code, w.Body.String())
		}
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(canonical))
	if e != nil || format != "png" || cfg.Width != 32 || cfg.Height != 24 {
		t.Fatal(cfg, format, e)
	}
	w = call("HEAD", path, "fixture-admin", "", nil, 200)
	if w.Body.Len() != 0 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatal("invalid thumbnail HEAD")
	}
	w = call("GET", "/api/studio/assets", "fixture-admin", "", nil, 200)
	var list struct {
		ThumbnailAssetIDs []string
		Assets            []StudioAsset
	}
	if e = json.Unmarshal(w.Body.Bytes(), &list); e != nil || len(list.ThumbnailAssetIDs) != 1 || list.ThumbnailAssetIDs[0] != id {
		t.Fatal(list.ThumbnailAssetIDs, e)
	}
	if e = s.db.Close(); e != nil {
		t.Fatal(e)
	}
	s = open()
	w = call("GET", path, "fixture-admin", "", nil, 200)
	if !bytes.Equal(w.Body.Bytes(), canonical) {
		t.Fatal("thumbnail not durable after DB reopen")
	}
	// Public demo cannot upload even with its maintenance/recovery access.
	t.Setenv("RENDER", "1")
	call("PUT", path, "fixture-admin", "image/png", imageBody, 403)
	t.Setenv("RENDER", "")
	// Explicit replacement with JPEG persists one row and stores known media.
	im := image.NewRGBA(image.Rect(0, 0, 16, 8))
	var buf bytes.Buffer
	if e = jpeg.Encode(&buf, im, &jpeg.Options{Quality: 80}); e != nil {
		t.Fatal(e)
	}
	call("PUT", path, "fixture-admin", "image/jpeg", buf.Bytes(), 200)
	w = call("GET", path, "fixture-admin", "", nil, 200)
	cfg, format, e = image.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
	if e != nil || format != "jpeg" || cfg.Width != 16 || cfg.Height != 8 {
		t.Fatal(cfg, format, e)
	}
	var n int
	if e = s.db.QueryRow("SELECT count(*) FROM studio_asset_thumbnails WHERE asset_id=?", id).Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	w = call("GET", "/api/studio/assets/"+id, "fixture-admin", "", nil, 200)
	if !bytes.Equal(w.Body.Bytes(), glb) {
		t.Fatal("original GLB modified")
	}
	// There is deliberately no public visitor/asset thumbnail operation.
	call("GET", "/api/studio/visit/fake/asset/"+id+"/thumbnail", "", "", nil, 404)
	schemaExec(t, s.db, "PRAGMA foreign_keys=OFF")
	schemaExec(t, s.db, "DELETE FROM studio_assets WHERE id=?", id)
	if e = s.db.QueryRow("SELECT count(*) FROM studio_asset_thumbnails WHERE asset_id=?", id).Scan(&n); e != nil || n != 0 {
		t.Fatal("cleanup trigger failed", n, e)
	}
	call("GET", path, "fixture-admin", "", nil, 404)
}

func TestStudioThumbnailSchemaV8MigrationPreservesData(t *testing.T) {
	db := schemaTestDB(t)
	schemaV4Fixture(t, db)
	for _, tb := range studioSchemaV5Tables {
		schemaExec(t, db, tb.ddl)
	}
	schemaExec(t, db, "UPDATE studio_schema SET version=8 WHERE id=1")
	schemaExec(t, db, "INSERT INTO studio_factories VALUES('old','factory',2,'old draft exact','date')")
	schemaExec(t, db, "INSERT INTO studio_assets VALUES('old-model','model.glb','model','model/gltf-binary',?,3,'date')", []byte{0, 1, 2})
	if e := studioCheckSchemaVersion(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != 8 || schemaTableExists(t, db, studioSchemaThumbnail.name) {
		t.Fatal("read-only preflight changed old DB")
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != 9 {
		t.Fatal("schema migration did not reach v9")
	}
	var doc string
	var raw []byte
	var n int
	if e := db.QueryRow("SELECT document FROM studio_factories WHERE id='old'").Scan(&doc); e != nil || doc != "old draft exact" {
		t.Fatal(doc, e)
	}
	if e := db.QueryRow("SELECT body FROM studio_assets WHERE id='old-model'").Scan(&raw); e != nil || !bytes.Equal(raw, []byte{0, 1, 2}) {
		t.Fatal(raw, e)
	}
	if e := db.QueryRow("SELECT count(*) FROM studio_asset_thumbnails").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	// Missing cleanup is not a valid current schema.
	schemaExec(t, db, "DROP TRIGGER studio_asset_thumbnail_delete")
	if e := studioCheckSchemaVersion(db); e == nil {
		t.Fatal("missing cleanup trigger not rejected")
	}
}

func TestStudioThumbnailSchemaRejectUnexpectedRowsBeforeV9(t *testing.T) {
	db := schemaTestDB(t)
	schemaV4Fixture(t, db)
	for _, tb := range studioSchemaV5Tables {
		schemaExec(t, db, tb.ddl)
	}
	schemaExec(t, db, "UPDATE studio_schema SET version=8 WHERE id=1")
	schemaExec(t, db, studioSchemaThumbnail.ddl)
	schemaExec(t, db, "INSERT INTO studio_asset_thumbnails VALUES('old-model','image/png',?,1,1,1,'date')", []byte{0})
	if e := studioCheckSchemaVersion(db); e == nil {
		t.Fatal("unexpected prior-version thumbnail accepted")
	}
	if e := studioMigrate(db); e == nil {
		t.Fatal("unexpected prior-version thumbnail migrated")
	}
	if schemaVersion(t, db) != 8 {
		t.Fatal("failed migration changed database")
	}
}
