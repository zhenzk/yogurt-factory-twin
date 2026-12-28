package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"testing"
)

func spatialTile(id string) StudioTile {
	return StudioTile{ID: id, Name: id, Kind: "workshop", W: 4, D: 4, Color: "#718992"}
}

func spatialTestFactory(tiles ...StudioTile) StudioFactory {
	return StudioFactory{Name: "synthetic spatial test", CellSize: 1, GroundColor: "#123456", Workshops: tiles}
}

func spatialValidate(t *testing.T, f StudioFactory, ok bool) {
	t.Helper()
	err := validateStudioAssets(&f, studioBuiltinKind)
	if (err == nil) != ok {
		t.Fatalf("expected valid=%v, got %v: %+v", ok, err, f.Workshops)
	}
}

func TestStudioSpatialRoadAndOccupiedRange(t *testing.T) {
	road := spatialTile("road")
	road.X, road.Z, road.W, road.D = 0, 4, 20, 4
	road.AreaKind, road.Flat = "road", true
	bridge := spatialTile("bridge")
	bridge.X, bridge.Z, bridge.W, bridge.D = 8, 0, 3, 12
	bridge.AreaKind = "trestle"
	if !studioFootprintsOverlap(road, bridge) {
		t.Fatal("fixture must physically cross in the ground projection")
	}
	for _, tc := range []struct {
		name                                string
		base, height, clearance, roadHeight float64
		ok                                  bool
	}{
		{"legacy near ground remains blocked", 0, 0, 0, 0, false},
		{"visual offset cannot create clearance", 0, 0, 0, 0, false},
		{"raised but unknown volume", 5, 0, 0, 0, false},
		{"below default clearance", 4.699, 1, 0, 0, false},
		{"exact default clearance", 4.7, 1, 0, 0, true},
		{"well above road", 6, 2, 0, 0, true},
		{"thick explicit road prevents inadequate gap", 4.7, 1, 0, .5, false},
		{"custom illustrative clearance", 3.2, 1, 3, 0, true},
		{"custom clearance too little", 3.19, 1, 3, 0, false},
		{"invalid negative clearance", 5, 1, -.1, 0, false},
		{"invalid clearance too small", 5, 1, .49, 0, false},
		{"invalid clearance too large", 5, 1, 31, 0, false},
		{"invalid NaN", math.NaN(), 1, 0, 0, false},
		{"invalid infinite", 5, math.Inf(1), 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := road, bridge
			a.OccupancyHeight = tc.roadHeight
			b.Elevation, b.OccupancyHeight, b.RoadClearance = tc.base, tc.height, tc.clearance
			if tc.name == "visual offset cannot create clearance" {
				b.ModelY = 10
			}
			spatialValidate(t, spatialTestFactory(a, b), tc.ok)
		})
	}
	t.Run("ground car on existing flat legacy remains legal", func(t *testing.T) {
		car := bridge
		car.AreaKind = "vehicle"
		car.Model = "builtin:car"
		spatialValidate(t, spatialTestFactory(road, car), true)
		car.Elevation, car.OccupancyHeight = 1, 1
		spatialValidate(t, spatialTestFactory(road, car), false)
	})
	t.Run("raised flat or thick road rejected", func(t *testing.T) {
		a := road
		a.Elevation, a.OccupancyHeight = 1, 1
		spatialValidate(t, spatialTestFactory(a), false)
		a = road
		a.OccupancyHeight = 1.01
		spatialValidate(t, spatialTestFactory(a), false)
	})
	t.Run("ordinary vertically disjoint declared volumes", func(t *testing.T) {
		a, b := spatialTile("a"), spatialTile("b")
		a.OccupancyHeight = 3
		b.Elevation, b.OccupancyHeight = 3, 2
		spatialValidate(t, spatialTestFactory(a, b), true)
		b.Elevation = 2.99
		spatialValidate(t, spatialTestFactory(a, b), false)
		b.Elevation = 3
		a.OccupancyHeight = 0
		spatialValidate(t, spatialTestFactory(a, b), false)
	})
}

func spatialMultiFloorFixture() StudioTile {
	ws := spatialTile("ws")
	ws.W, ws.D = 12, 10
	ws.LocalBounds = true
	ws.Floors = []StudioFloor{{ID: "floor-1", Name: "一层", Elevation: 0, Height: 4}, {ID: "floor-2", Name: "二层", Elevation: 4, Height: 4}, {ID: "floor-3", Name: "三层", Elevation: 8, Height: 5}}
	for i, id := range []string{"dev-1", "dev-2", "dev-3"} {
		d := spatialTile(id)
		d.Kind = "equipment"
		d.X, d.Z, d.W, d.D = 2, 3, 2, 2
		d.FloorID = ws.Floors[i].ID
		d.Points = []StudioPoint{{ID: "reading", Name: id + " 独立点位", Unit: "℃", Source: "mqtt", Address: "synthetic/" + id}}
		ws.Devices = append(ws.Devices, d)
	}
	ws.Devices[0].FloorID = "" // old ground-level device stays unchanged
	return ws
}

func TestStudioSpatialFloorValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*StudioTile)
		ok    bool
	}{
		{"duplicate XY on separate floors", func(*StudioTile) {}, true},
		{"same floor remains collision", func(w *StudioTile) { w.Devices[1].FloorID = "floor-1" }, false},
		{"explicit 1F equals inherited 1F", func(w *StudioTile) { w.Devices[1].FloorID = "" }, false},
		{"same floor explicitly disjoint volumes", func(w *StudioTile) {
			w.Devices[1].FloorID = "floor-1"
			w.Devices[0].OccupancyHeight = 2
			w.Devices[1].Elevation, w.Devices[1].OccupancyHeight = 2, 2
		}, true},
		{"floor extent exceeded", func(w *StudioTile) { w.Devices[1].Elevation, w.Devices[1].OccupancyHeight = 3, 2 }, false},
		{"nested spatial clearance not accepted", func(w *StudioTile) { w.Devices[1].RoadClearance = 3 }, false},
		{"orphan floor removal rejected", func(w *StudioTile) { w.Floors = w.Floors[:2] }, false},
		{"floors overlap rejected", func(w *StudioTile) { w.Floors[1].Elevation = 3.5 }, false},
		{"floors duplicate ID rejected", func(w *StudioTile) { w.Floors[1].ID = "floor-1" }, false},
		{"invalid floor label", func(w *StudioTile) { w.Floors[1].Name = " " }, false},
		{"invalid floor ID", func(w *StudioTile) { w.Floors[1].ID = "bad floor" }, false},
		{"first floor base must zero", func(w *StudioTile) { w.Floors[0].Elevation = 1 }, false},
		{"unknown floor rejected", func(w *StudioTile) { w.Devices[1].FloorID = "unknown" }, false},
		{"floor metadata only on workshop", func(w *StudioTile) { w.Devices[1].Floors = append([]StudioFloor(nil), w.Floors...) }, false},
		{"floor over explicit building shell rejected", func(w *StudioTile) { w.OccupancyHeight = 12.9 }, false},
		{"floor top exact declared shell allowed", func(w *StudioTile) { w.OccupancyHeight = 13 }, true},
		{"device outside parent footprint rejected even on another floor", func(w *StudioTile) { w.Devices[2].X = 11 }, false},
		{"explicit floor bounds enforced even for former unrestricted workshop", func(w *StudioTile) { w.LocalBounds = false; w.Devices[2].X = 11 }, false},
		{"duplicate device identity across floors rejected", func(w *StudioTile) { w.Devices[1].ID = w.Devices[0].ID }, false},
		{"nonfinite floor value rejected", func(w *StudioTile) { w.Floors[2].Height = math.Inf(1) }, false},
		{"thirteen floors rejected", func(w *StudioTile) {
			for len(w.Floors) <= studioMaxFloors {
				w.Floors = append(w.Floors, StudioFloor{ID: "extra", Name: "额外层", Elevation: 20, Height: 2})
			}
		}, false},

		{"legacy no floor with nonblank floor ref rejected", func(w *StudioTile) { w.Floors = nil; w.Devices = w.Devices[1:] }, false},
		{"legacy no floor unchanged", func(w *StudioTile) { w.Floors = nil; w.Devices = w.Devices[:1] }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := spatialMultiFloorFixture()
			tc.alter(&w)
			spatialValidate(t, spatialTestFactory(w), tc.ok)
		})
	}
	t.Run("declared floors create effective building range", func(t *testing.T) {
		w, b := spatialMultiFloorFixture(), spatialTile("overhead")
		b.Elevation, b.OccupancyHeight = 13, 1
		spatialValidate(t, spatialTestFactory(w, b), true)
		b.Elevation = 12.99
		spatialValidate(t, spatialTestFactory(w, b), false)
	})
}

func TestStudioSpatialLegacyGeometryAndJSON(t *testing.T) {
	legacy := spatialTile("legacy")
	b, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"Elevation", "OccupancyHeight", "RoadClearance", "Floors", "FloorID"} {
		if bytes.Contains(b, []byte(k)) {
			t.Fatalf("legacy emitted new field %s", k)
		}
	}
	a, bound := spatialTile("w"), spatialTile("f")
	a.AreaKind, a.W, a.D = "wall", 10, 1
	bound.AreaKind, bound.W, bound.D = "fence", 1, 10
	bound.X, bound.Z = 9, 0
	bound.CenterOffsetX, bound.CenterOffsetZ = .5, .5
	// Existing exact corner shares endpoint at (10,.5).
	if !studioBoundaryEndJoint(a, bound, studioFootprintOf(a), studioFootprintOf(bound)) {
		t.Fatal("fixture did not match legacy corner")
	}
	bound.Elevation, bound.OccupancyHeight = 1, 1
	if studioBoundaryEndJoint(a, bound, studioFootprintOf(a), studioFootprintOf(bound)) {
		t.Fatal("cross-elevation wall end incorrectly joined")
	}
}

