package main

import (
	"database/sql"
	"slices"
	"strings"
	"sync"
	"time"
)

type studioRuntimeCache struct {
	mu        sync.Mutex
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
	if c.id == id && c.head.Generation == h.Generation && c.head.ActiveVersion == h.ActiveVersion {
		return c.f, c.rel, c.head, nil
	}
	f, rel, actual, e := studioGetActive(s.db, id)
	if e != nil {
		return f, rel, actual, e
	}
	c.id, c.f, c.rel, c.head = id, f, rel, actual
	c.summaries = map[string]runtimeSummaryEntry{}
	c.dashboard = nil
	return f, rel, actual, nil
}
func (s *Server) cachedRuntimeSummary(id string, h StudioHead, f StudioFactory, workshop string) ([]StudioState, bool) {
	if s.studioDemo {
		return s.studioSummary(f, workshop, time.Now().UTC())
	}
	c := &s.runtimeCache
	c.mu.Lock()
	defer c.mu.Unlock()
	cacheable := c.id == id && c.head.Generation == h.Generation && c.head.ActiveVersion == h.ActiveVersion
	now := time.Now().UTC()
	sourceState := "stopped"
	if s.studioMQTTAllowed() {
		if client := s.studioMQTT.current(); client != nil {
			status := client.Status()
			sourceState = status.State + status.LastDisconnectedAt.String() + status.LastConnectedAt.String()
		}
	}
	if cacheable {
		if v, ok := c.summaries[workshop]; ok && now.Sub(v.at) < time.Second && v.sourceState == sourceState {
			return v.states, v.ok
		}
	}
	v, ok := s.studioSummary(f, workshop, now)
	if cacheable && ok {
		if len(c.summaries) >= 8 {
			c.summaries = map[string]runtimeSummaryEntry{}
		}
		c.summaries[workshop] = runtimeSummaryEntry{now, v, ok, sourceState}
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

type studioRuntimePoint struct {
	ID, Name, Unit, Node string
	Display              *bool `json:",omitempty"`
}

func runtimePointMetadata(points []StudioPoint) []studioRuntimePoint {
	out := make([]studioRuntimePoint, 0, len(points))
	for _, p := range points {
		out = append(out, studioRuntimePoint{p.ID, p.Name, p.Unit, p.Node, p.Display})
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
