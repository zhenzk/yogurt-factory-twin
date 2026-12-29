package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Studio's schema version is independent of the legacy twin database schema.
// Version 1 adopts the unversioned Studio 0.6 tables without rewriting any data.
const studioSchemaVersion = 9

type studioSchemaColumn struct {
	name, kind  string
	notNull, pk int
}
type studioSchemaTable struct {
	name, ddl string
	columns   []studioSchemaColumn
}

var studioSchemaTables = []studioSchemaTable{
	{"studio_factories", "CREATE TABLE IF NOT EXISTS studio_factories(id TEXT PRIMARY KEY,name TEXT NOT NULL,revision INTEGER NOT NULL,document TEXT NOT NULL,updated_at TEXT NOT NULL)", []studioSchemaColumn{
		{"id", "TEXT", 0, 1}, {"name", "TEXT", 1, 0}, {"revision", "INTEGER", 1, 0}, {"document", "TEXT", 1, 0}, {"updated_at", "TEXT", 1, 0},
	}},
	{"studio_assets", "CREATE TABLE IF NOT EXISTS studio_assets(id TEXT PRIMARY KEY,name TEXT NOT NULL,kind TEXT NOT NULL,mime TEXT NOT NULL,body BLOB NOT NULL,size INTEGER NOT NULL,created_at TEXT NOT NULL)", []studioSchemaColumn{
		{"id", "TEXT", 0, 1}, {"name", "TEXT", 1, 0}, {"kind", "TEXT", 1, 0}, {"mime", "TEXT", 1, 0}, {"body", "BLOB", 1, 0}, {"size", "INTEGER", 1, 0}, {"created_at", "TEXT", 1, 0},
	}},
	{"studio_releases", "CREATE TABLE IF NOT EXISTS studio_releases(factory_id TEXT NOT NULL,version INTEGER NOT NULL,draft_revision INTEGER NOT NULL,document TEXT NOT NULL,published_at TEXT NOT NULL,note TEXT NOT NULL,PRIMARY KEY(factory_id,version))", []studioSchemaColumn{
		{"factory_id", "TEXT", 1, 1}, {"version", "INTEGER", 1, 2}, {"draft_revision", "INTEGER", 1, 0}, {"document", "TEXT", 1, 0}, {"published_at", "TEXT", 1, 0}, {"note", "TEXT", 1, 0},
	}},
	{"studio_release_heads", "CREATE TABLE IF NOT EXISTS studio_release_heads(factory_id TEXT PRIMARY KEY,active_version INTEGER NOT NULL,generation INTEGER NOT NULL,updated_at TEXT NOT NULL)", []studioSchemaColumn{
		{"factory_id", "TEXT", 0, 1}, {"active_version", "INTEGER", 1, 0}, {"generation", "INTEGER", 1, 0}, {"updated_at", "TEXT", 1, 0},
	}},
	{"studio_templates", "CREATE TABLE IF NOT EXISTS studio_templates(id TEXT PRIMARY KEY,name TEXT NOT NULL,category TEXT NOT NULL,document TEXT NOT NULL)", []studioSchemaColumn{
		{"id", "TEXT", 0, 1}, {"name", "TEXT", 1, 0}, {"category", "TEXT", 1, 0}, {"document", "TEXT", 1, 0},
	}},
	{"studio_audit", "CREATE TABLE IF NOT EXISTS studio_audit(seq INTEGER PRIMARY KEY AUTOINCREMENT,at TEXT NOT NULL,action TEXT NOT NULL,target TEXT NOT NULL,actor TEXT NOT NULL,revision INTEGER NOT NULL,generation INTEGER NOT NULL)", []studioSchemaColumn{
		{"seq", "INTEGER", 0, 1}, {"at", "TEXT", 1, 0}, {"action", "TEXT", 1, 0}, {"target", "TEXT", 1, 0}, {"actor", "TEXT", 1, 0}, {"revision", "INTEGER", 1, 0}, {"generation", "INTEGER", 1, 0},
	}},
}
var studioSchemaVisitTable = studioSchemaTable{"studio_visits", "CREATE TABLE IF NOT EXISTS studio_visits(factory_id TEXT PRIMARY KEY,draft_revision INTEGER NOT NULL,draft_document TEXT NOT NULL,published_document TEXT NOT NULL,enabled INTEGER NOT NULL,release_version INTEGER NOT NULL,release_generation INTEGER NOT NULL,config_revision INTEGER NOT NULL)", []studioSchemaColumn{
	{"factory_id", "TEXT", 0, 1}, {"draft_revision", "INTEGER", 1, 0}, {"draft_document", "TEXT", 1, 0}, {"published_document", "TEXT", 1, 0}, {"enabled", "INTEGER", 1, 0}, {"release_version", "INTEGER", 1, 0}, {"release_generation", "INTEGER", 1, 0}, {"config_revision", "INTEGER", 1, 0},
}}
var studioSchemaPortableImports = studioSchemaTable{"studio_portable_imports", "CREATE TABLE IF NOT EXISTS studio_portable_imports(request_id TEXT PRIMARY KEY,digest TEXT NOT NULL,factory_id TEXT NOT NULL)", []studioSchemaColumn{
	{"request_id", "TEXT", 0, 1}, {"digest", "TEXT", 1, 0}, {"factory_id", "TEXT", 1, 0},
}}
var studioSchemaAIReceipts = studioSchemaTable{"studio_scene_ai_receipts", "CREATE TABLE IF NOT EXISTS studio_scene_ai_receipts(plan_id TEXT PRIMARY KEY,factory_id TEXT NOT NULL,base_revision INTEGER NOT NULL,applied_revision INTEGER NOT NULL,state TEXT NOT NULL,expires_at INTEGER NOT NULL,preview_hash TEXT NOT NULL,result_hash TEXT NOT NULL)", []studioSchemaColumn{
	{"plan_id", "TEXT", 0, 1}, {"factory_id", "TEXT", 1, 0}, {"base_revision", "INTEGER", 1, 0}, {"applied_revision", "INTEGER", 1, 0}, {"state", "TEXT", 1, 0}, {"expires_at", "INTEGER", 1, 0}, {"preview_hash", "TEXT", 1, 0}, {"result_hash", "TEXT", 1, 0},
}}
var studioSchemaReleaseArchives = studioSchemaTable{"studio_release_archives", "CREATE TABLE IF NOT EXISTS studio_release_archives(archive_id TEXT PRIMARY KEY,factory_id TEXT NOT NULL,versions TEXT NOT NULL,max_version INTEGER NOT NULL,sha256 TEXT NOT NULL,bytes INTEGER NOT NULL,created_at TEXT NOT NULL)", []studioSchemaColumn{
	{"archive_id", "TEXT", 0, 1}, {"factory_id", "TEXT", 1, 0}, {"versions", "TEXT", 1, 0}, {"max_version", "INTEGER", 1, 0}, {"sha256", "TEXT", 1, 0}, {"bytes", "INTEGER", 1, 0}, {"created_at", "TEXT", 1, 0},
}}
var studioSchemaV5Tables = append([]studioSchemaTable{studioSchemaReleaseArchives}, studioSchemaAccountTables...)
var studioSchemaThumbnail = studioSchemaTable{"studio_asset_thumbnails", "CREATE TABLE IF NOT EXISTS studio_asset_thumbnails(asset_id TEXT PRIMARY KEY REFERENCES studio_assets(id) ON DELETE CASCADE,mime TEXT NOT NULL,body BLOB NOT NULL,size INTEGER NOT NULL,width INTEGER NOT NULL,height INTEGER NOT NULL,updated_at TEXT NOT NULL)", []studioSchemaColumn{
	{"asset_id", "TEXT", 0, 1}, {"mime", "TEXT", 1, 0}, {"body", "BLOB", 1, 0}, {"size", "INTEGER", 1, 0}, {"width", "INTEGER", 1, 0}, {"height", "INTEGER", 1, 0}, {"updated_at", "TEXT", 1, 0},
}}
var studioSchemaAllTables = append(append(append(append([]studioSchemaTable{}, studioSchemaTables...), studioSchemaVisitTable, studioSchemaPortableImports, studioSchemaAIReceipts), studioSchemaV5Tables...), studioSchemaThumbnail)

