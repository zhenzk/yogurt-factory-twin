package main

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func gisFixture() StudioFactory {
	return StudioFactory{Name: "GIS synthetic", Description: "synthetic reference only", CellSize: 1, GroundColor: "#778899", Workshops: []StudioTile{},
		GeoReference: &StudioGeoReference{CRS: "WGS84", AnchorX: 2.5, AnchorZ: -3.75, Latitude: 1.23456, Longitude: 2.34567, NorthAngle: 37.5},
		Environment:  &StudioEnvironment{Preset: "overcast"},
		BaseMap:      &StudioBaseMap{Asset: studioConcreteTexture, X: -3, Z: 2, W: 8, D: 9, Opacity: .6, Rotation: 31.25, Hidden: true},
	}
}

func TestStudioGISValidation(t *testing.T) {
	s := onboardingFixture(t)
	if e := s.validateStudio(func() *StudioFactory { f := gisFixture(); return &f }()); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*StudioFactory){
		func(f *StudioFactory) { f.GeoReference.CRS = "EPSG:3857" },
		func(f *StudioFactory) { f.GeoReference.CRS = "local" },
		func(f *StudioFactory) { f.GeoReference.Latitude = 85.1 },
		func(f *StudioFactory) { f.GeoReference.Longitude = -180.01 },
		func(f *StudioFactory) { f.GeoReference.NorthAngle = 181 },
		func(f *StudioFactory) { f.GeoReference.AnchorX = 10000001 },
		func(f *StudioFactory) { f.GeoReference.AnchorZ = math.Inf(1) },
		func(f *StudioFactory) { f.BaseMap.Rotation = math.NaN() },
		func(f *StudioFactory) { f.BaseMap.Rotation = -180.1 },
		func(f *StudioFactory) { f.Environment.Preset = "http://not-a-preset.invalid" },
	} {
		f := gisFixture()
		change(&f)
		if s.validateStudio(&f) == nil {
			t.Fatalf("invalid GIS accepted: %+v %+v %+v", f.GeoReference, f.BaseMap, f.Environment)
		}
	}
	f := gisFixture()
	f.GeoReference.CRS = "local"
	f.GeoReference.Latitude = 0
	f.GeoReference.Longitude = 0
	if e := s.validateStudio(&f); e != nil {
		t.Fatal(e)
	}
}

func TestStudioGISPublicDemoLocationGuard(t *testing.T) {
	t.Setenv("RENDER", "true")
	f := gisFixture()
	if validateStudioGeo(&f) == nil {
		t.Fatal("public Render must not retain WGS84 geolocation")
	}
	f.GeoReference.CRS = "local"
	f.GeoReference.Latitude = 0
	f.GeoReference.Longitude = 0
	if err := validateStudioGeo(&f); err != nil {
		t.Fatal(err)
	}
}

