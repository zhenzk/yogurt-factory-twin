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
