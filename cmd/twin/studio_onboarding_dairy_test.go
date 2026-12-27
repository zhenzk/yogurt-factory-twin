package main

import (
	"strings"
	"testing"
)

func TestStudioOnboardingDairyLifecycle(t *testing.T) {
	source := onboardingFixture(t)
	target := onboardingFixture(t)
	const admin = "onboard-admin"
	const viewer = "onboard-view"
	path := "/api/studio/onboarding"
	key := strings.Repeat("d", 32)
	req := studioOnboardingRequest{Mode: "dairy", Name: "虚构乳品教学", Description: "不保留的私有描述", CellSize: 10, RequestID: key}
	onboardCall(t, source, "POST", path, viewer, req, 403, nil)
	var out studioOnboardingResponse
	onboardCall(t, source, "POST", path, admin, req, 201, &out)
	f, p := out.Factory, out.Progress
	if out.Existing || f.ID != "sample-dairy-"+key || f.Description != onboardingDairyDescription || p.Mode != "dairy" || p.WorkshopCount != 3 || p.DeviceCount != 16 || p.ObjectCount != 19 || p.ModelReadyCount != 19 || p.UniqueModelCount != 19 || p.ThumbnailCount != 19 || p.VisitStopCount != 19 || p.VisitRouteCount != 3 || p.VisitState != "off" || p.Next != "publish" || p.ActiveVersion != 0 || p.VisitBound {
		t.Fatalf("unexpected dairy draft/progress: %+v", p)
	}
	if strings.Contains(f.Description, req.Description) {
		t.Fatal("private description unexpectedly retained")
	}
	for i, w := range f.Workshops {
		if w.Kind != "workshop" || len(w.Devices) != []int{7, 5, 4}[i] || len(w.Points) != 0 || w.SimMode != "" {
			t.Fatal("workshop inconsistent", w)
		}
		for _, d := range w.Devices {
			if d.X < 0 || d.Z < 0 || float64(d.X+d.W) > float64(w.W)*f.CellSize || float64(d.Z+d.D) > float64(w.D)*f.CellSize {
				t.Fatal("generic placement outside illustrative envelope", d)
			}
			if d.Kind != "equipment" || !strings.HasPrefix(d.Name, "示意") || d.Model == "" || len(d.Points) != 0 || d.SimMode != "" || d.SimCycleSec != 0 || d.SimSeed != 0 {
				t.Fatal("nonillustrative/telemetry-bearing model", d)
			}
		}
	}
	runtime, visit, config := "/api/studio/runtime/"+f.ID, "/api/studio/visit/"+f.ID, "/api/studio/visit-config/"+f.ID
	onboardCall(t, source, "GET", runtime, viewer, nil, 404, nil)
	onboardCall(t, source, "GET", visit, "", nil, 404, nil)
	if onboardCount(t, source, "SELECT count(*) FROM studio_releases") != 0 || onboardCount(t, source, "SELECT count(*) FROM studio_release_heads") != 0 || onboardCount(t, source, "SELECT count(*) FROM studio_visits WHERE enabled=0 AND release_version=0 AND release_generation=0") != 1 {
		t.Fatal("draft automatically published")
	}
	// Stable request id works across all three UI modes, without overwriting
	// sample provenance or adding new database rows.
	for _, mode := range []string{"blank", "sample", "dairy"} {
		req.Mode = mode
		req.Name = "different"
		req.CellSize = 1
		var replay studioOnboardingResponse
		onboardCall(t, source, "POST", path, admin, req, 200, &replay)
		if !replay.Existing || replay.Factory.ID != f.ID || replay.Factory.Name != f.Name || replay.Progress.Mode != "dairy" {
			t.Fatal("cross-preset replay changed factory")
		}
	}
	if onboardCount(t, source, "SELECT count(*) FROM studio_factories") != 1 || onboardCount(t, source, "SELECT count(*) FROM studio_audit") != 2 {
		t.Fatal("replayed request wrote rows")
	}
	var cfg studioVisitAdminResponse
	onboardCall(t, source, "GET", config, admin, nil, 200, &cfg)
	if !cfg.Config.Illustrative || len(cfg.Config.Route) != 3 || len(cfg.Config.Stops) != 19 || cfg.Published.Enabled {
		t.Fatal("wrong unbound visit draft")
	}
	for _, stop := range cfg.Config.Stops {
		if !stop.Illustrative || stop.Name == "" || stop.Purpose == "" {
			t.Fatal("missing draft explanation", stop)
		}
	}
	onboardCall(t, source, "POST", "/api/studio/releases/"+f.ID, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: 1, ExpectedGeneration: 0}, 200, nil)
	var run StudioRuntime
	onboardCall(t, source, "GET", runtime, viewer, nil, 200, &run)
	if !run.Sample {
		t.Fatal("runtime lost permanent sample provenance")
	}
	onboardCall(t, source, "GET", visit, "", nil, 404, nil)
	c := cfg.Config
	c.ReleaseVersion = 1
	c.ReleaseGeneration = 1
	onboardCall(t, source, "POST", config+"/preview", admin, c, 200, nil)
	onboardCall(t, source, "PUT", config, admin, c, 200, &cfg)
	c = cfg.Config
	onboardCall(t, source, "POST", config+"/publish", admin, map[string]any{"Revision": c.Revision, "ReleaseVersion": 1, "ReleaseGeneration": 1, "ApproveAssets": true}, 200, &cfg)
	var projection studioVisitProjection
	onboardCall(t, source, "GET", visit, "", nil, 200, &projection)
	if !projection.Visit.Sample || len(projection.Factory.Workshops) != 3 || len(projection.Visit.Stops) != 19 || len(projection.Visit.Route) != 3 {
		t.Fatal("approved projection wrong")
	}
	// Export the existing draft; independent empty target imports without
	// reinstating either the business publication or visitor approval.
	pp := "/api/studio/portable/" + f.ID
	var preview portableSummary
	portableCall(t, source, "GET", pp+"/preview", admin, "", "", nil, 200, &preview)
	if !preview.Sample || preview.DeviceCount != 16 || preview.VisitRouteCount != 3 {
		t.Fatal("portable source provenance missing", preview)
	}
	raw := portableCall(t, source, "GET", pp+"/export?revision=1&visitRevision=2", admin, "", "", nil, 200, nil).Body.Bytes()
	var pre portableSummary
	portableCall(t, target, "POST", "/api/studio/portable/preflight", admin, "", "", raw, 200, &pre)
	if !pre.Sample || pre.DeviceCount != 16 || pre.WorkshopCount != 3 {
		t.Fatal("portable preview lost dairy scope")
	}
	var result portableResult
	portableCall(t, target, "POST", "/api/studio/portable/import", admin, strings.Repeat("a", 32), portableSHA(raw), raw, 201, &result)
	if result.FactoryID == f.ID || !strings.HasPrefix(result.FactoryID, "sample-") {
		t.Fatal("import provenance or new identity missing")
	}
	var imported StudioFactory
	onboardCall(t, target, "GET", "/api/studio/factories/"+result.FactoryID, admin, nil, 200, &imported)
	if len(imported.Workshops) != 3 || len(imported.Workshops[0].Devices) != 7 || len(imported.Workshops[1].Devices) != 5 || len(imported.Workshops[2].Devices) != 4 {
		t.Fatal("independent import changed layout")
	}
	onboardCall(t, target, "GET", "/api/studio/runtime/"+result.FactoryID, viewer, nil, 404, nil)
	onboardCall(t, target, "GET", "/api/studio/visit/"+result.FactoryID, "", nil, 404, nil)
	onboardCall(t, target, "GET", "/api/studio/visit-config/"+result.FactoryID, admin, nil, 200, &cfg)
	if cfg.Published.Enabled || cfg.Config.ReleaseVersion != 0 || cfg.Config.ReleaseGeneration != 0 || len(cfg.Config.Stops) != 19 || len(cfg.Config.Route) != 3 || cfg.Config.Route[0] != imported.Workshops[0].ID {
		t.Fatal("import leaked approval or lost remapped route")
	}
	// Source remains published and independent of import.
	onboardCall(t, source, "GET", visit, "", nil, 200, nil)
}

func TestStudioOnboardingDairyGeometryAllAllowedGridSizes(t *testing.T) {
	for _, cell := range []float64{1, 2.5, 10, 100} {
		f, v := onboardingDairyFactory(studioOnboardingRequest{Mode: "dairy", Name: "教学", CellSize: cell, RequestID: strings.Repeat("f", 32)})
		if err := validateStudioAssets(&f, studioBuiltinKind); err != nil {
			t.Fatal(cell, err)
		}
		if err := visitValidate(*v, f, false); err != nil {
			t.Fatal(cell, err)
		}
		for _, w := range f.Workshops {
			for _, d := range w.Devices {
				if float64(d.X+d.W) > float64(w.W)*cell || float64(d.Z+d.D) > float64(w.D)*cell {
					t.Fatal("illustrative envelope mismatch", cell, d)
				}
			}
		}
	}
}
