package main

// Real-data mapping: paste one PLC JSON packet, flatten its fields, fuzzy
// match them against the factory's existing device points, persist the
// confirmed mapping, then accept HTTP pushes that update live values through
// that mapping. Pushed values overlay the runtime readings (production mode)
// with quality online/stale and a data-age field; on disconnect the last
// value stays frozen and its age keeps growing instead of disappearing or
// being replaced by invented data.

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// --- JSON flattening -----------------------------------------------------------

type flatField struct {
	Path    string   `json:"field"`
	Value   any      `json:"value"`
	Numeric *float64 `json:"numericValue,omitempty"`
}

const (
	flatMaxFields = 2000
	flatMaxDepth  = 12
)

// flattenJSON walks objects/arrays into dot paths (arrays as name[i]).
// Numbers, numeric strings and booleans (1/0) get a numeric value; other
// leaves are reported but cannot be mapped to a point.
func flattenJSON(v any) []flatField {
	out := []flatField{}
	var walk func(path string, node any, depth int)
	walk = func(path string, node any, depth int) {
		if len(out) >= flatMaxFields {
			return
		}
		switch n := node.(type) {
		case map[string]any:
			if depth >= flatMaxDepth || len(n) == 0 {
				out = append(out, flatField{Path: path, Value: node})
				return
			}
			keys := make([]string, 0, len(n))
			for k := range n {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				child := k
				if path != "" {
					child = path + "." + k
				}
				walk(child, n[k], depth+1)
			}
		case []any:
			if depth >= flatMaxDepth || len(n) == 0 {
				out = append(out, flatField{Path: path, Value: node})
				return
			}
			for i, item := range n {
				walk(path+"["+strconv.Itoa(i)+"]", item, depth+1)
			}
		default:
			f := flatField{Path: path, Value: node}
			if num, ok := numericValue(node); ok {
				f.Numeric = &num
			}
			out = append(out, f)
		}
	}
	walk("", v, 0)
	// A scalar/array root has no field name; drop the nameless leaf.
	filtered := out[:0]
	for _, f := range out {
		if f.Path != "" {
			filtered = append(filtered, f)
		}
	}
	return filtered
}

func numericValue(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case bool:
		if n {
			return 1, true
		}
		return 0, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

func decodePLCJSON(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		return nil, errors.New("请求必须是单个 JSON")
	}
	if _, ok := v.(map[string]any); !ok {
		if _, ok := v.([]any); !ok {
			return nil, errors.New("PLC 数据包须为 JSON 对象或数组")
		}
	}
	return v, nil
}

// --- fuzzy matching --------------------------------------------------------------

func normalizeKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Synonym groups bridge PLC English/abbreviated field names and the Chinese
// point names used in the factory document.
var pointSynonyms = [][]string{
	{"temp", "temperature", "温度", "气温"},
	{"pressure", "press", "压力", "压强"},
	{"level", "液位", "水位", "料位"},
	{"flow", "流量"},
	{"speed", "rpm", "转速", "速度"},
	{"current", "电流"},
	{"voltage", "volt", "电压"},
	{"power", "功率"},
	{"weight", "重量", "称重"},
	{"humidity", "湿度"},
	{"vibration", "振动"},
	{"ph", "酸碱", "ph值"},
	{"conductivity", "电导"},
	{"turbidity", "浊度"},
	{"oxygen", "溶氧", "含氧"},
	{"torque", "扭矩"},
	{"position", "位置", "开度"},
	{"count", "计数", "数量", "产量"},
	{"runtime", "运行时长", "运行时间"},
	{"alarm", "报警", "故障"},
	{"status", "状态", "运行"},
	{"density", "密度"},
	{"viscosity", "粘度"},
	{"height", "高度"},
	{"diameter", "直径"},
}

