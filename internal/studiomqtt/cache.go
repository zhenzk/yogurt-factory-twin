package studiomqtt

import (
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	QualityOnline      = "online"
	QualityStale       = "stale"
	QualityOffline     = "offline"
	QualityUnconnected = "unconnected"
)

type PointKey struct {
	SourceID string `json:"sourceID"`
	Topic    string `json:"topic"`
	ClientID string `json:"clientID"`
	Group    string `json:"group"`
	Key      string `json:"key"`
}
type Reading struct {
	PointKey
	Quality    string    `json:"quality"`
	Value      *float64  `json:"value"`               // only fresh, connected data; nil is not zero
	LastValue  *float64  `json:"lastValue,omitempty"` // actual previous receipt, diagnostics only
	SourceTime time.Time `json:"sourceTime"`
	ReceivedAt time.Time `json:"receivedAt"`
}
type GroupInfo struct {
	SourceID   string `json:"sourceID"`
	Topic      string `json:"topic"`
	ClientID   string `json:"clientID"`
	Group      string `json:"group"`
	PointCount int    `json:"pointCount"`
}
type Status struct {
	SourceID           string    `json:"sourceID"`
	State              string    `json:"state"`
	Connected          bool      `json:"connected"`
	Started            bool      `json:"started"`
	TestOK             bool      `json:"testOK,omitempty"`
	TestedAt           time.Time `json:"testedAt"`
	LastConnectedAt    time.Time `json:"lastConnectedAt"`
	LastDisconnectedAt time.Time `json:"lastDisconnectedAt"`
	LastMessageAt      time.Time `json:"lastMessageAt"`
	LastErrorCode      string    `json:"lastErrorCode,omitempty"`
	Attempts           uint64    `json:"attempts"`
	Disconnects        uint64    `json:"disconnects"`
	ReceivedPackets    uint64    `json:"receivedPackets"`
	AcceptedPackets    uint64    `json:"acceptedPackets"`
	RejectedPackets    uint64    `json:"rejectedPackets"`
	DuplicatePackets   uint64    `json:"duplicatePackets"`
	Records            int       `json:"records"`
	Streams            int       `json:"streams"`
}
type streamKey struct{ topic, client string }
type streamValue struct{ source, received time.Time }
type cachedPoint struct {
	value            float64
	number           string
	source, received time.Time
	epoch            uint64
}
type dataCache struct {
	mu         sync.RWMutex
	cfg        Config
	points     map[PointKey]cachedPoint
	streams    map[streamKey]streamValue
	status     Status
	epoch      uint64
	lastPrune  time.Time
	keys       []PointKey
	indexMu    sync.Mutex
	keyVersion uint64
}

