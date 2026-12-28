package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const studioVisitMaxStops = 300

var errVisitUnavailable = errors.New("访客展示未启用或已失效")

// Explicit allowlist. Stop names and copy are public labels written by the
// administrator, never inherited from private object/factory names.
type StudioVisitStop struct {
	ID, Name, Purpose, Intro, Photo string
	Illustrative                    bool
}
type StudioVisitConfig struct {
	Revision, ReleaseVersion, ReleaseGeneration int
	Title, Intro, Photo                         string
	Illustrative, GroundTexture                 bool
	Stops                                       []StudioVisitStop
	Route                                       []string
}
type studioVisitPublication struct {
	Enabled                                           bool
	ReleaseVersion, ReleaseGeneration, ConfigRevision int
}
type studioVisitRow struct {
	Config            StudioVisitConfig
	Published         studioVisitPublication
	PublishedDocument string
}
type studioVisitCandidate struct {
	ID, Name, Kind, WorkshopID, Model, Texture string
	UsesPlaceholder                            bool
}
type studioVisitAdminResponse struct {
	Config      StudioVisitConfig
	Head        StudioHead
	Published   studioVisitPublication
	Candidates  []studioVisitCandidate
	Photos      []StudioAsset
	AccessReady bool
	Review      studioVisitReview
}

// Deliberately independent public DTOs: embedding StudioFactory or StudioTile
// would silently expose future fields, point names/addresses or telemetry.
type studioVisitTile struct {
	ID, Name, Kind                           string
	X, Z, W, D, Rotation                     int
	Color, Model, Texture                    string
	Devices                                  []studioVisitTile
	ModelScale, ModelY, Roughness, Metalness float64
	CustomMaterial                           bool
	AreaKind                                 string             `json:",omitempty"`
	Flat                                     bool               `json:",omitempty"`
	PositionOffsetX, PositionOffsetZ         float64            `json:",omitempty"`
	CenterOffsetX, CenterOffsetZ             float64            `json:",omitempty"`
	Elevation, OccupancyHeight               float64            `json:",omitempty"`
	Floors                                   []studioVisitFloor `json:",omitempty"`
	FloorID                                  string             `json:",omitempty"`
}

// Project only geometry. Internal floor names/IDs are never public.
type studioVisitFloor struct {
	ID, Name          string
	Elevation, Height float64
}
type studioVisitFactory struct {
	ID, Name, Description, GroundColor, GroundTexture string
	CellSize                                          float64
	Workshops                                         []studioVisitTile
	Environment                                       *StudioEnvironment `json:",omitempty"`
}
type studioVisitPublicStop struct {
	StudioVisitStop
	WorkshopID string
}
type studioVisitCopy struct {
	Sample              bool
	Title, Intro, Photo string
	Illustrative        bool
	Stops               []studioVisitPublicStop
	Route               []string
}
type studioVisitProjection struct {
	Factory studioVisitFactory
	Assets  []StudioAsset
	Visit   studioVisitCopy
}
type studioVisitIndexed struct {
	Tile         StudioTile
	Parent, Kind string
}

