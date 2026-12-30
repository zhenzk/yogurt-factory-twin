package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Optional synthetic-only read adapter. The one allowed destination is a numeric
// loopback port and fixed GET path. There is no target/address/credential payload,
// redirect, proxy, write method or production fallback.
type StudioMockReading struct {
	Schema   int
	Quality  string
	Fraction *float64
	At       string
	Alarm    bool
}
type studioMockHTTP struct {
	url    string
	client *http.Client
	mu     sync.Mutex
	next   time.Time
	cached StudioMockReading
}

func newStudioMockHTTP(raw string) (*studioMockHTTP, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || strconv.Itoa(port) != raw || port < 1024 || port > 65535 {
		return nil, fmt.Errorf("TWIN_STUDIO_MOCK_HTTP_PORT must be a numeric loopback port 1024–65535")
	}
	transport := &http.Transport{
		Proxy: nil, DialContext: (&net.Dialer{Timeout: 350 * time.Millisecond}).DialContext,
		MaxConnsPerHost: 1, MaxIdleConns: 1, MaxIdleConnsPerHost: 1, IdleConnTimeout: 5 * time.Second,
		ResponseHeaderTimeout: 550 * time.Millisecond, MaxResponseHeaderBytes: 8 << 10,
		DisableCompression: true,
	}
	return &studioMockHTTP{
		url:    fmt.Sprintf("http://127.0.0.1:%d/v1/synthetic-sample", port),
		client: &http.Client{Transport: transport, Timeout: 750 * time.Millisecond, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}
func (a *studioMockHTTP) close()     { a.client.CloseIdleConnections() }
func mockOffline() StudioMockReading { return StudioMockReading{Schema: 1, Quality: "offline"} }
func (a *studioMockHTTP) sample() StudioMockReading {
	// Share one bounded in-flight fetch, cache including failures for 350ms only.
	a.mu.Lock()
	defer a.mu.Unlock()
	if time.Now().Before(a.next) {
		return a.cached
	}
	v := a.fetch()
	a.cached = v
	a.next = time.Now().Add(350 * time.Millisecond)
	return v
}
func (a *studioMockHTTP) fetch() StudioMockReading {
	unavailable := mockOffline()
	req, err := http.NewRequest(http.MethodGet, a.url, nil)
	if err != nil {
		return unavailable
	}
	req.Header.Set("Accept", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return unavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "application/json") {
		return unavailable
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || len(body) > 4096 {
		return unavailable
	}
	if !studioMockStrictJSON(body) {
		return unavailable
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var v StudioMockReading
	if dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF || v.Schema != 1 {
		return unavailable
	}
	if v.Quality == "offline" {
		return unavailable
	}
	if v.Quality != "good" && v.Quality != "stale" {
		return unavailable
	}
	if v.Fraction == nil || math.IsNaN(*v.Fraction) || math.IsInf(*v.Fraction, 0) || *v.Fraction < 0 || *v.Fraction > 1 {
		return unavailable
	}
	stamp, err := time.Parse(time.RFC3339Nano, v.At)
	if err != nil || stamp.After(time.Now().Add(2*time.Second)) || time.Since(stamp) > 24*time.Hour {
		return unavailable
	}
	if time.Since(stamp) > 10*time.Second {
		v.Quality = "stale"
	}
	if v.Quality == "stale" {
		v.Alarm = false
	}
	v.At = stamp.UTC().Format(time.RFC3339Nano)
	return v
}
func hasStudioMockPoints(t StudioTile) bool {
	for _, p := range t.Points {
		if p.Source == "simulate" {
			return true
		}
	}
	return false
}
func mockStudioTile(t StudioTile, sample StudioMockReading) StudioSample {
	state := StudioState{TileID: t.ID, State: "unconfigured", Mode: "http-mock", PointCount: len(t.Points)}
	readings := []StudioReading{}
	sims := 0
	for _, p := range t.Points {
		r := StudioReading{ID: p.ID, Name: p.Name, Unit: p.Unit, Source: p.Source, Quality: "未连接"}
		if p.Source == "simulate" {
			sims++
			r.Quality = "模拟HTTP离线"
			if sample.Quality != "offline" && sample.Fraction != nil {
				v := math.Round((p.Min+(p.Max-p.Min)*(*sample.Fraction))*100) / 100
				r.Value = &v
				r.At = sample.At
				r.Quality = "模拟HTTP"
				r.Alarm = sample.Alarm || (p.AlarmEnabled && (v < p.AlarmLow || v > p.AlarmHigh))
				if sample.Quality == "stale" {
					r.Quality = "模拟HTTP陈旧"
					r.Alarm = false
				}
				if currentStudioValue(r) {
					state.ValidCount++
				}
				if r.Alarm {
					state.AlarmCount++
				}
			}
		}
		readings = append(readings, r)
	}
	if len(readings) > 0 {
		state.State = "unconnected"
	}
	if sims > 0 {
		state.At = sample.At
		switch sample.Quality {
		case "good":
			state.State = "normal"
			if state.AlarmCount > 0 {
				state.State = "alarm"
			}
		case "stale":
			state.State = "stale"
		default:
			state.State = "offline"
			state.At = ""
		}
	}
	return StudioSample{State: state, Readings: readings}
}

// The mock is a fixed, flat protocol. Reject duplicate keys (including a
// valid field following an invalid one), case variants, nulls and unknown fields.
func studioMockStrictJSON(body []byte) bool {
	d := json.NewDecoder(bytes.NewReader(body))
	first, e := d.Token()
	if e != nil || first != json.Delim('{') {
		return false
	}
	keys := map[string]bool{}
	for d.More() {
		tok, e := d.Token()
		key, ok := tok.(string)
		if e != nil || !ok || keys[key] {
			return false
		}
		switch key {
		case "Schema", "Quality", "Fraction", "At", "Alarm":
		default:
			return false
		}
		keys[key] = true
		var raw json.RawMessage
		if d.Decode(&raw) != nil || string(bytes.TrimSpace(raw)) == "null" {
			return false
		}
	}
	last, e := d.Token()
	if e != nil || last != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return false
	}
	return len(keys) == 5
}
