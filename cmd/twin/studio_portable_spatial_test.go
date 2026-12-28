package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestPortableV3SpatialAcrossInstances(t *testing.T) {
	source, target := onboardingFixture(t), onboardingFixture(t)
	const admin = "onboard-admin"
	var c studioOnboardingResponse
	onboardCall(t, source, "POST", "/api/studio/onboarding", admin, studioOnboardingRequest{Mode: "sample", Name: "Spatial transfer", CellSize: 10, RequestID: strings.Repeat("9", 32)}, 201, &c)
	f := c.Factory
	w := &f.Workshops[0]
	w.Floors = []StudioFloor{{ID: "private-floor-a", Name: "private level A", Elevation: 0, Height: 4}, {ID: "private-floor-b", Name: "private level B", Elevation: 4, Height: 4}, {ID: "private-floor-c", Name: "private level C", Elevation: 8, Height: 4}}
	w.OccupancyHeight = 12
	w.RoadClearance = 6
	d := &w.Devices[0]
	d.FloorID = w.Floors[1].ID
	d.OccupancyHeight = 2
	d.Elevation = .5
	d.Points = []StudioPoint{{ID: "private-point-v3", Name: "private-marker-v3", Source: "mqtt", Address: "private-topic-v3"}}
	onboardCall(t, source, "PUT", "/api/studio/factories/"+f.ID, admin, f, 200, &f)
	pp := "/api/studio/portable/" + f.ID
	var preview portableSummary
	portableCall(t, source, "GET", pp+"/preview", admin, "", "", nil, 200, &preview)
	if preview.PackageVersion != 3 {
		t.Fatalf("version=%d", preview.PackageVersion)
	}
	raw := portableCall(t, source, "GET", pp+"/export?revision=2&visitRevision=1", admin, "", "", nil, 200, nil).Body.Bytes()
	p, e := portableDecode(raw)
	if e != nil {
		t.Fatal(e)
	}
	m := p.Manifest
	doc, _ := json.Marshal(m)
	for _, private := range []string{f.ID, w.ID, d.ID, "private-point-v3", "private-marker-v3", "private-topic-v3", "Points"} {
		if bytes.Contains(doc, []byte(private)) {
			t.Fatalf("manifest leaks %s", private)
		}
	}
	for _, v := range []int{1, 2} {
		downgrade := m
		downgrade.PackageVersion = v
		if portableValidateManifest(downgrade) == nil {
			t.Fatal("spatial downgrade accepted")
		}
		bad, _ := json.Marshal(downgrade)
		if _, e := portableDecodeManifest(bad); e == nil {
			t.Fatal("spatial wire downgrade accepted")
		}
	}
	var result portableResult
	portableCall(t, target, "POST", "/api/studio/portable/import", admin, strings.Repeat("6", 32), portableSHA(raw), raw, 201, &result)
	var dest StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+result.FactoryID, admin, nil, 200, &dest)
	nw, nd := dest.Workshops[0], dest.Workshops[0].Devices[0]
	if dest.ID == f.ID || nw.ID == w.ID || nd.ID == d.ID || len(nw.Floors) != 3 || nw.Floors[1] != w.Floors[1] || nw.OccupancyHeight != 12 || nw.RoadClearance != 6 || nd.FloorID != w.Floors[1].ID || nd.Elevation != .5 || nd.OccupancyHeight != 2 || len(nd.Points) != 0 {
		t.Fatalf("invalid spatial transfer: %+v %+v", nw, nd)
	}
	if _, e := source.sceneAIContextFor(f.ID, sceneAIRequest{Revision: f.Revision, Scope: "workshop", WorkshopID: w.ID}); e == nil {
		t.Fatal("multi-floor AI context accepted")
	}
	if _, e := applySceneCommand(&dest, []byte(`{"op":"setTransform","id":"`+nd.ID+`","x":2}`)); e == nil {
		t.Fatal("legacy command changed floor-scoped device")
	}
	cVisit := StudioVisitConfig{Stops: []StudioVisitStop{{ID: w.ID, Name: "Approved workshop"}, {ID: d.ID, Name: "Approved device"}}, Route: []string{w.ID}, Title: "Public tour"}
	proj, e := source.visitProject(source.db, f, cVisit, w.ID, true, false)
	if e != nil {
		t.Fatal(e)
	}
	public, _ := json.Marshal(proj)
	for _, private := range []string{"private-floor-b", "private level B", "private-topic-v3", "RoadClearance", w.Devices[1].ID} {
		if bytes.Contains(public, []byte(private)) {
			t.Fatalf("visitor leaks %s", private)
		}
	}
	pw := proj.Factory.Workshops[0]
	if len(pw.Floors) != 3 || len(pw.Devices) != 1 || pw.Devices[0].FloorID != "floor-2" || pw.Floors[1].Elevation != 4 || pw.Devices[0].Elevation != .5 {
		t.Fatalf("visitor geometry wrong %+v", pw)
	}
}
