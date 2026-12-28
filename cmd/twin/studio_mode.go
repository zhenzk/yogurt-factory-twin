package main

import "time"

// Production is the fail-closed default. Only server startup may enable demo.
func (s *Server) studioModeName() string {
	if s.studioDemo {
		return "demo"
	}
	return "production"
}
func stripStudioDemoProfile(t *StudioTile) {
	t.SimMode = ""
	t.SimSeed, t.SimCycleSec = 0, 0
	for i := range t.Points {
		p := &t.Points[i]
		if p.Source == "simulate" {
			p.Source = "unconnected"
		}
		p.Min, p.Max, p.Base, p.PeriodSec, p.AlarmLow, p.AlarmHigh = 0, 0, 0, 0, 0, 0
		p.AlarmEnabled = false
	}
}

// Layout data and point names remain useful; never emit invented sample times,
// status, values or alarms when no actual acquisition has been configured.
func productionStudioTile(t StudioTile) StudioSample {
	state := StudioState{TileID: t.ID, State: "unconfigured", Mode: "production", PointCount: len(t.Points)}
	readings := []StudioReading{}
	if len(t.Points) > 0 {
		state.State = "unconnected"
	}
	for _, p := range t.Points {
		source := p.Source
		if source == "simulate" {
			source = "unconnected"
		}
		readings = append(readings, StudioReading{ID: p.ID, Name: p.Name, Unit: p.Unit, Source: source, Quality: "未接入"})
	}
	return StudioSample{State: state, Readings: readings}
}
func (s *Server) studioSample(t StudioTile, now time.Time) StudioSample {
	if s.studioDemo {
		if s.studioMock != nil {
			sample := mockOffline()
			if hasStudioMockPoints(t) {
				sample = s.studioMock.sample()
			}
			return mockStudioTile(t, sample)
		}
		return simulateStudioTile(t, now)
	}
	return s.productionMQTTTile(t)
}
func (s *Server) studioSummary(f StudioFactory, workshop string, now time.Time) ([]StudioState, bool) {
	if s.studioDemo {
		if s.studioMock != nil {
			sample := mockOffline()
			read := false
			return studioSummaryWithSampler(f, workshop, func(t StudioTile) StudioSample {
				if !read && hasStudioMockPoints(t) {
					sample = s.studioMock.sample()
					read = true
				}
				return mockStudioTile(t, sample)
			})
		}
		return simulateStudioSummary(f, workshop, now)
	}
	states := []StudioState{}
	if workshop != "" {
		for _, w := range f.Workshops {
			if w.ID != workshop || w.Kind == "equipment" {
				continue
			}
			for _, d := range w.Devices {
				states = append(states, s.productionMQTTTile(d).State)
			}
			return states, true
		}
		return nil, false
	}
	for _, w := range f.Workshops {
		own := s.productionMQTTTile(w)
		state := own.State
		readings := append([]StudioReading{}, own.Readings...)
		latest, _ := time.Parse(time.RFC3339Nano, state.At)
		for _, d := range w.Devices {
			ds := s.productionMQTTTile(d)
			st := ds.State
			readings = append(readings, ds.Readings...)
			state.PointCount += st.PointCount
			state.AlarmCount += st.AlarmCount
			if statePriority(st.State) > statePriority(state.State) {
				state.State = st.State
			}
			if tm, e := time.Parse(time.RFC3339Nano, st.At); e == nil && tm.After(latest) {
				latest = tm
			}
		}
		state.At = mqttTime(latest)
		state.Tag = computeStudioTag(w, readings)
		states = append(states, state)
	}
	return states, true
}