func visitIndex(f StudioFactory) (map[string]studioVisitIndexed, []studioVisitCandidate) {
	index := map[string]studioVisitIndexed{}
	list := []studioVisitCandidate{}
	for _, t := range f.Workshops {
		kind := "workshop"
		if t.Kind == "equipment" {
			kind = "equipment"
		}
		index[t.ID] = studioVisitIndexed{t, "", kind}
		list = append(list, studioVisitCandidate{ID: t.ID, Name: t.Name, Kind: kind, Model: t.Model, Texture: t.Texture, UsesPlaceholder: kind == "equipment" && t.Model == ""})
		if kind == "workshop" {
			for _, d := range t.Devices {
				index[d.ID] = studioVisitIndexed{d, t.ID, "equipment"}
				list = append(list, studioVisitCandidate{ID: d.ID, Name: d.Name, Kind: "equipment", WorkshopID: t.ID, Model: d.Model, Texture: d.Texture, UsesPlaceholder: d.Model == ""})
			}
		}
	}
	return index, list
}
func visitTextOK(v string, n int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) <= n && !strings.ContainsRune(v, '\x00')
}
func visitNormalize(c *StudioVisitConfig) {
	c.Title = strings.TrimSpace(c.Title)
	c.Intro = strings.TrimSpace(c.Intro)
	if c.Route == nil {
		c.Route = []string{}
	}
	if c.Stops == nil {
		c.Stops = []StudioVisitStop{}
	}
	for i := range c.Stops {
		x := &c.Stops[i]
		x.Name = strings.TrimSpace(x.Name)
		x.Purpose = strings.TrimSpace(x.Purpose)
		x.Intro = strings.TrimSpace(x.Intro)
	}
}
func visitReadRow(q studioRowQuery, id string, h StudioHead) (studioVisitRow, error) {
	v := studioVisitRow{Config: StudioVisitConfig{ReleaseVersion: h.ActiveVersion, ReleaseGeneration: h.Generation, Stops: []StudioVisitStop{}, Route: []string{}}}
	var enabled int
	var raw string
	var rev int
	e := q.QueryRow("SELECT draft_revision,draft_document,published_document,enabled,release_version,release_generation,config_revision FROM studio_visits WHERE factory_id=?", id).Scan(&rev, &raw, &v.PublishedDocument, &enabled, &v.Published.ReleaseVersion, &v.Published.ReleaseGeneration, &v.Published.ConfigRevision)
	if errors.Is(e, sql.ErrNoRows) {
		return v, nil
	}
	if e != nil {
		return v, e
	}
	if json.Unmarshal([]byte(raw), &v.Config) != nil || v.Config.Revision != rev {
		return v, errors.New("invalid visit draft")
	}
	visitNormalize(&v.Config)
	v.Published.Enabled = visitAccessReady() && enabled == 1 && h.ActiveVersion > 0 && v.Published.ReleaseVersion == h.ActiveVersion && v.Published.ReleaseGeneration == h.Generation
	return v, nil
}
func visitBindingMatches(c StudioVisitConfig, h StudioHead) bool {
	return h.ActiveVersion > 0 && c.ReleaseVersion == h.ActiveVersion && c.ReleaseGeneration == h.Generation
}
func visitAsset(q studioRowQuery, s *Server, fid, id, kind string, preview bool) (StudioAsset, error) {
	var a StudioAsset
	a.ID = id
	a.Kind = kind
	if strings.HasPrefix(id, "builtin:") {
		builtin, ok := s.studioBuiltinMeta(id)
		if !ok || builtin.Kind != kind {
			return a, errors.New("无效内置资产")
		}
		return builtin, nil
	}
	if !studioIDPattern.MatchString(id) {
		return a, errors.New("无效资产")
	}
	var mime string
	if e := q.QueryRow("SELECT kind,size,mime FROM studio_assets WHERE id=?", id).Scan(&a.Kind, &a.Size, &mime); e != nil {
		return a, errors.New("批准资产不存在")
	}
	if a.Kind != kind || a.Size < 1 || a.Size > studioMaxAsset ||
		(kind == "model" && mime != "model/gltf-binary") ||
		(kind == "texture" && (a.Size > 8<<20 || mime != "image/png" && mime != "image/jpeg")) {
		return a, errors.New("批准资产类型或大小无效")
	}
	// Source asset filenames are not necessary for rendering and may disclose
	// internal nomenclature. Public metadata uses a generic display label.
	if kind == "model" {
		a.Name = "访客模型"
	} else {
		a.Name = "访客图片"
	}
	if preview {
		a.URL = "/api/studio/assets/" + id
	} else {
		a.URL = "/api/studio/visit/" + fid + "/assets/" + id
	}
	return a, nil
}
func visitValidate(c StudioVisitConfig, f StudioFactory, complete bool) error {
	if c.Revision < 0 || !visitTextOK(c.Title, 120) || !visitTextOK(c.Intro, 2000) || len(c.Stops) > studioVisitMaxStops || len(c.Route) > studioVisitMaxStops {
		return errors.New("访客标题、介绍或路线超出限制")
	}
	if complete && (strings.TrimSpace(c.Title) == "" || len(c.Stops) == 0) {
		return errors.New("请填写公开标题并至少批准一个参观站")
	}
	index, _ := visitIndex(f)
	all := map[string]bool{}
	for _, x := range c.Stops {
		if _, ok := index[x.ID]; !ok || all[x.ID] {
			return errors.New("访客路线含未知或重复对象")
		}
		all[x.ID] = true
		if strings.TrimSpace(x.Name) == "" || !visitTextOK(x.Name, 100) || !visitTextOK(x.Purpose, 240) || !visitTextOK(x.Intro, 1200) {
			return errors.New("访客站点公开名称、用途或介绍无效")
		}
	}
	seenRoute := map[string]bool{}
	for _, id := range c.Route {
		if !all[id] || seenRoute[id] {
			return errors.New("导览路线只能包含不重复的已批准站点")
		}
		seenRoute[id] = true
	}
	for _, x := range c.Stops {
		if p := index[x.ID].Parent; p != "" && !all[p] {
			return errors.New("批准设备前必须同时批准其所属车间")
		}
	}
	return nil
}
func visitMakeTile(t StudioTile, name, kind string) studioVisitTile {
	var ox, oz float64
	if studioIsLinear(t) {
		ox, oz = t.CenterOffsetX, t.CenterOffsetZ
	}
	return studioVisitTile{ID: t.ID, Name: name, Kind: kind, X: t.X, Z: t.Z, W: t.W, D: t.D, Rotation: t.Rotation, AreaKind: t.AreaKind, Flat: t.Flat, CenterOffsetX: ox, CenterOffsetZ: oz, PositionOffsetX: t.PositionOffsetX, PositionOffsetZ: t.PositionOffsetZ,
		Color: t.Color, Model: t.Model, Texture: t.Texture, Devices: []studioVisitTile{}, ModelScale: t.ModelScale,
		ModelY: t.ModelY, Roughness: t.Roughness, Metalness: t.Metalness, CustomMaterial: t.CustomMaterial, Elevation: t.Elevation, OccupancyHeight: t.OccupancyHeight}
}

