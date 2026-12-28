package main

import "testing"

func TestIndustrialAreaKindsAndChargerOverlap(t *testing.T) {
	kinds := []string{"solar", "solarcarport", "windturbine", "coolingtower", "boilerhouse", "wastewater", "substation", "firepool", "piperack", "trestle", "silos", "charger"}
	f := StudioFactory{Name: "t", GroundColor: "#68757a", CellSize: 1}
	for i, k := range kinds {
		f.Workshops = append(f.Workshops, StudioTile{ID: k, Name: k, Kind: "workshop", X: i * 30, Z: 0, W: 20, D: 12, Color: "#7d8a8f", AreaKind: k})
	}
	if e := validateStudioAssets(&f, func(string) string { return "model" }); e != nil {
		t.Fatalf("industrial area kinds should validate: %v", e)
	}
	// Charger and solar carport may sit on a parking lot.
	f.Workshops = []StudioTile{
		{ID: "park", Name: "停车场", Kind: "workshop", X: 0, Z: 0, W: 24, D: 14, Color: "#4c565e", Flat: true, AreaKind: "parking"},
		{ID: "chg", Name: "充电桩", Kind: "equipment", X: 2, Z: 2, W: 2, D: 1, Color: "#3f9e8f", AreaKind: "charger"},
		{ID: "canopy", Name: "光伏车棚", Kind: "workshop", X: 6, Z: 2, W: 16, D: 10, Color: "#2e5f8a", AreaKind: "solarcarport"},
	}
	if e := validateStudioAssets(&f, func(string) string { return "model" }); e != nil {
		t.Fatalf("charger/solarcarport on parking should pass: %v", e)
	}
}
