package main

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestStudioCIPVersionedIndustrialAsset(t *testing.T) {
	root := filepath.Join("..", "..")
	names := func(stem string) []string {
		t.Helper()
		b, e := os.ReadFile(filepath.Join(root, "assets", "glb", stem+".glb"))
		if e != nil {
			t.Fatal(e)
		}
		if e = studioCheckGLB(b); e != nil {
			t.Fatal(e)
		}
		n := binary.LittleEndian.Uint32(b[12:16])
		var d struct{ Nodes []struct{ Name string } }
		if e = json.Unmarshal(b[20:20+n], &d); e != nil {
			t.Fatal(e)
		}
		out := []string{}
		for _, v := range d.Nodes {
			out = append(out, v.Name)
		}
		return out
	}
	expect := []string{"CIP01_SkidFrame", "CIP01_AcidTank", "CIP01_AlkaliTank", "CIP01_HotWaterTank", "CIP01_PlateHeatExchanger", "CIP01_PumpSet", "CIP01_Piping", "CIP01_ValveGroup", "CIP01_Instruments"}
	for _, stem := range []string{"cip", "cip-realistic"} {
		got := names(stem)
		if len(got) != len(expect) {
			t.Fatal(stem, got)
		}
		unique := map[string]bool{}
		for _, n := range got {
			if unique[n] {
				t.Fatal("duplicate", n)
			}
			unique[n] = true
		}
		for _, n := range expect {
			if !unique[n] {
				t.Fatal(stem, n)
			}
		}
	}
	s := onboardingFixture(t)
	if e := s.seedStudioDemo(); e != nil {
		t.Fatal(e)
	}
	var old string
	if e := s.db.QueryRow("SELECT document FROM studio_releases WHERE factory_id=? AND version=1", studioExampleID).Scan(&old); e != nil {
		t.Fatal(e)
	}
	f, _, _, e := studioGetActive(s.db, studioExampleID)
	if e != nil {
		t.Fatal(e)
	}
	before := []StudioPoint{}
	target := ""
	for i := range f.Workshops {
		for j := range f.Workshops[i].Devices {
			d := &f.Workshops[i].Devices[j]
			if d.Model == "builtin:cip" {
				target = d.ID
				before = append(before, d.Points...)
				d.Model = "builtin:cip-realistic"
			}
		}
	}
	if target == "" || len(before) == 0 {
		t.Fatal("sample CIP not found")
	}
	path := "/api/studio/factories/" + studioExampleID
	onboardCall(t, s, "PUT", path, "onboard-admin", f, 200, nil)
	rel := "/api/studio/releases/" + studioExampleID
	onboardCall(t, s, "POST", rel, "onboard-admin", StudioReleaseRequest{Action: "publish", ExpectedRevision: 2, ExpectedGeneration: 1}, 200, nil)
	var oldAfter string
	if e = s.db.QueryRow("SELECT document FROM studio_releases WHERE factory_id=? AND version=1", studioExampleID).Scan(&oldAfter); e != nil || oldAfter != old {
		t.Fatal("historic release modified", e)
	}
	after, r, _, e := studioGetActive(s.db, studioExampleID)
	if e != nil || r.Version != 2 {
		t.Fatal(e, r.Version)
	}
	seen := false
	for _, w := range after.Workshops {
		for _, d := range w.Devices {
			if d.ID == target {
				seen = true
				if d.Model != "builtin:cip-realistic" || !reflect.DeepEqual(d.Points, before) {
					t.Fatal("point/node mapping changed")
				}
			}
		}
	}
	if !seen {
		t.Fatal("new variant not on published sample")
	}
}
