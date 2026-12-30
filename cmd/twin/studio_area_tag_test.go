package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestVehicleOnParkingOverlapAllowed(t *testing.T) {
	f := StudioFactory{Name: "t", GroundColor: "#68757a", CellSize: 1, Workshops: []StudioTile{
		{ID: "park", Name: "停车场", Kind: "workshop", X: 0, Z: 0, W: 20, D: 12, Color: "#4c565e", Flat: true, AreaKind: "parking"},
		{ID: "car1", Name: "厂区车辆", Kind: "equipment", X: 2, Z: 2, W: 5, D: 2, Color: "#84959b", Model: "builtin:car", AreaKind: "vehicle"},
		{ID: "tree1", Name: "树", Kind: "equipment", X: 16, Z: 2, W: 2, D: 2, Color: "#4e7a4a", AreaKind: "tree"},
	}}
	if e := validateStudioAssets(&f, func(string) string { return "model" }); e != nil {
		t.Fatalf("vehicle/tree on flat parking should pass: %v", e)
	}
	// Building overlapping parking still rejected.
	f.Workshops = append(f.Workshops, StudioTile{ID: "ws", Name: "车间", Kind: "workshop", X: 5, Z: 5, W: 10, D: 8, Color: "#728888"})
	if e := validateStudioAssets(&f, func(string) string { return "model" }); e == nil {
		t.Fatal("building overlapping parking should be rejected")
	}
	// Two vehicles overlapping each other rejected.
	f.Workshops = f.Workshops[:3]
	f.Workshops = append(f.Workshops, StudioTile{ID: "car2", Name: "货车", Kind: "equipment", X: 3, Z: 2, W: 5, D: 2, Color: "#84959b", Model: "builtin:truck", AreaKind: "vehicle"})
	if e := validateStudioAssets(&f, func(string) string { return "model" }); e == nil {
		t.Fatal("vehicle overlapping vehicle should be rejected")
	}
}

func TestDataTagCompute(t *testing.T) {
	pt := func(id string, base float64) StudioPoint {
		return StudioPoint{ID: id, Name: id, Unit: "℃", Source: "simulate", Min: 0, Max: 100, Base: base, PeriodSec: 3600}
	}
	ws := StudioTile{ID: "ws", Name: "发酵车间", Kind: "workshop", X: 0, Z: 0, W: 20, D: 12, Color: "#728888",
		DataTag: &StudioDataTag{Label: "平均温度", Unit: "℃", Formula: "avg", PointIDs: []string{"p1", "p2"}},
		Devices: []StudioTile{
			{ID: "d1", Name: "罐1", Kind: "equipment", X: 0, Z: 0, W: 3, D: 3, Color: "#718992", Points: []StudioPoint{pt("p1", 40)}},
			{ID: "d2", Name: "罐2", Kind: "equipment", X: 4, Z: 0, W: 3, D: 3, Color: "#718992", Points: []StudioPoint{pt("p2", 44)}},
		}}
	f := StudioFactory{Name: "t", GroundColor: "#68757a", CellSize: 1, Workshops: []StudioTile{ws}}
	states, ok := simulateStudioSummary(f, "", time.Unix(1700000000, 0))
	if !ok || len(states) != 1 || states[0].Tag == nil || states[0].Tag.Value == nil {
		t.Fatalf("tag missing: %+v", states)
	}
	if states[0].Tag.Count != 2 || *states[0].Tag.Value < 38 || *states[0].Tag.Value > 46 {
		t.Fatalf("avg tag out of range: %+v", states[0].Tag)
	}
	ws.DataTag.Formula = "sum"
	f.Workshops[0] = ws
	states, _ = simulateStudioSummary(f, "", time.Unix(1700000000, 0))
	if *states[0].Tag.Value < 76 || *states[0].Tag.Value > 92 {
		t.Fatalf("sum tag out of range: %+v", states[0].Tag)
	}
	if e := validateStudioDataTag(StudioTile{DataTag: &StudioDataTag{Formula: "evil"}}); e == nil {
		t.Fatal("bad formula should be rejected")
	}
}