type mappingCandidate struct {
	WorkshopID   string   `json:"workshopId"`
	WorkshopName string   `json:"workshopName"`
	TileID       string   `json:"tileId"`
	TileName     string   `json:"tileName"`
	PointID      string   `json:"pointId"`
	PointName    string   `json:"pointName"`
	Unit         string   `json:"unit"`
	Source       string   `json:"source"`
	Score        int      `json:"score"`
	Reasons      []string `json:"reasons"`
}

func leafName(path string) string {
	if i := strings.LastIndex(path, "."); i >= 0 {
		path = path[i+1:]
	}
	if i := strings.Index(path, "["); i >= 0 {
		path = path[:i]
	}
	return path
}

// scoreFieldPoint rates one flattened field against one existing point.
// Device/workshop context in the path, exact ID/name hits and synonym hits
// dominate; the value merely being inside the engineering range is a weak
// tie-breaker only.
func scoreFieldPoint(field flatField, ref telemetryPointRef) (int, []string) {
	score := 0
	reasons := []string{}
	leaf := normalizeKey(leafName(field.Path))
	full := normalizeKey(field.Path)
	pointID := normalizeKey(ref.Point.ID)
	pointName := normalizeKey(ref.Point.Name)
	legacy := normalizeKey(ref.Point.LegacyPointID)
	address := normalizeKey(ref.Point.Address)
	node := normalizeKey(ref.Point.Node)

	match := func(target string, exact, contains int, label string) {
		if target == "" || leaf == "" {
			return
		}
		if leaf == target {
			score += exact
			reasons = append(reasons, label+"完全一致")
		} else if len([]rune(target)) >= 3 && len([]rune(leaf)) >= 3 &&
			(strings.Contains(leaf, target) || strings.Contains(target, leaf)) {
			score += contains
			reasons = append(reasons, label+"相似")
		}
	}
	match(pointID, 100, 60, "点位ID")
	match(pointName, 95, 55, "点位名")
	match(legacy, 90, 50, "原始点位ID")
	match(address, 80, 40, "点位地址")
	match(node, 70, 35, "语义节点")

	// Device context: path segments naming the device strongly disambiguate
	// same-named points (e.g. every fermenter has a temperature).
	for _, seg := range strings.FieldsFunc(field.Path, func(r rune) bool { return r == '.' || r == '[' || r == ']' }) {
		segNorm := normalizeKey(seg)
		if segNorm == "" {
			continue
		}
		if segNorm == normalizeKey(ref.TileID) || segNorm == normalizeKey(ref.LegacyDeviceID) {
			score += 35
			reasons = append(reasons, "路径含设备ID")
			break
		}
		if segNorm == normalizeKey(ref.TileName) {
			score += 30
			reasons = append(reasons, "路径含设备名")
			break
		}
	}
	if ws := normalizeKey(ref.WorkshopName); ws != "" && strings.Contains(full, ws) {
		score += 10
		reasons = append(reasons, "路径含车间名")
	}

	synHits := 0
	for _, group := range pointSynonyms {
		fieldHit, pointHit := false, false
		for _, term := range group {
			t := normalizeKey(term)
			if strings.Contains(leaf, t) {
				fieldHit = true
			}
			if strings.Contains(pointName, t) || strings.Contains(pointID, t) {
				pointHit = true
			}
		}
		if fieldHit && pointHit && synHits < 2 {
			score += 40
			synHits++
			reasons = append(reasons, "量测类型同义（"+group[len(group)-1]+"）")
		}
	}

	if field.Numeric != nil {
		if low, high, ok := pointLimits(ref.Point); ok && *field.Numeric >= low && *field.Numeric <= high {
			score += 5
			reasons = append(reasons, "值在量程内")
		}
	}
	return score, reasons
}

const mappingSuggestThreshold = 40

type mappingPreviewField struct {
	flatField
	Suggestion *mappingCandidate  `json:"suggestion"`
	Candidates []mappingCandidate `json:"candidates"`
}

