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
	if s.studioDemo {
		if e := s.ensureStudioDemoAdmin(); e != nil {
			return e
		}
	}
	var exists int
	e := s.db.QueryRow("SELECT 1 FROM studio_factories WHERE id=?", studioExampleID).Scan(&exists)
	if e == nil {
		return nil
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
	// The embedded current sample uses workshop-local positive coordinates. Set bounds only on first initialization; existing drafts and releases above are never rewritten.
	for i := range f.Workshops {
		f.Workshops[i].LocalBounds = true
	}
	// Only new databases receive the spatial teaching annex. All existing
	// examples (including V1 releases and unpublished drafts) remain byte-identical.
	f.Description += " 新增三层行政楼及接待、办公、培训功能区域均为规划体块示意，不代表实际办公布局；无虚构点位。"
	f.Workshops = append(f.Workshops, studioExampleOffice())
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

// studioExampleOffice uses a deliberately simplified floor plan, not a real
// office, construction drawing, or imported GLB furnishing. The functional
// areas are thin selectable zones, with no device telemetry or legacy binding.
func studioExampleOffice() StudioTile {
	return StudioTile{
		ID: "administration", Name: "三层行政楼（示意）", Kind: "workshop",
		AreaKind: "office", X: -7, Z: 0, W: 16, D: 10,
		Color: "#a6b2b8", Model: "builtin:officebuilding", ModelScale: 1, LocalBounds: true, OccupancyHeight: 12,
		Floors: []StudioFloor{
			{ID: "floor-1", Name: "1F 接待大厅", Elevation: 0, Height: 4},
			{ID: "floor-2", Name: "2F 协同办公", Elevation: 4, Height: 4},
			{ID: "floor-3", Name: "3F 培训会议", Elevation: 8, Height: 4},
		},
		Devices: []StudioTile{
			{ID: "administration-reception", Name: "接待功能区（示意）", Kind: "equipment", FloorID: "floor-1", X: 4, Z: 3, W: 8, D: 4, OccupancyHeight: .15, ModelScale: 1, Color: "#6d9c9e"},
			{ID: "administration-office", Name: "协同办公区（示意）", Kind: "equipment", FloorID: "floor-2", X: 4, Z: 3, W: 8, D: 4, OccupancyHeight: .15, ModelScale: 1, Color: "#9ba6bb"},
			{ID: "administration-training", Name: "培训会议区（示意）", Kind: "equipment", FloorID: "floor-3", X: 4, Z: 3, W: 8, D: 4, OccupancyHeight: .15, ModelScale: 1, Color: "#b8a181"},
		},
	}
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
