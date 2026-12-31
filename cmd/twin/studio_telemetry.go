package main

// Telemetry闭环: alarm records, point history sampling and trend queries.
//
// Tables are created lazily (CREATE TABLE IF NOT EXISTS) outside the strict
// Studio schema registry, so schema version stays 9 and older binaries that
// open the same database simply ignore these extra tables. Nothing here
// invents data: rows only come from simulated readings (demo mode), live
// MQTT readings, or values pushed through the HTTP ingest mapping. IoTDB is
// explicitly reported as not configured / not verified until a real client
// is integrated; no series is fabricated for it.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// --- state -----------------------------------------------------------------

type studioLiveValue struct {
	FactoryID, TileID, PointID string
	Value                      float64
	Source                     string
	At                         time.Time
}

type studioTelemetryState struct {
	mu       sync.Mutex
	ready    bool
	readyErr error
	live     map[string]studioLiveValue // factory|tile|point -> last pushed value (frozen on disconnect)
	stop     chan struct{}
	stopped  chan struct{}
}

func liveKey(factory, tile, point string) string { return factory + "|" + tile + "|" + point }

func telemetryEnvInt(name string, def, min, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil || n < min || n > max {
		return def
	}
	return n
}

// Sampler cadence / retention are operator-tunable but always bounded.
func telemetrySampleSec() int {
	return telemetryEnvInt("TWIN_TELEMETRY_SAMPLE_SEC", 60, 0, 3600)
}
func telemetryRetentionDays() int {
	return telemetryEnvInt("TWIN_TELEMETRY_RETENTION_DAYS", 7, 1, 90)
}
func telemetryMaxRows() int {
	return telemetryEnvInt("TWIN_TELEMETRY_MAX_ROWS", 5000000, 10000, 50000000)
}
func telemetryStaleSec() int {
	return telemetryEnvInt("TWIN_TELEMETRY_STALE_SEC", 120, 10, 86400)
}

const telemetryDDL = `
CREATE TABLE IF NOT EXISTS studio_alarms(
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 factory_id TEXT NOT NULL, factory_name TEXT NOT NULL DEFAULT '',
 workshop_id TEXT NOT NULL DEFAULT '', workshop_name TEXT NOT NULL DEFAULT '',
 tile_id TEXT NOT NULL, tile_name TEXT NOT NULL DEFAULT '',
 point_id TEXT NOT NULL, point_name TEXT NOT NULL DEFAULT '', unit TEXT NOT NULL DEFAULT '',
 source TEXT NOT NULL DEFAULT '',
 value REAL NOT NULL, peak_value REAL NOT NULL,
 alarm_low REAL NOT NULL, alarm_high REAL NOT NULL,
 status TEXT NOT NULL DEFAULT 'active',
 started_at TEXT NOT NULL, last_seen_at TEXT NOT NULL,
 acked_by TEXT NOT NULL DEFAULT '', acked_at TEXT NOT NULL DEFAULT '',
 recovered_at TEXT NOT NULL DEFAULT '');
CREATE UNIQUE INDEX IF NOT EXISTS studio_alarms_open_idx
 ON studio_alarms(factory_id,tile_id,point_id) WHERE status IN ('active','acked');
CREATE INDEX IF NOT EXISTS studio_alarms_query_idx
 ON studio_alarms(factory_id,status,started_at DESC);
CREATE TABLE IF NOT EXISTS studio_point_history(
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 factory_id TEXT NOT NULL, tile_id TEXT NOT NULL, point_id TEXT NOT NULL,
 value REAL NOT NULL, quality TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '',
 at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS studio_point_history_idx
 ON studio_point_history(factory_id,tile_id,point_id,at);
CREATE INDEX IF NOT EXISTS studio_point_history_at_idx ON studio_point_history(at);
CREATE TABLE IF NOT EXISTS studio_point_mappings(
 factory_id TEXT NOT NULL, field TEXT NOT NULL,
 tile_id TEXT NOT NULL, point_id TEXT NOT NULL,
 scale REAL NOT NULL DEFAULT 1, offset REAL NOT NULL DEFAULT 0,
 updated_at TEXT NOT NULL, updated_by TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(factory_id,field));
CREATE TABLE IF NOT EXISTS studio_live_values(
 factory_id TEXT NOT NULL, tile_id TEXT NOT NULL, point_id TEXT NOT NULL,
 value REAL NOT NULL, source TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL,
 PRIMARY KEY(factory_id,tile_id,point_id));`

