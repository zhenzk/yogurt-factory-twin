package main

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestBackupRestoreFresh(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.db")
	backup := filepath.Join(dir, "backup.db")
	restored := filepath.Join(dir, "restored.db")
	db, e := sql.Open("sqlite", src)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec("PRAGMA journal_mode=WAL;CREATE TABLE studio_factories(id TEXT);INSERT INTO studio_factories VALUES('a')"); e != nil {
		t.Fatal(e)
	}
	r, e := copySnapshot(src, backup)
	if e != nil || r.Integrity != "ok" || r.Counts["studio_factories"] != 1 {
		t.Fatal(r, e)
	}
	if _, e = db.Exec("INSERT INTO studio_factories VALUES('b')"); e != nil {
		t.Fatal(e)
	}
	r, e = copySnapshot(backup, restored)
	if e != nil || r.Counts["studio_factories"] != 1 {
		t.Fatal(r, e)
	}
	if _, e = copySnapshot(src, restored); e == nil {
		t.Fatal("overwrite must fail")
	}
}

func TestBackupRestorePortableReceipts(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.db")
	backup := filepath.Join(dir, "backup.db")
	restored := filepath.Join(dir, "restored.db")
	db, e := sql.Open("sqlite", src)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec("PRAGMA journal_mode=WAL;CREATE TABLE studio_schema(id INTEGER PRIMARY KEY,version INTEGER NOT NULL);INSERT INTO studio_schema VALUES(1,3);CREATE TABLE studio_visits(factory_id TEXT PRIMARY KEY);CREATE TABLE studio_portable_imports(request_id TEXT PRIMARY KEY,digest TEXT NOT NULL,factory_id TEXT NOT NULL);INSERT INTO studio_portable_imports VALUES('receipt-1','hash-1','f-1')"); e != nil {
		t.Fatal(e)
	}
	r, e := copySnapshot(src, backup)
	if e != nil || r.StudioSchemaVersion != 3 || r.Counts["studio_portable_imports"] != 1 {
		t.Fatal(r, e)
	}
	if _, e = db.Exec("INSERT INTO studio_portable_imports VALUES('receipt-2','hash-2','f-2')"); e != nil {
		t.Fatal(e)
	}
	r, e = copySnapshot(backup, restored)
	if e != nil || r.StudioSchemaVersion != 3 || r.Counts["studio_portable_imports"] != 1 {
		t.Fatal(r, e)
	}
	restoredDB, _, e := fileDB(restored)
	if e != nil {
		t.Fatal(e)
	}
	defer restoredDB.Close()
	var digest, factory string
	if e = restoredDB.QueryRow("SELECT digest,factory_id FROM studio_portable_imports WHERE request_id='receipt-1'").Scan(&digest, &factory); e != nil || digest != "hash-1" || factory != "f-1" {
		t.Fatal(digest, factory, e)
	}
}