// SQLite foreign_keys may be off in older tools/connections; the explicit
// delete trigger also preserves thumbnail ownership when an asset is removed.
const studioThumbnailDeleteTrigger = "CREATE TRIGGER studio_asset_thumbnail_delete AFTER DELETE ON studio_assets BEGIN DELETE FROM studio_asset_thumbnails WHERE asset_id=OLD.id; END"

func studioValidateThumbnailSchema(q studioSchemaQuery, version int) error {
	exists, e := studioSchemaHasTable(q, studioSchemaThumbnail.name)
	if e != nil || !exists {
		return e
	}
	var id, seq int
	var table, from, to, onUpdate, onDelete, match string
	if e = q.QueryRow("PRAGMA foreign_key_list(studio_asset_thumbnails)").Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); e != nil || id != 0 || seq != 0 || table != "studio_assets" || from != "asset_id" || to != "id" || onUpdate != "NO ACTION" || onDelete != "CASCADE" || match != "NONE" {
		return errors.New("incompatible Studio schema: thumbnail ownership differs")
	}
	var trigger, tbl, kind string
	e = q.QueryRow("SELECT sql,tbl_name,type FROM sqlite_master WHERE name='studio_asset_thumbnail_delete'").Scan(&trigger, &tbl, &kind)
	if errors.Is(e, sql.ErrNoRows) && version < 9 {
		return nil // Empty pre-existing exact table may be adopted.
	}
	if e != nil || tbl != "studio_assets" || kind != "trigger" || trigger != studioThumbnailDeleteTrigger {
		return errors.New("incompatible Studio schema: thumbnail cleanup trigger differs")
	}
	return nil
}

