package main

import (
	"errors"
	"math"
	"time"
)

// Simulation is read-only, deterministic by timestamp, tile seed and point ID.
// No timers/goroutines per device and no requests to PLC, network broker or IoTDB.
type StudioReading struct {
	ID, Name, Unit, Source, Quality, At string
	CollectedAt                         string `json:",omitempty"`
	Value                               *float64
	Alarm                               bool
}
type StudioTagValue struct {
	Label, Unit string
	Value       *float64
	Count       int
}
type StudioState struct {
	TileID, State, Mode, At string
	PointCount, AlarmCount  int
	Tag                     *StudioTagValue `json:",omitempty"`
}

// computeStudioTag aggregates the tile's DataTag points from readings of the
// tile itself and its devices. No values -> Value nil (never invented).
func computeStudioTag(t StudioTile, readings []StudioReading) *StudioTagValue {
	if t.DataTag == nil || len(t.DataTag.PointIDs) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, id := range t.DataTag.PointIDs {
		want[id] = true
	}
	vals := []float64{}
	for _, r := range readings {
		if want[r.ID] && r.Value != nil {
			vals = append(vals, *r.Value)
		}
	}
	out := &StudioTagValue{Label: t.DataTag.Label, Unit: t.DataTag.Unit, Count: len(vals)}
	if len(vals) == 0 {
		return out
	}
	v := vals[0]
	switch t.DataTag.Formula {
	case "sum":
		v = 0
		for _, x := range vals {
			v += x
		}
	case "max":
		for _, x := range vals {
			v = math.Max(v, x)
		}
	case "min":
		for _, x := range vals {
			v = math.Min(v, x)
		}
	case "first":
	default: // avg
		v = 0
		for _, x := range vals {
			v += x
		}
		v /= float64(len(vals))
	}
	v = math.Round(v*100) / 100
	out.Value = &v
	return out
}

type StudioSample struct {
	State    StudioState
	Readings []StudioReading
}

func validateStudioSim(t StudioTile) error {
	switch t.SimMode {
	case "", "normal", "alarm", "offline", "stale", "cycle":
	default:
		return errors.New("未知模拟故障模式")
	}
	if t.SimSeed < 0 || t.SimSeed > 1000000000 {
		return errors.New("模拟种子必须为0–10亿整数")
	}
	if t.SimCycleSec != 0 && (t.SimCycleSec < 8 || t.SimCycleSec > 3600) {
		return errors.New("故障循环周期须为8–3600秒")
	}
	return nil
}
func studioMode(t StudioTile, now time.Time) string {
	mode := t.SimMode
	if mode == "" {
		return "normal"
	}
	if mode != "cycle" {
		return mode
	}
	period := t.SimCycleSec
	if period < 8 {
		period = 40
	}
	phase := ((now.Unix()+int64(t.SimSeed))%int64(period) + int64(period)) % int64(period)
	return []string{"normal", "alarm", "stale", "offline"}[int(phase*4/int64(period))]
}
func studioSimValueSeed(point StudioPoint, now time.Time, seed int) float64 {
	period := math.Max(2, point.PeriodSec)
	seconds := float64(now.UnixMilli()) / 1000
	phase := math.Mod(seconds, period) / period * 2 * math.Pi
	hash := uint32(seed)
	id := point.ID
	if point.LegacyPointID != "" {
		id = point.LegacyPointID
	}
	for _, c := range id {
		hash = hash*31 + uint32(c)
	}
	if point.LegacyBehavior == "alarm" || point.LegacyBehavior == "status" {
		return point.Base
	}
	amp := math.Min(point.Max-point.Base, point.Base-point.Min) * .8
	return math.Max(point.Min, math.Min(point.Max, math.Round((point.Base+amp*math.Sin(phase+float64(hash%360)*math.Pi/180))*100)/100))
}
func studioSimValue(point StudioPoint, now time.Time) float64 {
	return studioSimValueSeed(point, now, 0)
}
func simulateStudioTile(tile StudioTile, now time.Time) StudioSample {
	mode := studioMode(tile, now)
	stamp := now.UTC()
	result := StudioSample{State: StudioState{TileID: tile.ID, State: "unconfigured", Mode: mode, At: stamp.Format(time.RFC3339), PointCount: len(tile.Points)}, Readings: []StudioReading{}}
	sims := 0
	unconnected := 0
	for _, p := range tile.Points {
		r := StudioReading{ID: p.ID, Name: p.Name, Unit: p.Unit, Source: p.Source, Quality: "未连接"}
		if p.Source != "simulate" {
			unconnected++
			result.Readings = append(result.Readings, r)
			continue
		}
		sims++
		if mode == "offline" {
			r.Quality = "模拟离线"
			result.Readings = append(result.Readings, r)
			continue
		}
		sampleTime := stamp
		r.Quality = "模拟"
		if mode == "stale" {
			sampleTime = stamp.Truncate(time.Hour).Add(-time.Hour)
			r.Quality = "模拟陈旧"
		}
		v := studioSimValueSeed(p, sampleTime, tile.SimSeed)
		if mode == "alarm" {
			v = p.Max
		}
		r.Value = &v
		r.At = sampleTime.Format(time.RFC3339)
		r.Alarm = mode == "alarm" || (p.AlarmEnabled && p.LegacyBehavior != "alarm" && (v <= p.AlarmLow || v >= p.AlarmHigh))
		if mode == "stale" {
			r.Alarm = false
		}
		if r.Alarm {
			result.State.AlarmCount++
		}
		result.Readings = append(result.Readings, r)
	}
	if sims > 0 {
		result.State.State = mode
		if mode == "normal" && result.State.AlarmCount > 0 {
			result.State.State = "alarm"
		}
	} else if unconnected > 0 {
		result.State.State = "unconnected"
	}
	return result
}
func statePriority(s string) int {
	switch s {
	case "alarm":
		return 5
	case "offline":
		return 4
	case "stale":
		return 3
	case "normal":
		return 2
	case "unconnected":
		return 1
	}
	return 0
}
func simulateStudioSummary(f StudioFactory, workshop string, now time.Time) ([]StudioState, bool) {
	return studioSummaryWithSampler(f, workshop, func(t StudioTile) StudioSample { return simulateStudioTile(t, now) })
}
func studioSummaryWithSampler(f StudioFactory, workshop string, sample func(StudioTile) StudioSample) ([]StudioState, bool) {
	states := []StudioState{}
	if workshop != "" {
		for _, w := range f.Workshops {
			if w.ID != workshop || w.Kind == "equipment" {
				continue
			}
			for _, d := range w.Devices {
				states = append(states, sample(d).State)
			}
			return states, true
		}
		return nil, false
	}
	for _, w := range f.Workshops {
		own := sample(w)
		state := own.State
		readings := append([]StudioReading{}, own.Readings...)
		for _, d := range w.Devices {
			ds := sample(d)
			v := ds.State
			readings = append(readings, ds.Readings...)
			state.PointCount += v.PointCount
			state.AlarmCount += v.AlarmCount
			if statePriority(v.State) > statePriority(state.State) {
				state.State = v.State
				state.Mode = v.Mode
			}
		}
		state.Tag = computeStudioTag(w, readings)
		states = append(states, state)
	}
	return states, true
}