func TestVerifySchema3MissingPortableReceipts(t *testing.T) {
	src := filepath.Join(t.TempDir(), "missing.db")
	db, e := sql.Open("sqlite", src)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("CREATE TABLE studio_schema(id INTEGER PRIMARY KEY,version INTEGER NOT NULL);INSERT INTO studio_schema VALUES(1,3);CREATE TABLE studio_visits(factory_id TEXT PRIMARY KEY)"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	if _, e = verify(src); e == nil {
		t.Fatal("schema3 backup without durable receipts passed verification")
	}
}

func TestBackupRestoreAIReceipts(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source.db")
	snap := filepath.Join(dir, "snapshot.db")
	restored := filepath.Join(dir, "restored.db")
	db, e := sql.Open("sqlite", src)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec("PRAGMA journal_mode=WAL;CREATE TABLE studio_schema(id INTEGER PRIMARY KEY,version INTEGER NOT NULL);INSERT INTO studio_schema VALUES(1,4);CREATE TABLE studio_visits(factory_id TEXT PRIMARY KEY);CREATE TABLE studio_portable_imports(request_id TEXT PRIMARY KEY,digest TEXT NOT NULL,factory_id TEXT NOT NULL);CREATE TABLE studio_scene_ai_receipts(plan_id TEXT PRIMARY KEY,factory_id TEXT NOT NULL,base_revision INTEGER NOT NULL,applied_revision INTEGER NOT NULL,state TEXT NOT NULL,expires_at INTEGER NOT NULL,preview_hash TEXT NOT NULL,result_hash TEXT NOT NULL);INSERT INTO studio_scene_ai_receipts VALUES('plan','factory',7,8,'applied',9999999999,'preview-sha','result-sha')"); e != nil {
		t.Fatal(e)
	}
	r, e := copySnapshot(src, snap)
	if e != nil || r.StudioSchemaVersion != 4 || r.Counts["studio_scene_ai_receipts"] != 1 {
		t.Fatal(r, e)
	}
	if _, e = db.Exec("UPDATE studio_scene_ai_receipts SET state='undone',result_hash='undo-sha' WHERE plan_id='plan'"); e != nil {
		t.Fatal(e)
	}
	r, e = copySnapshot(snap, restored)
	if e != nil || r.StudioSchemaVersion != 4 || r.Counts["studio_scene_ai_receipts"] != 1 {
		t.Fatal(r, e)
	}
	rb, _, e := fileDB(restored)
	if e != nil {
		t.Fatal(e)
	}
	defer rb.Close()
	var id, state, preview, result string
	var base, applied int
	var expires int64
	if e = rb.QueryRow("SELECT factory_id,base_revision,applied_revision,state,expires_at,preview_hash,result_hash FROM studio_scene_ai_receipts WHERE plan_id='plan'").Scan(&id, &base, &applied, &state, &expires, &preview, &result); e != nil || id != "factory" || base != 7 || applied != 8 || state != "applied" || expires != 9999999999 || preview != "preview-sha" || result != "result-sha" {
		t.Fatal(id, base, applied, state, expires, preview, result, e)
	}
}
func TestVerifySchema4MissingAIReceipts(t *testing.T) {
	src := filepath.Join(t.TempDir(), "missing.db")
	db, e := sql.Open("sqlite", src)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("CREATE TABLE studio_schema(id INTEGER PRIMARY KEY,version INTEGER NOT NULL);INSERT INTO studio_schema VALUES(1,4);CREATE TABLE studio_visits(factory_id TEXT PRIMARY KEY);CREATE TABLE studio_portable_imports(request_id TEXT PRIMARY KEY,digest TEXT NOT NULL,factory_id TEXT NOT NULL)"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	if _, e = verify(src); e == nil {
		t.Fatal("schema4 backup without AI receipts passed")
	}
}

func TestVerifySchema5ArchiveAccounts(t *testing.T) {
	src := filepath.Join(t.TempDir(), "source.db")
	db, e := sql.Open("sqlite", src)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("CREATE TABLE studio_schema(id INTEGER PRIMARY KEY,version INTEGER NOT NULL);INSERT INTO studio_schema VALUES(1,5);CREATE TABLE studio_visits(factory_id TEXT PRIMARY KEY);CREATE TABLE studio_portable_imports(request_id TEXT PRIMARY KEY);CREATE TABLE studio_scene_ai_receipts(plan_id TEXT PRIMARY KEY);CREATE TABLE studio_release_archives(archive_id TEXT PRIMARY KEY);CREATE TABLE studio_accounts(username TEXT PRIMARY KEY,password_hash TEXT);INSERT INTO studio_accounts VALUES('synthetic','not-a-report-field');CREATE TABLE studio_creation(factory_id TEXT,object_id TEXT)"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	report, e := verify(src)
	if e != nil || report.StudioSchemaVersion != 5 || report.Counts["studio_accounts"] != 1 || report.Counts["studio_release_archives"] != 0 || report.Counts["studio_creation"] != 0 {
		t.Fatal(report, e)
	}
	db, e = sql.Open("sqlite", src)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("DROP TABLE studio_creation"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	if _, e = verify(src); e == nil {
		t.Fatal("missing schema5 table passed verification")
	}
}
