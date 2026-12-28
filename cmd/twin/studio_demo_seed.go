package main

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const studioExampleID = "sample-legacy-yogurt"
const oldDemoSeedFactory = "sample-dairy-20261227000000000000000000000001"

// Only sanitized, local teaching metadata: no legacy source topics, paths, or credentials.
//
//go:embed studio_example_legacy.json
var studioExampleJSON []byte

func (s *Server) seedStudioDemo() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var exists int
	e := s.db.QueryRow("SELECT 1 FROM studio_factories WHERE id=?", studioExampleID).Scan(&exists)
	if e == nil {
		return s.migrateStudioExampleLayout()
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	var f StudioFactory
	if e = json.Unmarshal(studioExampleJSON, &f); e != nil {
		return e
	}
	if f.ID != studioExampleID {
		return errors.New("invalid example identifier")
	}
	if e = s.validateStudio(&f); e != nil {
		return e
	}
	raw, e := json.Marshal(f)
	if e != nil {
		return e
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var n int
	var used int64
	if e = tx.QueryRow("SELECT count(*) FROM studio_factories").Scan(&n); e != nil {
		return e
	}
	if e = tx.QueryRow("SELECT coalesce(sum(length(CAST(document AS BLOB))),0) FROM studio_releases").Scan(&used); e != nil {
		return e
	}
	if n >= 200 || used+int64(len(raw)) > studioReleaseBytes {
		return errors.New("example unavailable: storage budget exhausted")
	}
	if e = s.studioValidateReleaseModels(tx, f); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, f.Revision, string(raw), now); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO studio_releases VALUES(?,?,?,?,?,?)", f.ID, 1, f.Revision, string(raw), now, "内置教学示意，非实际工厂"); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO studio_release_heads VALUES(?,?,?,?)", f.ID, 1, 1, now); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO studio_creation(factory_id,object_id,creator,created_at) VALUES(?,?,?,?)", f.ID, "@factory", "系统内置示例", now); e != nil {
		return e
	}
	for _, ws := range f.Workshops {
		if _, e = tx.Exec("INSERT INTO studio_creation(factory_id,object_id,creator,created_at) VALUES(?,?,?,?)", f.ID, ws.ID, "系统内置示例", now); e != nil {
			return e
		}
		for _, d := range ws.Devices {
			if _, e = tx.Exec("INSERT INTO studio_creation(factory_id,object_id,creator,created_at) VALUES(?,?,?,?)", f.ID, d.ID, "系统内置示例", now); e != nil {
				return e
			}
		}
	}
	return tx.Commit()
}

func (s *Server) studioExample(w http.ResponseWriter, r *http.Request) {
	var f StudioFactory
	var version int
	if r.URL.Query().Get("draft") == "1" {
		if e := studioWriteAccess(r); e != nil {
			deny(w, e)
			return
		}
		var raw string
		e := s.db.QueryRowContext(r.Context(), "SELECT f.document,coalesce(h.active_version,0) FROM studio_factories f LEFT JOIN studio_release_heads h ON h.factory_id=f.id WHERE f.id=?", studioExampleID).Scan(&raw, &version)
		if errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 404, "示例工厂尚未初始化")
			return
		}
		if e != nil || json.Unmarshal([]byte(raw), &f) != nil {
			errJSON(w, 500, "示例工厂读取失败")
			return
		}
	} else {
		var e error
		var rel StudioRelease
		f, rel, _, e = studioGetActive(s.db, studioExampleID)
		if errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 404, "示例工厂尚未发布")
			return
		}
		if e != nil {
			errJSON(w, 500, "示例工厂读取失败")
			return
		}
		version = rel.Version
	}
	devices, bindings := 0, 0
	unique := map[string]bool{}
	for _, ws := range f.Workshops {
		for _, d := range ws.Devices {
			devices++
			for _, p := range d.Points {
				bindings++
				key := p.LegacyPointID
				if key == "" {
					key = d.ID + "/" + p.ID
				}
				unique[key] = true
			}
		}
	}
	writeJSON(w, 200, map[string]any{"ID": f.ID, "FactoryID": f.ID, "Name": f.Name, "WorkshopCount": len(f.Workshops), "DeviceCount": devices, "PointCount": bindings, "BindingCount": bindings, "UniquePointCount": len(unique), "ActiveVersion": version, "PublishedVersion": version, "Revision": f.Revision, "Sample": true})
}

// migrateStudioExampleLayout aligns a previously seeded example with the
// embedded layout: device coordinates are workshop-local (0-based), so any
// device outside its workshop is moved to the embedded position. Other
// edits (names, points, added devices clamped inside) are preserved.
func (s *Server) migrateStudioExampleLayout() error {
	var raw string
	if e := s.db.QueryRow("SELECT document FROM studio_factories WHERE id=?", studioExampleID).Scan(&raw); e != nil {
		return e
	}
	var f, embedded StudioFactory
	if e := json.Unmarshal([]byte(raw), &f); e != nil {
		return e
	}
	if e := json.Unmarshal(studioExampleJSON, &embedded); e != nil {
		return e
	}
	type geom struct{ x, z, w, d int }
	wsGeom := map[string]geom{}
	devPos := map[string][2]int{}
	for _, ws := range embedded.Workshops {
		wsGeom[ws.ID] = geom{ws.X, ws.Z, ws.W, ws.D}
		for _, d := range ws.Devices {
			devPos[ws.ID+"/"+d.ID] = [2]int{d.X, d.Z}
		}
	}
	changed := false
	for i := range f.Workshops {
		ws := &f.Workshops[i]
		restoreAll := false
		if g, ok := wsGeom[ws.ID]; ok && (ws.X != g.x || ws.Z != g.z || ws.W != g.w || ws.D != g.d) {
			// Only resize when a device would otherwise fall outside.
			outside := false
			for _, d := range ws.Devices {
				if d.X < 0 || d.Z < 0 || d.X+d.W > ws.W || d.Z+d.D > ws.D {
					outside = true
				}
			}
			if outside {
				ws.X, ws.Z, ws.W, ws.D = g.x, g.z, g.w, g.d
				changed = true
				restoreAll = true
			}
		}
		for j := range ws.Devices {
			d := &ws.Devices[j]
			if restoreAll || d.X < 0 || d.Z < 0 || d.X+d.W > ws.W || d.Z+d.D > ws.D {
				if pos, ok := devPos[ws.ID+"/"+d.ID]; ok {
					if d.X != pos[0] || d.Z != pos[1] {
						d.X, d.Z = pos[0], pos[1]
						changed = true
					}
				} else if d.X < 0 || d.Z < 0 || d.X+d.W > ws.W || d.Z+d.D > ws.D {
					d.X = min(max(d.X, 0), max(ws.W-d.W, 0))
					d.Z = min(max(d.Z, 0), max(ws.D-d.D, 0))
				}
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	if e := s.validateStudio(&f); e != nil {
		return e
	}
	out, e := json.Marshal(f)
	if e != nil {
		return e
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, e := s.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("UPDATE studio_factories SET document=?,updated_at=? WHERE id=?", string(out), now, studioExampleID); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE studio_releases SET document=? WHERE factory_id=? AND version=(SELECT active_version FROM studio_release_heads WHERE factory_id=?)", string(out), studioExampleID, studioExampleID); e != nil {
		return e
	}
	return tx.Commit()
}
