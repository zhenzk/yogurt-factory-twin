package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Demo-only seed so the public Render验收 instance is not an empty shell:
// a test maintenance account plus one published fictional dairy sample.
// Production mode never runs this. Credentials are intentionally public
// test values for the demo instance only; real deployments must set their
// own TWIN_ADMIN_TOKEN and create their own accounts.
const (
	demoSeedUsername = "matt"
	demoSeedPassword = "TwinTest2026"
	demoSeedFactory  = "sample-dairy-20261227000000000000000000000001"
)

func (s *Server) seedStudioDemo() error {
	if !s.studioDemo {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var n int
	if e := s.db.QueryRow("SELECT count(*) FROM studio_accounts WHERE username=?", demoSeedUsername).Scan(&n); e != nil {
		return e
	}
	if n == 0 {
		salt, hash, e := studioNewAccountHash(demoSeedPassword)
		if e != nil {
			return e
		}
		if _, e = s.db.Exec("INSERT INTO studio_accounts VALUES(?,?,?,?,1,?,?)", demoSeedUsername, "测试账号", salt, hash, now, now); e != nil {
			return e
		}
	}
	var raw string
	var rev int
	e := s.db.QueryRow("SELECT revision,document FROM studio_factories WHERE id=?", demoSeedFactory).Scan(&rev, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		f, v := onboardingFactory(studioOnboardingRequest{Mode: "dairy", Name: "测试乳品工厂（示意样板）", CellSize: 2, RequestID: "20261227000000000000000000000001"})
		if e = s.validateStudio(&f); e != nil {
			return e
		}
		data, e2 := json.Marshal(f)
		if e2 != nil {
			return e2
		}
		raw, rev = string(data), f.Revision
		tx, e2 := s.db.Begin()
		if e2 != nil {
			return e2
		}
		defer tx.Rollback()
		if _, e2 = tx.Exec("INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, f.Revision, raw, now); e2 != nil {
			return e2
		}
		if v != nil {
			visit, e2 := json.Marshal(v)
			if e2 != nil {
				return e2
			}
			if _, e2 = tx.Exec("INSERT INTO studio_visits VALUES(?,?,?,'',0,0,0,0)", f.ID, v.Revision, string(visit)); e2 != nil {
				return e2
			}
		}
		if e2 = tx.Commit(); e2 != nil {
			return e2
		}
	} else if e != nil {
		return e
	}
	var active int
	e = s.db.QueryRow("SELECT active_version FROM studio_release_heads WHERE factory_id=?", demoSeedFactory).Scan(&active)
	if e == nil && active > 0 {
		return nil
	}
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	var maxV int
	if e = s.db.QueryRow("SELECT coalesce(max(version),0) FROM studio_releases WHERE factory_id=?", demoSeedFactory).Scan(&maxV); e != nil {
		return e
	}
	next := maxV + 1
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("INSERT INTO studio_releases VALUES(?,?,?,?,?,?)", demoSeedFactory, next, rev, raw, now, "demo 测试内容"); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO studio_release_heads VALUES(?,?,1,?) ON CONFLICT(factory_id) DO UPDATE SET active_version=excluded.active_version,generation=studio_release_heads.generation+1,updated_at=excluded.updated_at", demoSeedFactory, next, now); e != nil {
		return e
	}
	return tx.Commit()
}