// ensureTelemetry creates tables once and reloads frozen live values so a
// restart keeps showing the last pushed value with its real age.
func (s *Server) ensureTelemetry() error {
	if s == nil || s.db == nil {
		return errors.New("telemetry unavailable: no database")
	}
	s.telemetryMu.Lock()
	defer s.telemetryMu.Unlock()
	if s.telemetry == nil {
		s.telemetry = &studioTelemetryState{live: map[string]studioLiveValue{}}
	}
	st := s.telemetry
	if st.ready {
		return st.readyErr
	}
	st.ready = true
	if _, err := s.db.Exec(telemetryDDL); err != nil {
		st.readyErr = err
		return err
	}
	rows, err := s.db.Query("SELECT factory_id,tile_id,point_id,value,source,updated_at FROM studio_live_values")
	if err != nil {
		st.readyErr = err
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v studioLiveValue
		var at string
		if err := rows.Scan(&v.FactoryID, &v.TileID, &v.PointID, &v.Value, &v.Source, &at); err != nil {
			st.readyErr = err
			return err
		}
		v.At, _ = time.Parse(time.RFC3339Nano, at)
		st.live[liveKey(v.FactoryID, v.TileID, v.PointID)] = v
	}
	st.readyErr = rows.Err()
	return st.readyErr
}

// --- factory document lookup ------------------------------------------------

// telemetryFactory loads the draft document first (what the operator is
// configuring), falling back to the published snapshot. The returned source
// label keeps the distinction explicit in API responses.
func (s *Server) telemetryFactory(id string) (StudioFactory, string, error) {
	var raw string
	err := s.db.QueryRow("SELECT document FROM studio_factories WHERE id=?", id).Scan(&raw)
	if err == nil {
		var f StudioFactory
		if json.Unmarshal([]byte(raw), &f) != nil {
			return f, "", errors.New("工厂数据损坏")
		}
		return f, "draft", nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return StudioFactory{}, "", err
	}
	f, _, _, err := studioGetActive(s.db, id)
	if err != nil {
		return f, "", err
	}
	return f, "published", nil
}

type telemetryPointRef struct {
	WorkshopID, WorkshopName string
	TileID, TileName         string
	LegacyDeviceID           string
	Point                    StudioPoint
}

func telemetryFactoryPoints(f StudioFactory) []telemetryPointRef {
	out := []telemetryPointRef{}
	for _, w := range f.Workshops {
		for _, p := range w.Points {
			out = append(out, telemetryPointRef{w.ID, w.Name, w.ID, w.Name, w.LegacyDeviceID, p})
		}
		for _, d := range w.Devices {
			for _, p := range d.Points {
				out = append(out, telemetryPointRef{w.ID, w.Name, d.ID, d.Name, d.LegacyDeviceID, p})
			}
		}
	}
	return out
}

// pointLimits resolves the alarm band: explicit alarm thresholds win, then
// the configured engineering range. No band means no alarm evaluation.
func pointLimits(p StudioPoint) (low, high float64, ok bool) {
	if p.AlarmEnabled && p.AlarmLow < p.AlarmHigh {
		return p.AlarmLow, p.AlarmHigh, true
	}
	if p.Max > p.Min {
		return p.Min, p.Max, true
	}
	return 0, 0, false
}

// --- alarm engine ------------------------------------------------------------

type alarmObservation struct {
	FactoryID, FactoryName   string
	WorkshopID, WorkshopName string
	TileID, TileName         string
	PointID, PointName, Unit string
	Source                   string
	Value, Low, High         float64
	At                       time.Time
}

type studioAlarm struct {
	ID           int64   `json:"id"`
	FactoryID    string  `json:"factoryId"`
	FactoryName  string  `json:"factoryName"`
	WorkshopID   string  `json:"workshopId"`
	WorkshopName string  `json:"workshopName"`
	TileID       string  `json:"tileId"`
	TileName     string  `json:"tileName"`
	PointID      string  `json:"pointId"`
	PointName    string  `json:"pointName"`
	Unit         string  `json:"unit"`
	Source       string  `json:"source"`
	Value        float64 `json:"value"`
	PeakValue    float64 `json:"peakValue"`
	AlarmLow     float64 `json:"alarmLow"`
	AlarmHigh    float64 `json:"alarmHigh"`
	Status       string  `json:"status"` // active | acked | recovered
	StartedAt    string  `json:"startedAt"`
	LastSeenAt   string  `json:"lastSeenAt"`
	AckedBy      string  `json:"ackedBy,omitempty"`
	AckedAt      string  `json:"ackedAt,omitempty"`
	RecoveredAt  string  `json:"recoveredAt,omitempty"`
}

const alarmColumns = `id,factory_id,factory_name,workshop_id,workshop_name,tile_id,tile_name,point_id,point_name,unit,source,value,peak_value,alarm_low,alarm_high,status,started_at,last_seen_at,acked_by,acked_at,recovered_at`

