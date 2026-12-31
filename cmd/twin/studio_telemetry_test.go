package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func telemetryTestServer(t *testing.T, demo bool) *Server {
	t.Helper()
	t.Setenv("TWIN_ADMIN_TOKEN", "")
	t.Setenv("TWIN_VIEW_TOKEN", "")
	t.Setenv("RENDER", "")
	t.Setenv("TWIN_IOTDB_URL", "")
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &Server{db: db, root: filepath.Join("..", ".."), studioDemo: demo}
	if err := s.initStudio(); err != nil {
		t.Fatal(err)
	}
	return s
}

func telemetryFixtureFactory() StudioFactory {
	point := func(id, name, unit, source string, min, max, base, low, high float64) StudioPoint {
		return StudioPoint{ID: id, Name: name, Unit: unit, Source: source,
			Min: min, Max: max, Base: base, PeriodSec: 60,
			AlarmEnabled: true, AlarmLow: low, AlarmHigh: high}
	}
	return StudioFactory{
		ID: "factory1", Name: "试验工厂", Revision: 1, CellSize: 10, GroundColor: "#667788",
		Workshops: []StudioTile{{
			ID: "ws-ferment", Name: "发酵车间", X: 0, Z: 0, W: 4, D: 4, Color: "#112233",
			Devices: []StudioTile{
				{ID: "FER01", Name: "发酵罐1", X: 0, Z: 0, W: 1, D: 1, Color: "#334455", Model: "builtin:fermenter",
					Points: []StudioPoint{
						point("temp", "温度", "℃", "http", 0, 100, 36, 2, 45),
						point("pressure", "压力", "MPa", "http", 0, 10, 1, 0, 8),
					}},
				{ID: "FER02", Name: "发酵罐2", X: 2, Z: 0, W: 1, D: 1, Color: "#334455", Model: "builtin:fermenter",
					Points: []StudioPoint{
						point("temp", "温度", "℃", "http", 0, 100, 36, 2, 45),
					}},
			},
		}},
	}
}

func insertTelemetryFactory(t *testing.T, s *Server, f StudioFactory, publish bool) {
	t.Helper()
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.Exec("INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, f.Revision, string(raw), now); err != nil {
		t.Fatal(err)
	}
	if publish {
		if _, err := s.db.Exec("INSERT INTO studio_releases VALUES(?,?,?,?,?,?)", f.ID, 1, f.Revision, string(raw), now, "test"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec("INSERT INTO studio_release_heads VALUES(?,?,?,?)", f.ID, 1, 1, now); err != nil {
			t.Fatal(err)
		}
	}
}

func telemetryRequest(t *testing.T, s *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		switch b := body.(type) {
		case string:
			raw = []byte(b)
		default:
			raw, _ = json.Marshal(b)
		}
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(raw))
	r.RemoteAddr = "127.0.0.1:1234"
	if raw != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.studioRoute(w, r)
	return w
}

