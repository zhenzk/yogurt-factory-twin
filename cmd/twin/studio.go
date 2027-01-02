package main

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const studioMaxAsset = 24 << 20
const studioMaxTotal = 512 << 20

var studioSlots = make(chan struct{}, 2)
var studioIDPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
var studioColorPattern = regexp.MustCompile("^#[0-9a-fA-F]{6}$")
var studioBuiltins = []string{"agv", "aircompressor", "boiler", "car", "chiller", "cip", "cip-realistic", "coldstore", "conveyor", "fermenter", "filler", "homogenizer", "palletizer", "pasteurizer", "silo", "truck", "factorybuilding", "energybuilding", "warehousebuilding", "officebuilding", "site-sign", "firehydrant", "landscapetree", "sanitaryskid", "cipdualskid", "platecoolerskid", "palletrack"}

type StudioConnection struct {
	From, To, Kind string
	// Medium is the transported medium (material/steam/chilled-water/
	// compressed-air/cip/logistics, see docs/DESIGN_STANDARD.md). Empty
	// keeps historical connections valid; Kind stays the legacy grouping.
	Medium string `json:",omitempty"`
}

// StudioDataTag is a computed label shown above a workshop/building on the
// big screen. Refs are ordered and scoped to this tile or its direct children.
// Formula aggregates their current values (avg/sum/max/min/first).
type StudioDataTag struct {
	Label, Unit, Formula string
	PointIDs             []string             `json:",omitempty"` // Legacy: unique within the area only.
	Refs                 []StudioDashboardRef `json:",omitempty"`
}
type StudioTile struct {
	ID, Name, Kind                            string
	X, Z, W, D, Rotation                      int
	Color, Model, Texture                     string
	Devices                                   []StudioTile
	Points                                    []StudioPoint
	ModelScale, ModelY, Roughness, Metalness  float64
	CustomMaterial                            bool
	SimMode                                   string
	SimCycleSec, SimSeed                      int
	LegacyDeviceID                            string             `json:",omitempty"`
	PositionOffsetX, PositionOffsetZ          float64            `json:",omitempty"`
	CenterOffsetX, CenterOffsetZ              float64            `json:",omitempty"`
	NativeModel                               bool               `json:",omitempty"`
	LocalBounds                               bool               `json:",omitempty"`
	Flat                                      bool               `json:",omitempty"`
	AreaKind                                  string             `json:",omitempty"`
	DataTag                                   *StudioDataTag     `json:",omitempty"`
	Connections                               []StudioConnection `json:",omitempty"`
	Elevation, OccupancyHeight, RoadClearance float64            `json:",omitempty"`
	Floors                                    []StudioFloor      `json:",omitempty"`
	FloorID                                   string             `json:",omitempty"`
}

// StudioBaseMap is a reference image (plan/aerial photo) under the 2D
// factory layout for tracing. X/Z/W/D are in grid cells. Locked prevents
// accidental moves while tracing; ShowOnScreen also renders it as a ground
// overlay on the published big screen.
type StudioBaseMap struct {
	Asset        string
	X, Z, W, D   float64
	Opacity      float64
	Locked       bool
	ShowOnScreen bool
	Rotation     float64 `json:",omitempty"`
	Hidden       bool    `json:",omitempty"`
}
type StudioFactory struct {
	Dashboard                                         *StudioDashboard `json:",omitempty"`
	ID, Name, Description, GroundColor, GroundTexture string
	Revision                                          int
	CellSize                                          float64
	Workshops                                         []StudioTile
	Connections                                       []StudioConnection  `json:",omitempty"`
	BaseMap                                           *StudioBaseMap      `json:",omitempty"`
	GeoReference                                      *StudioGeoReference `json:",omitempty"`
	Environment                                       *StudioEnvironment  `json:",omitempty"`
}
type StudioAsset struct {
	ID, Name, Kind string
	Size           int
	URL            string
}

