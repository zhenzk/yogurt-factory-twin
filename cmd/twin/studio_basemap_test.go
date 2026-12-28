package main

import "testing"

func TestStudioBaseMapValidation(t *testing.T) {
	lookup := func(id string) string {
		if id == "img1" {
			return "texture"
		}
		return "invalid"
	}
	base := func() StudioFactory {
		return StudioFactory{Name: "厂", CellSize: 10, GroundColor: "#112233", Workshops: []StudioTile{}}
	}
	f := base()
	f.BaseMap = &StudioBaseMap{Asset: "img1", X: -20, Z: -10, W: 60, D: 40, Opacity: .6, Locked: true, ShowOnScreen: true}
	if e := validateStudioAssets(&f, lookup); e != nil {
		t.Fatal(e)
	}
	if !studioUsedAssets(f)["img1"] {
		t.Fatal("base map asset must be collected for release")
	}
	for _, bm := range []*StudioBaseMap{
		{Asset: "nope", W: 10, D: 10, Opacity: .5},
		{Asset: "img1", W: 0, D: 10, Opacity: .5},
		{Asset: "img1", W: 10, D: 10, Opacity: 2},
		{Asset: "img1", X: 5000, W: 10, D: 10, Opacity: .5},
	} {
		f = base()
		f.BaseMap = bm
		if e := validateStudioAssets(&f, lookup); e == nil {
			t.Fatalf("expected error for %+v", bm)
		}
	}
}

func TestStudioBaseMapPortableAndPublicationIsolation(t *testing.T) {
	source, target := onboardingFixture(t), onboardingFixture(t)
	admin := "onboard-admin"
	pic := portableSmallPNG(t)
	if _, e := source.db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", "draft-map", "synthetic-map.png", "texture", "image/png", pic, len(pic), "now"); e != nil {
		t.Fatal(e)
	}
	f := StudioFactory{Name: "portable map fixture", CellSize: 1, GroundColor: "#112233", BaseMap: &StudioBaseMap{Asset: "draft-map", X: -2, Z: 3, W: 15, D: 9, Opacity: .6, Locked: true}, Workshops: []StudioTile{{ID: "room", Kind: "workshop", Name: "bounded room", W: 10, D: 8, Color: "#778899", LocalBounds: true, AreaKind: "workshop", Devices: []StudioTile{}}, {ID: "parking", Kind: "workshop", Name: "flat parking", X: 15, W: 10, D: 8, Color: "#556677", Flat: true, AreaKind: "parking", Devices: []StudioTile{}}}}
	onboardCall(t, source, "POST", "/api/studio/factories", admin, f, 201, &f)
	onboardCall(t, source, "POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 0}, 200, nil)
	released, _, _, e := studioGetActive(source.db, f.ID)
	if e != nil || released.BaseMap != nil {
		t.Fatal("draft-only bottom map exposed", e)
	}
	var old StudioFactory
	onboardCall(t, source, "GET", "/api/studio/factories/"+f.ID, admin, nil, 200, &old)
	if old.BaseMap == nil || old.BaseMap.Asset != "draft-map" {
		t.Fatal("draft map lost")
	}
	route := "/api/studio/portable/" + f.ID
	var prev portableSummary
	portableCall(t, source, "GET", route+"/preview", admin, "", "", nil, 200, &prev)
	if prev.PackageVersion != portableGeometryVersion {
		t.Fatalf("version %d", prev.PackageVersion)
	}
	raw := portableCall(t, source, "GET", route+"/export?revision=1&visitRevision=0", admin, "", "", nil, 200, nil).Body.Bytes()
	var result portableResult
	portableCall(t, target, "POST", "/api/studio/portable/import", admin, "11112222333344445555666677778888", portableSHA(raw), raw, 201, &result)
	var imported StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+result.FactoryID, admin, nil, 200, &imported)
	if imported.BaseMap == nil || imported.BaseMap.Asset == "" || imported.BaseMap.Asset == "draft-map" || imported.BaseMap.ShowOnScreen || !imported.Workshops[0].LocalBounds || !imported.Workshops[1].Flat || imported.Workshops[1].Model != "" {
		t.Fatalf("portable geometry lost: %+v", imported)
	}
	f = old
	f.BaseMap.ShowOnScreen = true
	onboardCall(t, source, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	onboardCall(t, source, "POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 1}, 200, nil)
	live, _, _, e := studioGetActive(source.db, f.ID)
	if e != nil || live.BaseMap == nil || !live.BaseMap.ShowOnScreen {
		t.Fatal("explicit map publish lost", e)
	}
}
