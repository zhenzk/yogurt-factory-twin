package main

import (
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