func tagFixture() StudioTile {
	point := func(id string, value float64) StudioPoint {
		return StudioPoint{ID: id, Name: id, Unit: "bar", Source: "simulate", Min: 0, Max: 100, Base: value, PeriodSec: 20, LegacyPointID: id, LegacyBehavior: "status"}
	}
	return StudioTile{ID: "hall", Kind: "workshop", Name: "动力站", DataTag: &StudioDataTag{Unit: "bar", Formula: "sum", PointIDs: []string{"a", "b"}},
		Devices: []StudioTile{{ID: "left", Points: []StudioPoint{point("a", 12)}}, {ID: "right", Points: []StudioPoint{point("b", 0)}}}}
}
func tagSummary(w StudioTile) *StudioTagValue {
	rows, _ := simulateStudioSummary(StudioFactory{Workshops: []StudioTile{w}}, "", time.Unix(1700000000, 0))
	return rows[0].Tag
}
func TestDataTagUnsafeHistoricalInputs(t *testing.T) {
	for name, change := range map[string]func(*StudioTile){
		"mixed":     func(w *StudioTile) { w.Devices[0].Points[0].Unit = "℃" },
		"falseUnit": func(w *StudioTile) { w.DataTag.Unit = "MPa" },
		"missing":   func(w *StudioTile) { w.DataTag.PointIDs[1] = "gone" },
		"ambiguous": func(w *StudioTile) { w.Devices[1].Points[0].ID = "a"; w.DataTag.PointIDs = []string{"a"} },
		"repeated":  func(w *StudioTile) { w.DataTag.PointIDs = []string{"a", "a"} },
		"empty":     func(w *StudioTile) { w.DataTag.PointIDs = nil },
	} {
		t.Run(name, func(t *testing.T) {
			w := tagFixture()
			change(&w)
			if validateStudioDataTag(w) == nil {
				t.Error("unsafe configuration accepted")
			}
			if got := tagSummary(w); got != nil && got.Value != nil {
				t.Errorf("historical layout produced %v", *got.Value)
			}
		})
	}
}
func TestDataTagMissingOrStale(t *testing.T) {
	for _, mode := range []string{"stale", "offline"} {
		w := tagFixture()
		w.Devices[1].SimMode = mode
		for _, formula := range []string{"sum", "avg", "max", "min", "first"} {
			w.DataTag.Formula = formula
			if got := tagSummary(w); got == nil || got.Value != nil || got.Count != 1 {
				t.Errorf("%s %s partial reading used: %+v", mode, formula, got)
			}
		}
	}
}
func TestDataTagFirstRespectsOrderAndZero(t *testing.T) {
	w := tagFixture()
	w.DataTag.Formula = "first"
	w.DataTag.PointIDs = []string{"b", "a"}
	if got := tagSummary(w); got == nil || got.Value == nil || *got.Value != 0 || got.Count != 2 {
		t.Fatalf("first not the selected zero: %+v", got)
	}
}
func TestWorkshopOwnAlarmIsVisibleOnce(t *testing.T) {
	w := tagFixture()
	w.Points = []StudioPoint{w.Devices[0].Points[0]}
	w.Points[0].ID = "total"
	w.SimMode = "alarm"
	f := StudioFactory{Workshops: []StudioTile{w}}
	now := time.Unix(1700000000, 0)
	for _, scope := range []string{"", "hall"} {
		rows, ok := simulateStudioSummary(f, scope, now)
		alarms, points := 0, 0
		for _, row := range rows {
			alarms += row.AlarmCount
			points += row.PointCount
		}
		if !ok || alarms != 1 || points != 3 {
			t.Errorf("scope %q %d alarms, %d points", scope, alarms, points)
		}
	}
}

