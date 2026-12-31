package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const studioReleaseLimit = 40
const studioReleaseBytes = 128 << 20

type StudioPoint struct {
	// Display controls default detail visibility, not binding or alarm evaluation. nil preserves historical visibility.
	Display                               *bool `json:",omitempty"`
	ID, Name, Unit, Source, Address, Node string
	SourceID, Topic, ClientID, Group, Key string `json:",omitempty"`
	Min, Max, Base, PeriodSec             float64
	AlarmEnabled                          bool
	AlarmLow, AlarmHigh                   float64
	LegacyPointID, LegacyBehavior         string `json:",omitempty"`
}
type StudioRelease struct {
	Version, DraftRevision int
	PublishedAt, Note      string
}
type StudioHead struct {
	ActiveVersion, Generation int
	UpdatedAt                 string
}
type StudioReleaseRequest struct {
	Action                                        string
	ExpectedRevision, ExpectedGeneration, Version int
	Note                                          string
	ConfirmVisitInvalidation                      bool
}
type StudioRuntime struct {
	Factory StudioFactory
	Release StudioRelease
	Head    StudioHead
	Assets  []StudioAsset
	Mode    string
	Sample  bool
}

func (s *Server) initStudioRelease() error {
	_, e := s.db.Exec("CREATE TABLE IF NOT EXISTS studio_releases(factory_id TEXT NOT NULL,version INTEGER NOT NULL,draft_revision INTEGER NOT NULL,document TEXT NOT NULL,published_at TEXT NOT NULL,note TEXT NOT NULL,PRIMARY KEY(factory_id,version));CREATE TABLE IF NOT EXISTS studio_release_heads(factory_id TEXT PRIMARY KEY,active_version INTEGER NOT NULL,generation INTEGER NOT NULL,updated_at TEXT NOT NULL);")
	return e
}

type studioRowQuery interface{ QueryRow(string, ...any) *sql.Row }