func (s *Server) initStudio() error { return studioMigrate(s.db) }
func studioID() (string, error) {
	b := make([]byte, 16)
	_, e := rand.Read(b)
	return hex.EncodeToString(b), e
}
func studioName(n string, max int) bool {
	return strings.TrimSpace(n) != "" && utf8.RuneCountInString(n) <= max
}

const studioFactoryMaxBytes = 32 << 20
const studioMaxObjectPoints = 1000
const studioMaxFactoryPoints = 50000

// Limit concurrent decoding/validation of large documents; other APIs and health remain independent.
var studioFactoryWriteSlots = make(chan struct{}, 2)

func studioAcquireFactoryWrite(w http.ResponseWriter) (func(), bool) {
	select {
	case studioFactoryWriteSlots <- struct{}{}:
		return func() { <-studioFactoryWriteSlots }, true
	default:
		w.Header().Set("Retry-After", "1")
		errJSON(w, 429, "工厂保存繁忙，请稍后重试")
		return nil, false
	}
}

func studioReadJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	limit := int64(2 << 20)
	if _, ok := dst.(*StudioFactory); ok {
		limit = studioFactoryMaxBytes
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(dst); e != nil {
		return e
	}
	var trailing any
	if e := d.Decode(&trailing); e != io.EOF {
		return errors.New("请求必须是单个 JSON 对象")
	}
	return nil
}
func (s *Server) studioAssetKind(id string) string {
	if id == "" {
		return ""
	}
	if strings.HasPrefix(id, "builtin:") {
		return studioBuiltinKind(id)
	}
	var k string
	if !studioIDPattern.MatchString(id) || s.db.QueryRow("SELECT kind FROM studio_assets WHERE id=?", id).Scan(&k) != nil {
		return "invalid"
	}
	return k
}
func (s *Server) validateStudio(f *StudioFactory) error {
	return validateStudioAssets(f, s.studioAssetKind)
}
func validateStudioConnections(links []StudioConnection, tiles []StudioTile) error {
	if len(links) > 1024 {
		return errors.New("工艺示意连线数量超限")
	}
	ids := map[string]bool{}
	for _, tile := range tiles {
		ids[tile.ID] = true
	}
	seen := map[StudioConnection]bool{}
	for _, link := range links {
		if !ids[link.From] || !ids[link.To] || link.From == link.To || seen[link] {
			return errors.New("工艺示意连线端点无效或重复")
		}
		switch link.Kind {
		case "pipe", "conveyor", "agv", "utility":
		default:
			return errors.New("工艺示意连线类型无效")
		}
		switch link.Medium {
		case "", "material", "steam", "chilled-water", "compressed-air", "cip", "logistics":
		default:
			return errors.New("工艺示意连线介质无效")
		}
		seen[link] = true
	}
	return nil
}