func newDataCache(cfg Config) *dataCache {
	cfg.Username = ""
	cfg.Password = ""
	cfg.RootCAPEM = nil
	return &dataCache{cfg: cfg, points: map[PointKey]cachedPoint{}, streams: map[streamKey]streamValue{}, status: Status{SourceID: cfg.SourceID, State: "stopped"}}
}
func (c *dataCache) setState(state, code string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.State == "stopping" && state != "stopped" {
		return
	}
	if c.status.Connected && state != "online" {
		c.status.LastDisconnectedAt = time.Now().UTC()
		if state == "reconnecting" {
			c.status.Disconnects++
		}
	}
	c.status.State = state
	c.status.Connected = state == "online"
	c.status.Started = state != "stopped"
	c.status.LastErrorCode = code
}
func (c *dataCache) beginAttempt() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.status.Attempts++
	if c.status.State != "stopping" {
		c.status.State = "connecting"
		c.status.Started = true
		c.status.Connected = false
	}
}
func (c *dataCache) connected() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.State == "stopping" || c.status.State == "stopped" {
		return 0
	}
	c.epoch++
	c.status.State = "online"
	c.status.Connected = true
	c.status.Started = true
	c.status.LastConnectedAt = time.Now().UTC()
	c.status.LastErrorCode = ""
	return c.epoch
}
func (c *dataCache) reject(epoch uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch != 0 && epoch == c.epoch && c.status.Connected {
		c.status.ReceivedPackets++
		c.status.RejectedPackets++
	}
}
func (c *dataCache) ingest(epoch uint64, topic string, payload []byte, received time.Time, retained bool) error {
	if !matches(c.cfg.Filters, topic) {
		c.reject(epoch)
		return ErrWrongTopic
	}
	if retained && !c.cfg.AllowRetained {
		c.reject(epoch)
		return ErrInvalidPayload
	}
	env, e := ParseEnvelope(payload, received, c.cfg.MaxPastAge, c.cfg.FutureSkew)
	if e != nil {
		c.reject(epoch)
		return e
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch == 0 || epoch != c.epoch || !c.status.Connected {
		return ErrInactive
	}
	c.status.ReceivedPackets++
	fail := func(e error) error { c.status.RejectedPackets++; return e }
	stream := streamKey{topic, env.ClientID}
	if c.lastPrune.IsZero() || received.Sub(c.lastPrune) >= time.Minute {
		c.pruneLocked(received)
	}
	if prior, ok := c.streams[stream]; ok && env.SourceTime.Before(prior.source) {
		return fail(ErrOutOfOrder)
	}
	updates := 0
	newCount := 0
	for _, p := range env.Points {
		k := PointKey{c.cfg.SourceID, topic, env.ClientID, p.Group, p.Key}
		if old, ok := c.points[k]; ok {
			if env.SourceTime.Before(old.source) {
				return fail(ErrOutOfOrder)
			}
			if env.SourceTime.Equal(old.source) {
				if old.number != p.number {
					return fail(ErrTimestampConflict)
				}
				continue
			}
		} else {
			newCount++
		}
		updates++
	}
	if updates == 0 {
		c.status.DuplicatePackets++
		return nil
	}
	_, streamExists := c.streams[stream]
	if len(c.points)+newCount > c.cfg.MaxRecords || (!streamExists && len(c.streams) >= c.cfg.MaxStreams) {
		// Do not evict recent records or re-count after changes mid-batch.
		// Expired records are reclaimed on the periodic prune above.
		return fail(ErrCacheFull)
	}
	for _, p := range env.Points {
		k := PointKey{c.cfg.SourceID, topic, env.ClientID, p.Group, p.Key}
		if old, ok := c.points[k]; ok && env.SourceTime.Equal(old.source) {
			continue
		}
		c.points[k] = cachedPoint{p.Value, p.number, env.SourceTime, received.UTC(), epoch}
	}
	if newCount > 0 {
		c.keys = nil
		c.keyVersion++
	}
	c.streams[stream] = streamValue{env.SourceTime, received.UTC()}
	c.status.AcceptedPackets++
	c.status.LastMessageAt = received.UTC()
	return nil
}
func (c *dataCache) pruneLocked(now time.Time) {
	// Retention is configured >= MaxPastAge, so expiration cannot cause
	// currently accepted-but-older frames to reappear after watermark removal.
	cutoff := now.Add(-c.cfg.Retention)
	for k, v := range c.points {
		if v.received.Before(cutoff) {
			delete(c.points, k)
			c.keys = nil
			c.keyVersion++
		}
	}
	for k, v := range c.streams {
		if v.received.Before(cutoff) {
			delete(c.streams, k)
		}
	}
	c.lastPrune = now
}
func (c *dataCache) snapshot() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := c.status
	s.Records = len(c.points)
	s.Streams = len(c.streams)
	return s
}
func (c *dataCache) lookup(k PointKey, now time.Time) Reading {
	r := Reading{PointKey: k, Quality: QualityUnconnected}
	if k.SourceID != c.cfg.SourceID {
		return r
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	v, ok := c.points[k]
	if ok {
		last := v.value
		r.LastValue = &last
		r.ReceivedAt = v.received
		r.SourceTime = v.source
	}
	if c.status.State == "stopped" || c.status.State == "stopping" {
		return r
	}
	if !c.status.Connected {
		r.Quality = QualityOffline
		return r
	}
	if !ok {
		return r
	}
	if v.epoch != c.epoch || now.Sub(v.received) > c.cfg.StaleAfter || now.Sub(v.source) > c.cfg.StaleAfter || now.Before(v.received.Add(-c.cfg.FutureSkew)) {
		r.Quality = QualityStale
		return r
	}
	fresh := v.value
	r.Value = &fresh
	r.Quality = QualityOnline
	return r
}

// DiscoverFilter retains all exact tuple strings. Query is a case-insensitive
// substring, never used as a normalized identity.
type DiscoverFilter struct {
	SourceID, Topic, ClientID, Group, Query string
}

func (c *dataCache) sortedKeys() []PointKey {
	c.indexMu.Lock()
	defer c.indexMu.Unlock()
	c.mu.RLock()
	if c.keys != nil {
		keys := c.keys
		c.mu.RUnlock()
		return keys
	}
	version := c.keyVersion
	keys := make([]PointKey, 0, len(c.points))
	for k := range c.points {
		keys = append(keys, k)
	}
	c.mu.RUnlock()
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.Topic != b.Topic {
			return a.Topic < b.Topic
		}
		if a.ClientID != b.ClientID {
			return a.ClientID < b.ClientID
		}
		if a.Group != b.Group {
			return a.Group < b.Group
		}
		return a.Key < b.Key
	})
	c.mu.Lock()
	if c.keyVersion == version {
		c.keys = keys
	}
	c.mu.Unlock()
	return keys
}
func (f DiscoverFilter) match(k PointKey) bool {
	return (f.SourceID == "" || f.SourceID == k.SourceID) && (f.Topic == "" || f.Topic == k.Topic) && (f.ClientID == "" || f.ClientID == k.ClientID) && (f.Group == "" || f.Group == k.Group)
}
func (f DiscoverFilter) matchText(k PointKey, query string, groupOnly bool) bool {
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(k.Group), query) || strings.Contains(strings.ToLower(k.Topic), query) || strings.Contains(strings.ToLower(k.ClientID), query) || strings.Contains(strings.ToLower(k.SourceID), query) || (!groupOnly && strings.Contains(strings.ToLower(k.Key), query))
}
func (c *dataCache) discoverPage(f DiscoverFilter, offset, limit int) ([]PointKey, int) {
	out := []PointKey{}
	if limit < 1 || offset < 0 {
		return out, 0
	}
	if limit > 2000 {
		limit = 2000
	}
	q := strings.ToLower(f.Query)
	total := 0
	for _, k := range c.sortedKeys() {
		if !f.match(k) || !f.matchText(k, q, false) {
			continue
		}
		if total >= offset && len(out) < limit {
			out = append(out, k)
		}
		total++
	}
	return out, total
}
func (c *dataCache) groupsPage(f DiscoverFilter, offset, limit int) ([]GroupInfo, int) {
	out := []GroupInfo{}
	if limit < 1 || offset < 0 {
		return out, 0
	}
	if limit > 2000 {
		limit = 2000
	}
	q := strings.ToLower(f.Query)
	var current GroupInfo
	total := 0
	flush := func() {
		if current.PointCount == 0 {
			return
		}
		if total >= offset && len(out) < limit {
			out = append(out, current)
		}
		total++
	}
	for _, k := range c.sortedKeys() {
		if !f.match(k) || !f.matchText(k, q, true) {
			continue
		}
		if current.PointCount > 0 && (current.Topic != k.Topic || current.ClientID != k.ClientID || current.Group != k.Group) {
			flush()
			current = GroupInfo{}
		}
		if current.PointCount == 0 {
			current = GroupInfo{SourceID: k.SourceID, Topic: k.Topic, ClientID: k.ClientID, Group: k.Group}
		}
		current.PointCount++
	}
	flush()
	return out, total
}
func (c *dataCache) discover(limit int) []PointKey {
	a, _ := c.discoverPage(DiscoverFilter{}, 0, limit)
	return a
}
func (c *dataCache) groups(limit int) []GroupInfo {
	if limit > 512 {
		limit = 512
	}
	a, _ := c.groupsPage(DiscoverFilter{}, 0, limit)
	return a
}