func TestDataTagScopedRefsAndHistoricalAmbiguity(t *testing.T) {
	w := tagFixture()
	w.Devices[1].Points[0].ID = "a"
	w.DataTag.Unit = ""
	if got := tagSummary(w); got == nil || got.Quality != "invalid" || got.Value != nil {
		t.Fatal(got)
	}
	w.DataTag.PointIDs = nil
	w.DataTag.Refs = []StudioDashboardRef{{"right", "a"}}
	if got := tagSummary(w); got == nil || got.Quality != "valid" || got.Unit != "bar" || got.Expected != 1 || got.Count != 1 || *got.Value != 0 {
		t.Fatal(got)
	}
	w.DataTag.Refs = append(w.DataTag.Refs, StudioDashboardRef{"left", "a"})
	if got := tagSummary(w); got == nil || got.Expected != 2 || got.Count != 2 || *got.Value != 12 {
		t.Fatal(got)
	}
	w.Devices[0].SimMode = "stale"
	if got := tagSummary(w); got == nil || got.Quality != "incomplete" || got.Count != 1 || got.Value != nil {
		t.Fatal(got)
	}
	w.DataTag.PointIDs = []string{"a"}
	if validateStudioDataTag(w) == nil {
		t.Fatal("accepted two formats")
	}
	w.DataTag.PointIDs = nil
	w.DataTag.Refs[0].TileID = "outside"
	if validateReleaseDataTags(StudioFactory{Workshops: []StudioTile{w}}) == nil {
		t.Fatal("cross-area target allowed")
	}
}

func TestDataTagPreUpgradeDraftCannotPublishInvalidTag(t *testing.T) {
	s := onboardingFixture(t)
	var f StudioFactory
	onboardCall(t, s, "POST", "/api/studio/factories", "onboard-admin", dashboardTestFactory(), 201, &f)
	release := "/api/studio/releases/" + f.ID
	publish := StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision}
	onboardCall(t, s, "POST", release, "onboard-admin", publish, 200, nil)
	f.Workshops[0].DataTag = &StudioDataTag{Label: "旧标签", PointIDs: []string{"lost"}}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("UPDATE studio_factories SET document=? WHERE id=?", string(raw), f.ID); err != nil {
		t.Fatal(err)
	}
	publish.ExpectedGeneration = 1
	onboardCall(t, s, "POST", release, "onboard-admin", publish, 422, nil)
	h, err := studioReadHead(s.db, f.ID)
	if err != nil || h.ActiveVersion != 1 || h.Generation != 1 {
		t.Fatal("invalid publish changed active snapshot", h, err)
	}
	var draft StudioFactory
	onboardCall(t, s, "GET", "/api/studio/factories/"+f.ID, "onboard-admin", nil, 200, &draft)
	if draft.Workshops[0].DataTag.PointIDs[0] != "lost" {
		t.Fatal("legacy draft was rewritten")
	}
}

func TestStudioAlarmExactLimitsAcrossSimulators(t *testing.T) {
	for _, v := range []float64{0, 100} {
		p := StudioPoint{ID: "bound", Source: "simulate", Base: v, Min: 0, Max: 100, PeriodSec: 10, AlarmEnabled: true, AlarmLow: 0, AlarmHigh: 100}
		tile := StudioTile{ID: "tile", Points: []StudioPoint{p}}
		fraction := v / 100
		sample := StudioMockReading{Quality: "good", Fraction: &fraction}
		for _, r := range []StudioSample{simulateStudioTile(tile, time.Unix(100, 0)), mockStudioTile(tile, sample)} {
			if r.State.ValidCount != 1 || r.Readings[0].Alarm || r.State.AlarmCount != 0 || r.State.State != "normal" {
				t.Errorf("reading exactly on limit %g must be valid and normal: %+v", v, r.State)
			}
		}
		tile.SimMode = "alarm"
		sample.Alarm = true
		if !simulateStudioTile(tile, time.Unix(100, 0)).Readings[0].Alarm || !mockStudioTile(tile, sample).Readings[0].Alarm {
			t.Fatal("explicit simulated alarm lost")
		}
	}
}