func TestStudioGISPublishPrivacyAndPortable(t *testing.T) {
	source, target := onboardingFixture(t), onboardingFixture(t)
	const admin, viewer = "onboard-admin", "onboard-view"
	f := gisFixture()
	onboardCall(t, source, "POST", "/api/studio/factories", admin, f, 201, &f)
	source.ai = &studioAI{}
	aiInput, ae := source.sceneAIContextFor(f.ID, sceneAIRequest{Revision: f.Revision, Scope: "factory"})
	if ae != nil {
		t.Fatal(ae)
	}
	ctx, _ := json.Marshal(aiInput.context)
	for _, key := range []string{"GeoReference", "BaseMap", "1.23456", "2.34567", "Latitude", "Longitude", "AnchorX", "NorthAngle"} {
		if bytes.Contains(ctx, []byte(key)) {
			t.Fatalf("GIS leaked into AI context: %s", key)
		}
	}
	draft := "/api/studio/factories/" + f.ID
	release := "/api/studio/releases/" + f.ID
	runtime := "/api/studio/runtime/" + f.ID
	onboardCall(t, source, "POST", release, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision}, 200, nil)
	var first StudioRuntime
	onboardCall(t, source, "GET", runtime, viewer, nil, 200, &first)
	if first.Factory.GeoReference != nil || first.Factory.BaseMap != nil || first.Factory.Environment == nil || first.Factory.Environment.Preset != "overcast" {
		t.Fatal("private unapproved fields in published runtime")
	}
	// First release bytes stay unchanged after later explicit disclosure.
	var firstRaw string
	if e := source.db.QueryRow("SELECT document FROM studio_releases WHERE factory_id=? AND version=1", f.ID).Scan(&firstRaw); e != nil {
		t.Fatal(e)
	}
	f.GeoReference.ShowOnScreen = true
	f.BaseMap.ShowOnScreen = true
	onboardCall(t, source, "PUT", draft, admin, f, 200, &f)
	onboardCall(t, source, "POST", release, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 1}, 200, nil)
	var second StudioRuntime
	onboardCall(t, source, "GET", runtime, viewer, nil, 200, &second)
	if second.Factory.GeoReference == nil || *second.Factory.GeoReference != *f.GeoReference || second.Factory.BaseMap == nil || second.Factory.BaseMap.Hidden || second.Factory.BaseMap.Rotation != f.BaseMap.Rotation || second.Factory.BaseMap.Asset != f.BaseMap.Asset || !second.Factory.BaseMap.ShowOnScreen {
		t.Fatal("approved GIS geometry did not publish")
	}
	var verify string
	if e := source.db.QueryRow("SELECT document FROM studio_releases WHERE factory_id=? AND version=1", f.ID).Scan(&verify); e != nil || verify != firstRaw {
		t.Fatal("old release changed")
	}
	proj, e := source.visitProject(source.db, f, StudioVisitConfig{Title: "Synthetic visit"}, "", true, false)
	if e != nil {
		t.Fatal(e)
	}
	pub, _ := json.Marshal(proj)
	for _, key := range []string{"GeoReference", "BaseMap", "1.23456", "2.34567", "Latitude", "Longitude"} {
		if bytes.Contains(pub, []byte(key)) {
			t.Fatalf("visitor GIS leak: %s", key)
		}
	}
	pp := "/api/studio/portable/" + f.ID
	var preview portableSummary
	portableCall(t, source, "GET", pp+"/preview", admin, "", "", nil, 200, &preview)
	if preview.PackageVersion != 4 || !strings.Contains(strings.Join(preview.Warnings, " "), "敏感位置") {
		t.Fatal(preview)
	}
	raw := portableCall(t, source, "GET", pp+"/export?revision=2&visitRevision=0", admin, "", "", nil, 200, nil).Body.Bytes()
	p, e := portableDecode(raw)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []int{1, 2, 3} {
		m := p.Manifest
		m.PackageVersion = v
		b, _ := json.Marshal(m)
		if _, e := portableDecodeManifest(b); e == nil {
			t.Fatal("GIS downgrade accepted")
		}
	}
	// BaseMap Rotation is already a legal tile field in v2/v3, but not legal
	// on a map object until v4, including an explicitly supplied zero value.
	m := p.Manifest
	m.PackageVersion = 3
	m.Factory.GeoReference = nil
	m.Factory.Environment = nil
	m.Factory.BaseMap.Hidden = false
	b, _ := json.Marshal(m)
	if _, e := portableDecodeManifest(b); e == nil {
		t.Fatal("old map rotation accepted")
	}
	var result portableResult
	portableCall(t, target, "POST", "/api/studio/portable/import", admin, strings.Repeat("4", 32), portableSHA(raw), raw, 201, &result)
	var dest StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+result.FactoryID, admin, nil, 200, &dest)
	if dest.ID == f.ID || dest.GeoReference == nil || *dest.GeoReference != *f.GeoReference || dest.BaseMap == nil || dest.BaseMap.Rotation != 31.25 || !dest.BaseMap.Hidden || dest.Environment == nil || *dest.Environment != *f.Environment || dest.CellSize != f.CellSize {
		t.Fatalf("GIS package lost fields %+v", dest)
	}
	if onboardCount(t, target, "SELECT count(*) FROM studio_release_heads") != 0 {
		t.Fatal("package bypassed publication")
	}
}

func TestStudioSchemaV7ToCurrentPreservesBytes(t *testing.T) {
	db := schemaTestDB(t)
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	schemaExec(t, db, "DROP TRIGGER studio_asset_thumbnail_delete")
	schemaExec(t, db, "DROP TABLE studio_asset_thumbnails")
	schemaExec(t, db, "UPDATE studio_schema SET version=7 WHERE id=1")
	const raw = `{"ID":"f","Name":"old spatial", "Workshops":[]}`
	schemaExec(t, db, "INSERT INTO studio_factories VALUES('f','old',1,?,'date')", raw)
	schemaExec(t, db, "INSERT INTO studio_releases VALUES('f',1,1,?,'date','note')", raw)
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != studioSchemaVersion {
		t.Fatal("current schema not reached")
	}
	for _, q := range []string{"SELECT document FROM studio_factories WHERE id='f'", "SELECT document FROM studio_releases WHERE factory_id='f'"} {
		var got string
		if e := db.QueryRow(q).Scan(&got); e != nil || got != raw {
			t.Fatal("schema rewrite", got, e)
		}
	}
}
