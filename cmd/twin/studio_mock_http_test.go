package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStudioMockHTTPReadOnly(t *testing.T) {
	var calls atomic.Int32
	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/v1/synthetic-sample" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" || r.ContentLength != 0 {
			t.Errorf("unexpected outbound request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		if mode.Load() == 4 {
			http.Redirect(w, r, "/must-not-follow", 302)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		f := 0.25
		payload := StudioMockReading{Schema: 1, Quality: "good", Fraction: &f, At: time.Now().UTC().Format(time.RFC3339Nano)}
		switch mode.Load() {
		case 1:
			payload.At = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
			payload.Alarm = true
		case 2:
			payload.Alarm = true
		case 3:
			fmt.Fprint(w, strings.Repeat("x", 4097))
			return
		case 5:
			payload.At = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()
	parsed, _ := url.Parse(srv.URL)
	a, err := newStudioMockHTTP(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	d := StudioTile{ID: "fixture", Points: []StudioPoint{{ID: "private-point", Name: "local only", Source: "simulate", Min: 0, Max: 100}}}
	prod := &Server{studioMock: a}
	r := prod.studioSample(d, time.Now())
	if r.State.State != "unconnected" || r.Readings[0].Value != nil || calls.Load() != 0 {
		t.Fatal("production called mock")
	}
	demo := &Server{studioDemo: true, studioMock: a}
	get := func(m int32) StudioSample {
		mode.Store(m)
		a.mu.Lock()
		a.next = time.Time{}
		a.mu.Unlock()
		return demo.studioSample(d, time.Now())
	}
	r = get(0)
	if r.State.State != "normal" || *r.Readings[0].Value != 25 || r.Readings[0].Quality != "模拟HTTP" {
		t.Fatal(r)
	}
	r = get(1)
	if r.State.State != "stale" || r.Readings[0].Alarm || r.State.AlarmCount != 0 {
		t.Fatal(r)
	}
	r = get(2)
	if r.State.State != "alarm" || !r.Readings[0].Alarm {
		t.Fatal(r)
	}
	for _, m := range []int32{3, 4, 5} {
		before := calls.Load()
		r = get(m)
		if calls.Load() != before+1 || r.State.State != "offline" || r.Readings[0].Value != nil || r.Readings[0].At != "" || r.Readings[0].Alarm {
			t.Fatalf("invalid or redirect data escaped: %d %+v", m, r)
		}
	}
	for _, p := range []string{"http://remote:8080", "80", "0008090", "8090/path", "99999"} {
		if v, e := newStudioMockHTTP(p); e == nil || v != nil {
			t.Fatalf("invalid address accepted: %s", p)
		}
	}
	before := calls.Load()
	_ = demo.studioSample(StudioTile{ID: "empty"}, time.Now())
	if calls.Load() != before {
		t.Fatal("empty device unnecessarily contacted mock")
	}
	srv.Close()
	r = get(0)
	if r.State.State != "offline" || r.Readings[0].Value != nil {
		t.Fatal("fallback invented a value")
	}
}
