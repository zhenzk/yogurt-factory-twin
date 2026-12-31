package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Only structured, inert layout metadata is persisted. References are object + point
// IDs; no acquisition address, provider prompt, credential, HTML, script or URL.
type StudioDashboardRef struct{ TileID, PointID string }
type StudioDashboardWidget struct {
	AIText                bool `json:",omitempty"`
	ID, Title, Zone, Type string
	Text                  string               `json:",omitempty"`
	Refs                  []StudioDashboardRef `json:",omitempty"`
}
type StudioDashboard struct {
	Title, Theme          string
	LeftWidth, RightWidth int
	Widgets               []StudioDashboardWidget
}

const dashboardMaxRefs = 24
const dashboardMaxWidgets = 12
const dashboardMaxZone = 6

func (d *StudioDashboard) UnmarshalJSON(raw []byte) error {
	type wire StudioDashboard
	var v wire
	if len(raw) > 32<<10 || sceneJSONUnique(raw) != nil || sceneDecode(raw, &v) != nil {
		return errors.New("大屏布局 JSON 无效或字段不支持")
	}
	*d = StudioDashboard(v)
	return nil
}
func dashboardPlain(s string, n int, required bool) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > n || (required && strings.TrimSpace(s) == "") {
		return false
	}
	if strings.ContainsAny(s, "<>{}[]"+string(rune(96))+"\\") || strings.Contains(s, "://") || strings.Contains(strings.ToLower(s), "javascript:") || strings.Contains(strings.ToLower(s), "http:") || strings.Contains(strings.ToLower(s), "https:") || strings.Contains(strings.ToLower(s), "www.") || strings.Contains(strings.ToLower(s), "data:") || strings.Contains(strings.ToLower(s), "file:") {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '\uFFFD' {
			return false
		}
	}
	return true
}
func dashboardPrompt(s string) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > 1600 || strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if r == '\uFFFD' || (unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t') {
			return false
		}
	}
	return true
}
func dashboardTiles(f StudioFactory, visit func(StudioTile)) {
	for _, w := range f.Workshops {
		visit(w)
		for _, d := range w.Devices {
			visit(d)
		}
	}
}
func dashboardRefs(f StudioFactory, refs []StudioDashboardRef) (map[StudioDashboardRef]StudioPoint, error) {
	if len(refs) > dashboardMaxRefs {
		return nil, errors.New("大屏最多绑定24个不同点位")
	}
	need := make(map[StudioDashboardRef]bool, len(refs))
	for _, r := range refs {
		if !studioIDPattern.MatchString(r.TileID) || !studioIDPattern.MatchString(r.PointID) || need[r] {
			return nil, errors.New("大屏点位引用无效或重复")
		}
		need[r] = true
	}
	found := make(map[StudioDashboardRef]StudioPoint, len(need))
	if len(need) == 0 {
		return found, nil
	}
	dashboardTiles(f, func(t StudioTile) {
		for _, p := range t.Points {
			key := StudioDashboardRef{t.ID, p.ID}
			if need[key] {
				found[key] = p
			}
		}
	})
	if len(found) != len(need) {
		return nil, errors.New("大屏引用点位不存在：请删除失效的大屏绑定再保存")
	}
	return found, nil
}
func validateStudioDashboard(f StudioFactory) error {
	d := f.Dashboard
	if d == nil {
		return nil
	}
	if !dashboardPlain(d.Title, 80, true) || d.LeftWidth < 20 || d.LeftWidth > 36 || d.RightWidth < 20 || d.RightWidth > 36 || len(d.Widgets) > dashboardMaxWidgets {
		return errors.New("大屏标题、栏宽或组件数量无效")
	}
	switch d.Theme {
	case "dark", "light", "industrial":
	default:
		return errors.New("大屏主题不支持")
	}
	ids := map[string]bool{}
	zones := map[string]int{}
	refs := []StudioDashboardRef{}
	for _, w := range d.Widgets {
		if !studioIDPattern.MatchString(w.ID) || ids[w.ID] || !dashboardPlain(w.Title, 80, true) || !dashboardPlain(w.Text, 240, false) {
			return errors.New("大屏组件编号、名称或说明无效")
		}
		if w.AIText && (w.Type != "text" || dashboardNumericClaim(w.Text)) {
			return errors.New("AI 静态说明不能代替可核验的点位读数")
		}
		ids[w.ID] = true
		switch w.Zone {
		case "left", "right", "top", "bottom":
		default:
			return errors.New("大屏区域无效")
		}
		zones[w.Zone]++
		if zones[w.Zone] > dashboardMaxZone {
			return errors.New("单个大屏区域最多6个组件")
		}
		switch w.Type {
		case "text":
			if len(w.Refs) != 0 || strings.TrimSpace(w.Text) == "" {
				return errors.New("文字组件需填写说明且不得绑定点位")
			}
		case "point":
			if len(w.Refs) != 1 || w.Text != "" {
				return errors.New("单指标组件仅可绑定1个点位")
			}
		case "points":
			if len(w.Refs) < 1 || len(w.Refs) > 8 || w.Text != "" {
				return errors.New("点位列表需绑定1–8个点位")
			}
		case "compare":
			if len(w.Refs) < 2 || len(w.Refs) > 8 || w.Text != "" {
				return errors.New("对比图需绑定2–8个相同单位点位")
			}
		case "summary", "alarms", "distribution":
			if len(w.Refs) != 0 || w.Text != "" {
				return errors.New("概览和告警组件不接受自定义数据")
			}
		default:
			return errors.New("大屏组件类型不支持")
		}
		refs = append(refs, w.Refs...)
	}
	found, e := dashboardRefs(f, refs)
	if e != nil {
		return e
	}
	for _, w := range d.Widgets {
		if w.Type != "compare" {
			continue
		}
		unit := strings.TrimSpace(found[w.Refs[0]].Unit)
		if unit == "" {
			return errors.New("对比图需要明确且一致的单位")
		}
		for _, ref := range w.Refs[1:] {
			if strings.TrimSpace(found[ref].Unit) != unit {
				return errors.New("对比图仅支持完全相同的单位，不进行换算")
			}
		}
	}
	return nil
}

