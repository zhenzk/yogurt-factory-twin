package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"math"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// Place the chosen design long-axis endpoint at an exact grid coordinate;
// preserve integer X/Z and the same nine-digit offsets as the browser editor.
func boundaryFixture(id, kind string, w, d, rotation, side int, px, pz float64) StudioTile {
	t := StudioTile{ID: id, Name: id, Kind: "workshop", AreaKind: kind, W: w, D: d, Rotation: rotation, Color: "#879694"}
	angle := float64(rotation) * math.Pi / 180
	dx, dz := math.Cos(angle), -math.Sin(angle)
	if w < d {
		dx, dz = math.Sin(angle), math.Cos(angle)
	}
	x := px - float64(side*max(w, d))/2*dx - float64(w)/2
	z := pz - float64(side*max(w, d))/2*dz - float64(d)/2
	t.X, t.Z = int(math.Round(x)), int(math.Round(z))
	t.CenterOffsetX = math.Round((x-float64(t.X))*1e9) / 1e9
	t.CenterOffsetZ = math.Round((z-float64(t.Z))*1e9) / 1e9
	return t
}

func TestStudioBoundaryEndpointCornerClassification(t *testing.T) {
	const x, z = 48.25, 2.5
	wall := boundaryFixture("wall", "wall", 97, 1, 0, 1, x, z)
	for _, tc := range []struct {
		name        string
		other       StudioTile
		wantJoint   bool
		wantOverlap bool
	}{
		{"mixed ninety", boundaryFixture("f", "fence", 1, 46, 0, -1, x, z), true, false},
		{"mixed sixty", boundaryFixture("f", "fence", 46, 2, 60, -1, x, z), true, false},
		{"same wall", boundaryFixture("w2", "wall", 46, 2, 45, -1, x, z), true, false},
		{"opposite straight", boundaryFixture("f", "fence", 46, 1, 0, -1, x, z), true, false},
		{"same direction", boundaryFixture("f", "fence", 46, 1, 0, 1, x, z), false, true},
		{"too narrow outward angle", boundaryFixture("f", "fence", 46, 2, 20, 1, x, z), false, true},
		{"not quite coincident", boundaryFixture("f", "fence", 1, 46, 0, -1, x-.002, z), false, true},
		{"crosses middle", boundaryFixture("f", "fence", 46, 1, 90, 1, x-10, z-5), false, true},
		{"wrong area gate", boundaryFixture("g", "gate", 1, 46, 0, -1, x, z), false, true},
		{"road not boundary", boundaryFixture("r", "road", 1, 46, 0, -1, x, z), false, true},
		{"piperack not boundary", boundaryFixture("r", "piperack", 1, 46, 0, -1, x, z), false, true},
		{"trestle not boundary", boundaryFixture("r", "trestle", 1, 46, 0, -1, x, z), false, true},
		{"square area", boundaryFixture("f", "fence", 2, 2, 90, -1, x, z), false, true},
		{"short wider than allowed", boundaryFixture("f", "fence", 3, 5, 0, -1, x, z), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := studioBoundaryEndJoint(wall, tc.other, studioFootprintOf(wall), studioFootprintOf(tc.other)); got != tc.wantJoint {
				t.Fatalf("joint: got %v want %v", got, tc.wantJoint)
			}
			if got := studioFootprintsOverlap(wall, tc.other); got != tc.wantOverlap {
				t.Fatalf("overlap: got %v want %v", got, tc.wantOverlap)
			}
			if got := studioFootprintsOverlap(tc.other, wall); got != tc.wantOverlap {
				t.Fatalf("symmetric overlap: got %v want %v", got, tc.wantOverlap)
			}
		})
	}
	// Arbitrary rotation and either axis, independent model source/height/scale.
	a := boundaryFixture("rotated", "fence", 97, 2, 37, 1, x, z)
	b := boundaryFixture("custom", "fence", 1, 47, 37, -1, x, z)
	a.Model, b.Model = "custom-one", "custom-two"
	a.ModelY, b.ModelY, b.ModelScale = .2, .5, 1.5
	if !studioBoundaryEndJoint(a, b, studioFootprintOf(a), studioFootprintOf(b)) || studioFootprintsOverlap(a, b) {
		t.Fatal("37/127-degree custom boundary corner should be accepted")
	}
	// A device accidentally retaining old boundary category metadata is not a region connection.
	misclassified := boundaryFixture("device", "fence", 1, 46, 0, -1, x, z)
	misclassified.Kind = "equipment"
	if studioBoundaryEndJoint(wall, misclassified, studioFootprintOf(wall), studioFootprintOf(misclassified)) || !studioFootprintsOverlap(wall, misclassified) {
		t.Fatal("an equipment object must not gain the boundary overlap allowance")
	}
	// Existing precise offsets are both part of the footprint.
	a.PositionOffsetX, a.CenterOffsetX = .025, a.CenterOffsetX-.025
	if studioFootprintsOverlap(a, b) {
		t.Fatal("combined precise offset broke joint")
	}
}

