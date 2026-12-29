package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestStudioPointCapacityAndCompactProjection(t *testing.T) {
	hide := false
	f := StudioFactory{Name: "synthetic capacity", CellSize: 1, GroundColor: "#82959b", Workshops: []StudioTile{{ID: "w", Name: "room", Kind: "workshop", W: 32, D: 18, Color: "#82959b", LocalBounds: true}}}
	for i := 0; i < 50; i++ {
		d := StudioTile{ID: fmt.Sprintf("d%d", i), Name: "device", Kind: "equipment", X: i%10*3 + 1, Z: i/10*3 + 1, W: 2, D: 2, Color: "#82959b"}
		for j := 0; j < 1000; j++ {
			d.Points = append(d.Points, StudioPoint{ID: fmt.Sprintf("p%d-%d", i, j), Name: "point", Source: "mqtt", SourceID: "main", Topic: "fixture", ClientID: "fixture", Group: "fixture", Key: fmt.Sprintf(" raw.%d", j), Display: &hide})
		}
		f.Workshops[0].Devices = append(f.Workshops[0].Devices, d)
	}
	validate := func() error { return validateStudioAssets(&f, func(string) string { return "" }) }
	if e := validate(); e != nil {
		t.Fatal(e)
	}
	d := &f.Workshops[0].Devices[0]
	d.Points = append(d.Points, StudioPoint{ID: "overflow", Name: "point", Source: "mqtt", Address: "fixture"})
	if e := validate(); e == nil || !strings.Contains(e.Error(), "1000") {
		t.Fatal(e)
	}
	d.Points = d.Points[:1000]
	f.Workshops[0].Points = []StudioPoint{{ID: "overflow", Name: "point", Source: "mqtt", Address: "fixture"}}
	if e := validate(); e == nil || !strings.Contains(e.Error(), "50000") {
		t.Fatal(e)
	}
	f.Workshops[0].Points = nil
	clone := cloneRuntimePointSlices(f)
	stripStudioMQTTBinding(&clone.Workshops[0].Devices[0].Points[0])
	if d.Points[0].Topic != "fixture" {
		t.Fatal("runtime redaction mutated cached document")
	}
	raw, e := json.Marshal(compactRuntime(f, StudioRelease{}, StudioHead{}, nil, "production"))
	if e != nil || len(raw) > 100000 || strings.Contains(string(raw), " raw.") || !strings.Contains(string(raw), "\"PointCount\":1000") || !strings.Contains(string(raw), "\"DisplayPointCount\":0") {
		t.Fatal(e, len(raw))
	}
	meta := runtimePointMetadata(d.Points)
	if len(meta) != 1000 || meta[0].Display == nil || *meta[0].Display {
		t.Fatal("point metadata lost display preference")
	}
}