// Decor/vehicle tiles may sit on flat ground areas (parking/road/green):
// a car on a parking lot, a tree on green, a lamp by the road.
func studioIsVehicle(t StudioTile) bool {
	return t.AreaKind == "vehicle" || t.Model == "builtin:car" || t.Model == "builtin:truck"
}
func studioIsDecor(t StudioTile) bool {
	switch t.AreaKind {
	case "sign", "hydrant", "vehicle", "fence", "wall", "gate", "lamp", "tree", "charger", "windturbine", "solarcarport":
		return true
	}
	return studioIsVehicle(t)
}
func studioOverlapAllowed(a, b StudioTile) bool {
	return studioSpatialOverlapAllowed(a, b)
}
func validateStudioAssets(f *StudioFactory, kindLookup func(string) string) error {
	if !studioName(f.Name, 80) || utf8.RuneCountInString(f.Description) > 1000 {
		return errors.New("名称需 1–80 字，说明最多 1000 字")
	}
	if f.CellSize < 1 || f.CellSize > 100 || math.IsInf(f.CellSize, 0) || math.IsNaN(f.CellSize) {
		return errors.New("网格边长须为 1–100 米")
	}
	if !studioColorPattern.MatchString(f.GroundColor) {
		return errors.New("地面颜色格式无效")
	}
	if f.GroundTexture != "" && kindLookup(f.GroundTexture) != "texture" {
		return errors.New("地面贴图不存在")
	}
	if e := validateStudioGeo(f); e != nil {
		return e
	}
	if bm := f.BaseMap; bm != nil {
		if kindLookup(bm.Asset) != "texture" {
			return errors.New("底图不存在，请重新上传")
		}
		for _, v := range []float64{bm.X, bm.Z, bm.W, bm.D, bm.Opacity, bm.Rotation} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return errors.New("底图位置或尺寸无效")
			}
		}
		if bm.W < 1 || bm.W > 400 || bm.D < 1 || bm.D > 400 || bm.X < -1000 || bm.X > 1000 || bm.Z < -1000 || bm.Z > 1000 {
			return errors.New("底图位置或尺寸超出范围")
		}
		if bm.Rotation < -180 || bm.Rotation > 180 {
			return errors.New("底图旋转角须在 ±180° 内")
		}
		if bm.Opacity < 0.05 || bm.Opacity > 1 {
			return errors.New("底图透明度须在 5%–100% 之间")
		}
	}
	if len(f.Workshops) > 120 {
		return errors.New("单厂最多 120 个车间/区域")
	}
	ids := map[string]bool{}
	count := 0
	pointCount := 0
	kinds := map[string]string{}
	asset := func(id, k string) bool {
		if id == "" {
			return true
		}
		v, ok := kinds[id]
		if !ok {
			v = kindLookup(id)
			kinds[id] = v
		}
		return v == k
	}
	var check func([]StudioTile, bool, int, int, []StudioFloor) error
	check = func(tiles []StudioTile, ws bool, parentW, parentD int, floors []StudioFloor) error {
		if !ws && len(tiles) > 250 {
			return errors.New("每车间最多 250 台设备")
		}
		for i, t := range tiles {
			count++
			if count > 3000 {
				return errors.New("单厂车间和设备总数最多 3000")
			}
			if !studioIDPattern.MatchString(t.ID) || ids[t.ID] {
				return errors.New("对象 ID 无效或重复")
			}
			ids[t.ID] = true
			if !studioName(t.Name, 80) || !studioColorPattern.MatchString(t.Color) {
				return errors.New("对象名称或颜色无效")
			}
			if e := validateStudioSpatial(t, ws, floors); e != nil {
				return e
			}
			if t.X < -100000 || t.X > 100000 || t.Z < -100000 || t.Z > 100000 || !studioTileDimensionsValid(t, func() float64 {
				if ws {
					return f.CellSize
				}
				return 1
			}()) {
				return errors.New("对象坐标或占地越界")
			}
			if !ws && parentW > 0 && !studioInsideLocalBounds(t, parentW, parentD) {
				return fmt.Errorf("设备 %s 超出车间范围，请拖回车间内", t.Name)
			}
			if t.Rotation < 0 || t.Rotation > 359 {
				return errors.New("旋转须为 0–359°")
			}
			if math.IsNaN(t.PositionOffsetX+t.PositionOffsetZ) || math.Abs(t.PositionOffsetX) > .5 || math.Abs(t.PositionOffsetZ) > .5 {
				return errors.New("精确位置偏移无效")
			}
			ax, az := float64(t.X)+t.PositionOffsetX, float64(t.Z)+t.PositionOffsetZ
			if studioIsLinear(t) {
				ax += t.CenterOffsetX
				az += t.CenterOffsetZ
			}
			if math.Abs(ax) > 100000 || math.Abs(az) > 100000 {
				return errors.New("精确坐标越界")
			}
			if math.IsNaN(t.CenterOffsetX+t.CenterOffsetZ) || math.Abs(t.CenterOffsetX) > .5 || math.Abs(t.CenterOffsetZ) > .5 || (t.LegacyDeviceID != "" && !studioIDPattern.MatchString(t.LegacyDeviceID)) || (t.NativeModel && t.Kind != "equipment") {
				return errors.New("原模型中心偏移或原设备编号无效")
			}
			if e := validateStudioConnections(t.Connections, t.Devices); e != nil {
				return e
			}
			if t.ModelScale != 0 && (t.ModelScale < .1 || t.ModelScale > 2 || math.IsNaN(t.ModelScale) || math.IsInf(t.ModelScale, 0)) {
				return errors.New("模型缩放须为 0.1–2 倍")
			}
			if t.ModelY < -20 || t.ModelY > 20 || math.IsNaN(t.ModelY) {
				return errors.New("模型高度偏移须为 ±20 米")
			}
			if t.CustomMaterial && (t.Roughness < 0 || t.Roughness > 1 || t.Metalness < 0 || t.Metalness > 1 || math.IsNaN(t.Roughness) || math.IsNaN(t.Metalness)) {
				return errors.New("材质粗糙度/金属度须为 0–1")
			}
			if e := validateStudioSim(t); e != nil {
				return e
			}
			if e := validateStudioDataTag(t); e != nil {
				return fmt.Errorf("%s：%w", t.Name, e)
			}
			switch t.AreaKind {
			case "", "sign", "hydrant", "workshop", "energy", "warehouse", "coldstore", "office", "parking", "road", "green", "vehicle", "fence", "wall", "gate", "lamp", "tree", "pool", "chimney", "tankyard", "solar", "solarcarport", "windturbine", "coolingtower", "boilerhouse", "wastewater", "substation", "firepool", "piperack", "trestle", "silos", "charger":
			default:
				return errors.New("无效区域类型")
			}
			if len(t.Points) > studioMaxObjectPoints {
				return errors.New("每个对象最多 1000 个数据点")
			}
			pointIDs := map[string]bool{}
			for _, p := range t.Points {
				pointCount++
				if pointCount > studioMaxFactoryPoints {
					return errors.New("单厂点位配置最多 50000 个")
				}
				if pointIDs[p.ID] {
					return errors.New("同对象点位编号重复")
				}
				pointIDs[p.ID] = true
				if e := validateStudioPoint(p); e != nil {
					return e
				}
			}
			if !asset(t.Model, "model") || !asset(t.Texture, "texture") {
				return errors.New("模型或贴图不存在")
			}
			for j := 0; j < i; j++ {
				u := tiles[j]
				if !ws && studioFloorID(t, floors) != studioFloorID(u, floors) {
					continue
				}
				if studioFootprintsOverlap(t, u) && !studioOverlapAllowed(t, u) {
					return fmt.Errorf("%s 与 %s 占地重叠", t.Name, u.Name)
				}
			}
			if t.Kind != "" && t.Kind != "workshop" && t.Kind != "equipment" {
				return errors.New("无效对象类型")
			}
			if !ws && t.Kind == "workshop" {
				return errors.New("设备网格不能嵌套车间")
			}
			if ws && t.Kind != "equipment" {
				pw, pd := 0, 0
				if t.LocalBounds || len(t.Floors) > 0 {
					pw, pd = int(float64(t.W)*f.CellSize), int(float64(t.D)*f.CellSize)
				}
				if e := check(t.Devices, false, pw, pd, t.Floors); e != nil {
					return e
				}
			} else if len(t.Devices) > 0 {
				return errors.New("设备下不能再嵌套设备")
			}
		}
		return nil
	}
	if e := validateStudioConnections(f.Connections, f.Workshops); e != nil {
		return e
	}
	if e := check(f.Workshops, true, 0, 0, nil); e != nil {
		return e
	}
	return validateStudioDashboard(*f)
}
func studioWriteAccess(r *http.Request) *authErr {
	_, e := checkWrite(r)
	if e != nil {
		return e
	}
	if adminToken() == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			return &authErr{403, "内网远程编辑需要服务器设置 TWIN_ADMIN_TOKEN", "admin_token_required"}
		}
	}
	return nil
}
func (s *Server) studioRoute(w http.ResponseWriter, r *http.Request) {
	p := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/studio"), "/")
	assetHead := r.Method == http.MethodHead && (strings.HasPrefix(p, "assets/") || (strings.HasPrefix(p, "runtime/") && strings.Count(p, "/") == 3 && strings.Contains(p, "/asset/")))
	if r.Method == http.MethodGet || assetHead {
		if _, e := checkRead(r); e != nil {
			deny(w, e)
			return
		}
	} else {
		if e := studioWriteAccess(r); e != nil {
			deny(w, e)
			return
		}
	}
	if (r.Method == http.MethodGet || assetHead) && (p == "factories" || strings.HasPrefix(p, "factories/") || p == "assets" || strings.HasPrefix(p, "assets/")) {
		if e := studioWriteAccess(r); e != nil {
			deny(w, e)
			return
		}
	}
	if id := studioThumbnailAssetID(p); id != "" {
		s.studioThumbnailRoute(w, r, id)
		return
	}
	switch {
	case p == "portable" || strings.HasPrefix(p, "portable/"):
		s.studioPortableRoute(w, r, p)
		return
	case p == "onboarding" || strings.HasPrefix(p, "onboarding/"):
		s.studioOnboardingRoute(w, r, p)
		return
	case p == "mqtt" || strings.HasPrefix(p, "mqtt/"):
		s.studioMQTTRoute(w, r, p)
		return
	case p == "telemetry" || strings.HasPrefix(p, "telemetry/"):
		s.studioTelemetryRoute(w, r, p)
		return
	case strings.HasPrefix(p, "dashboard-check/"):
		s.studioDashboardPointCheck(w, r, strings.TrimPrefix(p, "dashboard-check/"))
		return
	case strings.HasPrefix(p, "dashboard-ai/"):
		s.studioDashboardAIRoute(w, r, p)
		return
	case strings.HasPrefix(p, "drawing/"):
		s.studioDrawingRoute(w, r, p)
		return
	case strings.HasPrefix(p, "scene-ai/"):
		s.studioSceneAIRoute(w, r, p)
		return
	case strings.HasPrefix(p, "scene/"):
		s.studioSceneRoute(w, r, p)
		return
	case strings.HasPrefix(p, "ai/"):
		s.studioAIRoute(w, r, p)
		return
	case p == "ops":
		s.studioOpsRoute(w, r)
		return
	case p == "templates":
		s.studioTemplateRoute(w, r)
		return
	case p == "example" && r.Method == http.MethodGet:
		s.studioExample(w, r)
		return
	case p == "published" && r.Method == http.MethodGet:
		s.studioPublishedList(w, r)
		return
	case strings.HasPrefix(p, "runtime/"):
		s.studioRuntimeRoute(w, r, p)
		return
	case strings.HasPrefix(p, "release-archive/"):
		s.studioReleaseArchiveRoute(w, r, p)
		return
	case strings.HasPrefix(p, "creation/"):
		s.studioCreationRoute(w, r, p)
		return
	case strings.HasPrefix(p, "releases/"):
		s.studioReleaseRoute(w, r, p)
		return
	case p == "factories" && r.Method == http.MethodGet:
		rows, e := s.db.Query("SELECT f.id,f.name,f.revision,f.updated_at,coalesce(h.active_version,0),coalesce(h.generation,0),coalesce(v.enabled,0),coalesce(v.release_version,0),coalesce(v.release_generation,0),coalesce(c.creator,'历史记录 · 创建人未知'),coalesce(c.created_at,'') FROM studio_factories f LEFT JOIN studio_creation c ON c.factory_id=f.id AND c.object_id='@factory' LEFT JOIN studio_release_heads h ON h.factory_id=f.id LEFT JOIN studio_visits v ON v.factory_id=f.id WHERE f.id NOT IN (?,?) ORDER BY f.updated_at DESC LIMIT 200", studioExampleID, oldDemoSeedFactory)
		if e != nil {
			errJSON(w, 500, "工厂列表读取失败")
			return
		}
		defer rows.Close()
		out := []map[string]any{}
		for rows.Next() {
			var id, n, at, creator, createdAt string
			var rev, active, gen, visitEnabled, visitVersion, visitGeneration int
			if e := rows.Scan(&id, &n, &rev, &at, &active, &gen, &visitEnabled, &visitVersion, &visitGeneration, &creator, &createdAt); e != nil {
				errJSON(w, 500, "工厂列表读取失败")
				return
			}
			visitState := "off"
			if visitAccessReady() && active > 0 {
				if visitEnabled == 1 && visitVersion == active && visitGeneration == gen {
					visitState = "open"
				} else if visitVersion > 0 && (visitVersion != active || visitGeneration != gen) {
					visitState = "review"
				}
			}
			out = append(out, map[string]any{"ID": id, "Name": n, "Revision": rev, "UpdatedAt": at, "ActiveVersion": active, "Generation": gen, "VisitState": visitState, "Creator": creator, "CreatedAt": createdAt})
		}
		if rows.Err() != nil {
			errJSON(w, 500, "工厂列表读取失败")
			return
		}
		writeJSON(w, 200, map[string]any{"factories": out})
	case p == "factories" && r.Method == http.MethodPost:
		release, ok := studioAcquireFactoryWrite(w)
		if !ok {
			return
		}
		defer release()
		var f StudioFactory
		if e := studioReadJSON(w, r, &f); e != nil {
			errJSON(w, 400, e.Error())
			return
		}
		f.ID = ""
		f.Revision = 1
		if f.Workshops == nil {
			f.Workshops = []StudioTile{}
		}
		if e := s.validateStudio(&f); e != nil {
			errJSON(w, 400, e.Error())
			return
		}
		id, e := studioID()
		if e != nil {
			errJSON(w, 500, "无法创建工厂 ID")
			return
		}
		f.ID = id
		data, encErr := json.Marshal(f)
		if encErr != nil || len(data) > studioFactoryMaxBytes {
			errJSON(w, 400, "工厂文档超过 32 MiB 或格式无效")
			return
		}
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		if !studioAccountRecheck(w, r) {
			return
		}
		var count int
		if e = s.db.QueryRow("SELECT count(*) FROM studio_factories").Scan(&count); e != nil {
			errJSON(w, 500, "无法读取工厂数量")
			return
		}
		if count >= 200 {
			errJSON(w, 409, "本实例已达 200 座工厂上限")
			return
		}
		tx, e := s.db.Begin()
		if e != nil {
			errJSON(w, 500, "无法开始事务")
			return
		}
		defer tx.Rollback()
		_, e = tx.Exec("INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, f.Revision, string(data), time.Now().UTC().Format(time.RFC3339))
		if e != nil {
			errJSON(w, 500, "创建工厂失败")
			return
		}
		if e = studioRecordCreation(tx, r, f, nil); e != nil {
			errJSON(w, 500, "归属记录失败，创建未提交")
			return
		}
		if e = studioAudit(tx, r, "create-factory", f.ID, f.Revision, 0); e != nil {
			errJSON(w, 500, "审计失败，创建未提交")
			return
		}
		if e = tx.Commit(); e != nil {
			errJSON(w, 500, "创建未提交")
			return
		}
		writeJSON(w, 201, f)
	case strings.HasPrefix(p, "factories/"):
		id := strings.TrimPrefix(p, "factories/")
		if !studioIDPattern.MatchString(id) {
			errJSON(w, 404, "工厂不存在")
			return
		}
		if r.Method == http.MethodGet || assetHead {
			var data string
			e := s.db.QueryRow("SELECT document FROM studio_factories WHERE id=?", id).Scan(&data)
			if errors.Is(e, sql.ErrNoRows) {
				errJSON(w, 404, "工厂不存在")
				return
			}
			if e != nil {
				errJSON(w, 500, "读取工厂失败")
				return
			}
			var f StudioFactory
			if json.Unmarshal([]byte(data), &f) != nil {
				errJSON(w, 500, "工厂数据损坏")
				return
			}
			writeJSON(w, 200, f)
		} else if r.Method == http.MethodPut {
			release, ok := studioAcquireFactoryWrite(w)
			if !ok {
				return
			}
			defer release()
			var f StudioFactory
			if e := studioReadJSON(w, r, &f); e != nil {
				errJSON(w, 400, e.Error())
				return
			}
			if f.ID != id || f.Revision < 1 {
				errJSON(w, 400, "工厂 ID/版本无效")
				return
			}
			s.writeMu.Lock()
			defer s.writeMu.Unlock()
			if !studioAccountRecheck(w, r) {
				return
			}
			if e := s.saveStudioDraftLocked(r, &f, "save-draft"); e != nil {
				errJSON(w, e.status, e.message)
				return
			}
			writeJSON(w, 200, f)
		} else {
			errJSON(w, 405, "不支持的方法")
		}
	case p == "assets" && r.Method == http.MethodGet:
		assets := []StudioAsset{}
		for _, n := range studioBuiltins {
			a, _ := s.studioBuiltinMeta("builtin:" + n)
			assets = append(assets, a)
		}
		for _, t := range studioBuiltinTextures {
			if a, ok := s.studioBuiltinMeta("builtin:" + t.Stem); ok {
				assets = append(assets, a)
			}
		}
		thumbnailAssetIDs := []string{}
		rows, e := s.db.Query("SELECT a.id,a.name,a.kind,a.size,t.asset_id IS NOT NULL FROM studio_assets a LEFT JOIN studio_asset_thumbnails t ON t.asset_id=a.id AND a.kind='model' ORDER BY a.created_at DESC")
		if e != nil {
			errJSON(w, 500, "资产读取失败")
			return
		}
		defer rows.Close()
		for rows.Next() {
			var a StudioAsset
			var hasThumbnail bool
			if e := rows.Scan(&a.ID, &a.Name, &a.Kind, &a.Size, &hasThumbnail); e != nil {
				errJSON(w, 500, "资产读取失败")
				return
			}
			a.URL = "/api/studio/assets/" + a.ID
			assets = append(assets, a)
			if hasThumbnail {
				thumbnailAssetIDs = append(thumbnailAssetIDs, a.ID)
			}
		}
		if rows.Err() != nil {
			errJSON(w, 500, "资产读取失败")
			return
		}
		writeJSON(w, 200, map[string]any{"assets": assets, "thumbnailAssetIDs": thumbnailAssetIDs, "maxAssetBytes": studioMaxAsset, "maxTotalBytes": studioMaxTotal})
	case p == "assets" && r.Method == http.MethodPost:
		s.studioUpload(w, r)
	case strings.HasPrefix(p, "assets/") && (r.Method == http.MethodGet || assetHead):
		id := strings.TrimPrefix(p, "assets/")
		if !studioIDPattern.MatchString(id) {
			errJSON(w, 404, "资产不存在")
			return
		}
		release, ok := studioAcquireAssetRead(w, r)
		if !ok {
			return
		}
		defer release()
		a, e := studioReadBoundedAsset(r.Context(), s.db, id, 0, "")
		if errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 404, "资产不存在")
			return
		}
		if errors.Is(e, errAssetInvalidMetadata) {
			errJSON(w, 422, "历史资产元数据无效，请替换")
			return
		}
		if e != nil {
			errJSON(w, 500, "资产读取失败")
			return
		}
		if a.Kind == "model" {
			if e := s.studioAssetQuality(id, a.Blob); e != nil {
				errJSON(w, 422, e.Error())
				return
			}
		}
		mime, blob := a.MIME, a.Blob
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private,max-age=3600")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		http.ServeContent(w, r, id, time.Time{}, bytes.NewReader(blob))
	default:
		errJSON(w, 404, "unknown studio api")
	}
}
func (s *Server) studioUpload(w http.ResponseWriter, r *http.Request) {
	select {
	case studioSlots <- struct{}{}:
		defer func() { <-studioSlots }()
	default:
		errJSON(w, 429, "上传繁忙，请稍后再试")
		return
	}
	kind := r.URL.Query().Get("kind")
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if !studioName(name, 160) {
		errJSON(w, 400, "文件名无效")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, studioMaxAsset)
	b, e := io.ReadAll(r.Body)
	if e != nil {
		errJSON(w, 413, "资产超过 24 MiB 或上传中断")
		return
	}
	mime := ""
	switch kind {
	case "model":
		if e = studioCheckGLB(b); e != nil {
			errJSON(w, 400, e.Error())
			return
		}
		mime = "model/gltf-binary"
	case "texture":
		if len(b) > 8<<20 {
			errJSON(w, 413, "贴图最多 8 MiB")
			return
		}
		cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
		if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || (format != "png" && format != "jpeg") {
			errJSON(w, 400, "仅支持不超过 4096×4096 的 PNG/JPEG")
			return
		}
		if _, _, e := image.Decode(bytes.NewReader(b)); e != nil {
			errJSON(w, 400, "贴图损坏")
			return
		}
		mime = "image/" + format
	default:
		errJSON(w, 400, "资产类型必须是 model 或 texture")
		return
	}
	id, e := studioID()
	if e != nil {
		errJSON(w, 500, "资产 ID 生成失败")
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !studioAccountRecheck(w, r) {
		return
	}
	var total, count int64
	if e = s.db.QueryRow("SELECT coalesce(sum(size),0),count(*) FROM studio_assets").Scan(&total, &count); e != nil {
		errJSON(w, 500, "无法读取资产容量")
		return
	}
	if total+int64(len(b)) > studioMaxTotal || count >= 500 {
		errJSON(w, 409, "本实例容量已满（512 MiB / 500 个）")
		return
	}
	tx, e := s.db.Begin()
	if e != nil {
		errJSON(w, 500, "无法开始事务")
		return
	}
	defer tx.Rollback()
	_, e = tx.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", id, name, kind, mime, b, len(b), time.Now().UTC().Format(time.RFC3339))
	if e != nil {
		errJSON(w, 500, "资产保存失败")
		return
	}
	if e = studioAudit(tx, r, "upload-"+kind, id, 0, 0); e != nil {
		errJSON(w, 500, "审计失败，资产未提交")
		return
	}
	if e = tx.Commit(); e != nil {
		errJSON(w, 500, "资产未提交")
		return
	}
	writeJSON(w, 201, StudioAsset{id, name, kind, len(b), "/api/studio/assets/" + id})
}
func studioBuiltinName(stem string) string {
	switch stem {
	case "agv":
		return "AGV 自动搬运车"
	case "aircompressor":
		return "空气压缩机"
	case "boiler":
		return "锅炉"
	case "car":
		return "厂区车辆"
	case "chiller":
		return "冷水机组"
	case "cip":
		return "CIP 清洗站"
	case "cip-realistic":
		return "CIP 清洗站（工业细节版）"
	case "coldstore":
		return "冷库"
	case "conveyor":
		return "带式输送机"
	case "fermenter":
		return "不锈钢发酵罐"
	case "filler":
		return "自动灌装机"
	case "homogenizer":
		return "均质机"
	case "palletizer":
		return "机器人码垛站"
	case "pasteurizer":
		return "板式巴氏杀菌机"
	case "silo":
		return "原料奶仓"
	case "truck":
		return "物流货车"
	case "factorybuilding":
		return "通用生产厂房"
	case "energybuilding":
		return "能源动力房"
	case "warehousebuilding":
		return "仓储物流建筑"
	case "site-sign":
		return "厂区指示牌（示意）"
	case "firehydrant":
		return "室外消火栓（示意）"
	case "landscapetree":
		return "厂区绿化树（示意）"
	case "officebuilding":
		return "三层行政楼（示意）"
	case "sanitaryskid":
		return "通用卫生泵阀工艺撬"
	case "cipdualskid":
		return "通用双罐CIP清洗模块"
	case "platecoolerskid":
		return "通用板式换热循环模块"
	case "palletrack":
		return "通用三层托盘货架"
	}
	return stem
}