func TestStudioSpatialPublishAndReopen(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "onboard-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "onboard-view")
	t.Setenv("RENDER", "")
	dbPath := filepath.Join(t.TempDir(), "spatial.db")
	open := func() *Server {
		db, e := sql.Open("sqlite", dbPath)
		if e != nil {
			t.Fatal(e)
		}
		db.SetMaxOpenConns(1)
		s := &Server{db: db, root: filepath.Join("..", "..")}
		if e = s.initStudio(); e != nil {
			db.Close()
			t.Fatal(e)
		}
		return s
	}
	s := open()
	defer func() { s.db.Close() }()
	road := spatialTile("road")
	road.X, road.Z, road.W, road.D = 20, 0, 4, 20
	road.AreaKind, road.Flat = "road", true
	bridge := spatialTile("bridge")
	bridge.X, bridge.Z, bridge.W, bridge.D = 17, 8, 10, 2
	bridge.AreaKind = "trestle"
	bridge.Elevation, bridge.OccupancyHeight, bridge.RoadClearance = 5, 1, 4.5
	f := spatialTestFactory(spatialMultiFloorFixture(), road, bridge)
	admin, viewer := "onboard-admin", "onboard-view"
	onboardCall(t, s, "POST", "/api/studio/factories", admin, f, 201, &f)
	draft, release, run := "/api/studio/factories/"+f.ID, "/api/studio/releases/"+f.ID, "/api/studio/runtime/"+f.ID
	onboardCall(t, s, "POST", release, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision}, 200, nil)
	var reject StudioFactory
	raw, _ := json.Marshal(f)
	if e := json.Unmarshal(raw, &reject); e != nil {
		t.Fatal(e)
	}
	reject.Workshops[0].Floors = reject.Workshops[0].Floors[:2]
	onboardCall(t, s, "PUT", draft, admin, reject, 400, nil)
	s.db.Close()
	s = open()
	var published StudioRuntime
	onboardCall(t, s, "GET", run, viewer, nil, 200, &published)
	got := published.Factory
	if len(got.Workshops[0].Floors) != 3 || got.Workshops[0].Devices[0].FloorID != "" || got.Workshops[0].Devices[2].FloorID != "floor-3" || got.Workshops[2].Elevation != 5 || got.Workshops[2].RoadClearance != 4.5 || got.Workshops[2].OccupancyHeight != 1 {
		t.Fatalf("published spatial fields lost on reopen: %+v", got.Workshops)
	}
	for _, id := range []string{"dev-1", "dev-2", "dev-3"} {
		var points struct{ Readings []StudioReading }
		onboardCall(t, s, "GET", run+"/points?tile="+id+"&version=1", viewer, nil, 200, &points)
		if len(points.Readings) != 1 || points.Readings[0].Name != id+" 独立点位" || points.Readings[0].Value != nil {
			t.Fatalf("point crossed floor/device or fabricated: %+v", points)
		}
	}
	var stored StudioFactory
	onboardCall(t, s, "GET", draft, admin, nil, 200, &stored)
	if len(stored.Workshops[0].Floors) != 3 || stored.Workshops[0].Devices[1].Points[0].Address != "synthetic/dev-2" {
		t.Fatalf("failed request changed draft/point binding: %+v", stored)
	}
}

func TestStudioSchemaV6ToV7PreservesDocumentBytes(t *testing.T) {
	db := schemaTestDB(t)
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	schemaExec(t, db, "UPDATE studio_schema SET version=6 WHERE id=1")
	const draft = `{"ID":"f", "Name":"legacy", "Revision":2, "Workshops":[]}`
	const published = `{"ID":"f", "Name":"old release", "Revision":1, "Workshops":[]}`
	schemaExec(t, db, "INSERT INTO studio_factories VALUES('f','legacy',2,?,'date')", draft)
	schemaExec(t, db, "INSERT INTO studio_releases VALUES('f',1,1,?,'date','note')", published)
	if e := studioCheckSchemaVersion(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != 6 {
		t.Fatal("preflight mutated version")
	}
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	if schemaVersion(t, db) != studioSchemaVersion {
		t.Fatal("current schema not reached")
	}
	for q, want := range map[string]string{"SELECT document FROM studio_factories WHERE id='f'": draft, "SELECT document FROM studio_releases WHERE factory_id='f'": published} {
		var got string
		if e := db.QueryRow(q).Scan(&got); e != nil || got != want {
			t.Fatalf("migration rewrote old document: %q %v", got, e)
		}
	}
}