func TestAlarmLifecycleDedupeAckRecover(t *testing.T) {
	s := telemetryTestServer(t, false)
	now := time.Now().UTC()
	obs := alarmObservation{FactoryID: "factory1", FactoryName: "试验工厂",
		WorkshopID: "ws-ferment", WorkshopName: "发酵车间",
		TileID: "FER01", TileName: "发酵罐1", PointID: "temp", PointName: "温度", Unit: "℃",
		Source: "http-push", Value: 50, Low: 2, High: 45, At: now}

	alarm, created, err := s.evaluateAlarm(obs)
	if err != nil || !created || alarm == nil || alarm.Status != "active" {
		t.Fatalf("create: alarm=%+v created=%v err=%v", alarm, created, err)
	}
	// Same point still out of band: no duplicate, peak/last-seen refresh.
	obs.Value = 55
	obs.At = now.Add(time.Minute)
	again, created, err := s.evaluateAlarm(obs)
	if err != nil || created || again.ID != alarm.ID || again.PeakValue != 55 {
		t.Fatalf("dedupe: alarm=%+v created=%v err=%v", again, created, err)
	}
	var open int
	if err := s.db.QueryRow("SELECT count(*) FROM studio_alarms WHERE status IN ('active','acked')").Scan(&open); err != nil || open != 1 {
		t.Fatalf("open=%d err=%v", open, err)
	}
	// Ack via HTTP, idempotent, then recovery keeps ack fields.
	w := telemetryRequest(t, s, "POST", "/api/studio/telemetry/alarms/1/ack", map[string]any{"By": "张三"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"acked"`) || !strings.Contains(w.Body.String(), "张三") {
		t.Fatalf("ack: %d %s", w.Code, w.Body.String())
	}
	w = telemetryRequest(t, s, "POST", "/api/studio/telemetry/alarms/1/ack", map[string]any{"By": "李四"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "张三") {
		t.Fatalf("ack idempotent: %d %s", w.Code, w.Body.String())
	}
	obs.Value = 36
	obs.At = now.Add(2 * time.Minute)
	recovered, _, err := s.evaluateAlarm(obs)
	if err != nil || recovered.Status != "recovered" || recovered.RecoveredAt == "" || recovered.AckedBy != "张三" {
		t.Fatalf("recover: %+v err=%v", recovered, err)
	}
	// Ack after recovery conflicts; a new excursion opens a new record.
	w = telemetryRequest(t, s, "POST", "/api/studio/telemetry/alarms/1/ack", map[string]any{})
	if w.Code != 409 {
		t.Fatalf("ack recovered: %d %s", w.Code, w.Body.String())
	}
	obs.Value = 60
	obs.At = now.Add(3 * time.Minute)
	next, created, err := s.evaluateAlarm(obs)
	if err != nil || !created || next.ID == alarm.ID {
		t.Fatalf("new excursion: %+v created=%v err=%v", next, created, err)
	}
	// List defaults to open; history returns everything.
	w = telemetryRequest(t, s, "GET", "/api/studio/telemetry/alarms?factory=factory1", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"total":1`) {
		t.Fatalf("open list: %d %s", w.Code, w.Body.String())
	}
	w = telemetryRequest(t, s, "GET", "/api/studio/telemetry/alarms/history?factory=factory1", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"total":2`) {
		t.Fatalf("history list: %d %s", w.Code, w.Body.String())
	}
}

func TestAlarmDemoTriggerAndIoTDBStatus(t *testing.T) {
	s := telemetryTestServer(t, true)
	insertTelemetryFactory(t, s, telemetryFixtureFactory(), false)

	w := telemetryRequest(t, s, "POST", "/api/studio/telemetry/alarms/demo",
		map[string]any{"FactoryID": "factory1", "TileID": "FER01", "PointID": "temp"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"created":true`) ||
		!strings.Contains(w.Body.String(), "simulate-demo") {
		t.Fatalf("demo trigger: %d %s", w.Code, w.Body.String())
	}
	w = telemetryRequest(t, s, "POST", "/api/studio/telemetry/alarms/demo",
		map[string]any{"FactoryID": "factory1", "TileID": "FER01", "PointID": "temp", "Recover": true})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"recovered"`) {
		t.Fatalf("demo recover: %d %s", w.Code, w.Body.String())
	}
	// IoTDB is explicit about not being integrated; no fabricated series.
	w = telemetryRequest(t, s, "GET", "/api/studio/telemetry/iotdb/status", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"not_configured"`) ||
		!strings.Contains(w.Body.String(), `"connected":false`) {
		t.Fatalf("iotdb status: %d %s", w.Code, w.Body.String())
	}
	w = telemetryRequest(t, s, "GET", "/api/studio/telemetry/iotdb/trend?factory=factory1&tile=FER01&point=temp", nil)
	if w.Code != 501 || !strings.Contains(w.Body.String(), "未联调") {
		t.Fatalf("iotdb trend: %d %s", w.Code, w.Body.String())
	}
}

