package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func TestStudioExampleCanonical(t *testing.T) {
	s := onboardingFixture(t)
	if err := s.seedStudioDemo(); err != nil {
		t.Fatal(err)
	}
	if err := s.seedStudioDemo(); err != nil {
		t.Fatal(err)
	}
	var count int
	if e := s.db.QueryRow("SELECT count(*) FROM studio_accounts").Scan(&count); e != nil || count != 0 {
		t.Fatalf("unexpected seeded accounts %d %v", count, e)
	}
	f, rel, h, e := studioGetActive(s.db, studioExampleID)
	if e != nil || rel.Version != 1 || h.Generation != 1 {
		t.Fatalf("release=%+v, head=%+v, error=%v", rel, h, e)
	}
	if len(f.Workshops) != 6 || len(f.Connections) != 5 {
		t.Fatal("missing regions or top-level links")
	}
	annex := f.Workshops[5]
	if annex.ID != "administration" || annex.Model != "builtin:officebuilding" || annex.OccupancyHeight != 12 || len(annex.Floors) != 3 || len(annex.Devices) != 3 {
		t.Fatalf("missing office GLB or three separate floor zones: %+v", annex)
	}
	for i, fl := range annex.Floors {
		if fl.Elevation != float64(i*4) || fl.Height != 4 || annex.Devices[i].FloorID != fl.ID {
			t.Fatalf("floor datum/functional zone mismatch: %+v %+v", fl, annex.Devices[i])
		}
	}
	var original struct {
		Bindings []struct {
			Workshop, DeviceID, DeviceName, ModelNode, PointID, Name, Unit, Behavior string
			Min, Max                                                                 float64
		}
	}
	raw, e := os.ReadFile("../../config/bindings.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(raw, &original); e != nil {
		t.Fatal(e)
	}
	type key struct{ workshop, device, node, point string }
	bindings := map[key]int{}
	for _, b := range original.Bindings {
		bindings[key{b.Workshop, b.DeviceID, b.ModelNode, b.PointID}]++
	}
	total, devices := 0, 0
	values := map[string]float64{}
	unique := map[string]bool{}
	stamp := time.Unix(1700000000, 0)
	for _, ws := range f.Workshops {
		for _, d := range ws.Devices {
			devices++
			if ws.ID == "administration" {
				if d.LegacyDeviceID != "" || len(d.Points) != 0 || d.FloorID == "" {
					t.Fatalf("simulated office zone must have no legacy data: %+v", d)
				}
				continue
			}
			if !d.NativeModel || d.LegacyDeviceID == "" {
				t.Fatalf("missing equipment model metadata %s", d.ID)
			}
			p := productionStudioTile(d)
			for _, r := range p.Readings {
				if r.Value != nil || r.Alarm {
					t.Fatal("production returned simulated reading")
				}
			}
			readings := simulateStudioTile(d, stamp).Readings
			for i, point := range d.Points {
				total++
				k := key{ws.ID, d.LegacyDeviceID, point.Node, point.LegacyPointID}
				bindings[k]--
				if bindings[k] < 0 || point.Address != "" || point.Source != "simulate" {
					t.Fatalf("binding mapping mismatch %+v", point)
				}
				unique[point.LegacyPointID] = true
				if readings[i].Value == nil {
					t.Fatal("simulation value missing")
				}
				if v, ok := values[point.LegacyPointID]; ok && v != *readings[i].Value {
					t.Fatal("duplicate point aliases differ")
				}
				values[point.LegacyPointID] = *readings[i].Value
			}
		}
	}
	if devices != 27 || total != 304 || len(unique) != 292 {
		t.Fatalf("counts %d %d %d", devices, total, len(unique))
	}
	for k, n := range bindings {
		if n != 0 {
			t.Fatalf("missing binding %+v %d", k, n)
		}
	}
	var meta map[string]any
	onboardCall(t, s, "GET", "/api/studio/example", "onboard-view", nil, 200, &meta)
	if meta["WorkshopCount"] != float64(6) || meta["DeviceCount"] != float64(27) || meta["BindingCount"] != float64(304) || meta["UniquePointCount"] != float64(292) {
		t.Fatalf("example metadata %+v", meta)
	}
	var list struct{ Factories []any }
	onboardCall(t, s, "GET", "/api/studio/factories", "onboard-admin", nil, 200, &list)
	if len(list.Factories) != 0 {
		t.Fatal("example in ordinary list")
	}
	onboardCall(t, s, "GET", "/api/studio/published", "onboard-view", nil, 200, &list)
	if len(list.Factories) != 0 {
		t.Fatal("example in ordinary published list")
	}
	// Existing sample and user records are never rewritten by startup; stop is respected.
	f.Revision = 2
	f.Description = "local edit"
	data, _ := json.Marshal(f)
	if _, e = s.db.Exec("UPDATE studio_factories SET revision=2,document=? WHERE id=?", string(data), studioExampleID); e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("UPDATE studio_release_heads SET active_version=0 WHERE factory_id=?", studioExampleID); e != nil {
		t.Fatal(e)
	}
	if e = s.seedStudioDemo(); e != nil {
		t.Fatal(e)
	}
	onboardCall(t, s, "GET", "/api/studio/example", "onboard-view", nil, 404, nil)
	onboardCall(t, s, "GET", "/api/studio/example?draft=1", "onboard-view", nil, 403, nil)
	meta = map[string]any{}
	onboardCall(t, s, "GET", "/api/studio/example?draft=1", "onboard-admin", nil, 200, &meta)
	if meta["Revision"] != float64(2) || meta["PublishedVersion"] != float64(0) {
		t.Fatalf("draft metadata %+v", meta)
	}
	var rev, active int
	if e = s.db.QueryRow("SELECT revision FROM studio_factories WHERE id=?", studioExampleID).Scan(&rev); e != nil || rev != 2 {
		t.Fatal("draft replaced", e, rev)
	}
	if e = s.db.QueryRow("SELECT active_version FROM studio_release_heads WHERE factory_id=?", studioExampleID).Scan(&active); e != nil || active != 0 {
		t.Fatal("stopped release resurrected", e, active)
	}
}