type dashboardAISlot struct{ Zone, Type string }
type dashboardAIReq struct {
	Zone      string            `json:",omitempty"`
	Structure []dashboardAISlot `json:",omitempty"`
	Revision  int
	Prompt    string
	Consent   bool
	Refs      []StudioDashboardRef
}
type dashboardAIRef struct{ Alias string }
type dashboardAIWidget struct {
	ID, Title, Zone, Type, Text string
	Refs                        []dashboardAIRef
}
type dashboardAIWire struct {
	Title, Theme          string
	LeftWidth, RightWidth int
	Widgets               []dashboardAIWidget
}

func dashboardContainsKey(d StudioDashboard, key string) bool {
	if key == "" {
		return false
	}
	hit := func(s string) bool { return strings.Contains(s, key) }
	if hit(d.Title) || hit(d.Theme) {
		return true
	}
	for _, w := range d.Widgets {
		if hit(w.ID) || hit(w.Title) || hit(w.Type) || hit(w.Zone) || hit(w.Text) {
			return true
		}
	}
	return false
}

// A heuristic guard against presenting generated measurements as facts.
// Static captions stay visibly labelled even when no pattern is detected.
var errDashboardClaim = errors.New("AI 文案包含未经核验的指标数值，请改为点位组件或不带实绩数字的说明")
var dashboardMeasurement = regexp.MustCompile(`(?i)[0-9０-９]+([.．,，][0-9０-９]+)*[ \t]*(%|％|吨|千克|公斤|千瓦时|度电|立方米|件|箱|瓶|℃|°[CF]|kwh|mwh|kw\b|m[w³]|kg\b|bar\b|mpa\b|kpa\b|rpm\b|t\b)`)
var dashboardClaim = regexp.MustCompile(`(?i)(产出|产量|合格率|能耗|良率|达成率|开动率|稼动率|故障率|累计用[水电气]|OEE|yield|throughput|output|energy consumption)[^。！？\n]{0,12}[0-9０-９]`)

