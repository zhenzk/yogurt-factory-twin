package main

import "testing"

func TestStudioLongLinearValidationAndRotatedFootprint(t *testing.T) {
	base := StudioTile{ID: "bridge", Name: "教学栈桥", Kind: "workshop", AreaKind: "trestle", W: 512, D: 3, Color: "#718992"}
	f := StudioFactory{Name: "synthetic linear", CellSize: 1, GroundColor: "#123456", Workshops: []StudioTile{base}}
	lookup := func(string) string { return "model" }
	if e := validateStudioAssets(&f, lookup); e != nil {
		t.Fatal("512m permitted only for linear area", e)
	}
	f.Workshops[0].W = 513
	if e := validateStudioAssets(&f, lookup); e == nil {
		t.Fatal("513m accepted")
	}
	f.Workshops[0] = base
	f.Workshops[0].AreaKind = "warehouse"
	if e := validateStudioAssets(&f, lookup); e == nil {
		t.Fatal("ordinary region bypassed 64 cells")
	}
	f.Workshops[0] = base
	f.Workshops[0].D = 65
	if e := validateStudioAssets(&f, lookup); e == nil {
		t.Fatal("wide strip accepted")
	}
	f.Workshops[0] = base
	f.CellSize = 2
	f.Workshops[0].W = 256
	if e := validateStudioAssets(&f, lookup); e != nil {
		t.Fatal("256x2m rejected", e)
	}
	f.Workshops[0].W = 257
	if e := validateStudioAssets(&f, lookup); e == nil {
		t.Fatal("512m physical cap bypassed")
	}
	if !studioTileDimensionsValid(StudioTile{AreaKind: "road", W: 64, D: 4}, 10) {
		t.Fatal("legacy coarse grid invalidated")
	}
	a := StudioTile{AreaKind: "trestle", X: -50, Z: -1, W: 100, D: 3, Rotation: 90, CenterOffsetZ: -.5}
	b := StudioTile{X: -1, Z: 18, W: 2, D: 3}
	if !studioFootprintsOverlap(a, b) {
		t.Fatal("actual rotated crossing missed")
	}
	b.X = 18
	if studioFootprintsOverlap(a, b) {
		t.Fatal("phantom unrotated overlap")
	}
	roomFit := StudioTile{AreaKind: "road", X: -4, Z: 5, W: 12, D: 2, Rotation: 90}
	if studioInsideLocalBounds(roomFit, 10, 10) {
		t.Fatal("rotated strip outside room accepted")
	}
}

// Round-trip an anchored bridge through two independent instances; the public
// projection must not silently turn it into a building or expose bindings.
func TestStudioLinearPortableAndApprovedProjection(t *testing.T) {
	source, target := onboardingFixture(t), onboardingFixture(t)
	admin := "onboard-admin"
	bridge := StudioTile{ID: "bridge", Name: "Synthetic bridge", Kind: "workshop", AreaKind: "trestle", X: -28, Z: -13, W: 139, D: 3, Rotation: 37, CenterOffsetX: -.006822449, CenterOffsetZ: -.009075116, PositionOffsetX: .025, PositionOffsetZ: -.025, Color: "#718992", Points: []StudioPoint{}}
	f := StudioFactory{Name: "portable bridge", CellSize: 1, GroundColor: "#123456", Workshops: []StudioTile{bridge}}
	onboardCall(t, source, "POST", "/api/studio/factories", admin, f, 201, &f)
	route := "/api/studio/portable/" + f.ID
	raw := portableCall(t, source, "GET", route+"/export?revision=1&visitRevision=0", admin, "", "", nil, 200, nil).Body.Bytes()
	var result portableResult
	portableCall(t, target, "POST", "/api/studio/portable/import", admin, "22222222333344445555666677778888", portableSHA(raw), raw, 201, &result)
	var imported StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+result.FactoryID, admin, nil, 200, &imported)
	q := imported.Workshops[0]
	if q.Model != "" || q.AreaKind != bridge.AreaKind || q.W != bridge.W || q.Rotation != bridge.Rotation || q.CenterOffsetX != bridge.CenterOffsetX || q.CenterOffsetZ != bridge.CenterOffsetZ || q.PositionOffsetX != bridge.PositionOffsetX || q.PositionOffsetZ != bridge.PositionOffsetZ {
		t.Fatalf("bridge geometry changed: %+v", q)
	}
	v := visitMakeTile(q, "Approved bridge", "workshop")
	if v.Model != "" || v.AreaKind != "trestle" || v.CenterOffsetX != bridge.CenterOffsetX || v.PositionOffsetX != bridge.PositionOffsetX || v.PositionOffsetZ != bridge.PositionOffsetZ {
		t.Fatalf("approved geometry wrong: %+v", v)
	}
	if len(visitDiff(studioVisitIndexed{Tile: bridge}, studioVisitIndexed{Tile: q})) != 0 {
		t.Fatal("unchanged geometry falsely differed")
	}
	q.CenterOffsetX = 0
	if len(visitDiff(studioVisitIndexed{Tile: bridge}, studioVisitIndexed{Tile: q})) == 0 {
		t.Fatal("anchor change not seen in review")
	}
}

// Precise editor anchors are in the unchanged physical base-cell units.
func TestStudioPreciseAnchorGeometry(t *testing.T) {
	a := StudioTile{X: 1, Z: 2, W: 2, D: 2, PositionOffsetX: .25}
	b := StudioTile{X: 3, Z: 2, W: 2, D: 2}
	if !studioFootprintsOverlap(a, b) {
		t.Fatal("quarter-cell overlap missed")
	}
	b.PositionOffsetX = .25
	if studioFootprintsOverlap(a, b) {
		t.Fatal("touching boundaries must be allowed")
	}
	a.X = 0
	a.PositionOffsetX = -.25
	if studioInsideLocalBounds(a, 8, 8) {
		t.Fatal("fractional object outside room")
	}
	a.PositionOffsetX = .25
	if !studioInsideLocalBounds(a, 8, 8) {
		t.Fatal("valid quarter-cell rejected")
	}
	old := StudioTile{X: 0, Z: 0, W: 1, D: 1, NativeModel: true, CenterOffsetX: -.25}
	if !studioInsideLocalBounds(old, 8, 8) {
		t.Fatal("legacy native footprint changed")
	}
}
