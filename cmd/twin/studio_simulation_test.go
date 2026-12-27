package main

import (
	"testing"
	"time"
)

func TestStudioSimulationFaults(t *testing.T) {
	p := StudioPoint{ID: "temp", Name: "温度", Unit: "℃", Source: "simulate", Min: 0, Max: 100, Base: 50, PeriodSec: 20, AlarmEnabled: true, AlarmLow: 0, AlarmHigh: 100}
	tile := StudioTile{ID: "a", Points: []StudioPoint{p, {ID: "un", Name: "真实", Source: "mqtt", Address: "not-connected"}}, SimSeed: 123}
	at := time.Unix(1700000100, 0).UTC()
	a := simulateStudioTile(tile, at)
	b := simulateStudioTile(tile, at)
	if a.State.State != "normal" || a.Readings[0].Value == nil || *a.Readings[0].Value != *b.Readings[0].Value || a.Readings[1].Quality != "未连接" || a.Readings[1].Value != nil {
		t.Fatal(a, b)
	}
	tile.SimMode = "alarm"
	a = simulateStudioTile(tile, at)
	if a.State.State != "alarm" || a.State.AlarmCount != 1 || !a.Readings[0].Alarm || *a.Readings[0].Value != 100 {
		t.Fatal(a)
	}
	tile.SimMode = "offline"
	a = simulateStudioTile(tile, at)
	if a.State.State != "offline" || a.Readings[0].Value != nil || a.Readings[0].At != "" {
		t.Fatal(a)
	}
	tile.SimMode = "stale"
	a = simulateStudioTile(tile, at)
	b = simulateStudioTile(tile, at.Add(time.Second))
	ts, e := time.Parse(time.RFC3339, a.Readings[0].At)
	if e != nil || at.Sub(ts) < time.Hour || a.Readings[0].At != b.Readings[0].At || *a.Readings[0].Value != *b.Readings[0].Value || a.State.State != "stale" {
		t.Fatal(a, b)
	}
	tile.SimMode = "cycle"
	tile.SimCycleSec = 40
	tile.SimSeed = 0
	for i, want := range []string{"normal", "alarm", "stale", "offline"} {
		v := simulateStudioTile(tile, time.Unix(4000+int64(i*10), 0))
		if v.State.State != want {
			t.Fatal(i, v.State)
		}
	}
	tile.SimMode = "alarm"
	f := StudioFactory{Workshops: []StudioTile{{ID: "w", Kind: "workshop", Devices: []StudioTile{tile}}}}
	ss, ok := simulateStudioSummary(f, "", at)
	if !ok || len(ss) != 1 || ss[0].State != "alarm" || ss[0].AlarmCount != 1 {
		t.Fatal(ss)
	}
	if _, ok := simulateStudioSummary(f, "not-existing", at); ok {
		t.Fatal("missing workshop accepted")
	}
	tile.SimMode = "bad"
	if validateStudioSim(tile) == nil {
		t.Fatal("unknown fault accepted")
	}
}