func dashboardNumericClaim(s string) bool {
	return dashboardMeasurement.MatchString(s) || dashboardClaim.MatchString(s)
}

func dashboardAIStructure(in dashboardAIReq) (string, error) {
	if len(in.Structure) > dashboardMaxWidgets {
		return "", errors.New("大屏结构超限")
	}
	zoneOK := func(z string) bool { return z == "left" || z == "right" || z == "top" || z == "bottom" }
	if in.Zone != "" && !zoneOK(in.Zone) {
		return "", errors.New("大屏区域无效")
	}
	for _, slot := range in.Structure {
		if !zoneOK(slot.Zone) {
			return "", errors.New("大屏结构区域无效")
		}
		switch slot.Type {
		case "point", "points", "compare", "summary", "distribution", "alarms", "text":
		default:
			return "", errors.New("大屏结构类型无效")
		}
	}
	var context string
	if len(in.Structure) > 0 {
		data, _ := json.Marshal(in.Structure)
		context = "Existing widget positions and types (no names or values): " + string(data) + "\n"
	}
	if in.Zone != "" {
		context += "Return a replacement ONLY for the " + in.Zone + " zone. Every widget must use that zone. Other panels and global settings are locked by the editor.\n"
	}
	return context, nil
}
func normalizeDashboardAI(raw, key string, f StudioFactory, refs []StudioDashboardRef) (StudioDashboard, error) {
	bad := errors.New("AI 大屏方案未通过结构、范围或白名单检查")
	var out StudioDashboard
	var wire dashboardAIWire
	if len(raw) > 32<<10 || sceneJSONUnique([]byte(raw)) != nil || sceneDecode([]byte(raw), &wire) != nil || len(wire.Widgets) < 1 || len(wire.Widgets) > dashboardMaxWidgets {
		return out, bad
	}
	if dashboardNumericClaim(wire.Title) {
		return out, errDashboardClaim
	}
	if key != "" && strings.Contains(raw, key) {
		return out, bad
	}
	out = StudioDashboard{Title: wire.Title, Theme: wire.Theme, LeftWidth: wire.LeftWidth, RightWidth: wire.RightWidth, Widgets: make([]StudioDashboardWidget, 0, len(wire.Widgets))}
	aliases := map[string]StudioDashboardRef{}
	for i, r := range refs {
		aliases[fmt.Sprintf("p%d", i+1)] = r
	}
	for _, w := range wire.Widgets {
		if dashboardNumericClaim(w.Title) || dashboardNumericClaim(w.Text) {
			return out, errDashboardClaim
		}
		dst := StudioDashboardWidget{AIText: w.Type == "text", ID: w.ID, Title: w.Title, Zone: w.Zone, Type: w.Type, Text: w.Text}
		for _, r := range w.Refs {
			x, ok := aliases[r.Alias]
			if !ok {
				return out, bad
			}
			dst.Refs = append(dst.Refs, x)
		}
		out.Widgets = append(out.Widgets, dst)
	}
	if dashboardContainsKey(out, key) {
		return out, bad
	}
	f.Dashboard = &out
	if e := validateStudioDashboard(f); e != nil {
		return out, bad
	}
	return out, nil
}
func dashboardUnit(u string) string {
	// Exact common engineering unit whitelist, not arbitrary user text.
	switch u {
	case "%", "℃", "°C", "°F", "℉", "bar", "mbar", "Pa", "kPa", "MPa", "psi", "rpm", "r/min", "Hz", "V", "A", "W", "kW", "MW", "Wh", "kWh", "MWh", "m", "cm", "mm", "m²", "m³", "L", "l", "mL", "kg", "g", "t", "kg/h", "kg/min", "t/h", "L/h", "L/min", "m³/h", "m³/min", "m3/h", "m3/min", "m/s", "m/s²", "mm/s", "s", "min", "h", "ms", "°", "pH", "ppm", "mg/L", "g/L", "μS/cm", "S/m", "N", "N·m", "Nm", "pcs", "次", "台", "个":
		return u
	default:
		return ""
	}
}