// Construct only an explicitly approved projection, preserving route order.
// For workshop URLs remove all other top-level objects and route metadata.
func (s *Server) visitProject(q studioRowQuery, f StudioFactory, c StudioVisitConfig, wid string, preview, complete bool) (studioVisitProjection, error) {
	out := studioVisitProjection{Factory: studioVisitFactory{ID: f.ID, Name: c.Title, Description: c.Intro, GroundColor: f.GroundColor, Environment: f.Environment, CellSize: f.CellSize, Workshops: []studioVisitTile{}}, Assets: []StudioAsset{}, Visit: studioVisitCopy{Sample: strings.HasPrefix(f.ID, "sample-"), Title: c.Title, Intro: c.Intro, Photo: c.Photo, Illustrative: c.Illustrative, Stops: []studioVisitPublicStop{}, Route: []string{}}}
	if e := visitValidate(c, f, complete); e != nil {
		return out, e
	}
	index, _ := visitIndex(f)
	approved := map[string]StudioVisitStop{}
	for _, x := range c.Stops {
		approved[x.ID] = x
	}
	if wid != "" {
		x, ok := index[wid]
		_, allow := approved[wid]
		if !ok || !allow || x.Kind != "workshop" || x.Parent != "" {
			return out, errVisitUnavailable
		}
	}
	need := map[string]string{}
	add := func(id, kind string) error {
		if id == "" {
			return nil
		}
		if old, ok := need[id]; ok && old != kind {
			return errors.New("资产类型冲突")
		}
		need[id] = kind
		return nil
	}
	if c.GroundTexture {
		out.Factory.GroundTexture = f.GroundTexture
		if e := add(f.GroundTexture, "texture"); e != nil {
			return out, e
		}
	}
	if e := add(c.Photo, "texture"); e != nil {
		return out, e
	}
	for _, x := range c.Stops {
		i := index[x.ID]
		if wid != "" && x.ID != wid && i.Parent != wid {
			continue
		}
		out.Visit.Stops = append(out.Visit.Stops, studioVisitPublicStop{x, i.Parent})
		if e := add(x.Photo, "texture"); e != nil {
			return out, e
		}
	}
	for _, rid := range c.Route {
		i := index[rid]
		if wid == "" || rid == wid || i.Parent == wid {
			out.Visit.Route = append(out.Visit.Route, rid)
		}
	}
	addTile := func(t StudioTile, name, kind string) (studioVisitTile, error) {
		z := visitMakeTile(t, name, kind)
		if z.Model == "" && kind == "workshop" && !studioUsesProceduralArea(t) {
			z.Model = "builtin:factorybuilding"
		}
		if e := add(z.Model, "model"); e != nil {
			return z, e
		}
		if e := add(z.Texture, "texture"); e != nil {
			return z, e
		}
		return z, nil
	}
	for _, t := range f.Workshops {
		x, ok := approved[t.ID]
		if !ok || wid != "" && t.ID != wid {
			continue
		}
		z, e := addTile(t, x.Name, index[t.ID].Kind)
		if e != nil {
			return out, e
		}
		floorRefs := map[string]string{}
		if z.Kind == "workshop" {
			for i, fl := range t.Floors {
				ref := fmt.Sprintf("floor-%d", i+1)
				z.Floors = append(z.Floors, studioVisitFloor{ID: ref, Name: fmt.Sprintf("第%d层", i+1), Elevation: fl.Elevation, Height: fl.Height})
				floorRefs[fl.ID] = ref
				if i == 0 {
					floorRefs[""] = ref
				}
			}
		}
		for _, d := range t.Devices {
			if dx, ok := approved[d.ID]; ok && z.Kind == "workshop" {
				dz, e := addTile(d, dx.Name, "equipment")
				if e != nil {
					return out, e
				}
				dz.FloorID = floorRefs[d.FloorID]
				z.Devices = append(z.Devices, dz)
			}
		}
		out.Factory.Workshops = append(out.Factory.Workshops, z)
	}
	keys := make([]string, 0, len(need))
	for id := range need {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	for _, id := range keys {
		a, e := visitAsset(q, s, f.ID, id, need[id], preview)
		if e != nil {
			return out, e
		}
		out.Assets = append(out.Assets, a)
	}
	return out, nil
}

func (s *Server) visitAdminState(tx *sql.Tx, id string) (studioVisitAdminResponse, error) {
	out := studioVisitAdminResponse{AccessReady: visitAccessReady(), Candidates: []studioVisitCandidate{}, Photos: []StudioAsset{}}
	var exists int
	if e := tx.QueryRow("SELECT 1 FROM studio_factories WHERE id=?", id).Scan(&exists); e != nil {
		return out, e
	}
	h, e := studioReadHead(tx, id)
	if e != nil {
		return out, e
	}
	out.Head = h
	row, e := visitReadRow(tx, id, h)
	if e != nil {
		return out, e
	}
	out.Config = row.Config
	out.Published = row.Published
	out.Review = studioVisitReviewFor(tx, id, row, h, StudioFactory{})
	if h.ActiveVersion > 0 {
		f, _, _, e := studioGetActive(tx, id)
		if e != nil {
			return out, e
		}
		_, out.Candidates = visitIndex(f)
		out.Review = studioVisitReviewFor(tx, id, row, h, f)
	}
	rows, e := tx.Query("SELECT id,name,kind,size FROM studio_assets WHERE kind='texture' ORDER BY created_at,id LIMIT 500")
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var a StudioAsset
		if e = rows.Scan(&a.ID, &a.Name, &a.Kind, &a.Size); e != nil {
			return out, e
		}
		a.URL = "/api/studio/assets/" + a.ID
		out.Photos = append(out.Photos, a)
	}
	return out, rows.Err()
}
func visitWriteJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Cache-Control", "private,no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	writeJSON(w, status, data)
}
func visitError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Cache-Control", "private,no-store")
	if status == 404 {
		writeJSON(w, 404, map[string]any{"ok": false, "error": "访客展示未启用、已失效或不存在", "code": "visit_not_available"})
		return
	}
	errJSON(w, status, message)
}
func visitAccessReady() bool {
	return adminToken() != "" && viewToken() != "" && adminToken() != viewToken()
}
func visitRequireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !studioNamedOrRecovery(r) {
		deny(w, &authErr{403, "访客发布需要登录维护账号或输入恢复口令", "admin_token_required"})
		return false
	}
	return true
}
func (s *Server) studioVisitConfigRoute(w http.ResponseWriter, r *http.Request, path string) {
	if !visitRequireAdmin(w, r) {
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/api/studio/visit-config/"), "/")
	if len(parts) < 1 || len(parts) > 2 || !studioIDPattern.MatchString(parts[0]) {
		visitError(w, 404, "")
		return
	}
	id := parts[0]
	action := ""
	if len(parts) == 2 {
		action = parts[1]
	}
	if r.Method == http.MethodGet && action == "" {
		tx, e := s.db.Begin()
		if e != nil {
			visitError(w, 500, "读取访客配置失败")
			return
		}
		defer tx.Rollback()
		out, e := s.visitAdminState(tx, id)
		if errors.Is(e, sql.ErrNoRows) {
			visitError(w, 404, "")
			return
		}
		if e != nil || tx.Commit() != nil {
			visitError(w, 500, "读取访客配置失败")
			return
		}
		visitWriteJSON(w, 200, out)
		return
	}
	if r.Method == http.MethodPost && action == "preview" {
		var c StudioVisitConfig
		if e := studioReadJSON(w, r, &c); e != nil {
			visitError(w, 400, "无效访客配置")
			return
		}
		visitNormalize(&c)
		if !studioAccountRecheck(w, r) {
			return
		}
		tx, e := s.db.Begin()
		if e != nil {
			visitError(w, 500, "无法预览")
			return
		}
		defer tx.Rollback()
		f, _, h, e := studioGetActive(tx, id)
		if errors.Is(e, sql.ErrNoRows) {
			visitError(w, 409, "请先发布工厂运行版本")
			return
		}
		if e != nil {
			visitError(w, 500, "无法预览")
			return
		}
		row, e := visitReadRow(tx, id, h)
		if e != nil {
			visitError(w, 500, "无法预览")
			return
		}
		if !visitBindingMatches(c, h) || c.Revision != row.Config.Revision {
			visitError(w, 409, "运行版本或访客草稿已变更，请刷新重新审查")
			return
		}
		out, e := s.visitProject(tx, f, c, "", true, true)
		if e == nil {
			if qe := s.studioValidateVisitModels(tx, out.Assets); qe != nil {
				visitError(w, 422, qe.Error())
				return
			}
		}
		if e != nil {
			visitError(w, 400, e.Error())
			return
		}
		if tx.Commit() != nil {
			visitError(w, 500, "无法预览")
			return
		}
		visitWriteJSON(w, 200, out)
		return
	}
	if !(r.Method == http.MethodPut && action == "" || r.Method == http.MethodPost && (action == "publish" || action == "disable")) {
		visitError(w, 405, "不支持的操作")
		return
	}
	// Decode all request bodies before the shared writer lock. Otherwise
	// an already admitted slow upload could block account revocation/other writes.
	var incoming StudioVisitConfig
	var approval struct {
		Revision, ReleaseVersion, ReleaseGeneration int
		ApproveAssets                               bool
	}
	switch action {
	case "":
		if e := studioReadJSON(w, r, &incoming); e != nil {
			visitError(w, 400, "无效访客配置")
			return
		}
		visitNormalize(&incoming)
	case "publish":
		if e := studioReadJSON(w, r, &approval); e != nil || !approval.ApproveAssets {
			visitError(w, 400, "请显式确认批准公开所选对象模型、贴图及照片完整文件")
			return
		}
	case "disable":
		if r.ContentLength != 0 {
			var empty struct{}
			if e := studioReadJSON(w, r, &empty); e != nil {
				visitError(w, 400, "无效停用参数")
				return
			}
		}
	}
	// Concurrent release or visitor configuration changes cannot race approval.
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !studioAccountRecheck(w, r) {
		return
	}
	tx, e := s.db.Begin()
	if e != nil {
		visitError(w, 500, "无法开始访客事务")
		return
	}
	defer tx.Rollback()
	var exists int
	if e = tx.QueryRow("SELECT 1 FROM studio_factories WHERE id=?", id).Scan(&exists); errors.Is(e, sql.ErrNoRows) {
		visitError(w, 404, "")
		return
	} else if e != nil {
		visitError(w, 500, "读取工厂失败")
		return
	}
	h, e := studioReadHead(tx, id)
	if e != nil {
		visitError(w, 500, "读取发布状态失败")
		return
	}
	row, e := visitReadRow(tx, id, h)
	if e != nil {
		visitError(w, 500, "读取访客配置失败")
		return
	}
	rev := row.Config.Revision
	switch action {
	case "":
		c := incoming
		if c.Revision != rev || !visitBindingMatches(c, h) {
			visitError(w, 409, "运行版本或访客草稿已变更，请刷新重新审查")
			return
		}
		var f StudioFactory
		f, _, _, e = studioGetActive(tx, id)
		if e != nil {
			visitError(w, 409, "请先发布工厂运行版本")
			return
		}
		if _, e = s.visitProject(tx, f, c, "", true, false); e != nil {
			visitError(w, 400, e.Error())
			return
		}
		c.Revision++
		rev = c.Revision
		raw, _ := json.Marshal(c)
		_, e = tx.Exec("INSERT INTO studio_visits VALUES(?,?,?,'',0,0,0,0) ON CONFLICT(factory_id) DO UPDATE SET draft_revision=excluded.draft_revision,draft_document=excluded.draft_document", id, rev, string(raw))
		if e == nil {
			e = studioAudit(tx, r, "visit-save", id, rev, h.Generation)
		}
	case "publish":
		if !visitAccessReady() {
			visitError(w, 409, "公开访客展示前必须配置互不相同的管理员口令和业务查看口令，再重启服务")
			return
		}
		req := approval
		c := row.Config
		if rev < 1 || req.Revision != rev || req.ReleaseVersion != h.ActiveVersion || req.ReleaseGeneration != h.Generation || !visitBindingMatches(c, h) {
			visitError(w, 409, "运行版本或访客草稿已变更，请保存当前版本并重新审查")
			return
		}
		var f StudioFactory
		f, _, _, e = studioGetActive(tx, id)
		if e != nil {
			visitError(w, 409, "请先发布工厂运行版本")
			return
		}
		projection, pe := s.visitProject(tx, f, c, "", false, true)
		if pe == nil {
			if qe := s.studioValidateVisitModels(tx, projection.Assets); qe != nil {
				visitError(w, 422, qe.Error())
				return
			}
		}
		if e = pe; e != nil {
			visitError(w, 400, e.Error())
			return
		}
		raw, _ := json.Marshal(c)
		_, e = tx.Exec("UPDATE studio_visits SET published_document=?,enabled=1,release_version=?,release_generation=?,config_revision=? WHERE factory_id=? AND draft_revision=?", string(raw), h.ActiveVersion, h.Generation, rev, id, rev)
		if e == nil {
			e = studioAudit(tx, r, "visit-publish", id, rev, h.Generation)
		}
	case "disable":

		_, e = tx.Exec("UPDATE studio_visits SET enabled=0 WHERE factory_id=?", id)
		if e == nil {
			e = studioAudit(tx, r, "visit-disable", id, rev, h.Generation)
		}
	}
	if e != nil {
		visitError(w, 500, "访客事务失败")
		return
	}
	out, e := s.visitAdminState(tx, id)
	if e != nil || tx.Commit() != nil {
		visitError(w, 500, "访客事务未提交")
		return
	}
	visitWriteJSON(w, 200, out)
}

// A visitor publication is fixed to BOTH release version and generation.
// Stop, rollback, re-publish, or change away and back cannot silently reopen it.
func (s *Server) visitActive(tx *sql.Tx, id string) (StudioFactory, StudioVisitConfig, error) {
	var c StudioVisitConfig
	var f StudioFactory
	if !visitAccessReady() {
		return f, c, errVisitUnavailable
	}
	var raw string
	var ver, gen int
	e := tx.QueryRow("SELECT v.published_document,v.release_version,v.release_generation FROM studio_visits v JOIN studio_release_heads h ON v.factory_id=h.factory_id AND v.release_version=h.active_version AND v.release_generation=h.generation WHERE v.factory_id=? AND v.enabled=1 AND h.active_version>0", id).Scan(&raw, &ver, &gen)
	if errors.Is(e, sql.ErrNoRows) {
		return f, c, errVisitUnavailable
	}
	if e != nil {
		return f, c, e
	}
	if json.Unmarshal([]byte(raw), &c) != nil || c.ReleaseVersion != ver || c.ReleaseGeneration != gen {
		return f, c, errVisitUnavailable
	}
	f, _, h, e := studioGetActive(tx, id)
	if e != nil || !visitBindingMatches(c, h) {
		return f, c, errVisitUnavailable
	}
	return f, c, nil
}
func (s *Server) studioVisitPublicRoute(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		visitError(w, 405, "访客接口只读")
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/api/studio/visit/"), "/")
	if (len(parts) != 1 && len(parts) != 3) || !studioIDPattern.MatchString(parts[0]) {
		visitError(w, 404, "")
		return
	}
	id := parts[0]
	wid, asset := "", ""
	if len(parts) == 3 {
		if !studioIDPattern.MatchString(parts[2]) {
			visitError(w, 404, "")
			return
		}
		switch parts[1] {
		case "workshops":
			wid = parts[2]
		case "assets":
			asset = parts[2]
		default:
			visitError(w, 404, "")
			return
		}
	}
	ctx := r.Context()
	if asset != "" {
		release, ok := studioAcquireAssetRead(w, r)
		if !ok {
			return
		}
		defer release()
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		ctx = bounded
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		visitError(w, 500, "访客展示读取失败")
		return
	}
	defer tx.Rollback()
	f, c, e := s.visitActive(tx, id)
	if errors.Is(e, errVisitUnavailable) {
		visitError(w, 404, "")
		return
	}
	if e != nil {
		visitError(w, 500, "访客展示读取失败")
		return
	}
	out, e := s.visitProject(tx, f, c, wid, false, true)
	if e != nil {
		visitError(w, 404, "")
		return
	}
	if asset == "" {
		if tx.Commit() != nil {
			visitError(w, 500, "访客展示读取失败")
			return
		}
		visitWriteJSON(w, 200, out)
		return
	}
	var selected *StudioAsset
	for i := range out.Assets {
		if out.Assets[i].ID == asset {
			selected = &out.Assets[i]
			break
		}
	}
	if selected == nil {
		visitError(w, 404, "")
		return
	}
	a, e := studioReadBoundedAsset(r.Context(), tx, asset, selected.Size, selected.Kind)
	if errors.Is(e, errAssetInvalidMetadata) {
		visitError(w, 422, "历史资源不可预览，仍可通过文字与地图参观")
		return
	}
	if e != nil {
		visitError(w, 404, "")
		return
	}
	if tx.Commit() != nil {
		visitError(w, 500, "访客资源读取失败")
		return
	}
	if selected.Kind == "model" && s.studioAssetQuality(asset, a.Blob) != nil {
		visitError(w, 422, "历史模型不可预览，仍可通过文字与地图参观")
		return
	}
	mime, blob := a.MIME, a.Blob
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private,no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	http.ServeContent(w, r, asset, time.Time{}, bytes.NewReader(blob))
}
func visitPageError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private,no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>访客展示暂不可用</title><style>body{font:16px system-ui,sans-serif;background:#101a24;color:#e0edf4;display:grid;place-items:center;min-height:100vh;margin:0}main{max-width:32rem;padding:2rem}p{color:#b5c7d6;line-height:1.6}h1{font-size:1.6rem}</style></head><body><main><h1>访客展示暂不可用</h1><p>此展示尚未公开、已暂停或正在调整。请联系工厂接待管理员确认参观链接。</p></main></body></html>`))
}
func (s *Server) studioVisitPageRoute(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		visitPageError(w, 405)
		return
	}
	p := strings.TrimPrefix(path, "/visit/")
	parts := strings.Split(p, "/")
	id, wid := "", ""
	if len(parts) == 1 && strings.HasSuffix(parts[0], ".html") {
		id = strings.TrimSuffix(parts[0], ".html")
	} else if len(parts) == 3 && parts[0] == "workshops" && strings.HasSuffix(parts[2], ".html") {
		id = parts[1]
		wid = strings.TrimSuffix(parts[2], ".html")
	} else {
		visitPageError(w, 404)
		return
	}
	if !studioIDPattern.MatchString(id) || len(parts) == 3 && !studioIDPattern.MatchString(wid) {
		visitPageError(w, 404)
		return
	}
	tx, e := s.db.Begin()
	if e != nil {
		visitPageError(w, 500)
		return
	}
	defer tx.Rollback()
	f, c, e := s.visitActive(tx, id)
	if e != nil {
		if errors.Is(e, errVisitUnavailable) {
			visitPageError(w, 404)
		} else {
			visitPageError(w, 500)
		}
		return
	}
	if _, e = s.visitProject(tx, f, c, wid, false, true); e != nil {
		visitPageError(w, 404)
		return
	}
	if tx.Commit() != nil {
		visitPageError(w, 500)
		return
	}
	w.Header().Set("Cache-Control", "private,no-store")
	s.serveStatic(w, r, "/studio-visit-page.html")
}