func previewMappings(f StudioFactory, fields []flatField) []mappingPreviewField {
	refs := telemetryFactoryPoints(f)
	out := make([]mappingPreviewField, 0, len(fields))
	for _, field := range fields {
		row := mappingPreviewField{flatField: field, Candidates: []mappingCandidate{}}
		if field.Numeric != nil {
			scored := []mappingCandidate{}
			for _, ref := range refs {
				score, reasons := scoreFieldPoint(field, ref)
				if score < mappingSuggestThreshold {
					continue
				}
				scored = append(scored, mappingCandidate{
					WorkshopID: ref.WorkshopID, WorkshopName: ref.WorkshopName,
					TileID: ref.TileID, TileName: ref.TileName,
					PointID: ref.Point.ID, PointName: ref.Point.Name,
					Unit: ref.Point.Unit, Source: ref.Point.Source,
					Score: score, Reasons: reasons})
			}
			sort.Slice(scored, func(i, j int) bool {
				if scored[i].Score != scored[j].Score {
					return scored[i].Score > scored[j].Score
				}
				if scored[i].TileID != scored[j].TileID {
					return scored[i].TileID < scored[j].TileID
				}
				return scored[i].PointID < scored[j].PointID
			})
			if len(scored) > 3 {
				scored = scored[:3]
			}
			row.Candidates = scored
			if len(scored) > 0 {
				top := scored[0]
				row.Suggestion = &top
			}
		}
		out = append(out, row)
	}
	return out
}

// --- mapping persistence ---------------------------------------------------------

type pointMapping struct {
	Field   string  `json:"field"`
	TileID  string  `json:"tileId"`
	PointID string  `json:"pointId"`
	Scale   float64 `json:"scale"`
	Offset  float64 `json:"offset"`
}