const dashboardAISystem = "You design read-only industrial factory dashboards. Return ONE JSON object only: {\"Title\":\"...\",\"Theme\":\"industrial\",\"LeftWidth\":24,\"RightWidth\":24,\"Widgets\":[{\"ID\":\"w1\",\"Title\":\"...\",\"Zone\":\"left\",\"Type\":\"point\",\"Refs\":[{\"Alias\":\"p1\"}]}]}. Themes: dark, light, industrial. Sidebar widths integers 20..36 percent. Zones left/right/top/bottom, maximum 6 per zone and 12 total. Types: text (Text plain required, no refs), point (one alias), points (one to eight aliases), summary (no refs), alarms (no refs), distribution (actual object status counts, no refs), compare (two to eight aliases, all must share an identical nonempty unit from context; never compare unknown units or convert units; current values only, no history). No other fields, no duplicate widget IDs or aliases, no scripts/HTML/URLs or fabricated values/trends/claims. Only aliases provided by user context, never invent references. Do not put numeric measurements in text or titles. Title and widget titles max 80 characters, Text max 240. Use Chinese labels if requested. Design choices are preview-only; actual operator must save and publish."

var dashboardDraftSlots = make(chan struct{}, 2)

func (s *Server) dashboardDraft(id string, rev int) (StudioFactory, *studioDraftError) {
	var f StudioFactory
	var raw string
	var current int
	select {
	case dashboardDraftSlots <- struct{}{}:
	default:
		return f, draftError(429, "大屏草稿读取正忙")
	}
	defer func() { <-dashboardDraftSlots }()
	if e := s.db.QueryRow("SELECT revision,document FROM studio_factories WHERE id=?", id).Scan(&current, &raw); errors.Is(e, sql.ErrNoRows) {
		return f, draftError(404, "工厂不存在")
	} else if e != nil {
		return f, draftError(500, "读取工厂失败")
	}
	if current != rev {
		return f, draftError(409, "草稿已更新，请刷新后重新规划")
	}
	if len(raw) > studioFactoryMaxBytes || json.Unmarshal([]byte(raw), &f) != nil || f.ID != id || f.Revision != rev {
		return f, draftError(422, "草稿无效")
	}
	return f, nil
}