func studioSchemaSinceV5(name string) bool {
	for _, t := range studioSchemaV5Tables {
		if t.name == name {
			return true
		}
	}
	return false
}

var studioSchemaMeta = studioSchemaTable{"studio_schema", "CREATE TABLE studio_schema(id INTEGER PRIMARY KEY CHECK(id=1),version INTEGER NOT NULL CHECK(version>=1))", []studioSchemaColumn{
	{"id", "INTEGER", 0, 1}, {"version", "INTEGER", 1, 0},
}}

type studioSchemaQuery interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func studioSchemaHasTable(q studioSchemaQuery, table string) (bool, error) {
	var kind string
	e := q.QueryRow("SELECT type FROM sqlite_master WHERE name=? COLLATE NOCASE", table).Scan(&kind)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if kind != "table" {
		return false, fmt.Errorf("incompatible Studio schema: %s is not a table", table)
	}
	return true, nil
}

// Position/order is checked because older Studio code uses positional INSERTs.
// Exact declared types, nullability and PK order also prevent silently adopting
// incompatible tables. No table name here comes from an HTTP request.
func studioSchemaValidateTable(q studioSchemaQuery, t studioSchemaTable) error {
	rows, e := q.Query("PRAGMA table_info(" + t.name + ")")
	if e != nil {
		return e
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var cid int
		var c studioSchemaColumn
		var def any
		if e = rows.Scan(&cid, &c.name, &c.kind, &c.notNull, &def, &c.pk); e != nil {
			return e
		}
		c.kind = strings.ToUpper(c.kind)
		if i >= len(t.columns) || cid != i || c != t.columns[i] {
			return fmt.Errorf("incompatible Studio schema: table %s column %d differs", t.name, i+1)
		}
		i++
	}
	if e = rows.Err(); e != nil {
		return e
	}
	if i != len(t.columns) {
		return fmt.Errorf("incompatible Studio schema: table %s has missing columns", t.name)
	}
	return nil
}

func studioSchemaReadVersion(q studioSchemaQuery) (int, error) {
	ok, e := studioSchemaHasTable(q, studioSchemaMeta.name)
	if e != nil || !ok {
		return 0, e
	}
	if e = studioSchemaValidateTable(q, studioSchemaMeta); e != nil {
		return 0, e
	}
	rows, e := q.Query("SELECT id,version,typeof(id),typeof(version) FROM studio_schema")
	if e != nil {
		return 0, e
	}
	defer rows.Close()
	if !rows.Next() {
		if e = rows.Err(); e != nil {
			return 0, e
		}
		return 0, errors.New("invalid Studio schema: missing version")
	}
	var id, version int
	var idType, versionType string
	if e = rows.Scan(&id, &version, &idType, &versionType); e != nil {
		return 0, errors.New("invalid Studio schema: invalid version row")
	}
	if id != 1 || version < 1 || idType != "integer" || versionType != "integer" {
		return 0, errors.New("invalid Studio schema: invalid version row")
	}
	if rows.Next() {
		return 0, errors.New("invalid Studio schema: multiple version rows")
	}
	if e = rows.Err(); e != nil {
		return 0, e
	}
	if version > studioSchemaVersion {
		return 0, fmt.Errorf("Studio schema version %d is newer than supported version %d; upgrade Studio, do not downgrade the database", version, studioSchemaVersion)
	}
	return version, nil
}

