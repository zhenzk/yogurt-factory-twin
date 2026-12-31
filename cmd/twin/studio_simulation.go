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
	// AgeSec is the data age for pushed live values (frozen on disconnect).
	AgeSec *int64 `json:",omitempty"`
	Value  *float64
	Alarm  bool
}
type StudioTagValue struct {
	Label, Unit     string
	Value           *float64
	Count, Expected int
	Quality         string
}
type StudioState struct {
	TileID, State, Mode, At            string
	PointCount, AlarmCount, ValidCount int
	Tag                                *StudioTagValue `json:",omitempty"`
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
		r.Alarm = mode == "alarm" || (p.AlarmEnabled && p.LegacyBehavior != "alarm" && (v < p.AlarmLow || v > p.AlarmHigh))
		if mode == "stale" {
			r.Alarm = false
		}
		if currentStudioValue(r) {
			result.State.ValidCount++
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

// Use the same scope and aggregation for production and both simulation modes.
func studioSummaryWithSampler(f StudioFactory, workshop string, sample func(StudioTile) StudioSample) ([]StudioState, bool) {
	states := []StudioState{}
	for _, w := range f.Workshops {
		if workshop != "" && (w.ID != workshop || w.Kind == "equipment") {
			continue
		}
		if workshop != "" {
			// Keep the original device order for older clients. The area row only
			// contains its own points, never the roll-up of the children.
			for _, d := range w.Devices {
				states = append(states, sample(d).State)
			}
			if len(w.Points) > 0 {
				states = append(states, sample(w).State)
			}
			return states, true
		}
		own := sample(w)
		state := own.State
		plan := runtimeStudioTag(w)
		plan.collect(own)
		latest, _ := time.Parse(time.RFC3339Nano, state.At)
		for _, d := range w.Devices {
			ds := sample(d)
			plan.collect(ds)
			v := ds.State
			state.PointCount += v.PointCount
			state.AlarmCount += v.AlarmCount
			state.ValidCount += v.ValidCount
			if statePriority(v.State) > statePriority(state.State) {
				state.State = v.State
				state.Mode = v.Mode
			}
			if tm, e := time.Parse(time.RFC3339Nano, v.At); e == nil && tm.After(latest) {
				latest = tm
				state.At = v.At
			}
		}
		state.Tag = plan.finish()
		states = append(states, state)
	}
	if workshop != "" {
		return nil, false
	}
	return states, true
}