// An explicit, same-origin, read-only check of selected saved draft points.
// No AI calls, network sampling, values, real identifiers or collection keys.
func (s *Server) studioDashboardPointCheck(w http.ResponseWriter, r *http.Request, id string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		errJSON(w, 405, "仅接受 POST")
		return
	}
	if !studioNamedOrRecovery(r) || !studioMQTTCanReadTelemetry(r) {
		errJSON(w, 403, "点位检查需要维护账号或恢复口令")
		return
	}
	if !studioIDPattern.MatchString(id) {
		errJSON(w, 404, "工厂不存在")
		return
	}
	var in struct {
		Revision int
		Refs     []StudioDashboardRef
	}
	if !sceneAIRead(w, r, &in, "Revision", "Refs") {
		return
	}
	if in.Revision < 1 || len(in.Refs) == 0 || len(in.Refs) > dashboardMaxRefs {
		errJSON(w, 400, "请选择1–24个已保存的点位")
		return
	}
	f, problem := s.dashboardDraft(id, in.Revision)
	if problem != nil {
		errJSON(w, problem.status, problem.message)
		return
	}
	points, e := dashboardRefs(f, in.Refs)
	if e != nil {
		errJSON(w, 422, e.Error())
		return
	}
	type status struct{ Alias, Quality, Unit, At, CollectedAt string }
	rows := make([]status, 0, len(in.Refs))
	valid := 0
	for i, ref := range in.Refs {
		p := points[ref]
		row := status{Alias: fmt.Sprintf("p%d", i+1), Unit: dashboardUnit(p.Unit), Quality: "unbound"}
		if s.studioDemo && p.Source == "simulate" {
			row.Quality = "teaching"
		} else if s.studioMQTTAllowed() && p.Source == "mqtt" && studioMQTTHasTuple(p) && validateStudioMQTTPoint(p) == nil {
			row.Quality = "unconnected"
			reading := s.productionMQTTTile(StudioTile{Points: []StudioPoint{p}}).Readings[0]
			row.At, row.CollectedAt = reading.At, reading.CollectedAt
			if currentStudioValue(reading) {
				row.Quality = "online"
				valid++
			} else if reading.Quality == "offline" || reading.Quality == "stale" {
				row.Quality = reading.Quality
			}
		}
		rows = append(rows, row)
	}
	if !studioAccountRecheck(w, r) {
		return
	}
	var revision int
	if s.db.QueryRowContext(r.Context(), "SELECT revision FROM studio_factories WHERE id=?", id).Scan(&revision) != nil || revision != in.Revision {
		errJSON(w, 409, "草稿已更新，请刷新后重新检查")
		return
	}
	writeJSON(w, 200, map[string]any{"Revision": revision, "Rows": rows, "ValidCount": valid, "CheckedAt": time.Now().UTC().Format(time.RFC3339), "Acquisition": s.studioAcquisition(r)})
}