func (s *Server) loadMappings(factory string) ([]pointMapping, error) {
	rows, err := s.db.Query("SELECT field,tile_id,point_id,scale,offset FROM studio_point_mappings WHERE factory_id=? ORDER BY field", factory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []pointMapping{}
	for rows.Next() {
		var m pointMapping
		if err := rows.Scan(&m.Field, &m.TileID, &m.PointID, &m.Scale, &m.Offset); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func readRawBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	return io.ReadAll(r.Body)
}

// --- HTTP handlers -----------------------------------------------------------------

func (s *Server) telemetryMappingPreview(w http.ResponseWriter, r *http.Request) {
	raw, err := readRawBody(w, r, 2<<20)
	if err != nil {
		errJSON(w, 413, "数据包过大或读取中断")
		return
	}
	// Accept {factoryId, payload:{...}} / {factoryId, payload:"<json text>"}
	// and also a bare PLC packet with ?factory= for quick pasting.
	factoryID := r.URL.Query().Get("factory")
	payloadRaw := raw
	var envelope struct {
		FactoryID string          `json:"factoryId"`
		Payload   json.RawMessage `json:"payload"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.FactoryID != "" && len(envelope.Payload) > 0 {
		factoryID = envelope.FactoryID
		payloadRaw = envelope.Payload
		var asText string
		if json.Unmarshal(envelope.Payload, &asText) == nil {
			payloadRaw = []byte(asText)
		}
	}
	if !studioIDPattern.MatchString(factoryID) {
		errJSON(w, 400, "须提供 factoryId")
		return
	}
	packet, err := decodePLCJSON(payloadRaw)
	if err != nil {
		errJSON(w, 400, "PLC JSON 无效："+err.Error())
		return
	}
	f, source, err := s.telemetryFactory(factoryID)
	if errors.Is(err, sql.ErrNoRows) {
		errJSON(w, 404, "工厂不存在")
		return
	}
	if err != nil {
		errJSON(w, 500, "读取工厂失败")
		return
	}
	fields := flattenJSON(packet)
	preview := previewMappings(f, fields)
	matched, numeric := 0, 0
	targetCount := map[string][]string{}
	for _, row := range preview {
		if row.Numeric != nil {
			numeric++
		}
		if row.Suggestion != nil {
			matched++
			key := row.Suggestion.TileID + "|" + row.Suggestion.PointID
			targetCount[key] = append(targetCount[key], row.Path)
		}
	}
	conflicts := []map[string]any{}
	for key, fs := range targetCount {
		if len(fs) > 1 {
			parts := strings.SplitN(key, "|", 2)
			conflicts = append(conflicts, map[string]any{"tileId": parts[0], "pointId": parts[1], "fields": fs})
		}
	}
	sort.Slice(conflicts, func(i, j int) bool { return conflicts[i]["tileId"].(string) < conflicts[j]["tileId"].(string) })
	writeJSON(w, 200, map[string]any{
		"factoryId": f.ID, "factoryName": f.Name, "factorySource": source,
		"fields": preview, "fieldCount": len(preview), "numericCount": numeric,
		"matchedCount": matched, "unmatchedCount": numeric - matched,
		"conflicts": conflicts,
		"note":      "预览不落盘；确认后 PUT /api/studio/telemetry/mapping 保存（整厂替换）",
	})
}

func (s *Server) telemetryMappingList(w http.ResponseWriter, r *http.Request) {
	factory := r.URL.Query().Get("factory")
	if !studioIDPattern.MatchString(factory) {
		errJSON(w, 400, "须提供 factory")
		return
	}
	mappings, err := s.loadMappings(factory)
	if err != nil {
		errJSON(w, 500, "映射读取失败")
		return
	}
	writeJSON(w, 200, map[string]any{"factoryId": factory, "mappings": mappings, "count": len(mappings)})
}

func (s *Server) telemetryMappingSave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FactoryID string         `json:"factoryId"`
		Mappings  []pointMapping `json:"mappings"`
	}
	raw, err := readRawBody(w, r, 2<<20)
	if err != nil || json.Unmarshal(raw, &in) != nil {
		errJSON(w, 400, "请求须为 {factoryId,mappings:[...]}")
		return
	}
	if !studioIDPattern.MatchString(in.FactoryID) {
		errJSON(w, 400, "factoryId 无效")
		return
	}
	if len(in.Mappings) > flatMaxFields {
		errJSON(w, 400, "映射条数超限")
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
	refs := map[string]telemetryPointRef{}
	for _, ref := range telemetryFactoryPoints(f) {
		refs[ref.TileID+"|"+ref.Point.ID] = ref
	}
	seenField, seenTarget := map[string]bool{}, map[string]bool{}
	warnings := []string{}
	for i := range in.Mappings {
		m := &in.Mappings[i]
		m.Field = strings.TrimSpace(m.Field)
		if m.Field == "" || len(m.Field) > 512 {
			errJSON(w, 400, "映射字段名无效")
			return
		}
		if m.Scale == 0 {
			m.Scale = 1
		}
		if math.IsNaN(m.Scale+m.Offset) || math.IsInf(m.Scale+m.Offset, 0) {
			errJSON(w, 400, "scale/offset 无效")
			return
		}
		ref, ok := refs[m.TileID+"|"+m.PointID]
		if !ok {
			errJSON(w, 400, "映射目标点位不存在："+m.TileID+"/"+m.PointID)
			return
		}
		if seenField[m.Field] {
			errJSON(w, 400, "映射字段重复："+m.Field)
			return
		}
		if seenTarget[m.TileID+"|"+m.PointID] {
			errJSON(w, 400, "多个字段映射到同一点位："+m.TileID+"/"+m.PointID)
			return
		}
		seenField[m.Field] = true
		seenTarget[m.TileID+"|"+m.PointID] = true
		if ref.Point.Source == "mqtt" || ref.Point.Source == "iotdb" {
			warnings = append(warnings, m.TileID+"/"+m.PointID+" 数据源为 "+ref.Point.Source+"，HTTP 推送值不会覆盖其运行读数")
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		errJSON(w, 500, "映射保存失败")
		return
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM studio_point_mappings WHERE factory_id=?", in.FactoryID); err != nil {
		errJSON(w, 500, "映射保存失败")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, m := range in.Mappings {
		if _, err := tx.Exec("INSERT INTO studio_point_mappings(factory_id,field,tile_id,point_id,scale,offset,updated_at,updated_by) VALUES(?,?,?,?,?,?,?,?)",
			in.FactoryID, m.Field, m.TileID, m.PointID, m.Scale, m.Offset, now, telemetryWho(r)); err != nil {
			errJSON(w, 500, "映射保存失败")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		errJSON(w, 500, "映射保存失败")
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok": true, "factoryId": in.FactoryID, "factorySource": source,
		"count": len(in.Mappings), "warnings": warnings,
		"note": "整厂替换保存；推送入口 POST /api/studio/telemetry/ingest/" + in.FactoryID,
	})
}

// telemetryIngest accepts one PLC packet, applies the saved mapping, updates
// frozen live values, and evaluates alarms immediately. History rows are
// written by the periodic sampler from these live values.
func (s *Server) telemetryIngest(w http.ResponseWriter, r *http.Request, factoryID string) {
	if !studioIDPattern.MatchString(factoryID) {
		errJSON(w, 400, "须提供工厂 ID：/telemetry/ingest/{factoryId}")
		return
	}
	raw, err := readRawBody(w, r, 2<<20)
	if err != nil {
		errJSON(w, 413, "数据包过大或读取中断")
		return
	}
	packet, err := decodePLCJSON(raw)
	if err != nil {
		errJSON(w, 400, "PLC JSON 无效："+err.Error())
		return
	}
	mappings, err := s.loadMappings(factoryID)
	if err != nil {
		errJSON(w, 500, "映射读取失败")
		return
	}
	if len(mappings) == 0 {
		errJSON(w, 409, "该工厂尚未保存映射配置，先预览并确认映射")
		return
	}
	f, _, err := s.telemetryFactory(factoryID)
	if errors.Is(err, sql.ErrNoRows) {
		errJSON(w, 404, "工厂不存在")
		return
	}
	if err != nil {
		errJSON(w, 500, "读取工厂失败")
		return
	}
	refs := map[string]telemetryPointRef{}
	for _, ref := range telemetryFactoryPoints(f) {
		refs[ref.TileID+"|"+ref.Point.ID] = ref
	}
	byField := map[string]flatField{}
	for _, field := range flattenJSON(packet) {
		byField[field.Path] = field
	}
	now := time.Now().UTC()
	updated := []map[string]any{}
	alarms := []studioAlarm{}
	mappedFields := map[string]bool{}
	for _, m := range mappings {
		field, ok := byField[m.Field]
		if !ok || field.Numeric == nil {
			continue
		}
		mappedFields[m.Field] = true
		value := *field.Numeric*m.Scale + m.Offset
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		if _, err := s.db.Exec(`INSERT INTO studio_live_values(factory_id,tile_id,point_id,value,source,updated_at) VALUES(?,?,?,?,?,?)
			ON CONFLICT(factory_id,tile_id,point_id) DO UPDATE SET value=excluded.value,source=excluded.source,updated_at=excluded.updated_at`,
			factoryID, m.TileID, m.PointID, value, "http-push", now.Format(time.RFC3339Nano)); err != nil {
			errJSON(w, 500, "实时值保存失败")
			return
		}
		s.telemetryMu.Lock()
		if s.telemetry != nil {
			s.telemetry.live[liveKey(factoryID, m.TileID, m.PointID)] = studioLiveValue{
				FactoryID: factoryID, TileID: m.TileID, PointID: m.PointID,
				Value: value, Source: "http-push", At: now}
		}
		s.telemetryMu.Unlock()
		updated = append(updated, map[string]any{"field": m.Field, "tileId": m.TileID, "pointId": m.PointID, "value": value})
		if ref, ok := refs[m.TileID+"|"+m.PointID]; ok {
			if low, high, has := pointLimits(ref.Point); has {
				if alarm, _, err := s.evaluateAlarm(alarmObservation{
					FactoryID: f.ID, FactoryName: f.Name,
					WorkshopID: ref.WorkshopID, WorkshopName: ref.WorkshopName,
					TileID: ref.TileID, TileName: ref.TileName,
					PointID: ref.Point.ID, PointName: ref.Point.Name, Unit: ref.Point.Unit,
					Source: "http-push", Value: value, Low: low, High: high, At: now}); err == nil && alarm != nil {
					alarms = append(alarms, *alarm)
				}
			}
		}
	}
	unmatched := []string{}
	for path, field := range byField {
		if field.Numeric != nil && !mappedFields[path] {
			unmatched = append(unmatched, path)
		}
	}
	sort.Strings(unmatched)
	if len(unmatched) > 100 {
		unmatched = unmatched[:100]
	}
	writeJSON(w, 200, map[string]any{
		"ok": true, "factoryId": factoryID, "at": now.Format(time.RFC3339Nano),
		"accepted": len(updated), "updated": updated, "alarms": alarms,
		"unmatchedFields": unmatched,
	})
}

// --- runtime overlay ---------------------------------------------------------------

// studioSampleForFactory is the runtime sampling entry that knows the
// factory, so HTTP-pushed live values can overlay the base sample. Demo mode
// keeps pure simulation (real pushes never masquerade as simulation, and
// vice versa); production overlays only points not bound to MQTT/IoTDB.
func (s *Server) studioSampleForFactory(factoryID string, tile StudioTile, now time.Time) StudioSample {
	sample := s.studioSample(tile, now)
	if s.studioDemo || factoryID == "" || s.db == nil {
		return sample
	}
	if err := s.ensureTelemetry(); err != nil {
		return sample
	}
	points := map[string]StudioPoint{}
	for _, p := range tile.Points {
		points[p.ID] = p
	}
	s.telemetryMu.Lock()
	live := map[string]studioLiveValue{}
	if s.telemetry != nil {
		for _, r := range sample.Readings {
			if v, ok := s.telemetry.live[liveKey(factoryID, tile.ID, r.ID)]; ok {
				live[r.ID] = v
			}
		}
	}
	s.telemetryMu.Unlock()
	if len(live) == 0 {
		return sample
	}
	staleAfter := time.Duration(telemetryStaleSec()) * time.Second
	changed := false
	for i := range sample.Readings {
		r := &sample.Readings[i]
		v, ok := live[r.ID]
		if !ok {
			continue
		}
		if p, ok := points[r.ID]; ok && (p.Source == "mqtt" || p.Source == "iotdb") {
			continue // bound sources keep their own acquisition path
		}
		age := now.Sub(v.At)
		if age < 0 {
			age = 0
		}
		ageSec := int64(age.Seconds())
		value := v.Value
		r.Value = &value
		r.Source = "http"
		r.At = v.At.UTC().Format(time.RFC3339Nano)
		r.CollectedAt = r.At
		r.AgeSec = &ageSec
		r.Alarm = false
		if age > staleAfter {
			r.Quality = "stale" // frozen last value, explicitly aged
		} else {
			r.Quality = "online"
			if p, ok := points[r.ID]; ok {
				if low, high, has := pointLimits(p); has && (value < low || value > high) {
					r.Alarm = true
				}
			}
		}
		changed = true
	}
	if !changed {
		return sample
	}
	// Recompute tile state from the merged readings.
	valid, alarms := 0, 0
	state := "unconnected"
	for _, r := range sample.Readings {
		if currentStudioValue(r) {
			valid++
		}
		if r.Alarm {
			alarms++
		}
		next := "unconnected"
		switch {
		case r.Alarm:
			next = "alarm"
		case r.Quality == "offline":
			next = "offline"
		case r.Quality == "stale":
			next = "stale"
		case r.Quality == "online":
			next = "normal"
		}
		if statePriority(next) > statePriority(state) {
			state = next
		}
	}
	sample.State.ValidCount = valid
	sample.State.AlarmCount = alarms
	sample.State.State = state
	sample.State.At = now.UTC().Format(time.RFC3339Nano)
	return sample
}
