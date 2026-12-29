package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	_ "modernc.org/sqlite"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Report struct {
	Path                string
	Integrity           string
	SHA256              string
	Bytes               int64
	Counts              map[string]int64
	StudioSchemaVersion int
}

func fileDB(path string) (*sql.DB, string, error) {
	abs, e := filepath.Abs(path)
	if e != nil {
		return nil, "", e
	}
	info, e := os.Stat(abs)
	if e != nil || !info.Mode().IsRegular() {
		return nil, "", errors.New("database must be an existing regular file")
	}
	p := filepath.ToSlash(abs)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "mode=ro&_pragma=busy_timeout(10000)"}
	db, e := sql.Open("sqlite", u.String())
	if e != nil {
		return nil, "", e
	}
	db.SetMaxOpenConns(1)
	if e = db.Ping(); e != nil {
		db.Close()
		return nil, "", e
	}
	return db, abs, nil
}
func verify(path string) (Report, error) {
	db, abs, e := fileDB(path)
	if e != nil {
		return Report{}, e
	}
	defer db.Close()
	rows, e := db.Query("PRAGMA integrity_check")
	if e != nil {
		return Report{}, e
	}
	ok := false
	for rows.Next() {
		var msg string
		if e = rows.Scan(&msg); e != nil {
			rows.Close()
			return Report{}, e
		}
		if msg != "ok" {
			rows.Close()
			return Report{}, fmt.Errorf("integrity_check: %s", msg)
		}
		ok = true
	}
	e = rows.Err()
	rows.Close()
	if e != nil || !ok {
		return Report{}, errors.New("integrity check incomplete")
	}
	counts := map[string]int64{}
	for _, name := range []string{"bindings", "studio_factories", "studio_assets", "studio_releases", "studio_release_heads", "studio_templates", "studio_audit", "studio_schema", "studio_visits", "studio_portable_imports", "studio_scene_ai_receipts", "studio_release_archives", "studio_accounts", "studio_creation", "studio_asset_thumbnails"} {
		var exists int
		if e = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", name).Scan(&exists); e != nil {
			return Report{}, e
		}
		if exists > 0 {
			var n int64
			if e = db.QueryRow("SELECT count(*) FROM " + name).Scan(&n); e != nil {
				return Report{}, e
			}
			counts[name] = n
		}
	}
	if len(counts) == 0 {
		return Report{}, errors.New("not a recognized twin database")
	}
	f, e := os.Open(abs)
	if e != nil {
		return Report{}, e
	}
	defer f.Close()
	hash := sha256.New()
	n, e := io.Copy(hash, f)
	if e != nil {
		return Report{}, e
	}
	schema := 0
	if counts["studio_schema"] > 0 {
		if e = db.QueryRow("SELECT version FROM studio_schema WHERE id=1").Scan(&schema); e != nil {
			return Report{}, errors.New("studio schema metadata invalid")
		}
	}
	if schema >= 2 {
		if _, ok := counts["studio_visits"]; !ok {
			return Report{}, errors.New("Studio schema missing visitor configuration table")
		}
	}
	if schema >= 3 {
		if _, ok := counts["studio_portable_imports"]; !ok {
			return Report{}, errors.New("Studio schema 3 missing portable import receipts table")
		}
	}
	if schema >= 4 {
		if _, ok := counts["studio_scene_ai_receipts"]; !ok {
			return Report{}, errors.New("Studio schema 4 missing AI action receipts table")
		}
	}
	if schema >= 5 {
		for _, name := range []string{"studio_release_archives", "studio_accounts", "studio_creation"} {
			if _, ok := counts[name]; !ok {
				return Report{}, fmt.Errorf("Studio schema 5 missing required table %s", name)
			}
		}
	}
	if schema >= 9 {
		if _, ok := counts["studio_asset_thumbnails"]; !ok {
			return Report{}, errors.New("Studio schema 9 missing asset thumbnails table")
		}
	}
	return Report{abs, "ok", hex.EncodeToString(hash.Sum(nil)), n, counts, schema}, nil
}
func copySnapshot(src, dst string) (Report, error) {
	db, srcAbs, e := fileDB(src)
	if e != nil {
		return Report{}, e
	}
	defer db.Close()
	out, e := filepath.Abs(dst)
	if e != nil {
		return Report{}, e
	}
	if strings.EqualFold(srcAbs, out) {
		return Report{}, errors.New("source and output must differ")
	}
	if _, e = os.Lstat(out); e == nil {
		return Report{}, errors.New("destination exists; refusing overwrite")
	} else if !os.IsNotExist(e) {
		return Report{}, e
	}
	parent, e := os.Stat(filepath.Dir(out))
	if e != nil || !parent.IsDir() {
		return Report{}, errors.New("destination directory must already exist")
	}
	// SQLite VACUUM INTO takes a consistent read snapshot including committed WAL data.
	// It refuses overwriting a nonempty target; the CLI also refuses any existing path.
	if _, e = db.Exec("VACUUM INTO ?", out); e != nil {
		return Report{}, e
	}
	f, e := os.OpenFile(out, os.O_RDWR, 0)
	if e != nil {
		return Report{}, e
	}
	e = f.Sync()
	closeErr := f.Close()
	if e != nil {
		return Report{}, e
	}
	if closeErr != nil {
		return Report{}, closeErr
	}
	return verify(out)
}
func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: studio-maint backup --src source.db --out fresh.db | verify --src backup.db | restore --src backup.db --out fresh.db")
		os.Exit(2)
	}
	mode := os.Args[1]
	flags := flag.NewFlagSet(mode, flag.ExitOnError)
	src := flags.String("src", "", "source database")
	dst := flags.String("out", "", "new output database (must not exist)")
	_ = flags.Parse(os.Args[2:])
	if *src == "" {
		fmt.Fprintln(os.Stderr, "--src is required")
		os.Exit(2)
	}
	var r Report
	var e error
	switch mode {
	case "verify":
		r, e = verify(*src)
	case "backup", "restore":
		if *dst == "" {
			fmt.Fprintln(os.Stderr, "--out is required")
			os.Exit(2)
		}
		if mode == "restore" {
			if _, e = verify(*src); e != nil {
				break
			}
		}
		r, e = copySnapshot(*src, *dst)
	default:
		e = errors.New("invalid action")
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(r)
}