func TestStudioExampleSeedBudget(t *testing.T) {
	s := onboardingFixture(t)
	if _, e := s.db.Exec("WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<200) INSERT INTO studio_factories SELECT 'fixture-'||x,'capacity fixture',1,'{}','' FROM n"); e != nil {
		t.Fatal(e)
	}
	if e := s.seedStudioDemo(); e == nil {
		t.Fatal("example bypassed capacity")
	}
	var n int
	if e := s.db.QueryRow("SELECT count(*) FROM studio_factories").Scan(&n); e != nil || n != 200 {
		t.Fatal(n, e)
	}
	if e := s.db.QueryRow("SELECT count(*) FROM studio_releases").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}

func TestStudioExampleLegacyPreservedAndNewBounds(t *testing.T) {
	s := onboardingFixture(t)
	if err := s.seedStudioDemo(); err != nil {
		t.Fatal(err)
	}
	var raw string
	if e := s.db.QueryRow("SELECT document FROM studio_factories WHERE id=?", studioExampleID).Scan(&raw); e != nil {
		t.Fatal(e)
	}
	var f StudioFactory
	if e := json.Unmarshal([]byte(raw), &f); e != nil {
		t.Fatal(e)
	}
	if len(f.Workshops) != 6 || f.Workshops[5].ID != "administration" || len(f.Workshops[5].Floors) != 3 {
		t.Fatal("new sample must include three-storey annex")
	}
	for _, ws := range f.Workshops {
		if !ws.LocalBounds {
			t.Fatal("fresh sample must be bounded")
		}
	}
	// Historical fixture predates elevation/floors; use the original embedded
	// five-zone document, not a fresh seed that already has a changed annex.
	f = StudioFactory{}
	if e := json.Unmarshal(studioExampleJSON, &f); e != nil {
		t.Fatal(e)
	}
	for i := range f.Workshops {
		f.Workshops[i].LocalBounds = true
		for j := range f.Workshops[i].Devices {
			f.Workshops[i].Devices[j].X -= 20
			f.Workshops[i].Devices[j].Z -= 10
		}
	}
	if s.validateStudio(&f) == nil {
		t.Fatal("new bounded layout accepted out-of-range device")
	}
	for i := range f.Workshops {
		f.Workshops[i].LocalBounds = false
	}
	if e := s.validateStudio(&f); e != nil {
		t.Fatal("legacy free grid must remain valid", e)
	}
	legacy, _ := json.Marshal(f)
	if _, e := s.db.Exec("UPDATE studio_factories SET document=? WHERE id=?", string(legacy), studioExampleID); e != nil {
		t.Fatal(e)
	}
	if _, e := s.db.Exec("UPDATE studio_releases SET document=? WHERE factory_id=?", string(legacy), studioExampleID); e != nil {
		t.Fatal(e)
	}
	before, _, _, e := studioGetActive(s.db, studioExampleID)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.seedStudioDemo(); e != nil {
		t.Fatal(e)
	}
	var draft, pub string
	if e = s.db.QueryRow("SELECT document FROM studio_factories WHERE id=?", studioExampleID).Scan(&draft); e != nil {
		t.Fatal(e)
	}
	if e = s.db.QueryRow("SELECT document FROM studio_releases WHERE factory_id=? AND version=1", studioExampleID).Scan(&pub); e != nil {
		t.Fatal(e)
	}
	if draft != string(legacy) || pub != string(legacy) {
		t.Fatal("startup rewrote historical draft or publication")
	}
	after, _, _, e := studioGetActive(s.db, studioExampleID)
	if e != nil || after.Revision != before.Revision {
		t.Fatal(e)
	}
}
