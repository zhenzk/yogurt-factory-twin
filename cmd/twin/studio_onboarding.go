package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"math"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var onboardingRequestID = regexp.MustCompile("^[0-9a-f]{32}$")

const onboardingSampleDescription = "虚构教学样板：所有厂房、设备、布局和导览文案均为通用示意，不代表任何实际工厂、工程测绘、真实用途、产能或实时数据。本教学样板始终保持示意标识；真实厂区请另建空白工程并使用经核对与授权的现场素材。"

type studioOnboardingRequest struct {
	Mode, Name, Description, RequestID string
	CellSize                           float64
}
type studioOnboardingProgress struct {
	ID, Mode, Name                                                                      string
	Revision, WorkshopCount, DeviceCount, WorkshopDeviceCount, ObjectCount              int
	ConfiguredModelCount, ModelCount, ModelReadyCount, UniqueModelCount, ThumbnailCount int
	UploadedAssetCount, UploadedModelCount, UploadedModelsUsed                          int
	LayoutReady, ModelsReady                                                            bool
	ActiveVersion, Generation, PublishedRevision                                        int
	ReleaseCurrent                                                                      bool
	VisitDraftRevision, VisitStopCount, VisitRouteCount                                 int
	VisitBound, VisitAccessReady, VisitConfigCurrent                                    bool
	VisitState, Next                                                                    string
}
type studioOnboardingResponse struct {
	Factory  StudioFactory
	Progress studioOnboardingProgress
	Existing bool
}

func onboardingMode(id string) string {
	switch {
	case strings.HasPrefix(id, "blank-") && onboardingRequestID.MatchString(strings.TrimPrefix(id, "blank-")):
		return "blank"
	case strings.HasPrefix(id, "sample-dairy-") && onboardingRequestID.MatchString(strings.TrimPrefix(id, "sample-dairy-")):
		return "dairy"
	case strings.HasPrefix(id, "sample-") && onboardingRequestID.MatchString(strings.TrimPrefix(id, "sample-")):
		return "sample"
	default:
		return "existing"
	}
}