func studioSchemaCheckTables(q studioSchemaQuery, version int) error {
	for _, t := range studioSchemaAllTables {
		ok, e := studioSchemaHasTable(q, t.name)
		if e != nil {
			return e
		}
		if !ok {
			requires := 1
			switch t.name {
			case studioSchemaVisitTable.name:
				requires = 2
			case studioSchemaAIReceipts.name:
				requires = 4
			case studioSchemaPortableImports.name:
				requires = 3
			case studioSchemaThumbnail.name:
				requires = 9
			}
			if studioSchemaSinceV5(t.name) {
				requires = 5
			}
			if version >= requires {
				return fmt.Errorf("incompatible Studio schema: missing table %s", t.name)
			}
			continue
		}
		if e = studioSchemaValidateTable(q, t); e != nil {
			return e
		}
		// Schema v0/v1 never had guest publications. Refuse a nonempty
		// pre-existing visitor table rather than implicitly enabling rows
		// without the v2 application's explicit approval.
		if version < 2 && t.name == studioSchemaVisitTable.name {
			var n int
			if e = q.QueryRow("SELECT count(*) FROM studio_visits").Scan(&n); e != nil {
				return e
			}
			if n != 0 {
				return errors.New("incompatible Studio schema: unexpected guest publication rows before version 2")
			}
		}
		// Versions before v3 had no portable import receipts. Never adopt
		// receipts from an unknown table as authoritative idempotency history.
		if version < 3 && t.name == studioSchemaPortableImports.name {
			var n int
			if e = q.QueryRow("SELECT count(*) FROM studio_portable_imports").Scan(&n); e != nil {
				return e
			}
			if n != 0 {
				return errors.New("incompatible Studio schema: unexpected portable import receipts before version 3")
			}
		}
		// Old versions never committed durable AI receipts. Do not implicitly adopt unknown history.
		if version < 4 && t.name == studioSchemaAIReceipts.name {
			var n int
			if e = q.QueryRow("SELECT count(*) FROM studio_scene_ai_receipts").Scan(&n); e != nil {
				return e
			}
			if n != 0 {
				return errors.New("incompatible Studio schema: unexpected AI action receipts before version 4")
			}
		}
		// No archive/account history can exist legitimately before v5.
		// Empty exact tables can be safely adopted, but unknown state cannot.
		if version < 5 && studioSchemaSinceV5(t.name) {
			var n int
			if e = q.QueryRow("SELECT count(*) FROM " + t.name).Scan(&n); e != nil {
				return e
			}
			if n != 0 {
				return fmt.Errorf("incompatible Studio schema: unexpected rows in %s before version 5", t.name)
			}
		}
		if version < 9 && t.name == studioSchemaThumbnail.name {
			var n int
			if e = q.QueryRow("SELECT count(*) FROM studio_asset_thumbnails").Scan(&n); e != nil || n != 0 {
				return errors.New("incompatible Studio schema: unexpected asset thumbnails before version 9")
			}
		}
	}
	return studioValidateThumbnailSchema(q, version)
}

// Read-only preflight verifies old required tables before any initialization.
func studioCheckSchemaVersion(db *sql.DB) error {
	version, e := studioSchemaReadVersion(db)
	if e != nil {
		return e
	}
	return studioSchemaCheckTables(db, version)
}