func TestStudioBoundaryJointSavePublishReopen(t *testing.T) {
	t.Setenv("TWIN_ADMIN_TOKEN", "onboard-admin")
	t.Setenv("TWIN_VIEW_TOKEN", "onboard-view")
	t.Setenv("RENDER", "")
	path := filepath.Join(t.TempDir(), "synthetic-boundary.db")
	root := filepath.Join("..", "..")
	open := func() *Server {
		t.Helper()
		db, e := sql.Open("sqlite", path)
		if e != nil {
			t.Fatal(e)
		}
		db.SetMaxOpenConns(1)
		s := &Server{db: db, root: root}
		if e = s.initStudio(); e != nil {
			db.Close()
			t.Fatal(e)
		}
		return s
	}
	s := open()
	defer func() { _ = s.db.Close() }()
	upload := func(name string) StudioAsset {
		t.Helper()
		doc, bin := studioTestGLBDoc()
		glb := studioTestGLBFromDoc(doc, bin)
		r := httptest.NewRequest("POST", "http://127.0.0.1:8080/api/studio/assets?kind=model&name="+name, bytes.NewReader(glb))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Origin", "http://127.0.0.1:8080")
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("X-Twin-Token", "onboard-admin")
		w := httptest.NewRecorder()
		s.route(w, r)
		if w.Code != 201 {
			t.Fatalf("asset upload status %d: %s", w.Code, w.Body.String())
		}
		var asset StudioAsset
		if e := json.Unmarshal(w.Body.Bytes(), &asset); e != nil {
			t.Fatal(e)
		}
		return asset
	}
	one, two := upload("fixture-fence.glb"), upload("fixture-fence-2.glb")
	a := boundaryFixture("boundary-wall", "wall", 97, 1, 0, -1, .25, 2.5)
	b := boundaryFixture("boundary-left", "fence", 1, 46, 0, -1, .25, 2.5)
	c := boundaryFixture("boundary-right", "fence", 1, 47, 0, -1, 97.25, 2.5)
	b.Model, c.Model = one.ID, two.ID
	f := StudioFactory{Name: "Synthetic boundary corner test", CellSize: 1, GroundColor: "#123456", Workshops: []StudioTile{a, b, c}}
	onboardCall(t, s, "POST", "/api/studio/factories", "onboard-admin", f, 201, &f)
	pathDraft, pathRelease := "/api/studio/factories/"+f.ID, "/api/studio/releases/"+f.ID
	// A near but unmatched crossing must still fail saving.
	bad := f
	bad.Workshops = append([]StudioTile(nil), f.Workshops...)
	bad.Workshops[1].CenterOffsetX += .01
	onboardCall(t, s, "PUT", pathDraft, "onboard-admin", bad, 400, nil)
	// Independently edit the right fence only, same end kept coincident.
	f.Workshops[2] = boundaryFixture(c.ID, "fence", 1, 47, 37, -1, 97.25, 2.5)
	f.Workshops[2].Model = two.ID
	onboardCall(t, s, "PUT", pathDraft, "onboard-admin", f, 200, &f)
	onboardCall(t, s, "POST", pathRelease, "onboard-admin", StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision}, 200, nil)
	if e := s.db.Close(); e != nil {
		t.Fatal(e)
	}
	s = open()
	var after StudioFactory
	onboardCall(t, s, "GET", pathDraft, "onboard-admin", nil, 200, &after)
	var run StudioRuntime
	onboardCall(t, s, "GET", "/api/studio/runtime/"+f.ID, "onboard-view", nil, 200, &run)
	for _, tiles := range [][]StudioTile{after.Workshops, run.Factory.Workshops} {
		if len(tiles) != 3 || tiles[0].ID != a.ID || tiles[1].ID != b.ID || tiles[2].ID != c.ID || tiles[1].Model != one.ID || tiles[2].Model != two.ID || tiles[2].Rotation != 37 || !studioBoundaryEndJoint(tiles[0], tiles[1], studioFootprintOf(tiles[0]), studioFootprintOf(tiles[1])) || !studioBoundaryEndJoint(tiles[0], tiles[2], studioFootprintOf(tiles[0]), studioFootprintOf(tiles[2])) {
			t.Fatalf("independent objects, model refs, or endpoint changed after restart: %+v", tiles)
		}
	}
}