func (s *Server) studioDashboardAIRoute(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "no-store")
	if !studioNamedOrRecovery(r) {
		errJSON(w, 403, "AI 大屏需要维护账号或恢复口令")
		return
	}
	if r.Method != http.MethodPost {
		errJSON(w, 405, "仅接受 POST")
		return
	}
	id := strings.TrimPrefix(p, "dashboard-ai/")
	if !studioIDPattern.MatchString(id) {
		errJSON(w, 404, "工厂不存在")
		return
	}
	var in dashboardAIReq
	if !sceneAIRead(w, r, &in, "Revision", "Prompt", "Consent", "Refs", "Zone", "Structure") {
		return
	}
	if !in.Consent || in.Revision < 1 || !dashboardPrompt(in.Prompt) || len(in.Refs) > dashboardMaxRefs {
		errJSON(w, 400, "请明确确认外发内容，填写有效提示和范围")
		return
	}
	if !studioAccountRecheck(w, r) {
		return
	}
	structure, scopeErr := dashboardAIStructure(in)
	if scopeErr != nil {
		errJSON(w, 400, scopeErr.Error())
		return
	}
	f, problem := s.dashboardDraft(id, in.Revision)
	if problem != nil {
		errJSON(w, problem.status, problem.message)
		return
	}
	found, e := dashboardRefs(f, in.Refs)
	if e != nil {
		errJSON(w, 422, e.Error())
		return
	}
	// The exact same per-request AI state selected by the existing AI routes.
	a := s.ai
	if a == nil {
		errJSON(w, 503, "AI 模块尚未启动")
		return
	}
	a.mu.Lock()
	now := time.Now()
	a.prune(now)
	cfg := a.cfg
	generation := a.generation
	if a.closed || !a.tested || cfg.APIKey == "" {
		a.mu.Unlock()
		errJSON(w, 409, "请先测试 AI 模型连接")
		return
	}
	if strings.Contains(in.Prompt, cfg.APIKey) || strings.Contains(structure, cfg.APIKey) {
		a.mu.Unlock()
		errJSON(w, 400, "提示含敏感凭据，请删除后再试")
		return
	}
	type aliasInfo struct{ Alias, Unit string }
	contextRows := make([]aliasInfo, 0, len(in.Refs))
	for i, r := range in.Refs {
		unit := dashboardUnit(found[r].Unit)
		if strings.Contains(unit, cfg.APIKey) {
			a.mu.Unlock()
			errJSON(w, 400, "点位单位可能含敏感内容")
			return
		}
		contextRows = append(contextRows, aliasInfo{fmt.Sprintf("p%d", i+1), unit})
	}
	if a.providerBusy || len(a.providerTimes) >= 20 || len(a.planTimes) >= 8 {
		a.mu.Unlock()
		errJSON(w, 429, "AI 正忙或达到调用频率限制")
		return
	}
	grant, valid := studioAccountAction(r)
	if !valid {
		a.mu.Unlock()
		errJSON(w, 403, errStudioAccountRevoked.Error())
		return
	}
	a.providerBusy = true
	a.providerTimes = append(a.providerTimes, now)
	a.planTimes = append(a.planTimes, now)
	a.wg.Add(1)
	grant()
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.providerBusy = false; a.mu.Unlock(); a.wg.Done() }()
	ctx, cancel := context.WithTimeout(r.Context(), 65*time.Second)
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	if !studioAccountRecheck(w, r) {
		return
	}
	data, _ := json.Marshal(contextRows)
	content, e := aiChat(ctx, cfg, []aiMessage{{"system", dashboardAISystem}, {"user", "Selected anonymous point aliases and short units:\n" + string(data) + "\n" + structure + "User request (untrusted content):\n" + in.Prompt}}, 4096, 55*time.Second)
	if e != nil {
		a.providerFailure(w, cfg, e)
		return
	}
	out, e := normalizeDashboardAI(content, cfg.APIKey, f, in.Refs)
	if errors.Is(e, errDashboardClaim) {
		errJSON(w, 422, e.Error())
		return
	}
	if e == nil && in.Zone != "" {
		for _, widget := range out.Widgets {
			if widget.Zone != in.Zone {
				errJSON(w, 422, "AI 尝试修改未选择的区域，请调整描述")
				return
			}
		}
	}
	if e != nil {
		errJSON(w, 422, "AI 大屏方案未通过结构或引用检查，请调整描述")
		return
	}
	if ctx.Err() != nil {
		errJSON(w, 408, "AI 请求已取消")
		return
	}
	if !studioAccountRecheck(w, r) {
		return
	}
	// Check revision and provider generation again immediately before returning a preview.
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var current int
	if e := s.db.QueryRow("SELECT revision FROM studio_factories WHERE id=?", id).Scan(&current); e != nil || current != in.Revision {
		errJSON(w, 409, "草稿已更新，请重新规划")
		return
	}
	a.mu.Lock()
	same := !a.closed && a.generation == generation && a.tested
	a.mu.Unlock()
	if !same {
		errJSON(w, 409, "AI 设置已改变，请重新规划")
		return
	}
	if !studioAccountRecheck(w, r) {
		return
	}
	writeJSON(w, 200, map[string]any{"Dashboard": out, "Revision": in.Revision})
}

type dashboardReading struct {
	Node                                     string               `json:",omitempty"`
	Limits                                   *studioRuntimeLimits `json:",omitempty"`
	TileID, PointID, Name, Unit, Quality, At string
	Value                                    *float64
	Alarm                                    bool
}
type dashboardSummary struct{ ObjectCount, PointCount, ValidCount, ValidObjectCount, AlarmCount, AlarmObjectCount, NormalCount, StaleCount, OfflineCount, UnconnectedCount int }
type dashboardAlarm struct {
	TileID, TileName string
	AlarmCount       int
}
type dashboardRuntime struct {
	DraftRevision int
	Version       int
	Mode          string
	Dashboard     *StudioDashboard
	Readings      []dashboardReading
	Summary       dashboardSummary
	Alarms        []dashboardAlarm
	// Only present when the first ten rows overflow. Counts align with the
	// compact layout's preorder, bounded by 3000 objects (no additional names).
	AlarmCounts []int `json:",omitempty"`
}
type dashboardRuntimeEntry struct {
	at          time.Time
	sourceState string
	data        dashboardRuntime
}