// Migration creates/adopts the 0.6 schema and independently adds guest visit
// configuration for v2, durable import receipts for v3 and minimal AI action receipts for v4. Existing data is untouched.
func studioMigrate(db *sql.DB) error {
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	version, e := studioSchemaReadVersion(tx)
	if e != nil {
		return e
	}
	if version > 0 {
		if e = studioSchemaCheckTables(tx, version); e != nil {
			return e
		}
	}
	if version == 0 {
		for _, t := range studioSchemaTables {
			if _, e = tx.Exec(t.ddl); e != nil {
				return e
			}
		}
		if e = studioSchemaCheckTables(tx, 1); e != nil {
			return e
		}
		if _, e = tx.Exec(studioSchemaMeta.ddl); e != nil {
			return e
		}
		if _, e = tx.Exec("INSERT INTO studio_schema(id,version) VALUES(1,1)"); e != nil {
			return e
		}
		version = 1
	}
	if version == 1 {
		if _, e = tx.Exec(studioSchemaVisitTable.ddl); e != nil {
			return e
		}
		if e = studioSchemaCheckTables(tx, 2); e != nil {
			return e
		}
		if _, e = tx.Exec("UPDATE studio_schema SET version=2 WHERE id=1 AND version=1"); e != nil {
			return e
		}
		version = 2
	}
	if version == 2 {
		if _, e = tx.Exec(studioSchemaPortableImports.ddl); e != nil {
			return e
		}
		if e = studioSchemaCheckTables(tx, 3); e != nil {
			return e
		}
		if _, e = tx.Exec("UPDATE studio_schema SET version=3 WHERE id=1 AND version=2"); e != nil {
			return e
		}
		version = 3
	}
	if version == 3 {
		if _, e = tx.Exec(studioSchemaAIReceipts.ddl); e != nil {
			return e
		}
		if e = studioSchemaCheckTables(tx, 4); e != nil {
			return e
		}
		if _, e = tx.Exec("UPDATE studio_schema SET version=4 WHERE id=1 AND version=3"); e != nil {
			return e
		}
		version = 4
	}
	if version == 4 {
		for _, t := range studioSchemaV5Tables {
			if _, e = tx.Exec(t.ddl); e != nil {
				return e
			}
		}
		if e = studioSchemaCheckTables(tx, 5); e != nil {
			return e
		}
		if _, e = tx.Exec("UPDATE studio_schema SET version=5 WHERE id=1 AND version=4"); e != nil {
			return e
		}
		version = 5
	}
	// V6 extends the immutable JSON document with validated connection and
	// native-layout metadata. No user document is rewritten. Older binaries
	// must refuse the newer schema rather than discard fields on a subsequent save.
	if version == 5 {
		if _, e = tx.Exec("UPDATE studio_schema SET version=6 WHERE id=1 AND version=5"); e != nil {
			return e
		}
		version = 6
	}
	// V7 adds authoritative declared spatial occupancy and floor metadata to
	// factory/release JSON. No DDL or document rewrite is needed. The version
	// guard prevents old binaries dropping those fields on later saves.
	if version == 6 {
		if _, e = tx.Exec("UPDATE studio_schema SET version=7 WHERE id=1 AND version=6"); e != nil {
			return e
		}
		version = 7
	}
	// V8 adds optional local GIS reference/environment and map rotation to JSON.
	// No existing documents are rewritten; old executables refuse newer schema.
	if version == 7 {
		if _, e = tx.Exec("UPDATE studio_schema SET version=8 WHERE id=1 AND version=7"); e != nil {
			return e
		}
		version = 8
	}
	// V9 adds derived, private picker thumbnails, not model or factory rewrites.
	if version == 8 {
		if _, e = tx.Exec(studioSchemaThumbnail.ddl); e != nil {
			return e
		}
		var n int
		if e = tx.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='studio_asset_thumbnail_delete' AND type='trigger'").Scan(&n); e != nil {
			return e
		}
		if n == 0 {
			if _, e = tx.Exec(studioThumbnailDeleteTrigger); e != nil {
				return e
			}
		}
		if e = studioSchemaCheckTables(tx, 9); e != nil {
			return e
		}
		if _, e = tx.Exec("UPDATE studio_schema SET version=9 WHERE id=1 AND version=8"); e != nil {
			return e
		}
		version = 9
	}
	if version != studioSchemaVersion {
		return fmt.Errorf("unsupported Studio schema version %d", version)
	}
	if e = studioSchemaCheckTables(tx, studioSchemaVersion); e != nil {
		return e
	}
	return tx.Commit()
}