func studioReadHead(q studioRowQuery, id string) (StudioHead, error) {
	var h StudioHead
	e := q.QueryRow("SELECT active_version,generation,updated_at FROM studio_release_heads WHERE factory_id=?", id).Scan(&h.ActiveVersion, &h.Generation, &h.UpdatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return h, nil
	}
	return h, e
}
func studioGetActive(q studioRowQuery, id string) (f StudioFactory, rel StudioRelease, head StudioHead, err error) {
	// A single snapshot join prevents mixing a head from one generation with another release.
	var raw string
	err = q.QueryRow("SELECT h.active_version,h.generation,h.updated_at,r.version,r.draft_revision,r.published_at,r.note,r.document FROM studio_release_heads h JOIN studio_releases r ON r.factory_id=h.factory_id AND r.version=h.active_version WHERE h.factory_id=?", id).Scan(&head.ActiveVersion, &head.Generation, &head.UpdatedAt, &rel.Version, &rel.DraftRevision, &rel.PublishedAt, &rel.Note, &raw)
	if err != nil {
		return
	}
	err = json.Unmarshal([]byte(raw), &f)
	return
}
func (s *Server) studioReleaseRoute(w http.ResponseWriter, r *http.Request, p string) {
	id := strings.TrimPrefix(p, "releases/")
	if !studioIDPattern.MatchString(id) {
		errJSON(w, 404, "无效工厂")
		return
	}
	if e := studioWriteAccess(r); e != nil {
		deny(w, e)
		return
	}
	if r.Method == http.MethodGet {
		var exists int
		if e := s.db.QueryRow("SELECT 1 FROM studio_factories WHERE id=?", id).Scan(&exists); errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 404, "工厂不存在")
			return
		} else if e != nil {
			errJSON(w, 500, "读取失败")
			return
		}
		// Explicit read transaction makes head and history consistent.
		tx, e := s.db.Begin()
		if e != nil {
			errJSON(w, 500, "读取失败")
			return
		}
		defer tx.Rollback()
		h, e := studioReadHead(tx, id)
		if e != nil {
			errJSON(w, 500, "读取发布状态失败")
			return
		}
		rows, e := tx.Query("SELECT version,draft_revision,published_at,note FROM studio_releases WHERE factory_id=? ORDER BY version DESC LIMIT 40", id)
		if e != nil {
			errJSON(w, 500, "读取历史失败")
			return
		}
		releases := []StudioRelease{}
		for rows.Next() {
			var a StudioRelease
			if e := rows.Scan(&a.Version, &a.DraftRevision, &a.PublishedAt, &a.Note); e != nil {
				rows.Close()
				errJSON(w, 500, "读取历史失败")
				return
			}
			releases = append(releases, a)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			errJSON(w, 500, "读取历史失败")
			return
		}
		visitEnabled, e := studioVisitEnabled(tx, id, h)
		if e != nil {
			errJSON(w, 500, "读取参观审批状态失败")
			return
		}
		if e = tx.Commit(); e != nil {
			errJSON(w, 500, "读取事务失败")
			return
		}
		writeJSON(w, 200, map[string]any{"Head": h, "Releases": releases, "VisitEnabled": visitEnabled})
		return
	}
	if r.Method != http.MethodPost {
		errJSON(w, 405, "不支持的方法")
		return
	}
	var req StudioReleaseRequest
	if e := studioReadJSON(w, r, &req); e != nil {
		errJSON(w, 400, e.Error())
		return
	}
	if req.ExpectedGeneration < 0 || utf8.RuneCountInString(req.Note) > 200 {
		errJSON(w, 400, "发布参数无效")
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !studioAccountRecheck(w, r) {
		return
	}
	tx, e := s.db.Begin()
	if e != nil {
		errJSON(w, 500, "无法开始发布事务")
		return
	}
	defer tx.Rollback()
	var rev int
	var raw string
	if e = tx.QueryRow("SELECT revision,document FROM studio_factories WHERE id=?", id).Scan(&rev, &raw); errors.Is(e, sql.ErrNoRows) {
		errJSON(w, 404, "工厂不存在")
		return
	} else if e != nil {
		errJSON(w, 500, "无法读取草稿")
		return
	}
	h, e := studioReadHead(tx, id)
	if e != nil {
		errJSON(w, 500, "发布状态读取失败")
		return
	}
	if h.Generation != req.ExpectedGeneration {
		errJSON(w, 409, "运行版本已被另一管理员更改，请刷新发布历史")
		return
	}
	if req.Action == "publish" || req.Action == "rollback" || req.Action == "stop" {
		live, qe := studioVisitEnabled(tx, id, h)
		if qe != nil {
			errJSON(w, 500, "无法读取参观审批状态")
			return
		}
		if live && !req.ConfirmVisitInvalidation {
			writeJSON(w, 409, map[string]any{"ok": false, "error": "变更运行版本将暂停当前访客参观，需重新审核并公开发布", "code": "visit_confirmation_required"})
			return
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	next := 0
	switch req.Action {
	case "publish":
		if rev != req.ExpectedRevision {
			errJSON(w, 409, "草稿已更新，请刷新后发布")
			return
		}
		var count, max int
		var bytesUsed int64
		if e = tx.QueryRow("SELECT count(*),coalesce(max(version),0) FROM studio_releases WHERE factory_id=?", id).Scan(&count, &max); e != nil {
			errJSON(w, 500, "无法读取发布历史")
			return
		}
		if e = tx.QueryRow("SELECT coalesce(sum(length(CAST(document AS BLOB))),0) FROM studio_releases").Scan(&bytesUsed); e != nil {
			errJSON(w, 500, "无法读取发布容量")
			return
		}
		if count >= studioReleaseLimit || bytesUsed+int64(len(raw)) > studioReleaseBytes {
			errJSON(w, 409, "发布历史容量上限（每厂 40 版 / 全局 128 MiB），需管理员安排备份归档")
			return
		}
		var f StudioFactory
		if json.Unmarshal([]byte(raw), &f) != nil {
			errJSON(w, 500, "草稿数据损坏")
			return
		}
		if e = validateReleaseDataTags(f); e != nil {
			errJSON(w, 422, e.Error())
			return
		}
		stripMap := f.BaseMap != nil && !f.BaseMap.ShowOnScreen
		stripGeo := f.GeoReference != nil && !f.GeoReference.ShowOnScreen
		// Hidden is the editor visibility switch, independent of runtime approval.
		clearEditorHidden := f.BaseMap != nil && f.BaseMap.Hidden
		if stripMap || stripGeo || clearEditorHidden {
			if stripMap {
				f.BaseMap = nil
			} else if clearEditorHidden {
				f.BaseMap.Hidden = false
			}
			if stripGeo {
				f.GeoReference = nil
			}
			clean, qe := json.Marshal(f)
			if qe != nil {
				errJSON(w, 500, "发布布局生成失败")
				return
			}
			raw = string(clean)
		}
		if e = s.studioValidateReleaseModels(tx, f); e != nil {
			errJSON(w, 422, e.Error())
			return
		}
		// Archived versions are immutable history, not number reuse. Retain
		// the durable high-water mark even if the highest live version is older.
		var archiveMax int
		if e = tx.QueryRow("SELECT coalesce(max(max_version),0) FROM studio_release_archives WHERE factory_id=?", id).Scan(&archiveMax); e != nil {
			errJSON(w, 500, "无法读取归档版本高水位")
			return
		}
		if archiveMax > max {
			max = archiveMax
		}
		if max >= math.MaxInt-1 {
			errJSON(w, 409, "版本编号达到上限")
			return
		}
		next = max + 1
		if _, e = tx.Exec("INSERT INTO studio_releases VALUES(?,?,?,?,?,?)", id, next, rev, raw, now, strings.TrimSpace(req.Note)); e != nil {
			errJSON(w, 409, "发布失败，请刷新后重试")
			return
		}
	case "rollback":
		if req.Version < 1 {
			errJSON(w, 400, "请选择历史版本")
			return
		}
		var v int
		var stored string
		if e = tx.QueryRow("SELECT version,document FROM studio_releases WHERE factory_id=? AND version=?", id, req.Version).Scan(&v, &stored); errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 404, "指定发布版本不存在")
			return
		} else if e != nil {
			errJSON(w, 500, "历史读取失败")
			return
		}
		var restore StudioFactory
		if json.Unmarshal([]byte(stored), &restore) != nil {
			errJSON(w, 422, "历史发布布局损坏")
			return
		}
		if e = s.studioValidateReleaseModels(tx, restore); e != nil {
			errJSON(w, 422, e.Error())
			return
		}
		next = v
	case "stop":
		next = 0
	default:
		errJSON(w, 400, "发布操作无效")
		return
	}
	h = StudioHead{ActiveVersion: next, Generation: h.Generation + 1, UpdatedAt: now}
	if _, e = tx.Exec("INSERT INTO studio_release_heads VALUES(?,?,?,?) ON CONFLICT(factory_id) DO UPDATE SET active_version=excluded.active_version,generation=excluded.generation,updated_at=excluded.updated_at", id, h.ActiveVersion, h.Generation, h.UpdatedAt); e != nil {
		errJSON(w, 409, "运行版本更新失败，请刷新后重试")
		return
	}
	if e = studioAudit(tx, r, req.Action, id, rev, h.Generation); e != nil {
		errJSON(w, 500, "审计失败，发布未提交")
		return
	}
	if e = tx.Commit(); e != nil {
		errJSON(w, 409, "发布事务未提交，请刷新确认")
		return
	}
	writeJSON(w, 200, h)
}
func studioUsedAssets(f StudioFactory) map[string]bool {
	out := map[string]bool{}
	add := func(id string) {
		if id != "" {
			out[id] = true
		}
	}
	add(f.GroundTexture)
	if f.BaseMap != nil {
		add(f.BaseMap.Asset)
	}
	for _, t := range f.Workshops {
		add(t.Model)
		add(t.Texture)
		for _, d := range t.Devices {
			add(d.Model)
			add(d.Texture)
		}
	}
	return out
}
func (s *Server) studioReleaseAssets(f StudioFactory, rel StudioRelease) ([]StudioAsset, error) {
	used := studioUsedAssets(f)
	// Missing workshop models are rendered using the immutable shipped generic hall.
	for _, tile := range f.Workshops {
		if tile.Kind != "equipment" && tile.Model == "" && !studioUsesProceduralArea(tile) {
			used["builtin:factorybuilding"] = true
		}
	}
	a := []StudioAsset{}
	for id := range used {
		if strings.HasPrefix(id, "builtin:") {
			builtin, ok := s.studioBuiltinMeta(id)
			if !ok {
				return nil, errors.New("未知内置资产")
			}
			a = append(a, builtin)
			continue
		}
		var x StudioAsset
		x.ID = id
		if e := s.db.QueryRow("SELECT name,kind,size FROM studio_assets WHERE id=?", id).Scan(&x.Name, &x.Kind, &x.Size); e != nil {
			return nil, e
		}
		x.URL = "/api/studio/runtime/" + f.ID + "/asset/" + id + "?version=" + strconv.Itoa(rel.Version)
		a = append(a, x)
	}
	sort.Slice(a, func(i, j int) bool { return a[i].ID < a[j].ID })
	return a, nil
}
func (s *Server) studioPublishedList(w http.ResponseWriter, r *http.Request) {
	rows, e := s.db.Query("SELECT r.document,r.version,h.updated_at FROM studio_release_heads h JOIN studio_releases r ON r.factory_id=h.factory_id AND r.version=h.active_version WHERE h.factory_id NOT IN (?,?) ORDER BY h.updated_at DESC LIMIT 200", studioExampleID, oldDemoSeedFactory)
	if e != nil {
		errJSON(w, 500, "读取发布列表失败")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw, at string
		var v int
		if e = rows.Scan(&raw, &v, &at); e != nil {
			errJSON(w, 500, "读取发布列表失败")
			return
		}
		var f StudioFactory
		if json.Unmarshal([]byte(raw), &f) != nil {
			errJSON(w, 500, "发布数据损坏")
			return
		}
		out = append(out, map[string]any{"ID": f.ID, "Name": f.Name, "Version": v, "UpdatedAt": at})
	}
	if rows.Err() != nil {
		errJSON(w, 500, "读取发布列表失败")
		return
	}
	writeJSON(w, 200, map[string]any{"factories": out})
}
func (s *Server) studioRuntimeRoute(w http.ResponseWriter, r *http.Request, p string) {
	assetHead := r.Method == http.MethodHead && strings.Count(p, "/") == 3 && strings.Contains(p, "/asset/")
	if r.Method != http.MethodGet && !assetHead {
		errJSON(w, 405, "运行态只读")
		return
	}
	parts := strings.Split(strings.TrimPrefix(p, "runtime/"), "/")
	if len(parts) < 1 || !studioIDPattern.MatchString(parts[0]) {
		errJSON(w, 404, "无效工厂")
		return
	}
	id := parts[0]
	if len(parts) == 2 && parts[1] == "status" {
		h, e := studioReadHead(s.db, id)
		if e != nil {
			errJSON(w, 500, "读取运行状态失败")
			return
		}
		writeJSON(w, 200, h)
		return
	}
	if len(parts) == 3 && parts[1] == "asset" {
		if !studioIDPattern.MatchString(parts[2]) {
			errJSON(w, 404, "发布资产不存在")
			return
		}
		release, ok := studioAcquireAssetRead(w, r)
		if !ok {
			return
		}
		defer release()
	}
	f, rel, h, e := s.activeRuntimeSnapshot(id)
	if errors.Is(e, sql.ErrNoRows) {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "该工厂尚未发布或已停用", "code": "not_published"})
		return
	} else if e != nil {
		errJSON(w, 500, "读取运行快照失败")
		return
	}
	if len(parts) == 1 {
		a, e := s.studioReleaseAssets(f, rel)
		if e != nil {
			errJSON(w, 500, "发布引用资产不可用")
			return
		}
		if r.URL.Query().Get("compact") == "1" {
			writeJSON(w, 200, compactRuntime(f, rel, h, a, s.studioModeName()))
			return
		}
		f = cloneRuntimePointSlices(f)
		for i := range f.Workshops {
			for j := range f.Workshops[i].Points {
				f.Workshops[i].Points[j].Address = ""
				stripStudioMQTTBinding(&f.Workshops[i].Points[j])
			}
			for k := range f.Workshops[i].Devices {
				for j := range f.Workshops[i].Devices[k].Points {
					f.Workshops[i].Devices[k].Points[j].Address = ""
					stripStudioMQTTBinding(&f.Workshops[i].Devices[k].Points[j])
				}
			}
		}
		if !s.studioDemo {
			for i := range f.Workshops {
				stripStudioDemoProfile(&f.Workshops[i])
				for j := range f.Workshops[i].Devices {
					stripStudioDemoProfile(&f.Workshops[i].Devices[j])
				}
			}
		}
		writeJSON(w, 200, StudioRuntime{f, rel, h, a, s.studioModeName(), strings.HasPrefix(f.ID, "sample-")})
		return
	}
	ver, e := strconv.Atoi(r.URL.Query().Get("version"))
	if e != nil || ver != rel.Version {
		errJSON(w, 409, "运行版本已变化，请刷新页面")
		return
	}
	if len(parts) == 3 && parts[1] == "asset" {
		aid := parts[2]
		if !studioIDPattern.MatchString(aid) || !studioUsedAssets(f)[aid] {
			errJSON(w, 404, "发布资产不存在")
			return
		}
		a, e := studioReadBoundedAsset(r.Context(), s.db, aid, 0, "")
		if errors.Is(e, errAssetInvalidMetadata) {
			errJSON(w, 422, "历史资产元数据无效，需替换并重新发布")
			return
		}
		if e != nil {
			errJSON(w, 404, "资产读取失败")
			return
		}
		if a.Kind == "model" && s.studioAssetQuality(aid, a.Blob) != nil {
			errJSON(w, 422, "历史模型无效，已显示安全占位，请管理员替换模型并重新发布")
			return
		}
		mime, blob := a.MIME, a.Blob
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private,no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		http.ServeContent(w, r, aid, time.Time{}, bytes.NewReader(blob))
		return
	}
	if !s.studioDemo && len(parts) == 2 && (parts[1] == "summary" || parts[1] == "points" || parts[1] == "dashboard") && studioFactoryHasMQTT(f) && !studioMQTTCanReadTelemetry(r) {
		errJSON(w, 403, "Authenticated business viewer required for live telemetry")
		return
	}
	if len(parts) == 2 && parts[1] == "dashboard" {
		if f.Dashboard == nil {
			errJSON(w, 404, "未发布大屏布局")
			return
		}
		out, e := s.cachedDashboard(id, h, f, rel)
		if e != nil {
			errJSON(w, 422, "发布大屏布局无效")
			return
		}
		w.Header().Set("Cache-Control", "private,no-store")
		writeJSON(w, 200, out)
		return
	}
	if len(parts) == 2 && parts[1] == "summary" {
		states, ok := s.cachedRuntimeSummary(id, h, f, r.URL.Query().Get("workshop"))
		if !ok {
			errJSON(w, 404, "发布车间不存在")
			return
		}
		writeJSON(w, 200, map[string]any{"Version": rel.Version, "States": states, "Mode": s.studioModeName(), "Acquisition": s.studioAcquisition(r)})
		return
	}
	if len(parts) == 2 && parts[1] == "points" {
		tileID := r.URL.Query().Get("tile")
		if !studioIDPattern.MatchString(tileID) {
			errJSON(w, 400, "请选择有效设备")
			return
		}
		var tile *StudioTile
		for _, t := range f.Workshops {
			if t.ID == tileID {
				copy := t
				tile = &copy
				break
			}
			for _, d := range t.Devices {
				if d.ID == tileID {
					copy := d
					tile = &copy
					break
				}
			}
			if tile != nil {
				break
			}
		}
		if tile == nil {
			errJSON(w, 404, "发布设备不存在")
			return
		}
		now := time.Now().UTC()
		sample := s.studioSampleForFactory(id, *tile, now)
		writeJSON(w, 200, map[string]any{"Version": rel.Version, "TileID": tile.ID, "Readings": sample.Readings, "Points": runtimePointMetadataForMode(tile.Points, s.studioDemo), "State": sample.State, "At": sample.State.At, "Mode": s.studioModeName()})
		return
	}
	errJSON(w, 404, "运行资源不存在")
}
func validateStudioPoint(p StudioPoint) error {
	if e := validateStudioMQTTPoint(p); e != nil {
		return e
	}
	if !studioIDPattern.MatchString(p.ID) || !studioName(p.Name, 64) || utf8.RuneCountInString(p.Unit) > 16 || utf8.RuneCountInString(p.Address) > 240 || utf8.RuneCountInString(p.Node) > 120 {
		return errors.New("点位编号、名称、单位、地址或语义节点无效")
	}
	if p.LegacyPointID != "" && !studioIDPattern.MatchString(strings.ReplaceAll(p.LegacyPointID, ".", "_")) {
		return errors.New("原始示意点位编号无效")
	}
	switch p.LegacyBehavior {
	case "", "value", "status", "alarm":
	default:
		return errors.New("原始示意点位类型无效")
	}
	if p.LegacyBehavior != "" && p.LegacyPointID == "" {
		return errors.New("缺少原始示意点位编号")
	}
	switch p.Source {
	case "simulate":
		vals := []float64{p.Min, p.Max, p.Base, p.PeriodSec}
		for _, v := range vals {
			if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 1e9 {
				return errors.New("模拟参数越界")
			}
		}
		if p.AlarmEnabled && (p.AlarmLow < p.Min || p.AlarmHigh > p.Max || p.AlarmLow >= p.AlarmHigh || math.IsNaN(p.AlarmLow+p.AlarmHigh) || math.IsInf(p.AlarmLow+p.AlarmHigh, 0)) {
			return errors.New("模拟告警阈值需在合法上下限内且低于高限")
		}
		if p.Min >= p.Max || p.Base < p.Min || p.Base > p.Max || p.PeriodSec < 2 || p.PeriodSec > 3600 {
			return errors.New("请检查模拟上下限、基准值和周期（2–3600秒）")
		}
	case "mqtt", "iotdb", "http":
		if strings.TrimSpace(p.Address) == "" && !(p.Source == "mqtt" && studioMQTTHasTuple(p)) {
			return fmt.Errorf("%s 点位需填写主题、路径或标识", p.Source)
		}
	default:
		return errors.New("不支持的数据来源")
	}
	return nil
}
