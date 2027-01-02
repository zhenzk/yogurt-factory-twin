package main

import "testing"

// Medium-typed connections (docs/DESIGN_STANDARD.md): known media pass,
// unknown media are rejected, historical empty-medium links stay valid,
// and the same pair may carry two different media.
func TestConnectionMediumValidation(t *testing.T) {
	tiles := []StudioTile{{ID: "a"}, {ID: "b"}}
	for _, m := range []string{"", "material", "steam", "chilled-water", "compressed-air", "cip", "logistics"} {
		links := []StudioConnection{{From: "a", To: "b", Kind: "pipe", Medium: m}}
		if e := validateStudioConnections(links, tiles); e != nil {
			t.Fatalf("medium %q should validate: %v", m, e)
		}
	}
	if e := validateStudioConnections([]StudioConnection{{From: "a", To: "b", Kind: "pipe", Medium: "hot-oil"}}, tiles); e == nil {
		t.Fatal("unknown medium must be rejected")
	}
	pair := []StudioConnection{
		{From: "a", To: "b", Kind: "pipe", Medium: "material"},
		{From: "a", To: "b", Kind: "pipe", Medium: "cip"},
	}
	if e := validateStudioConnections(pair, tiles); e != nil {
		t.Fatalf("same pair with two media should validate: %v", e)
	}
	dup := []StudioConnection{pair[0], pair[0]}
	if e := validateStudioConnections(dup, tiles); e == nil {
		t.Fatal("exact duplicate connection must be rejected")
	}
}
