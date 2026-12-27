package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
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

// Demo mock points for every sample device so runtime shows readings and
// the editor data tab is never blank. Simulate source only, clearly demo.
func demoMockPoints(stem string) []StudioPoint {
	type spec struct {
		name, unit     string
		min, max, base float64
	}
	specs := map[string][]spec{
		"silo":            {{"料位", "%", 10, 95, 62}, {"温度", "℃", 2, 8, 4.5}},
		"sanitaryskid":    {{"出口压力", "MPa", 0.1, 0.6, 0.32}, {"流量", "m³/h", 2, 20, 11}},
		"homogenizer":     {{"均质压力", "MPa", 5, 25, 17}, {"电机电流", "A", 10, 60, 34}},
		"pasteurizer":     {{"杀菌温度", "℃", 80, 95, 88}, {"出口温度", "℃", 2, 10, 5.5}},
		"fermenter":       {{"发酵温度", "℃", 38, 46, 42}, {"pH", "pH", 4.2, 6.8, 5.4}, {"搅拌转速", "rpm", 0, 60, 28}},
		"filler":          {{"灌装速度", "杯/min", 0, 240, 168}, {"合格率", "%", 94, 99.9, 98.6}},
		"conveyor":        {{"输送速度", "m/min", 0, 30, 16}, {"电机电流", "A", 0, 12, 5.6}},
		"boiler":          {{"蒸汽压力", "MPa", 0.4, 1.2, 0.82}, {"炉膛温度", "℃", 600, 1100, 860}},
		"aircompressor":   {{"排气压力", "MPa", 0.5, 1.0, 0.74}, {"排气温度", "℃", 60, 105, 82}},
		"chiller":         {{"出水温度", "℃", 2, 12, 6.5}, {"回水温度", "℃", 8, 18, 12.5}},
		"cipdualskid":     {{"清洗温度", "℃", 60, 90, 76}, {"电导率", "mS/cm", 0, 60, 28}},
		"platecoolerskid": {{"出口温度", "℃", 2, 10, 4.8}, {"压差", "kPa", 10, 120, 58}},
		"coldstore":       {{"库温", "℃", 2, 6, 4}, {"湿度", "%RH", 60, 95, 82}},
		"palletrack":      {{"库位占用率", "%", 0, 100, 57}},
		"palletizer":      {{"码垛速度", "托/h", 0, 60, 36}, {"电机电流", "A", 0, 20, 9.5}},
		"agv":             {{"电量", "%", 10, 100, 76}, {"速度", "m/s", 0, 1.5, 0.8}},
	}
	out := []StudioPoint{}
	for i, sp := range specs[stem] {
		out = append(out, StudioPoint{ID: stem + "-p" + string(rune('1'+i)), Name: sp.name, Unit: sp.unit, Source: "simulate", Min: sp.min, Max: sp.max, Base: sp.base, PeriodSec: 24 + float64(i*7), AlarmEnabled: true, AlarmLow: sp.min + (sp.max-sp.min)*0.05, AlarmHigh: sp.max - (sp.max-sp.min)*0.05})
	}
	return out
}
func demoInjectMock(f *StudioFactory) bool {
	changed := false
	for wi := range f.Workshops {
		for di := range f.Workshops[wi].Devices {
			d := &f.Workshops[wi].Devices[di]
			stem := strings.TrimPrefix(d.ID, "sample-dairy-")
			if len(d.Points) == 0 {
				d.Points = demoMockPoints(stem)
				changed = true
			}
			if d.SimMode == "" {
				d.SimMode = "normal"
				changed = true
			}
		}
	}
	return changed
}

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
		demoInjectMock(&f)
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
	// Existing demo factory from before mock points: backfill and republish.
	{
		var f StudioFactory
		if json.Unmarshal([]byte(raw), &f) == nil && demoInjectMock(&f) {
			f.Revision++
			if data, e2 := json.Marshal(f); e2 == nil {
				if _, e2 = s.db.Exec("UPDATE studio_factories SET revision=?,document=?,updated_at=? WHERE id=?", f.Revision, string(data), now, demoSeedFactory); e2 == nil {
					raw, rev = string(data), f.Revision
				}
			}
		} else {
			var active int
			e = s.db.QueryRow("SELECT active_version FROM studio_release_heads WHERE factory_id=?", demoSeedFactory).Scan(&active)
			if e == nil && active > 0 {
				return nil
			}
		}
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