// Generate only generic local Blender assets, never simulated point data,
// actual site names, or external services. Client chooses the sample explicitly.
func onboardingFactory(req studioOnboardingRequest) (StudioFactory, *StudioVisitConfig) {
	f := StudioFactory{ID: req.Mode + "-" + req.RequestID, Name: strings.TrimSpace(req.Name), Description: strings.TrimSpace(req.Description), Revision: 1, CellSize: req.CellSize, GroundColor: "#87958e", Workshops: []StudioTile{}}
	if req.Mode == "dairy" {
		return onboardingDairyFactory(req)
	}
	if req.Mode != "sample" {
		return f, nil
	}
	f.Description = onboardingSampleDescription
	f.GroundTexture = studioConcreteTexture
	templates := map[string]StudioTemplate{}
	for _, t := range standardStudioTemplates() {
		templates[strings.TrimPrefix(t.ID, "builtin:")] = t
	}
	type placement struct {
		stem string
		x, z int
	}
	device := func(p placement) StudioTile {
		t := templates[p.stem].Tile
		// Template model/size are generic; omit ALL simulation fields and points.
		return StudioTile{ID: "sample-" + p.stem, Name: "示意" + t.Name, Kind: "equipment", X: p.x, Z: p.z, W: t.W, D: t.D, Color: t.Color, Model: t.Model, ModelScale: 1, Devices: []StudioTile{}, Points: []StudioPoint{}}
	}
	size := func(m float64) int {
		v := int(math.Ceil(m / req.CellSize))
		if v < 1 {
			v = 1
		}
		return v
	}
	gap := size(6)
	workshop := func(id, name, stem string, x, z int, wm, dm float64, ps []placement) StudioTile {
		t := StudioTile{ID: id, Name: name, Kind: "workshop", X: x, Z: z, W: size(wm), D: size(dm), Color: "#728888", Model: "builtin:" + stem, ModelScale: 1, Devices: []StudioTile{}, Points: []StudioPoint{}}
		for _, p := range ps {
			t.Devices = append(t.Devices, device(p))
		}
		return t
	}
	a := workshop("sample-production", "示意生产车间", "factorybuilding", 0, 0, 16, 10, []placement{{"fermenter", 1, 1}, {"filler", 6, 1}})
	b := workshop("sample-utilities", "示意动力车间", "energybuilding", a.W+gap, 0, 14, 9, []placement{{"boiler", 1, 1}, {"aircompressor", 8, 1}})
	lower := a.D
	if b.D > lower {
		lower = b.D
	}
	c := workshop("sample-warehouse", "示意仓储车间", "warehousebuilding", 0, lower+gap, 14, 10, []placement{{"agv", 1, 1}, {"palletizer", 6, 1}})
	f.Workshops = []StudioTile{a, b, c}
	visit := &StudioVisitConfig{Revision: 1, Title: f.Name + "｜示意参观导览", Intro: "这是由通用 Blender 建模素材组成的虚构教学路线，所示设备用途和空间布局仅供理解参观流程。没有采集实际工厂数据；本路线不代表真实现场。", Illustrative: true, GroundTexture: true, Stops: []StudioVisitStop{}, Route: []string{"sample-production", "sample-utilities", "sample-warehouse"}}
	purpose := map[string]string{
		"sample-production": "示意原料处理与产品加工区域", "sample-utilities": "示意公共工程与动力保障区域", "sample-warehouse": "示意仓储与厂内物流区域",
		"sample-silo": "通用原料储存模型", "sample-fermenter": "通用加工罐模型", "sample-pasteurizer": "通用热处理模型", "sample-homogenizer": "通用原料均质模型", "sample-filler": "通用包装灌装模型", "sample-conveyor": "通用输送结构模型", "sample-palletizer": "通用码垛结构模型",
		"sample-boiler": "通用热水动力模型", "sample-aircompressor": "通用压缩空气设备模型", "sample-chiller": "通用冷却供能模型", "sample-cip": "通用清洗设备模型",
		"sample-coldstore": "通用仓储外形模型", "sample-agv": "通用厂内搬运模型", "sample-truck": "通用物流车辆模型", "sample-car": "通用车辆外形模型",
	}
	for _, ws := range f.Workshops {
		visit.Stops = append(visit.Stops, StudioVisitStop{ID: ws.ID, Name: ws.Name, Purpose: purpose[ws.ID], Intro: "虚构区域、非实际工厂用途。发布前需人工审查。", Illustrative: true})
		for _, d := range ws.Devices {
			visit.Stops = append(visit.Stops, StudioVisitStop{ID: d.ID, Name: d.Name, Purpose: purpose[d.ID], Intro: "通用工业模型，仅用于演示空间参观，非具体厂家或真实工厂设备。", Illustrative: true})
		}
	}
	return f, visit
}
func onboardingRequestKeyLookup(q studioRowQuery, key string) (string, error) {
	var id string
	// Request keys are instance-wide, independent of UI retries changing mode.
	// A normal single writer can never create multiple presets for the same key.
	err := q.QueryRow("SELECT id FROM studio_factories WHERE id IN (?,?,?) ORDER BY id LIMIT 1", "blank-"+key, "sample-"+key, "sample-dairy-"+key).Scan(&id)
	return id, err
}
func (s *Server) onboardingCreate(r *http.Request, req studioOnboardingRequest) (id string, existing bool, status int, err error) {
	if !onboardingRequestID.MatchString(req.RequestID) || req.Mode != "blank" && req.Mode != "sample" && req.Mode != "dairy" {
		return "", false, 400, errors.New("请选择 blank、sample 或 dairy，并提供 32 位小写十六进制请求编号")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !studioAccountActive(r) {
		return "", false, 403, errStudioAccountRevoked
	}
	// Check replay BEFORE validation of a new payload. Acknowledgement was lost
	// or fields were edited on reload: never overwrite the established project.
	old, e := onboardingRequestKeyLookup(s.db, req.RequestID)
	if e == nil {
		return old, true, 200, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return "", false, 500, errors.New("读取创建请求失败")
	}
	// Reject silent non-finite/negative or invalid meter sizes before geometry.
	if !utf8.ValidString(req.Name) || !utf8.ValidString(req.Description) || strings.ContainsRune(req.Name, '\x00') || strings.ContainsRune(req.Description, '\x00') || req.CellSize < 1 || req.CellSize > 100 || math.IsNaN(req.CellSize) || math.IsInf(req.CellSize, 0) {
		return "", false, 400, errors.New("工厂名称、说明或网格边长无效")
	}
	f, v := onboardingFactory(req)
	if e = s.validateStudio(&f); e != nil {
		return "", false, 400, e
	}
	if v != nil {
		if e = visitValidate(*v, f, false); e != nil {
			return "", false, 400, e
		}
	}
	data, e := json.Marshal(f)
	if e != nil {
		return "", false, 500, errors.New("创建工厂数据生成失败")
	}
	tx, e := s.db.BeginTx(r.Context(), nil)
	if e != nil {
		return "", false, 500, errors.New("无法开始工厂创建事务")
	}
	defer tx.Rollback()
	var count int
	if e = tx.QueryRow("SELECT count(*) FROM studio_factories").Scan(&count); e != nil {
		return "", false, 500, errors.New("无法读取工厂数量")
	}
	if count >= 200 {
		return "", false, 409, errors.New("本实例已达 200 座工厂上限")
	}
	_, e = tx.Exec("INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, f.Revision, string(data), time.Now().UTC().Format(time.RFC3339))
	if e != nil {
		return "", false, 500, errors.New("创建工厂失败，未提交")
	}
	if v != nil {
		raw, e := json.Marshal(v)
		if e != nil {
			return "", false, 500, errors.New("示意导览草稿生成失败")
		}
		// Atomic unbound draft only. No releases, publication head, approval or URL.
		if _, e = tx.Exec("INSERT INTO studio_visits VALUES(?,?,?,'',0,0,0,0)", f.ID, v.Revision, string(raw)); e != nil {
			return "", false, 500, errors.New("示意导览草稿创建失败，未提交")
		}
	}
	if e = studioRecordCreation(tx, r, f, nil); e != nil {
		return "", false, 500, errors.New("归属记录失败，创建未提交")
	}
	if e = studioAudit(tx, r, "onboarding-create-"+req.Mode, f.ID, f.Revision, 0); e != nil {
		return "", false, 500, errors.New("审计失败，创建未提交")
	}
	if v != nil {
		if e = studioAudit(tx, r, "visit-save", f.ID, v.Revision, 0); e != nil {
			return "", false, 500, errors.New("导览审计失败，创建未提交")
		}
	}
	if e = tx.Commit(); e != nil {
		return "", false, 500, errors.New("工厂创建未提交")
	}
	return f.ID, false, 201, nil
}

type onboardingModelProof struct{ ready, thumb, uploaded bool }

func (s *Server) onboardingModel(id string) onboardingModelProof {
	if id == "" {
		return onboardingModelProof{}
	}
	if s.studioAssetKindBuiltin(id) {
		stem := strings.TrimPrefix(id, "builtin:")
		path := "/assets/glb/" + stem + ".glb"
		data, e := readStudioStatic(s.root, path)
		if errors.Is(e, os.ErrNotExist) && studioBuiltinFallbacks[path] {
			var raw []byte
			raw, e = readStudioStatic(s.root, path+".b64")
			if e == nil {
				data, e = base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
			}
		}
		ready := e == nil && s.studioAssetQuality(id, data) == nil
		thumb := false
		if png, e := readStudioStatic(s.root, "/assets/thumbnails/"+stem+".png"); e == nil {
			cfg, format, e := image.DecodeConfig(bytes.NewReader(png))
			thumb = e == nil && format == "png" && cfg.Width > 0 && cfg.Height > 0
		}
		return onboardingModelProof{ready: ready, thumb: thumb}
	}
	// Uploaded resources are immutable via platform API; verify the very same
	// stored bytes/quality path used to authorize publishing (legacy bad GLBs
	// remain stored but cannot falsely mark an object model as ready).
	uploaded := s.studioAssetKind(id) == "model"
	return onboardingModelProof{ready: uploaded && s.studioStoredModelQuality(s.db, id) == nil, uploaded: uploaded}
}

func (s *Server) onboardingRead(ctx context.Context, id string) (f StudioFactory, p studioOnboardingProgress, err error) {
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return f, p, e
	}
	defer tx.Rollback()
	var raw, name string
	var revision int
	if e = tx.QueryRow("SELECT name,revision,document FROM studio_factories WHERE id=?", id).Scan(&name, &revision, &raw); e != nil {
		return f, p, e
	}
	if json.Unmarshal([]byte(raw), &f) != nil || f.ID != id || f.Revision != revision || f.Name != name {
		return f, p, errors.New("工厂草稿数据无效")
	}
	h, e := studioReadHead(tx, id)
	if e != nil {
		return f, p, e
	}
	v, e := visitReadRow(tx, id, h)
	if e != nil {
		return f, p, e
	}
	p = studioOnboardingProgress{ID: id, Mode: onboardingMode(id), Name: f.Name, Revision: f.Revision, ActiveVersion: h.ActiveVersion, Generation: h.Generation, VisitDraftRevision: v.Config.Revision, VisitStopCount: len(v.Config.Stops), VisitRouteCount: len(v.Config.Route), VisitBound: v.Config.Revision > 0 && visitBindingMatches(v.Config, h), VisitAccessReady: visitAccessReady(), VisitState: "off"}
	if h.ActiveVersion > 0 {
		if e = tx.QueryRow("SELECT draft_revision FROM studio_releases WHERE factory_id=? AND version=?", id, h.ActiveVersion).Scan(&p.PublishedRevision); e != nil {
			return f, p, errors.New("运行版本记录无效")
		}
		p.ReleaseCurrent = p.PublishedRevision == revision
	}
	if v.Published.Enabled {
		p.VisitState = "open"
	} else if p.VisitAccessReady && h.ActiveVersion > 0 && v.Published.ReleaseVersion > 0 && (v.Published.ReleaseVersion != h.ActiveVersion || v.Published.ReleaseGeneration != h.Generation) {
		p.VisitState = "review"
	}
	p.VisitConfigCurrent = v.Published.Enabled && p.VisitBound && v.Published.ConfigRevision == v.Config.Revision
	if e = tx.QueryRow("SELECT count(*),coalesce(sum(CASE WHEN kind='model' THEN 1 ELSE 0 END),0) FROM studio_assets").Scan(&p.UploadedAssetCount, &p.UploadedModelCount); e != nil {
		return f, p, e
	}
	if e = tx.Commit(); e != nil {
		return f, p, e
	}
	// Metadata was read in one consistent read transaction. Model proof uses
	// deduplicated immutable assets outside that transaction, avoiding a
	// nested-connection deadlock even on a one-connection instance.
	proof := map[string]onboardingModelProof{}
	uploadedUsed := map[string]bool{}
	countModel := func(t StudioTile, ws bool) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p.ObjectCount++
		model := t.Model
		if model != "" {
			p.ConfiguredModelCount++
		} else if ws {
			model = "builtin:factorybuilding"
		}
		if model == "" {
			return nil
		}
		p.ModelCount++
		pr, ok := proof[model]
		if !ok {
			pr = s.onboardingModel(model)
			proof[model] = pr
		}
		if pr.ready {
			p.ModelReadyCount++
		}
		if pr.thumb {
			p.ThumbnailCount++
		}
		if pr.uploaded {
			uploadedUsed[model] = true
		}
		return nil
	}
	for _, t := range f.Workshops {
		if t.Kind == "equipment" {
			p.DeviceCount++
			if e = countModel(t, false); e != nil {
				return f, p, e
			}
			continue
		}
		p.WorkshopCount++
		if e = countModel(t, true); e != nil {
			return f, p, e
		}
		for _, d := range t.Devices {
			p.DeviceCount++
			p.WorkshopDeviceCount++
			if e = countModel(d, false); e != nil {
				return f, p, e
			}
		}
	}
	p.UniqueModelCount = len(proof)
	p.UploadedModelsUsed = len(uploadedUsed)
	p.LayoutReady = p.WorkshopCount > 0 && p.WorkshopDeviceCount > 0
	p.ModelsReady = p.LayoutReady && p.ObjectCount > 0 && p.ModelReadyCount == p.ObjectCount
	switch {
	case !p.LayoutReady:
		p.Next = "layout"
	case !p.ModelsReady:
		p.Next = "models"
	case !p.ReleaseCurrent:
		p.Next = "publish"
	case !p.VisitConfigCurrent:
		p.Next = "visit"
	default:
		p.Next = "done"
	}
	return f, p, nil
}
func (s *Server) studioOnboardingRoute(w http.ResponseWriter, r *http.Request, p string) {
	if e := studioWriteAccess(r); e != nil {
		deny(w, e)
		return
	}
	if p == "onboarding" {
		if r.Method != http.MethodPost {
			errJSON(w, 405, "创建工厂向导需要 POST 请求")
			return
		}
		var req studioOnboardingRequest
		if e := studioReadJSON(w, r, &req); e != nil {
			errJSON(w, 400, "向导创建参数无效")
			return
		}
		id, existing, status, e := s.onboardingCreate(r, req)
		if e != nil {
			errJSON(w, status, e.Error())
			return
		}
		f, progress, e := s.onboardingRead(r.Context(), id)
		if e != nil {
			errJSON(w, 500, "工厂已创建，请使用原请求编号重试读取进度")
			return
		}
		writeJSON(w, status, studioOnboardingResponse{f, progress, existing})
		return
	}
	if r.Method != http.MethodGet {
		errJSON(w, 405, "向导进度仅支持 GET")
		return
	}
	if strings.HasPrefix(p, "onboarding/request/") {
		key := strings.TrimPrefix(p, "onboarding/request/")
		if !onboardingRequestID.MatchString(key) {
			errJSON(w, 404, "创建请求不存在")
			return
		}
		id, e := onboardingRequestKeyLookup(s.db, key)
		if errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 404, "创建请求不存在")
			return
		}
		if e != nil {
			errJSON(w, 500, "读取创建请求失败")
			return
		}
		f, progress, e := s.onboardingRead(r.Context(), id)
		if e != nil {
			errJSON(w, 500, "读取工厂创建进度失败")
			return
		}
		writeJSON(w, 200, studioOnboardingResponse{f, progress, true})
		return
	}
	id := strings.TrimPrefix(p, "onboarding/")
	if !studioIDPattern.MatchString(id) {
		errJSON(w, 404, "工厂不存在")
		return
	}
	_, progress, e := s.onboardingRead(r.Context(), id)
	if errors.Is(e, sql.ErrNoRows) {
		errJSON(w, 404, "工厂不存在")
		return
	}
	if e != nil {
		errJSON(w, 500, "读取工厂向导进度失败")
		return
	}
	writeJSON(w, 200, progress)
}
