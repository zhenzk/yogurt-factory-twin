package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func schemaTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "schema.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func schemaExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, e := db.Exec(q, args...); e != nil {
		t.Fatal(e)
	}
}
func schemaVersion(t *testing.T, db *sql.DB) int {
	t.Helper()
	version, e := studioSchemaReadVersion(db)
	if e != nil {
		t.Fatal(e)
	}
	return version
}
func schemaTableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	ok, e := studioSchemaHasTable(db, name)
	if e != nil {
		t.Fatal(e)
	}
	return ok
}

func TestStudioSchemaFresh(t *testing.T) {
	db := schemaTestDB(t)
	if e := studioCheckSchemaVersion(db); e != nil {
		t.Fatal(e)
	}
	if schemaTableExists(t, db, "studio_schema") {
		t.Fatal("preflight wrote metadata")
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	if got := schemaVersion(t, db); got != studioSchemaVersion {
		t.Fatalf("schema version=%d", got)
	}
	if e := studioCheckSchemaVersion(db); e != nil {
		t.Fatal(e)
	}
	for _, table := range studioSchemaAllTables {
		if !schemaTableExists(t, db, table.name) {
			t.Fatalf("missing %s", table.name)
		}
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
}

func TestStudioSchemaAdoptsOldDatabase(t *testing.T) {
	db := schemaTestDB(t)
	// Independent 0.6 DDL for the factory and asset tables, then use the
	// unchanged legacy initialization functions for the remaining old tables.
	schemaExec(t, db, "CREATE TABLE studio_factories(id TEXT PRIMARY KEY,name TEXT NOT NULL,revision INTEGER NOT NULL,document TEXT NOT NULL,updated_at TEXT NOT NULL); CREATE TABLE studio_assets(id TEXT PRIMARY KEY,name TEXT NOT NULL,kind TEXT NOT NULL,mime TEXT NOT NULL,body BLOB NOT NULL,size INTEGER NOT NULL,created_at TEXT NOT NULL)")
	s := Server{db: db}
	if e := s.initStudioRelease(); e != nil {
		t.Fatal(e)
	}
	if e := s.initStudioTemplates(); e != nil {
		t.Fatal(e)
	}
	if e := s.initStudioOps(); e != nil {
		t.Fatal(e)
	}
	schemaExec(t, db, "CREATE TABLE legacy_rows(id TEXT PRIMARY KEY, payload TEXT NOT NULL)")
	schemaExec(t, db, "INSERT INTO legacy_rows VALUES('legacy-1','keep me')")
	schemaExec(t, db, "PRAGMA user_version=77")
	// Preserve bytes (including whitespace) exactly rather than serializing
	// historical documents again.
	draft := `{ "ID":"factory-a", "Name":"draft", "Revision":2, "Workshops":[] }`
	published := `{ "ID":"factory-a", "Name":"published", "Revision":1, "Workshops":[] }`
	asset, e := os.ReadFile(filepath.Join("..", "..", "assets", "glb", "agv.glb"))
	if e != nil {
		t.Fatal(e)
	}
	const now = "2026-12-26T00:00:00Z"
	schemaExec(t, db, "INSERT INTO studio_factories VALUES(?,?,?,?,?)", "factory-a", "draft", 2, draft, now)
	schemaExec(t, db, "INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "asset-a", "AGV", "model", "model/gltf-binary", asset, len(asset), now)
	schemaExec(t, db, "INSERT INTO studio_releases VALUES(?,?,?,?,?,?)", "factory-a", 1, 1, published, now, "preserve note")
	schemaExec(t, db, "INSERT INTO studio_release_heads VALUES(?,?,?,?)", "factory-a", 1, 9, now)
	schemaExec(t, db, "INSERT INTO studio_templates VALUES(?,?,?,?)", "custom-a", "custom", "equipment", `{"ID":"custom-a"}`)
	schemaExec(t, db, "INSERT INTO studio_audit(at,action,target,actor,revision,generation) VALUES(?,?,?,?,?,?)", now, "publish", "factory-a", "administrator", 1, 9)
	if e = studioCheckSchemaVersion(db); e != nil {
		t.Fatal(e)
	}
	if schemaTableExists(t, db, "studio_schema") {
		t.Fatal("preflight wrote schema")
	}
	for i := 0; i < 2; i++ {
		if e = studioMigrate(db); e != nil {
			t.Fatal(e)
		}
		if schemaVersion(t, db) != studioSchemaVersion {
			t.Fatal("wrong version")
		}
		var gotDraft, gotPublished, gotLegacy, gotTemplate, gotNote, gotAudit string
		var gotAsset []byte
		var rev, gen, active, userVersion int
		if e = db.QueryRow("SELECT document,revision FROM studio_factories WHERE id='factory-a'").Scan(&gotDraft, &rev); e != nil {
			t.Fatal(e)
		}
		if e = db.QueryRow("SELECT document,note FROM studio_releases WHERE factory_id='factory-a' AND version=1").Scan(&gotPublished, &gotNote); e != nil {
			t.Fatal(e)
		}
		if e = db.QueryRow("SELECT generation,active_version FROM studio_release_heads WHERE factory_id='factory-a'").Scan(&gen, &active); e != nil {
			t.Fatal(e)
		}
		if e = db.QueryRow("SELECT body FROM studio_assets WHERE id='asset-a'").Scan(&gotAsset); e != nil {
			t.Fatal(e)
		}
		if e = db.QueryRow("SELECT payload FROM legacy_rows WHERE id='legacy-1'").Scan(&gotLegacy); e != nil {
			t.Fatal(e)
		}
		if e = db.QueryRow("PRAGMA user_version").Scan(&userVersion); e != nil {
			t.Fatal(e)
		}
		if e = db.QueryRow("SELECT document FROM studio_templates WHERE id='custom-a'").Scan(&gotTemplate); e != nil {
			t.Fatal(e)
		}
		if e = db.QueryRow("SELECT action FROM studio_audit WHERE target='factory-a'").Scan(&gotAudit); e != nil {
			t.Fatal(e)
		}
		if gotDraft != draft || gotPublished != published || !bytes.Equal(gotAsset, asset) || rev != 2 || gen != 9 || active != 1 || gotLegacy != "keep me" || userVersion != 77 || gotNote != "preserve note" || gotTemplate != `{"ID":"custom-a"}` || gotAudit != "publish" {
			t.Fatal("migration modified existing data")
		}
		f, rel, head, e := studioGetActive(db, "factory-a")
		if e != nil || f.Name != "published" || rel.Version != 1 || head.Generation != 9 {
			t.Fatalf("old publication unavailable: %+v %+v %+v %v", f, rel, head, e)
		}
	}
}

func TestStudioSchemaRollbackInvalidTable(t *testing.T) {
	db := schemaTestDB(t)
	schemaExec(t, db, "CREATE TABLE studio_assets(id TEXT PRIMARY KEY, unrelated TEXT)")
	schemaExec(t, db, "INSERT INTO studio_assets VALUES('keep','untouched')")
	if e := studioCheckSchemaVersion(db); e == nil {
		t.Fatal("preflight accepted incompatible unversioned table")
	}
	if e := studioMigrate(db); e == nil {
		t.Fatal("migration accepted incompatible table")
	}
	if schemaTableExists(t, db, "studio_factories") || schemaTableExists(t, db, "studio_schema") || schemaTableExists(t, db, "studio_releases") {
		t.Fatal("partial migration persisted")
	}
	var got string
	if e := db.QueryRow("SELECT unrelated FROM studio_assets WHERE id='keep'").Scan(&got); e != nil || got != "untouched" {
		t.Fatalf("old data changed: %q %v", got, e)
	}
}
func TestStudioSchemaRejectFuture(t *testing.T) {
	db := schemaTestDB(t)
	schemaExec(t, db, studioSchemaMeta.ddl)
	schemaExec(t, db, "INSERT INTO studio_schema VALUES(1,?)", studioSchemaVersion+1)
	e := studioCheckSchemaVersion(db)
	if e == nil || !strings.Contains(e.Error(), "newer") {
		t.Fatalf("expected future schema rejection, got %v", e)
	}
	if e = studioMigrate(db); e == nil {
		t.Fatal("future schema migrated")
	}
	var version int
	if e = db.QueryRow("SELECT version FROM studio_schema").Scan(&version); e != nil || version != studioSchemaVersion+1 {
		t.Fatalf("future metadata changed: %d %v", version, e)
	}
	if schemaTableExists(t, db, "studio_factories") {
		t.Fatal("future schema caused writes")
	}
}
func TestStudioSchemaRejectMalformedAndMissing(t *testing.T) {
	for _, fixture := range []struct{ name, insert string }{
		{"empty", ""},
		{"invalid", "INSERT INTO studio_schema VALUES(1,0)"},
		{"wrong singleton", "INSERT INTO studio_schema VALUES(2,1)"},
		{"multiple", "INSERT INTO studio_schema VALUES(1,1),(2,1)"},
		{"string version", "INSERT INTO studio_schema VALUES(1,'one')"},
		{"versioned missing tables", "INSERT INTO studio_schema VALUES(1,1)"},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			db := schemaTestDB(t)
			schemaExec(t, db, "CREATE TABLE studio_schema(id INTEGER PRIMARY KEY,version INTEGER NOT NULL)")
			if fixture.insert != "" {
				schemaExec(t, db, fixture.insert)
			}
			if e := studioCheckSchemaVersion(db); e == nil {
				t.Fatal("invalid schema accepted")
			}
			if e := studioMigrate(db); e == nil {
				t.Fatal("invalid schema migrated")
			}
			if schemaTableExists(t, db, "studio_factories") {
				t.Fatal("invalid schema caused writes")
			}
		})
	}
}

func TestStudioSchemaVisitMigrationV1(t *testing.T) {
	db := schemaTestDB(t)
	for _, table := range studioSchemaTables {
		schemaExec(t, db, table.ddl)
	}
	schemaExec(t, db, studioSchemaMeta.ddl)
	schemaExec(t, db, "INSERT INTO studio_schema VALUES(1,1)")
	schemaExec(t, db, "INSERT INTO studio_factories VALUES('f-v1','factory',7,'{}','2026-12-26')")
	if e := studioCheckSchemaVersion(db); e != nil {
		t.Fatal(e)
	}
	if schemaTableExists(t, db, "studio_visits") {
		t.Fatal("v1 preflight changed database")
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != studioSchemaVersion || !schemaTableExists(t, db, "studio_visits") {
		t.Fatal("v2 migration missing")
	}
	var rev int
	if e := db.QueryRow("SELECT revision FROM studio_factories WHERE id='f-v1'").Scan(&rev); e != nil || rev != 7 {
		t.Fatalf("factory changed: %v %d", e, rev)
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
}

func TestStudioSchemaVisitRejectUnexpectedRowsV1(t *testing.T) {
	db := schemaTestDB(t)
	for _, table := range studioSchemaTables {
		schemaExec(t, db, table.ddl)
	}
	schemaExec(t, db, studioSchemaMeta.ddl)
	schemaExec(t, db, "INSERT INTO studio_schema VALUES(1,1)")
	schemaExec(t, db, studioSchemaVisitTable.ddl)
	schemaExec(t, db, "INSERT INTO studio_visits VALUES('unknown',1,'{}','{}',1,1,1,1)")
	if e := studioCheckSchemaVersion(db); e == nil {
		t.Fatal("unexpected pre-v2 guest approval accepted")
	}
	if e := studioMigrate(db); e == nil {
		t.Fatal("unexpected pre-v2 guest approval migrated")
	}
	if schemaVersion(t, db) != 1 {
		t.Fatal("unexpected guest table changed schema version")
	}
}

func schemaV2Fixture(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, table := range studioSchemaTables {
		schemaExec(t, db, table.ddl)
	}
	schemaExec(t, db, studioSchemaVisitTable.ddl)
	schemaExec(t, db, studioSchemaMeta.ddl)
	schemaExec(t, db, "INSERT INTO studio_schema VALUES(1,2)")
}

func TestStudioSchemaPortableMigrationV2(t *testing.T) {
	db := schemaTestDB(t)
	schemaV2Fixture(t, db)
	const draft = `{ "Name":"old draft" }`
	const publication = `{ "Name":"old approved release" }`
	const guest = `{ "Title":"old approved guest" }`
	schemaExec(t, db, "INSERT INTO studio_factories VALUES('old-factory','old draft',7,?,'2026-12-26')", draft)
	schemaExec(t, db, "INSERT INTO studio_releases VALUES('old-factory',1,5,?,'2026-12-26','keep')", publication)
	schemaExec(t, db, "INSERT INTO studio_release_heads VALUES('old-factory',1,4,'2026-12-26')")
	schemaExec(t, db, "INSERT INTO studio_visits VALUES('old-factory',2,?,?,1,1,4,2)", guest, guest)
	if err := studioCheckSchemaVersion(db); err != nil {
		t.Fatal(err)
	}
	if schemaTableExists(t, db, "studio_portable_imports") || schemaVersion(t, db) != 2 {
		t.Fatal("preflight modified schema")
	}
	if err := studioMigrate(db); err != nil {
		t.Fatal(err)
	}
	if schemaVersion(t, db) != studioSchemaVersion || !schemaTableExists(t, db, "studio_portable_imports") {
		t.Fatal("schema3 missing")
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM studio_portable_imports").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	schemaExec(t, db, "INSERT INTO studio_portable_imports VALUES('request-1','digest-1','old-factory')")
	if err := studioMigrate(db); err != nil {
		t.Fatal(err)
	}
	var gotDraft, gotRelease, gotGuest, gotFactory, gotDigest string
	var enabled, generation int
	if err := db.QueryRow("SELECT document FROM studio_factories WHERE id='old-factory'").Scan(&gotDraft); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT document FROM studio_releases WHERE factory_id='old-factory'").Scan(&gotRelease); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT published_document,enabled,release_generation FROM studio_visits WHERE factory_id='old-factory'").Scan(&gotGuest, &enabled, &generation); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT digest,factory_id FROM studio_portable_imports WHERE request_id='request-1'").Scan(&gotDigest, &gotFactory); err != nil {
		t.Fatal(err)
	}
	if gotDraft != draft || gotRelease != publication || gotGuest != guest || enabled != 1 || generation != 4 || gotDigest != "digest-1" || gotFactory != "old-factory" {
		t.Fatal("migration changed historical row or new receipt")
	}
	if _, err := db.Exec("INSERT INTO studio_portable_imports VALUES('request-1','other','other')"); err == nil {
		t.Fatal("duplicate durable receipt allowed")
	}
}

func TestStudioSchemaPortableRejectIncompatibleV2(t *testing.T) {
	for _, name := range []string{"nonempty prior receipts", "bad columns", "v3 missing receipts"} {
		t.Run(name, func(t *testing.T) {
			db := schemaTestDB(t)
			schemaV2Fixture(t, db)
			switch name {
			case "nonempty prior receipts":
				schemaExec(t, db, studioSchemaPortableImports.ddl)
				schemaExec(t, db, "INSERT INTO studio_portable_imports VALUES('old','unexpected','factory')")
			case "bad columns":
				schemaExec(t, db, "CREATE TABLE studio_portable_imports(request_id TEXT PRIMARY KEY,digest TEXT)")
			case "v3 missing receipts":
				schemaExec(t, db, "UPDATE studio_schema SET version=3 WHERE id=1")
			}
			before := schemaVersion(t, db)
			if err := studioCheckSchemaVersion(db); err == nil {
				t.Fatal("incompatible receipt schema passed preflight")
			}
			if err := studioMigrate(db); err == nil {
				t.Fatal("incompatible receipt schema migrated")
			}
			if schemaVersion(t, db) != before {
				t.Fatal("partial migration changed version")
			}
		})
	}
}

func TestStudioSchemaAIReceiptMigrationV3(t *testing.T) {
	db := schemaTestDB(t)
	schemaV2Fixture(t, db)
	schemaExec(t, db, studioSchemaPortableImports.ddl)
	schemaExec(t, db, "UPDATE studio_schema SET version=3 WHERE id=1")
	schemaExec(t, db, "INSERT INTO studio_factories VALUES('f','old factory',2,'old draft exact bytes','date')")
	schemaExec(t, db, "INSERT INTO studio_releases VALUES('f',1,1,'old published exact bytes','date','note')")
	schemaExec(t, db, "INSERT INTO studio_release_heads VALUES('f',1,2,'date')")
	schemaExec(t, db, "INSERT INTO studio_visits VALUES('f',1,'old visitor draft','old visitor publication',1,1,2,1)")
	schemaExec(t, db, "INSERT INTO studio_portable_imports VALUES('old-request','old-package-hash','f')")
	schemaExec(t, db, "INSERT INTO studio_assets VALUES('old-asset','asset','model','model/gltf-binary',X'010203',3,'date')")
	if err := studioCheckSchemaVersion(db); err != nil {
		t.Fatal(err)
	}
	if schemaVersion(t, db) != 3 || schemaTableExists(t, db, "studio_scene_ai_receipts") {
		t.Fatal("preflight wrote new schema")
	}
	if err := studioMigrate(db); err != nil {
		t.Fatal(err)
	}
	if schemaVersion(t, db) != studioSchemaVersion || !schemaTableExists(t, db, "studio_scene_ai_receipts") {
		t.Fatal("schema4 not created")
	}
	checks := map[string]string{
		"SELECT document FROM studio_factories WHERE id='f'":                        "old draft exact bytes",
		"SELECT document FROM studio_releases WHERE factory_id='f'":                 "old published exact bytes",
		"SELECT published_document FROM studio_visits WHERE factory_id='f'":         "old visitor publication",
		"SELECT digest FROM studio_portable_imports WHERE request_id='old-request'": "old-package-hash",
		"SELECT hex(body) FROM studio_assets WHERE id='old-asset'":                  "010203",
	}
	for q, want := range checks {
		var got string
		if err := db.QueryRow(q).Scan(&got); err != nil || got != want {
			t.Fatal(q, got, err)
		}
	}
	if err := studioMigrate(db); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM studio_scene_ai_receipts").Scan(&n); err != nil || n != 0 {
		t.Fatal("unexpected AI metadata", n, err)
	}
}
func TestStudioSchemaAIReceiptRejectInvalidV3(t *testing.T) {
	for _, kind := range []string{"prior nonempty", "incompatible table", "required missing"} {
		t.Run(kind, func(t *testing.T) {
			db := schemaTestDB(t)
			schemaV2Fixture(t, db)
			schemaExec(t, db, studioSchemaPortableImports.ddl)
			schemaExec(t, db, "UPDATE studio_schema SET version=3 WHERE id=1")
			switch kind {
			case "prior nonempty":
				schemaExec(t, db, studioSchemaAIReceipts.ddl)
				schemaExec(t, db, "INSERT INTO studio_scene_ai_receipts VALUES('old','f',1,2,'applied',9999999999,'p','r')")
			case "incompatible table":
				schemaExec(t, db, "CREATE TABLE studio_scene_ai_receipts(plan_id TEXT PRIMARY KEY, unrelated TEXT)")
			case "required missing":
				schemaExec(t, db, "UPDATE studio_schema SET version=4 WHERE id=1")
			}
			before := schemaVersion(t, db)
			if err := studioCheckSchemaVersion(db); err == nil {
				t.Fatal("invalid receipt schema passed read-only preflight")
			}
			if err := studioMigrate(db); err == nil {
				t.Fatal("invalid receipt schema migrated")
			}
			if schemaVersion(t, db) != before {
				t.Fatal("version changed on rejection")
			}
		})
	}
}

func schemaV4Fixture(t *testing.T, db *sql.DB) {
	t.Helper()
	schemaV2Fixture(t, db)
	schemaExec(t, db, studioSchemaPortableImports.ddl)
	schemaExec(t, db, studioSchemaAIReceipts.ddl)
	schemaExec(t, db, "UPDATE studio_schema SET version=4 WHERE id=1")
}
func TestStudioSchemaArchiveAccountsMigrationV4(t *testing.T) {
	db := schemaTestDB(t)
	schemaV4Fixture(t, db)
	schemaExec(t, db, "INSERT INTO studio_factories VALUES('f','existing',2,'draft exact','date')")
	schemaExec(t, db, "INSERT INTO studio_releases VALUES('f',1,1,'release exact','date','note')")
	schemaExec(t, db, "INSERT INTO studio_visits VALUES('f',1,'draft visit','approved visit',1,1,1,1)")
	schemaExec(t, db, "INSERT INTO studio_portable_imports VALUES('request','digest','f')")
	schemaExec(t, db, "INSERT INTO studio_scene_ai_receipts VALUES('plan','f',1,2,'applied',9999999999,'preview','result')")
	if e := studioCheckSchemaVersion(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != 4 || schemaTableExists(t, db, "studio_release_archives") || schemaTableExists(t, db, "studio_accounts") || schemaTableExists(t, db, "studio_creation") {
		t.Fatal("preflight changed old schema")
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != studioSchemaVersion {
		t.Fatal("current schema not reached")
	}
	for _, tb := range studioSchemaV5Tables {
		var n int
		if e := db.QueryRow("SELECT count(*) FROM " + tb.name).Scan(&n); e != nil || n != 0 {
			t.Fatal("new table missing or fabricated state", tb.name, n, e)
		}
	}
	for q, want := range map[string]string{"SELECT document FROM studio_factories WHERE id='f'": "draft exact", "SELECT document FROM studio_releases WHERE factory_id='f'": "release exact", "SELECT published_document FROM studio_visits WHERE factory_id='f'": "approved visit", "SELECT digest FROM studio_portable_imports WHERE request_id='request'": "digest", "SELECT result_hash FROM studio_scene_ai_receipts WHERE plan_id='plan'": "result"} {
		var got string
		if e := db.QueryRow(q).Scan(&got); e != nil || got != want {
			t.Fatal(q, got, e)
		}
	}
}
func TestStudioSchemaArchiveAccountsRejectUnexpectedV4(t *testing.T) {
	for _, tb := range studioSchemaV5Tables {
		t.Run(tb.name, func(t *testing.T) {
			db := schemaTestDB(t)
			schemaV4Fixture(t, db)
			schemaExec(t, db, tb.ddl)
			switch tb.name {
			case "studio_release_archives":
				schemaExec(t, db, "INSERT INTO studio_release_archives VALUES('archive','f','[1]',1,'hash',100,'date')")
			case "studio_accounts":
				schemaExec(t, db, "INSERT INTO studio_accounts VALUES('local','fixture','salt','hash',1,'date','date')")
			case "studio_creation":
				schemaExec(t, db, "INSERT INTO studio_creation VALUES('f','obj','creator','date')")
			default:
				t.Fatal("unexpected new schema table", tb.name)
			}
			if e := studioCheckSchemaVersion(db); e == nil {
				t.Fatal("prior-version nonempty metadata accepted")
			}
			if e := studioMigrate(db); e == nil {
				t.Fatal("prior-version nonempty metadata migrated")
			}
			if schemaVersion(t, db) != 4 {
				t.Fatal("partial migration persisted")
			}
		})
	}
}

func TestStudioSchemaV5ToCurrentKeepsDocuments(t *testing.T) {
	db := schemaTestDB(t)
	schemaV4Fixture(t, db)
	for _, table := range studioSchemaV5Tables {
		schemaExec(t, db, table.ddl)
	}
	schemaExec(t, db, "UPDATE studio_schema SET version=5 WHERE id=1")
	schemaExec(t, db, "INSERT INTO studio_factories VALUES('f','existing',2,'draft exact','date')")
	schemaExec(t, db, "INSERT INTO studio_releases VALUES('f',1,1,'release exact','date','note')")
	schemaExec(t, db, "INSERT INTO studio_accounts VALUES('operator','fixture','salt','hash',1,'date','date')")
	schemaExec(t, db, "INSERT INTO studio_creation VALUES('f','obj','creator','date')")
	if e := studioCheckSchemaVersion(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != 5 {
		t.Fatal("preflight mutated historical schema")
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != studioSchemaVersion {
		t.Fatal("current schema not reached")
	}
	for q, want := range map[string]string{"SELECT document FROM studio_factories WHERE id='f'": "draft exact", "SELECT document FROM studio_releases WHERE factory_id='f'": "release exact", "SELECT password_hash FROM studio_accounts WHERE username='operator'": "hash", "SELECT creator FROM studio_creation WHERE factory_id='f'": "creator"} {
		var got string
		if e := db.QueryRow(q).Scan(&got); e != nil || got != want {
			t.Fatal(q, got, e)
		}
	}
}