func scanAlarm(rows interface{ Scan(...any) error }) (studioAlarm, error) {
	var a studioAlarm
	err := rows.Scan(&a.ID, &a.FactoryID, &a.FactoryName, &a.WorkshopID, &a.WorkshopName,
		&a.TileID, &a.TileName, &a.PointID, &a.PointName, &a.Unit, &a.Source,
		&a.Value, &a.PeakValue, &a.AlarmLow, &a.AlarmHigh, &a.Status,
		&a.StartedAt, &a.LastSeenAt, &a.AckedBy, &a.AckedAt, &a.RecoveredAt)
	return a, err
}

// evaluateAlarm is the single alarm state machine. Out-of-band creates one
// open record per point (partial unique index enforces de-duplication even
// under concurrent sampler/ingest calls); repeated excursions only refresh
// value/peak/last-seen, an acked record stays acked, and returning in-band
// marks the open record recovered. Returns the resulting record, if any.
func (s *Server) evaluateAlarm(obs alarmObservation) (*studioAlarm, bool, error) {
	if err := s.ensureTelemetry(); err != nil {
		return nil, false, err
	}
	if math.IsNaN(obs.Value) || math.IsInf(obs.Value, 0) || obs.Low >= obs.High {
		return nil, false, nil
	}
	at := obs.At.UTC().Format(time.RFC3339Nano)
	out := obs.Value < obs.Low || obs.Value > obs.High
	tx, err := s.db.Begin()
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	row := tx.QueryRow("SELECT "+alarmColumns+" FROM studio_alarms WHERE factory_id=? AND tile_id=? AND point_id=? AND status IN ('active','acked')",
		obs.FactoryID, obs.TileID, obs.PointID)
	open, scanErr := scanAlarm(row)
	created := false
	switch {
	case errors.Is(scanErr, sql.ErrNoRows) && out:
		res, err := tx.Exec(`INSERT INTO studio_alarms(factory_id,factory_name,workshop_id,workshop_name,tile_id,tile_name,point_id,point_name,unit,source,value,peak_value,alarm_low,alarm_high,status,started_at,last_seen_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,'active',?,?)`,
			obs.FactoryID, obs.FactoryName, obs.WorkshopID, obs.WorkshopName, obs.TileID, obs.TileName,
			obs.PointID, obs.PointName, obs.Unit, obs.Source, obs.Value, obs.Value, obs.Low, obs.High, at, at)
		if err != nil {
			return nil, false, err
		}
		id, _ := res.LastInsertId()
		open = studioAlarm{ID: id, FactoryID: obs.FactoryID, FactoryName: obs.FactoryName,
			WorkshopID: obs.WorkshopID, WorkshopName: obs.WorkshopName, TileID: obs.TileID, TileName: obs.TileName,
			PointID: obs.PointID, PointName: obs.PointName, Unit: obs.Unit, Source: obs.Source,
			Value: obs.Value, PeakValue: obs.Value, AlarmLow: obs.Low, AlarmHigh: obs.High,
			Status: "active", StartedAt: at, LastSeenAt: at}
		created = true
	case errors.Is(scanErr, sql.ErrNoRows):
		return nil, false, tx.Commit() // in-band, nothing open
	case scanErr != nil:
		return nil, false, scanErr
	case out:
		peak := open.PeakValue
		if math.Abs(obs.Value-(obs.Low+obs.High)/2) > math.Abs(peak-(obs.Low+obs.High)/2) {
			peak = obs.Value
		}
		if _, err := tx.Exec("UPDATE studio_alarms SET value=?,peak_value=?,last_seen_at=?,source=? WHERE id=?",
			obs.Value, peak, at, obs.Source, open.ID); err != nil {
			return nil, false, err
		}
		open.Value, open.PeakValue, open.LastSeenAt, open.Source = obs.Value, peak, at, obs.Source
	default: // back in-band: recover (acked records keep their ack fields)
		if _, err := tx.Exec("UPDATE studio_alarms SET status='recovered',value=?,last_seen_at=?,recovered_at=? WHERE id=?",
			obs.Value, at, at, open.ID); err != nil {
			return nil, false, err
		}
		open.Status, open.Value, open.LastSeenAt, open.RecoveredAt = "recovered", obs.Value, at, at
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return &open, created, nil
}

func (s *Server) ackAlarm(id int64, by string, now time.Time) (*studioAlarm, int, error) {
	if err := s.ensureTelemetry(); err != nil {
		return nil, 500, err
	}
	a, err := scanAlarm(s.db.QueryRow("SELECT "+alarmColumns+" FROM studio_alarms WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 404, errors.New("报警记录不存在")
	}
	if err != nil {
		return nil, 500, err
	}
	if a.Status == "recovered" {
		return &a, 409, errors.New("报警已恢复，不能再确认")
	}
	if a.Status == "acked" {
		return &a, 200, nil // idempotent
	}
	at := now.UTC().Format(time.RFC3339Nano)
	if _, err := s.db.Exec("UPDATE studio_alarms SET status='acked',acked_by=?,acked_at=? WHERE id=? AND status='active'", by, at, id); err != nil {
		return nil, 500, err
	}
	a.Status, a.AckedBy, a.AckedAt = "acked", by, at
	return &a, 200, nil
}

// --- history sampling --------------------------------------------------------

type historyRow struct {
	FactoryID, TileID, PointID string
	Value                      float64
	Quality, Source            string
	At                         time.Time
}

func (s *Server) insertHistory(rows []historyRow) error {
	if len(rows) == 0 {
		return nil
	}
	if err := s.ensureTelemetry(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare("INSERT INTO studio_point_history(factory_id,tile_id,point_id,value,quality,source,at) VALUES(?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range rows {
		if math.IsNaN(r.Value) || math.IsInf(r.Value, 0) {
			continue
		}
		if _, err := stmt.Exec(r.FactoryID, r.TileID, r.PointID, r.Value, r.Quality, r.Source, r.At.UTC().UnixMilli()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// pruneHistory enforces both retention age and a hard row cap (oldest first).
func (s *Server) pruneHistory(now time.Time) error {
	if err := s.ensureTelemetry(); err != nil {
		return err
	}
	cutoff := now.Add(-time.Duration(telemetryRetentionDays()) * 24 * time.Hour).UnixMilli()
	if _, err := s.db.Exec("DELETE FROM studio_point_history WHERE at<?", cutoff); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM studio_point_history WHERE id<=(SELECT id FROM studio_point_history ORDER BY id DESC LIMIT 1 OFFSET ?)`,
		telemetryMaxRows())
	return err
}

type trendPoint struct {
	At      string  `json:"at"`
	Value   float64 `json:"value"`
	Quality string  `json:"quality,omitempty"`
	Source  string  `json:"source,omitempty"`
}

// queryTrend returns the stored series for one point, bucket-averaged down
// to at most maxPoints so a 24h window stays a bounded payload.
func (s *Server) queryTrend(factory, tile, point string, from, to time.Time, maxPoints int) ([]trendPoint, bool, error) {
	if err := s.ensureTelemetry(); err != nil {
		return nil, false, err
	}
	rows, err := s.db.Query(`SELECT at,value,quality,source FROM studio_point_history
		WHERE factory_id=? AND tile_id=? AND point_id=? AND at>=? AND at<=? ORDER BY at`,
		factory, tile, point, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	type raw struct {
		at      int64
		value   float64
		quality string
		source  string
	}
	all := []raw{}
	for rows.Next() {
		var r raw
		if err := rows.Scan(&r.at, &r.value, &r.quality, &r.source); err != nil {
			return nil, false, err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	downsampled := false
	if maxPoints > 0 && len(all) > maxPoints {
		downsampled = true
		bucketMs := float64(to.UnixMilli()-from.UnixMilli()) / float64(maxPoints)
		if bucketMs < 1 {
			bucketMs = 1
		}
		out := []trendPoint{}
		var sum float64
		var n int
		var bucket int64 = -1
		var last raw
		flush := func() {
			if n > 0 {
				out = append(out, trendPoint{
					At:      time.UnixMilli(last.at).UTC().Format(time.RFC3339Nano),
					Value:   math.Round(sum/float64(n)*1000) / 1000,
					Quality: last.quality, Source: last.source})
			}
		}
		for _, r := range all {
			b := int64(float64(r.at-from.UnixMilli()) / bucketMs)
			if bucket >= 0 && b != bucket {
				flush()
				sum, n = 0, 0
			}
			bucket, last = b, r
			sum += r.value
			n++
		}
		flush()
		return out, downsampled, nil
	}
	out := make([]trendPoint, 0, len(all))
	for _, r := range all {
		out = append(out, trendPoint{At: time.UnixMilli(r.at).UTC().Format(time.RFC3339Nano),
			Value: r.value, Quality: r.quality, Source: r.source})
	}
	return out, downsampled, nil
}

// --- sampler -----------------------------------------------------------------

// samplePublishedOnce samples every published factory through the normal
// runtime path (simulation in demo, MQTT + HTTP overlay in production),
// stores history rows and evaluates alarms. Points without a real/simulated
// value produce nothing.
func (s *Server) samplePublishedOnce(now time.Time) error {
	if err := s.ensureTelemetry(); err != nil {
		return err
	}
	rows, err := s.db.Query("SELECT factory_id FROM studio_release_heads WHERE active_version>0 ORDER BY factory_id LIMIT 200")
	if err != nil {
		return err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	history := []historyRow{}
	for _, id := range ids {
		f, _, _, err := studioGetActive(s.db, id)
		if err != nil {
			continue
		}
		tiles := []struct {
			workshop StudioTile
			tile     StudioTile
		}{}
		for _, w := range f.Workshops {
			if len(w.Points) > 0 {
				tiles = append(tiles, struct {
					workshop StudioTile
					tile     StudioTile
				}{w, w})
			}
			for _, d := range w.Devices {
				if len(d.Points) > 0 {
					tiles = append(tiles, struct {
						workshop StudioTile
						tile     StudioTile
					}{w, d})
				}
			}
		}
		for _, entry := range tiles {
			sample := s.studioSampleForFactory(f.ID, entry.tile, now)
			points := map[string]StudioPoint{}
			for _, p := range entry.tile.Points {
				points[p.ID] = p
			}
			for _, r := range sample.Readings {
				if r.Value == nil {
					continue
				}
				switch r.Quality {
				case "online", "模拟", "模拟HTTP", "stale":
				default:
					continue // offline / stale-simulation / unconnected: not a sample
				}
				source := r.Source
				if s.studioDemo && source == "simulate" {
					source = "simulate"
				}
				history = append(history, historyRow{f.ID, entry.tile.ID, r.ID, *r.Value, r.Quality, source, now})
				// Frozen (stale) values are recorded for trend honesty but do
				// not drive alarm transitions; only fresh values do.
				if r.Quality == "stale" {
					continue
				}
				p, ok := points[r.ID]
				if !ok {
					continue
				}
				low, high, has := pointLimits(p)
				if !has {
					continue
				}
				_, _, _ = s.evaluateAlarm(alarmObservation{
					FactoryID: f.ID, FactoryName: f.Name,
					WorkshopID: entry.workshop.ID, WorkshopName: entry.workshop.Name,
					TileID: entry.tile.ID, TileName: entry.tile.Name,
					PointID: p.ID, PointName: p.Name, Unit: p.Unit,
					Source: source, Value: *r.Value, Low: low, High: high, At: now})
			}
		}
	}
	if err := s.insertHistory(history); err != nil {
		return err
	}
	return s.pruneHistory(now)
}

func (s *Server) startTelemetrySampler() {
	sec := telemetrySampleSec()
	if sec == 0 || s.db == nil {
		return
	}
	if err := s.ensureTelemetry(); err != nil {
		return
	}
	s.telemetryMu.Lock()
	st := s.telemetry
	if st.stop != nil {
		s.telemetryMu.Unlock()
		return
	}
	st.stop = make(chan struct{})
	st.stopped = make(chan struct{})
	stop, stopped := st.stop, st.stopped
	s.telemetryMu.Unlock()
	go func() {
		defer close(stopped)
		// First pass shortly after startup so trends/alarms exist without
		// waiting a full interval; failures never take the server down.
		timer := time.NewTimer(2 * time.Second)
		for {
			select {
			case <-stop:
				timer.Stop()
				return
			case <-timer.C:
				_ = s.samplePublishedOnce(time.Now().UTC())
				timer.Reset(time.Duration(sec) * time.Second)
			}
		}
	}()
}

func (s *Server) stopTelemetrySampler() {
	s.telemetryMu.Lock()
	st := s.telemetry
	if st == nil || st.stop == nil {
		s.telemetryMu.Unlock()
		return
	}
	stop, stopped := st.stop, st.stopped
	st.stop = nil
	s.telemetryMu.Unlock()
	close(stop)
	<-stopped
}

// --- HTTP routes ---------------------------------------------------------------

func telemetryWho(r *http.Request) string {
	if who, err := checkWrite(r); err == nil && who != "" {
		return who
	}
	if who, err := checkRead(r); err == nil {
		return who
	}
	return ""
}

func (s *Server) studioTelemetryRoute(w http.ResponseWriter, r *http.Request, p string) {
	if err := s.ensureTelemetry(); err != nil {
		errJSON(w, 500, "遥测存储不可用")
		return
	}
	rest := strings.Trim(strings.TrimPrefix(p, "telemetry"), "/")
	switch {
	case rest == "status" && r.Method == http.MethodGet:
		s.telemetryStatus(w, r)
	case rest == "alarms" && r.Method == http.MethodGet:
		s.telemetryAlarmList(w, r, false)
	case rest == "alarms/history" && r.Method == http.MethodGet:
		s.telemetryAlarmList(w, r, true)
	case strings.HasPrefix(rest, "alarms/") && strings.HasSuffix(rest, "/ack") && r.Method == http.MethodPost:
		s.telemetryAlarmAck(w, r, strings.TrimSuffix(strings.TrimPrefix(rest, "alarms/"), "/ack"))
	case rest == "alarms/demo" && r.Method == http.MethodPost:
		s.telemetryAlarmDemo(w, r)
	case rest == "trend" && r.Method == http.MethodGet:
		s.telemetryTrend(w, r)
	case rest == "iotdb/status" && r.Method == http.MethodGet:
		writeJSON(w, 200, iotdbStatus())
	case rest == "iotdb/trend" && r.Method == http.MethodGet:
		st := iotdbStatus()
		st["ok"] = false
		st["error"] = "IoTDB 未联调：没有已验证的 IoTDB 连接，未返回任何趋势数据（不编数）"
		st["points"] = []trendPoint{}
		writeJSON(w, 501, st)
	case rest == "mapping/preview" && r.Method == http.MethodPost:
		s.telemetryMappingPreview(w, r)
	case rest == "mapping" && r.Method == http.MethodGet:
		s.telemetryMappingList(w, r)
	case rest == "mapping" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		s.telemetryMappingSave(w, r)
	case rest == "ingest" && r.Method == http.MethodPost:
		s.telemetryIngest(w, r, r.URL.Query().Get("factory"))
	case strings.HasPrefix(rest, "ingest/") && r.Method == http.MethodPost:
		s.telemetryIngest(w, r, strings.TrimPrefix(rest, "ingest/"))
	case rest == "live" && r.Method == http.MethodGet:
		s.telemetryLive(w, r)
	default:
		errJSON(w, 404, "unknown telemetry api")
	}
}

// iotdbStatus is deliberately explicit: no client is integrated yet, so the
// state is reported instead of returning invented series.
func iotdbStatus() map[string]any {
	configured := strings.TrimSpace(os.Getenv("TWIN_IOTDB_URL")) != ""
	state := "not_configured"
	note := "IoTDB 未联调：未配置连接（TWIN_IOTDB_URL 未设置），无数据返回"
	if configured {
		state = "configured_not_verified"
		note = "IoTDB 已配置地址但尚未联调验证：客户端未接入，无数据返回（不编数）"
	}
	return map[string]any{
		"configured": configured, "connected": false, "verified": false,
		"state": state, "note": note,
	}
}

func (s *Server) telemetryStatus(w http.ResponseWriter, r *http.Request) {
	var openAlarms, historyRows, mappings int
	_ = s.db.QueryRow("SELECT count(*) FROM studio_alarms WHERE status IN ('active','acked')").Scan(&openAlarms)
	_ = s.db.QueryRow("SELECT count(*) FROM studio_point_history").Scan(&historyRows)
	_ = s.db.QueryRow("SELECT count(*) FROM studio_point_mappings").Scan(&mappings)
	s.telemetryMu.Lock()
	liveCount := 0
	if s.telemetry != nil {
		liveCount = len(s.telemetry.live)
	}
	s.telemetryMu.Unlock()
	mqtt := map[string]any{"allowed": s.studioMQTTAllowed(), "state": "stopped", "connected": false}
	if s.studioMQTTAllowed() {
		if c := s.studioMQTT.current(); c != nil {
			st := c.Status()
			mqtt["state"] = st.State
			mqtt["connected"] = st.Connected
		}
	} else {
		mqtt["state"] = "disabled_demo_or_render"
	}
	writeJSON(w, 200, map[string]any{
		"mode":            s.studioModeName(),
		"sampleSec":       telemetrySampleSec(),
		"retentionDays":   telemetryRetentionDays(),
		"maxHistoryRows":  telemetryMaxRows(),
		"staleSec":        telemetryStaleSec(),
		"openAlarms":      openAlarms,
		"historyRows":     historyRows,
		"mappings":        mappings,
		"liveValues":      liveCount,
		"mqtt":            mqtt,
		"iotdb":           iotdbStatus(),
		"httpIngest":      "POST /api/studio/telemetry/ingest/{factoryId}（需写权限口令）",
		"alarmEvaluation": "采样器周期评估模拟/MQTT/HTTP 实时值，越限生成、恢复自动标记",
	})
}

func (s *Server) telemetryAlarmList(w http.ResponseWriter, r *http.Request, history bool) {
	q := r.URL.Query()
	where := []string{"1=1"}
	args := []any{}
	if f := q.Get("factory"); f != "" {
		where = append(where, "factory_id=?")
		args = append(args, f)
	}
	if tile := q.Get("tile"); tile != "" {
		where = append(where, "tile_id=?")
		args = append(args, tile)
	}
	status := q.Get("status")
	if status == "" {
		if history {
			status = "all"
		} else {
			status = "open"
		}
	}
	switch status {
	case "open":
		where = append(where, "status IN ('active','acked')")
	case "active", "acked", "recovered":
		where = append(where, "status=?")
		args = append(args, status)
	case "all":
	default:
		errJSON(w, 400, "status 须为 open/active/acked/recovered/all")
		return
	}
	for _, bound := range []struct{ param, op string }{{"from", ">="}, {"to", "<="}} {
		if v := q.Get(bound.param); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				errJSON(w, 400, bound.param+" 须为 RFC3339 时间")
				return
			}
			where = append(where, "started_at"+bound.op+"?")
			args = append(args, t.UTC().Format(time.RFC3339Nano))
		}
	}
	limit, offset := 200, 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1000 {
			errJSON(w, 400, "limit 须为 1–1000")
			return
		}
		limit = n
	}
	if v := q.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			errJSON(w, 400, "offset 无效")
			return
		}
		offset = n
	}
	var total int
	if err := s.db.QueryRow("SELECT count(*) FROM studio_alarms WHERE "+strings.Join(where, " AND "), args...).Scan(&total); err != nil {
		errJSON(w, 500, "报警查询失败")
		return
	}
	rows, err := s.db.Query("SELECT "+alarmColumns+" FROM studio_alarms WHERE "+strings.Join(where, " AND ")+
		" ORDER BY started_at DESC,id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		errJSON(w, 500, "报警查询失败")
		return
	}
	defer rows.Close()
	alarms := []studioAlarm{}
	for rows.Next() {
		a, err := scanAlarm(rows)
		if err != nil {
			errJSON(w, 500, "报警查询失败")
			return
		}
		alarms = append(alarms, a)
	}
	if rows.Err() != nil {
		errJSON(w, 500, "报警查询失败")
		return
	}
	writeJSON(w, 200, map[string]any{"alarms": alarms, "total": total, "limit": limit, "offset": offset})
}

func (s *Server) telemetryAlarmAck(w http.ResponseWriter, r *http.Request, idRaw string) {
	id, err := strconv.ParseInt(idRaw, 10, 64)
	if err != nil || id < 1 {
		errJSON(w, 400, "报警 ID 无效")
		return
	}
	var in struct {
		By string
	}
	// Body is optional; an empty body means "ack as the authenticated caller".
	if r.ContentLength != 0 {
		if err := studioReadJSON(w, r, &in); err != nil {
			errJSON(w, 400, "请求须为 JSON 对象")
			return
		}
	}
	by := strings.TrimSpace(in.By)
	if by == "" {
		by = telemetryWho(r)
	}
	if len([]rune(by)) > 64 {
		errJSON(w, 400, "确认人过长")
		return
	}
	a, status, err := s.ackAlarm(id, by, time.Now().UTC())
	if err != nil {
		if a != nil {
			writeJSON(w, status, map[string]any{"ok": false, "error": err.Error(), "alarm": a})
			return
		}
		errJSON(w, status, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "alarm": a})
}

// telemetryAlarmDemo forces one point out of band (or back in band with
// recover=true) through the same engine as real evaluation. The record is
// labelled source=simulate-demo so it is never mistaken for a real alarm.
func (s *Server) telemetryAlarmDemo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FactoryID string
		TileID    string
		PointID   string
		Value     *float64
		Recover   bool
	}
	if err := studioReadJSON(w, r, &in); err != nil {
		errJSON(w, 400, "请求须为 JSON 对象")
		return
	}
	if !studioIDPattern.MatchString(in.FactoryID) {
		errJSON(w, 400, "factoryId 无效")
		return
	}
	f, source, err := s.telemetryFactory(in.FactoryID)
	if errors.Is(err, sql.ErrNoRows) {
		errJSON(w, 404, "工厂不存在")
		return
	}
	if err != nil {
		errJSON(w, 500, "读取工厂失败")
		return
	}
	var chosen *telemetryPointRef
	for _, ref := range telemetryFactoryPoints(f) {
		if in.TileID != "" && ref.TileID != in.TileID {
			continue
		}
		if in.PointID != "" && ref.Point.ID != in.PointID {
			continue
		}
		if _, _, ok := pointLimits(ref.Point); !ok {
			continue
		}
		c := ref
		chosen = &c
		break
	}
	if chosen == nil {
		errJSON(w, 404, "未找到带上下限的点位（可指定 tileId/pointId）")
		return
	}
	low, high, _ := pointLimits(chosen.Point)
	value := high + math.Max(1, (high-low)*0.1)
	if in.Recover {
		value = (low + high) / 2
	}
	if in.Value != nil {
		value = *in.Value
	}
	now := time.Now().UTC()
	alarm, created, err := s.evaluateAlarm(alarmObservation{
		FactoryID: f.ID, FactoryName: f.Name,
		WorkshopID: chosen.WorkshopID, WorkshopName: chosen.WorkshopName,
		TileID: chosen.TileID, TileName: chosen.TileName,
		PointID: chosen.Point.ID, PointName: chosen.Point.Name, Unit: chosen.Point.Unit,
		Source: "simulate-demo", Value: value, Low: low, High: high, At: now})
	if err != nil {
		errJSON(w, 500, "模拟触发失败")
		return
	}
	_ = s.insertHistory([]historyRow{{f.ID, chosen.TileID, chosen.Point.ID, value, "模拟", "simulate-demo", now}})
	writeJSON(w, 200, map[string]any{
		"ok": true, "created": created, "alarm": alarm, "factorySource": source,
		"tileId": chosen.TileID, "pointId": chosen.Point.ID, "value": value,
		"alarmLow": low, "alarmHigh": high,
		"note": "演示触发，source=simulate-demo，非真实报警",
	})
}

func (s *Server) telemetryTrend(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	factory, tile, point := q.Get("factory"), q.Get("tile"), q.Get("point")
	if tile == "" {
		tile = q.Get("device")
	}
	if !studioIDPattern.MatchString(factory) || !studioIDPattern.MatchString(tile) || !studioIDPattern.MatchString(point) {
		errJSON(w, 400, "须提供 factory/tile(或 device)/point")
		return
	}
	now := time.Now().UTC()
	to := now
	if v := q.Get("to"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			errJSON(w, 400, "to 须为 RFC3339 时间")
			return
		}
		to = t.UTC()
	}
	span := time.Hour
	rangeName := q.Get("range")
	switch rangeName {
	case "", "1h":
		rangeName = "1h"
	case "24h":
		span = 24 * time.Hour
	case "7d":
		span = 7 * 24 * time.Hour
	default:
		if h, err := strconv.Atoi(strings.TrimSuffix(rangeName, "h")); err == nil && h >= 1 && h <= 168 {
			span = time.Duration(h) * time.Hour
			rangeName = fmt.Sprintf("%dh", h)
		} else {
			errJSON(w, 400, "range 须为 1h/24h/7d 或 1–168h")
			return
		}
	}
	from := to.Add(-span)
	if v := q.Get("from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			errJSON(w, 400, "from 须为 RFC3339 时间")
			return
		}
		from = t.UTC()
	}
	points, downsampled, err := s.queryTrend(factory, tile, point, from, to, 1440)
	if err != nil {
		errJSON(w, 500, "趋势查询失败")
		return
	}
	unit := ""
	if f, _, err := s.telemetryFactory(factory); err == nil {
		for _, ref := range telemetryFactoryPoints(f) {
			if ref.TileID == tile && ref.Point.ID == point {
				unit = ref.Point.Unit
				break
			}
		}
	}
	writeJSON(w, 200, map[string]any{
		"factoryId": factory, "tileId": tile, "pointId": point, "unit": unit,
		"range": rangeName, "from": from.Format(time.RFC3339Nano), "to": to.Format(time.RFC3339Nano),
		"points": points, "count": len(points), "downsampled": downsampled,
		"source": "sqlite-history", "sampleSec": telemetrySampleSec(),
		"note": "本地采样落盘序列；无采样时为空，不补造数据",
	})
}

// sortedLive returns frozen/live pushed values for one factory (optionally
// one tile), newest first, with data age and stale flag computed at read time.
func (s *Server) sortedLive(factory, tile string, now time.Time) []map[string]any {
	s.telemetryMu.Lock()
	defer s.telemetryMu.Unlock()
	out := []map[string]any{}
	if s.telemetry == nil {
		return out
	}
	staleAfter := time.Duration(telemetryStaleSec()) * time.Second
	for _, v := range s.telemetry.live {
		if v.FactoryID != factory || (tile != "" && v.TileID != tile) {
			continue
		}
		age := now.Sub(v.At)
		if age < 0 {
			age = 0
		}
		quality := "online"
		if age > staleAfter {
			quality = "stale" // disconnected: last value frozen, age keeps growing
		}
		out = append(out, map[string]any{
			"factoryId": v.FactoryID, "tileId": v.TileID, "pointId": v.PointID,
			"value": v.Value, "source": v.Source, "quality": quality,
			"at": v.At.UTC().Format(time.RFC3339Nano), "ageSec": int64(age.Seconds()),
			"stale": quality == "stale",
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i]["tileId"] != out[j]["tileId"] {
			return out[i]["tileId"].(string) < out[j]["tileId"].(string)
		}
		return out[i]["pointId"].(string) < out[j]["pointId"].(string)
	})
	return out
}

func (s *Server) telemetryLive(w http.ResponseWriter, r *http.Request) {
	factory := r.URL.Query().Get("factory")
	if !studioIDPattern.MatchString(factory) {
		errJSON(w, 400, "须提供 factory")
		return
	}
	writeJSON(w, 200, map[string]any{
		"factoryId": factory, "staleSec": telemetryStaleSec(),
		"values": s.sortedLive(factory, r.URL.Query().Get("tile"), time.Now().UTC()),
		"note":   "HTTP 推送实时值；断连后冻结最后值，quality=stale 且 ageSec 持续增长",
	})
}