func TestHistorySamplingTrendAndPrune(t *testing.T) {
	s := telemetryTestServer(t, true)
	f := telemetryFixtureFactory()
	// Demo simulation in alarm mode: value pinned at Max, above AlarmHigh.
	f.Workshops[0].Devices[0].SimMode = "alarm"
	for i := range f.Workshops[0].Devices[0].Points {
		f.Workshops[0].Devices[0].Points[i].Source = "simulate"
	}
	insertTelemetryFactory(t, s, f, true)

	now := time.Now().UTC()
	if err := s.samplePublishedOnce(now.Add(-2 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := s.samplePublishedOnce(now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	var history, alarms int
	if err := s.db.QueryRow("SELECT count(*) FROM studio_point_history WHERE factory_id='factory1' AND tile_id='FER01' AND point_id='temp'").Scan(&history); err != nil || history != 2 {
		t.Fatalf("history=%d err=%v", history, err)
	}
	// Both FER01 points are pinned at Max in alarm mode, so two alarms open;
	// the second sampling pass must not duplicate either of them.
	if err := s.db.QueryRow("SELECT count(*) FROM studio_alarms WHERE factory_id='factory1' AND tile_id='FER01' AND point_id='temp' AND status='active'").Scan(&alarms); err != nil || alarms != 1 {
		t.Fatalf("temp alarms=%d err=%v (simulated excursion must dedupe to one)", alarms, err)
	}

	// Trend query over HTTP: 1h window sees the samples, unit resolved.
	w := telemetryRequest(t, s, "GET", "/api/studio/telemetry/trend?factory=factory1&tile=FER01&point=temp&range=1h", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"count":2`) || !strings.Contains(w.Body.String(), `"unit":"℃"`) {
		t.Fatalf("trend: %d %s", w.Code, w.Body.String())
	}
	w = telemetryRequest(t, s, "GET", "/api/studio/telemetry/trend?factory=factory1&device=FER01&point=temp&range=24h", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"range":"24h"`) {
		t.Fatalf("trend 24h: %d %s", w.Code, w.Body.String())
	}

	// Downsampling bounds the payload.
	rows := []historyRow{}
	for i := 0; i < 3000; i++ {
		rows = append(rows, historyRow{"factory1", "FER01", "pressure", float64(i % 10), "模拟", "simulate",
			now.Add(-time.Hour).Add(time.Duration(i) * time.Second)})
	}
	if err := s.insertHistory(rows); err != nil {
		t.Fatal(err)
	}
	points, downsampled, err := s.queryTrend("factory1", "FER01", "pressure", now.Add(-time.Hour), now, 100)
	if err != nil || !downsampled || len(points) > 100 || len(points) == 0 {
		t.Fatalf("downsample: n=%d down=%v err=%v", len(points), downsampled, err)
	}

	// Retention prune removes rows older than the configured window.
	if err := s.insertHistory([]historyRow{{"factory1", "FER01", "temp", 1, "模拟", "simulate", now.Add(-8 * 24 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	if err := s.pruneHistory(now); err != nil {
		t.Fatal(err)
	}
	var old int
	if err := s.db.QueryRow("SELECT count(*) FROM studio_point_history WHERE at<?", now.Add(-7*24*time.Hour).UnixMilli()).Scan(&old); err != nil || old != 0 {
		t.Fatalf("old rows=%d err=%v", old, err)
	}
}

func TestMappingPreviewSaveIngestOverlay(t *testing.T) {
	s := telemetryTestServer(t, false)
	f := telemetryFixtureFactory()
	insertTelemetryFactory(t, s, f, true)

	// Ingest before any mapping is an explicit conflict, not silent loss.
	w := telemetryRequest(t, s, "POST", "/api/studio/telemetry/ingest/factory1", `{"FER01":{"temperature":36.5}}`)
	if w.Code != 409 {
		t.Fatalf("ingest without mapping: %d %s", w.Code, w.Body.String())
	}

	// Preview: flatten + fuzzy match with device context and synonyms.
	w = telemetryRequest(t, s, "POST", "/api/studio/telemetry/mapping/preview", map[string]any{
		"factoryId": "factory1",
		"payload": map[string]any{
			"FER01": map[string]any{"temperature": 36.5, "press": 0.32},
			"FER02": map[string]any{"temperature": 37.0},
			"meta":  map[string]any{"line": "A", "batch": 12},
		},
	})
	if w.Code != 200 {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String())
	}
	var preview struct {
		Fields []struct {
			Field      string `json:"field"`
			Suggestion *struct {
				TileID  string `json:"tileId"`
				PointID string `json:"pointId"`
				Score   int    `json:"score"`
			} `json:"suggestion"`
		} `json:"fields"`
		MatchedCount int `json:"matchedCount"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"FER01.temperature": "FER01/temp",
		"FER01.press":       "FER01/pressure",
		"FER02.temperature": "FER02/temp",
	}
	for _, row := range preview.Fields {
		if target, ok := want[row.Field]; ok {
			if row.Suggestion == nil || row.Suggestion.TileID+"/"+row.Suggestion.PointID != target {
				t.Fatalf("field %s suggestion=%+v want %s (body %s)", row.Field, row.Suggestion, target, w.Body.String())
			}
			delete(want, row.Field)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing suggestions %v body=%s", want, w.Body.String())
	}

	// Save the confirmed mapping, then push an out-of-band packet.
	w = telemetryRequest(t, s, "PUT", "/api/studio/telemetry/mapping", map[string]any{
		"factoryId": "factory1",
		"mappings": []map[string]any{
			{"field": "FER01.temperature", "tileId": "FER01", "pointId": "temp"},
			{"field": "FER01.press", "tileId": "FER01", "pointId": "pressure", "scale": 10},
		},
	})
	if w.Code != 200 {
		t.Fatalf("save mapping: %d %s", w.Code, w.Body.String())
	}
	w = telemetryRequest(t, s, "POST", "/api/studio/telemetry/ingest/factory1",
		`{"FER01":{"temperature":50,"press":0.32},"other":1}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"accepted":2`) ||
		!strings.Contains(w.Body.String(), `"status":"active"`) ||
		!strings.Contains(w.Body.String(), `"other"`) {
		t.Fatalf("ingest: %d %s", w.Code, w.Body.String())
	}

	// Runtime overlay: fresh pushed value is online with an age; after the
	// source goes silent the value freezes as stale with growing age.
	tile := f.Workshops[0].Devices[0]
	now := time.Now().UTC()
	sample := s.studioSampleForFactory("factory1", tile, now)
	var temp *StudioReading
	for i := range sample.Readings {
		if sample.Readings[i].ID == "temp" {
			temp = &sample.Readings[i]
		}
	}
	if temp == nil || temp.Value == nil || *temp.Value != 50 || temp.Quality != "online" ||
		!temp.Alarm || temp.AgeSec == nil || sample.State.State != "alarm" {
		t.Fatalf("overlay fresh: %+v state=%+v", temp, sample.State)
	}
	s.telemetryMu.Lock()
	v := s.telemetry.live[liveKey("factory1", "FER01", "temp")]
	v.At = now.Add(-10 * time.Minute)
	s.telemetry.live[liveKey("factory1", "FER01", "temp")] = v
	s.telemetryMu.Unlock()
	sample = s.studioSampleForFactory("factory1", tile, now)
	for i := range sample.Readings {
		if sample.Readings[i].ID == "temp" {
			temp = &sample.Readings[i]
		}
	}
	if temp.Value == nil || *temp.Value != 50 || temp.Quality != "stale" || temp.Alarm ||
		temp.AgeSec == nil || *temp.AgeSec < 600 {
		t.Fatalf("overlay frozen: %+v", temp)
	}
	// Live endpoint reports the same frozen value and age.
	w = telemetryRequest(t, s, "GET", "/api/studio/telemetry/live?factory=factory1&tile=FER01", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"quality":"stale"`) ||
		!strings.Contains(w.Body.String(), `"ageSec":`) {
		t.Fatalf("live: %d %s", w.Code, w.Body.String())
	}

	// A subsequent in-band push recovers the alarm automatically.
	w = telemetryRequest(t, s, "POST", "/api/studio/telemetry/ingest/factory1",
		`{"FER01":{"temperature":36,"press":0.3}}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"recovered"`) {
		t.Fatalf("ingest recover: %d %s", w.Code, w.Body.String())
	}
}

func TestFlattenJSONShapes(t *testing.T) {
	packet, err := decodePLCJSON([]byte(`{"a":{"b":[1,"2.5",true,null]},"c":"x","d":3}`))
	if err != nil {
		t.Fatal(err)
	}
	fields := flattenJSON(packet)
	byPath := map[string]flatField{}
	for _, f := range fields {
		byPath[f.Path] = f
	}
	if got := byPath["a.b[1]"]; got.Numeric == nil || *got.Numeric != 2.5 {
		t.Fatalf("numeric string: %+v", got)
	}
	if got := byPath["a.b[2]"]; got.Numeric == nil || *got.Numeric != 1 {
		t.Fatalf("bool: %+v", got)
	}
	if got := byPath["c"]; got.Numeric != nil {
		t.Fatalf("text must not be numeric: %+v", got)
	}
	if _, err := decodePLCJSON([]byte(`42`)); err == nil {
		t.Fatal("scalar packet must be rejected")
	}
}