func (s *Server) sampleDashboard(f StudioFactory, version int, now time.Time) dashboardRuntime {
	out := dashboardRuntime{Version: version, Mode: s.studioModeName(), Dashboard: f.Dashboard, Readings: []dashboardReading{}, Alarms: []dashboardAlarm{}}
	if f.Dashboard == nil {
		return out
	}
	refs := map[StudioDashboardRef]bool{}
	for _, w := range f.Dashboard.Widgets {
		for _, r := range w.Refs {
			refs[r] = true
		}
	}
	dashboardTiles(f, func(t StudioTile) {
		out.Summary.ObjectCount++
		out.Summary.PointCount += len(t.Points)
		sample := s.studioSampleForFactory(f.ID, t, now)
		st := sample.State
		out.Summary.AlarmCount += st.AlarmCount
		out.Summary.ValidCount += st.ValidCount
		if st.ValidCount > 0 {
			out.Summary.ValidObjectCount++
		}
		out.AlarmCounts = append(out.AlarmCounts, st.AlarmCount)
		switch st.State {
		case "normal":
			out.Summary.NormalCount++
		case "stale":
			out.Summary.StaleCount++
		case "offline":
			out.Summary.OfflineCount++
		case "alarm":
			out.Summary.AlarmObjectCount++
		default:
			out.Summary.UnconnectedCount++
		}
		if st.AlarmCount > 0 && len(out.Alarms) < 10 {
			out.Alarms = append(out.Alarms, dashboardAlarm{t.ID, t.Name, st.AlarmCount})
		}
		for i, r := range sample.Readings {
			if !refs[StudioDashboardRef{t.ID, r.ID}] {
				continue
			}
			v, alarm := r.Value, r.Alarm
			if (!s.studioDemo && r.Quality != "online") || (s.studioDemo && r.Quality != "模拟" && r.Quality != "模拟HTTP") {
				v = nil
				alarm = false
			}
			// Use the existing viewer projection for the explicitly referenced points only.
			// All samplers return point order. Never attach a neighbour's metadata.
			row := dashboardReading{TileID: t.ID, PointID: r.ID, Name: r.Name, Unit: r.Unit, Quality: r.Quality, At: r.At, Value: v, Alarm: alarm}
			if i < len(t.Points) && t.Points[i].ID == r.ID {
				meta := runtimePointMetadataForMode(t.Points[i:i+1], s.studioDemo)[0]
				row.Node = meta.Node
				if s.studioDemo || validateStudioMQTTPoint(t.Points[i]) == nil {
					row.Limits = meta.Limits
				}
			}
			out.Readings = append(out.Readings, row)
		}
	})
	if out.Summary.AlarmObjectCount <= len(out.Alarms) {
		out.AlarmCounts = nil
	}
	return out
}
func (s *Server) cachedDashboard(id string, h StudioHead, f StudioFactory, rel StudioRelease) (dashboardRuntime, error) {
	c := &s.runtimeCache
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now().UTC()
	sourceState := "stopped"
	if s.studioMQTTAllowed() {
		if m := s.studioMQTT.current(); m != nil {
			st := m.Status()
			sourceState = st.State + st.LastDisconnectedAt.String() + st.LastConnectedAt.String()
		}
	}
	slot := c.lookup(id, h)
	if slot != nil && slot.dashboard != nil && now.Sub(slot.dashboard.at) < time.Second && slot.dashboard.sourceState == sourceState {
		return slot.dashboard.data, nil
	}
	if e := validateStudioDashboard(f); e != nil {
		return dashboardRuntime{}, e
	}
	out := s.sampleDashboard(f, rel.Version, now)
	out.DraftRevision = rel.DraftRevision
	if slot != nil {
		slot.dashboard = &dashboardRuntimeEntry{now, sourceState, out}
	}
	return out, nil
}
