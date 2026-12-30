package main

import (
	"database/sql"
	"slices"
	"strings"
	"sync"
	"time"
)

// Two slots cover the common operator pattern of alternating an active line
// with a second published plant. Each slot owns its short-lived samples.
// Read the SQLite head on every request, including hits and rollbacks.
type studioRuntimeCache struct {
	mu sync.Mutex
	studioRuntimeSlot
	previous studioRuntimeSlot
}
type studioRuntimeSlot struct {
	id        string
	f         StudioFactory
	rel       StudioRelease
	head      StudioHead
	summaries map[string]runtimeSummaryEntry
	dashboard *dashboardRuntimeEntry
}
type runtimeSummaryEntry struct {
	at          time.Time
	states      []StudioState
	ok          bool
	sourceState string
}

func (slot *studioRuntimeSlot) matches(id string, h StudioHead) bool {
	return slot.id == id && slot.head.Generation == h.Generation && slot.head.ActiveVersion == h.ActiveVersion
}

// Caller holds c.mu. Do not move another project's samples into this slot.
func (c *studioRuntimeCache) lookup(id string, h StudioHead) *studioRuntimeSlot {
	if c.studioRuntimeSlot.matches(id, h) {
		return &c.studioRuntimeSlot
	}
	if c.previous.matches(id, h) {
		return &c.previous
	}
	return nil
}

func (s *Server) activeRuntimeSnapshot(id string) (StudioFactory, StudioRelease, StudioHead, error) {
	h, e := studioReadHead(s.db, id)
	if e != nil {
		return StudioFactory{}, StudioRelease{}, h, e
	}
	if h.ActiveVersion < 1 {
		return StudioFactory{}, StudioRelease{}, h, sql.ErrNoRows
	}
	c := &s.runtimeCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if slot := c.lookup(id, h); slot != nil {
		if slot == &c.previous {
			c.studioRuntimeSlot, c.previous = c.previous, c.studioRuntimeSlot
		}
		return c.f, c.rel, c.head, nil
	}
	f, rel, actual, e := studioGetActive(s.db, id)
	if e != nil {
		return f, rel, actual, e
	}
	if c.id != id {
		c.previous = c.studioRuntimeSlot
	}
	c.studioRuntimeSlot = studioRuntimeSlot{id: id, f: f, rel: rel, head: actual, summaries: map[string]runtimeSummaryEntry{}}
	return f, rel, actual, nil
}
func (s *Server) cachedRuntimeSummary(id string, h StudioHead, f StudioFactory, workshop string) ([]StudioState, bool) {
	if s.studioDemo {
		return s.studioSummary(f, workshop, time.Now().UTC())
	}
	c := &s.runtimeCache
	c.mu.Lock()
	defer c.mu.Unlock()
	slot := c.lookup(id, h)
	now := time.Now().UTC()
	sourceState := "stopped"
	if s.studioMQTTAllowed() {
		if client := s.studioMQTT.current(); client != nil {
			status := client.Status()
			sourceState = status.State + status.LastDisconnectedAt.String() + status.LastConnectedAt.String()
		}
	}
	if slot != nil {
		if v, ok := slot.summaries[workshop]; ok && now.Sub(v.at) < time.Second && v.sourceState == sourceState {
			return v.states, v.ok
		}
	}
	v, ok := s.studioSummary(f, workshop, now)
	if slot != nil && ok {
		if len(slot.summaries) >= 8 {
			slot.summaries = map[string]runtimeSummaryEntry{}
		}
		slot.summaries[workshop] = runtimeSummaryEntry{now, v, ok, sourceState}
	}
	return v, ok
}
func cloneRuntimePointSlices(f StudioFactory) StudioFactory {
	f.Workshops = slices.Clone(f.Workshops)
	for i := range f.Workshops {
		w := &f.Workshops[i]
		w.Points = slices.Clone(w.Points)
		w.Devices = slices.Clone(w.Devices)
		for j := range w.Devices {
			d := &w.Devices[j]
			d.Points = slices.Clone(d.Points)
		}
	}
	return f
}

type studioRuntimeLimits struct{ Low, High float64 }
type studioRuntimePoint struct {
	Limits               *studioRuntimeLimits `json:",omitempty"`
	ID, Name, Unit, Node string
	Display              *bool `json:",omitempty"`
}

func runtimePointMetadata(points []StudioPoint) []studioRuntimePoint {
	return runtimePointMetadataForMode(points, false)
}
func runtimePointMetadataForMode(points []StudioPoint, demo bool) []studioRuntimePoint {
	out := make([]studioRuntimePoint, 0, len(points))
	for _, p := range points {
		row := studioRuntimePoint{ID: p.ID, Name: p.Name, Unit: p.Unit, Node: p.Node, Display: p.Display}
		if p.AlarmEnabled && (demo && p.Source == "simulate" || !demo && p.Source == "mqtt" && studioMQTTHasTuple(p)) {
			row.Limits = &studioRuntimeLimits{Low: p.AlarmLow, High: p.AlarmHigh}
		}
		out = append(out, row)
	}
	return out
}

type studioCompactTile struct {
	StudioTile
	Devices                       []studioCompactTile
	PointCount, DisplayPointCount int
}

func compactRuntimeTile(t StudioTile) studioCompactTile {
	out := studioCompactTile{StudioTile: t, Devices: make([]studioCompactTile, 0, len(t.Devices)), PointCount: len(t.Points)}
	for _, p := range t.Points {
		if p.Display == nil || *p.Display {
			out.DisplayPointCount++
		}
	}
	out.Points = nil
	out.StudioTile.Devices = nil
	out.SimMode = ""
	out.SimSeed = 0
	out.SimCycleSec = 0
	for _, d := range t.Devices {
		out.Devices = append(out.Devices, compactRuntimeTile(d))
	}
	return out
}
func compactRuntime(f StudioFactory, rel StudioRelease, h StudioHead, assets []StudioAsset, mode string) any {
	type factory struct {
		StudioFactory
		Workshops []studioCompactTile
	}
	out := factory{StudioFactory: f, Workshops: make([]studioCompactTile, 0, len(f.Workshops))}
	out.StudioFactory.Workshops = nil
	for _, t := range f.Workshops {
		out.Workshops = append(out.Workshops, compactRuntimeTile(t))
	}
	return struct {
		Factory factory
		Release StudioRelease
		Head    StudioHead
		Assets  []StudioAsset
		Mode    string
		Sample  bool
	}{out, rel, h, assets, mode, strings.HasPrefix(f.ID, "sample-")}
}
