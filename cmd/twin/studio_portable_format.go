package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	portableVersion         = 1
	portableGeometryVersion = 2
	portableSpatialVersion  = 3
	portableGISVersion      = 4
	portableFormat          = "studio-portable-project"
	portableMaxArchive      = 128 << 20
	portableMaxAssetsBytes  = 96 << 20
	portableMaxAssets       = 128
	portableMaxManifest     = 2 << 20
)

var portableAssetRef = regexp.MustCompile("^[a][0-9]{4}$")
var portableObjectRef = regexp.MustCompile("^[o][0-9]{4}$")
var portableAssetEntryPattern = regexp.MustCompile(`^assets/a[0-9]{4}\.(glb|png|jpg)$`)
var portableBuiltinRef = regexp.MustCompile("^builtin:[a-z0-9-]{1,40}$")
var portableDigestPattern = regexp.MustCompile("^[0-9a-f]{64}$")
var portableRequestPattern = regexp.MustCompile("^[0-9a-f]{32}$")

// Deliberately independent from StudioFactory/StudioTile/StudioVisitConfig.
// These are the only fields crossing the portable archive boundary.
type portableTile struct {
	Key, Name, Kind                          string
	X, Z, W, D, Rotation                     int
	Color, Model, Texture                    string
	Devices                                  []portableTile
	ModelScale, ModelY, Roughness, Metalness float64
	CustomMaterial                           bool
	// V2 carries editable positioning and the within-workshop design graph.
	// Do not carry source object/device names as private IDs or any point metadata.
	NativeModel                               bool                 `json:",omitempty"`
	PositionOffsetX                           float64              `json:",omitempty"`
	PositionOffsetZ                           float64              `json:",omitempty"`
	CenterOffsetX                             float64              `json:",omitempty"`
	CenterOffsetZ                             float64              `json:",omitempty"`
	Connections                               []portableConnection `json:",omitempty"`
	Flat                                      bool                 `json:",omitempty"`
	LocalBounds                               bool                 `json:",omitempty"`
	AreaKind                                  string               `json:",omitempty"`
	Elevation, OccupancyHeight, RoadClearance float64              `json:",omitempty"`
	Floors                                    []portableFloor      `json:",omitempty"`
	FloorID                                   string               `json:",omitempty"`
}

// V3 permits geometry only. Floor IDs are scoped to their own workshop; no
// runtime data, point binding, source ID or visit approval travels here.
type portableFloor struct {
	ID, Name          string
	Elevation, Height float64
}
type portableConnection struct{ From, To, Kind string }
type portableBaseMap struct {
	Asset                string
	X, Z, W, D, Opacity  float64
	Locked, ShowOnScreen bool
	Rotation             float64 `json:",omitempty"`
	Hidden               bool    `json:",omitempty"`
}
type portableGeoReference struct {
	CRS                                               string
	AnchorX, AnchorZ, Latitude, Longitude, NorthAngle float64
	ShowOnScreen                                      bool
}
type portableEnvironment struct{ Preset string }
type portableFactory struct {
	Name, Description, GroundColor, GroundTexture string
	CellSize                                      float64
	Workshops                                     []portableTile
	Connections                                   []portableConnection  `json:",omitempty"`
	BaseMap                                       *portableBaseMap      `json:",omitempty"`
	GeoReference                                  *portableGeoReference `json:",omitempty"`
	Environment                                   *portableEnvironment  `json:",omitempty"`
}
type portableVisitStop struct {
	Key, Name, Purpose, Intro, Photo string
	Illustrative                     bool
}
type portableVisit struct {
	Title, Intro, Photo         string
	Illustrative, GroundTexture bool
	Stops                       []portableVisitStop
	Route                       []string
}
type portableAsset struct {
	Ref, Kind, MIME, Entry, SHA256 string
	Size                           int
	// The shipped source asset ID is only a reuse hint. Bytes are always
	// included and destination may reuse it only if its bytes match exactly.
	Builtin string `json:",omitempty"`
}
type portableManifest struct {
	Format         string
	PackageVersion int
	Sample         bool
	Factory        portableFactory
	VisitDraft     *portableVisit `json:",omitempty"`
	Assets         []portableAsset
}
type portablePackage struct {
	Manifest portableManifest
	Data     map[string][]byte
}
type portableSummary struct {
	PackageVersion                                      int
	Name                                                string
	Sample                                              bool
	WorkshopCount, DeviceCount, ObjectCount, AssetCount int
	AssetBytes                                          int64
	VisitDraft                                          bool
	VisitStopCount, VisitRouteCount                     int
	Revision, VisitRevision                             int
	SHA256                                              string `json:",omitempty"`
	ImportAssetCount                                    int
	ImportAssetBytes                                    int64
	Warnings                                            []string
}
type portableResult struct {
	FactoryID string
	Existing  bool
	Summary   portableSummary
}

func portableSHA(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func portableWarnings() []string {
	return []string{
		"仅复制草稿布局、模型、贴图、底图和导览草稿；不包含点位、大屏布局及绑定、数据标签点位绑定、连接配置、凭据、部署信息、审批和历史发布。",
		"模型/图片为原始完整文件，名称及介绍是用户填写的文案。分享前请人工审查内容及使用授权；包摘要不代表来源真实性。",
		"导入为新工厂且不自动发布业务或访客页面；现场资料和实际数据仍需独立核验。"}
}
func portablePackageSummary(m portableManifest) portableSummary {
	p := portableSummary{PackageVersion: m.PackageVersion, Name: m.Factory.Name, Sample: m.Sample, AssetCount: len(m.Assets), VisitDraft: m.VisitDraft != nil, Warnings: portableWarnings()}
	if m.PackageVersion >= portableGeometryVersion {
		p.Warnings = append(p.Warnings, "版本2保留模型原始尺寸、中心偏移与示意连线；导入会重建对象编号并重新连接。旧版本 Studio 仅支持版本1，请升级后导入。点位及原历史标识不会随项目复制。")
	}

	if m.PackageVersion >= portableSpatialVersion {
		p.Warnings = append(p.Warnings, "版本3保留竖向规划占用、楼层和设备所属楼层；导入到新工厂，旧版本 Studio 不支持版本3，请升级。")
	}
	if m.PackageVersion >= portableGISVersion {
		p.Warnings = append(p.Warnings, "版本4保留用户设置的地理参考、底图旋转/隐藏及环境预设。地理坐标与底图可能含敏感位置；仅向已授权接收人分享，访客不会收到地理参考或底图。")
	}

	for _, t := range m.Factory.Workshops {
		if t.Kind == "equipment" {
			p.DeviceCount++
		} else {
			p.WorkshopCount++
			p.DeviceCount += len(t.Devices)
		}
	}
	p.ObjectCount = p.WorkshopCount + p.DeviceCount
	for _, a := range m.Assets {
		p.AssetBytes += int64(a.Size)
	}
	if v := m.VisitDraft; v != nil {
		p.VisitStopCount = len(v.Stops)
		p.VisitRouteCount = len(v.Route)
	}
	return p
}
func portableAssetEntry(ref, kind, mime string) string {
	if !portableAssetRef.MatchString(ref) {
		return ""
	}
	switch {
	case kind == "model" && mime == "model/gltf-binary":
		return "assets/" + ref + ".glb"
	case kind == "texture" && mime == "image/png":
		return "assets/" + ref + ".png"
	case kind == "texture" && mime == "image/jpeg":
		return "assets/" + ref + ".jpg"
	default:
		return ""
	}
}
func portableAssetBytesOK(a portableAsset, b []byte) error {
	if a.Size != len(b) || a.Size < 1 || a.Size > studioMaxAsset || portableSHA(b) != a.SHA256 {
		return errors.New("资源长度或 SHA256 校验不符")
	}
	if a.Kind == "model" {
		if a.MIME != "model/gltf-binary" {
			return errors.New("模型 MIME 无效")
		}
		return studioCheckGLB(b)
	}
	if a.Kind != "texture" || len(b) > 8<<20 {
		return errors.New("贴图资源类型或大小无效")
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || (format != "png" && format != "jpeg") || "image/"+format != a.MIME {
		return errors.New("贴图必须是匹配 MIME 的 PNG/JPEG，最大 4096×4096")
	}
	if _, decoded, e := image.Decode(bytes.NewReader(b)); e != nil || decoded != format {
		return errors.New("贴图文件损坏")
	}
	return nil
}

// Disallow duplicate, incorrectly cased or unknown keys; prevent a null
// value from silently becoming a zero value in Go. No generic metadata bags.
var portableKeys = func() map[string]bool {
	keys := map[string]bool{}
	for _, k := range strings.Fields("Format PackageVersion Sample Factory VisitDraft Assets Name Description GroundColor GroundTexture CellSize Workshops Key Kind X Z W D Rotation Color Model Texture Devices ModelScale ModelY Roughness Metalness CustomMaterial Title Intro Photo Illustrative Stops Route Purpose Ref MIME Entry SHA256 Size Builtin NativeModel CenterOffsetX CenterOffsetZ PositionOffsetX PositionOffsetZ Connections From To Flat AreaKind LocalBounds BaseMap Asset Opacity Locked ShowOnScreen Elevation OccupancyHeight RoadClearance Floors FloorID ID Height GeoReference CRS AnchorX AnchorZ Latitude Longitude NorthAngle Environment Preset Hidden") {
		keys[k] = true
	}
	return keys
}()

func portableScanJSON(raw []byte) error {
	return portableScanJSONVersioned(raw, portableGISVersion)
}
func portableScanJSONVersioned(raw []byte, version int) error {
	if len(raw) == 0 || len(raw) > portableMaxManifest || !utf8.Valid(raw) {
		return errors.New("清单 UTF-8 或长度无效")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	tokens := 0
	var scan func(int, string) error
	scan = func(depth int, parent string) error {
		if depth > 20 {
			return errors.New("清单结构层级超限")
		}
		tok, e := d.Token()
		if e != nil {
			return errors.New("清单 JSON 无效")
		}
		tokens++
		if tokens > 350000 {
			return errors.New("清单复杂度超限")
		}
		if tok == nil {
			return errors.New("清单不允许 null")
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				key, ok := k.(string)
				if e != nil || !ok || !portableKeys[key] || seen[key] || version < portableGeometryVersion && portableGeometryKey(key) || version < portableSpatialVersion && portableSpatialKey(key) || version < portableGISVersion && (portableGISKey(key) || parent == "BaseMap" && key == "Rotation") {
					return errors.New("清单含重复、未知或大小写错误的字段")
				}
				seen[key] = true
				if e = scan(depth+1, key); e != nil {
					return e
				}
			}
			x, e := d.Token()
			if e != nil || x != json.Delim('}') {
				return errors.New("清单 JSON 对象无效")
			}
		case '[':
			for d.More() {
				if e = scan(depth+1, parent); e != nil {
					return e
				}
			}
			x, e := d.Token()
			if e != nil || x != json.Delim(']') {
				return errors.New("清单 JSON 数组无效")
			}
		default:
			return errors.New("清单 JSON 结构无效")
		}
		return nil
	}
	if e := scan(0, ""); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return errors.New("清单 JSON 有多余内容")
	}
	return nil
}
func portableGeometryKey(key string) bool {
	switch key {
	case "Connections", "From", "To", "NativeModel", "CenterOffsetX", "CenterOffsetZ", "PositionOffsetX", "PositionOffsetZ", "Flat", "AreaKind", "LocalBounds", "BaseMap", "Asset", "Opacity", "Locked", "ShowOnScreen":
		return true
	}
	return false
}
func portableSpatialKey(key string) bool {
	switch key {
	case "Elevation", "OccupancyHeight", "RoadClearance", "Floors", "FloorID", "ID", "Height":
		return true
	}
	return false
}
func portableGISKey(key string) bool {
	switch key {
	case "GeoReference", "CRS", "AnchorX", "AnchorZ", "Latitude", "Longitude", "NorthAngle", "Environment", "Preset", "Hidden":
		return true
	}
	return false
}
func portableHasGIS(f portableFactory) bool {
	return f.GeoReference != nil || f.Environment != nil || f.BaseMap != nil && (f.BaseMap.Hidden || f.BaseMap.Rotation != 0)
}
func portableSupportsVersion(v int) bool {
	return v == portableVersion || v == portableGeometryVersion || v == portableSpatialVersion || v == portableGISVersion
}
func portableUsesSpatial(t portableTile) bool {
	if t.Elevation != 0 || t.OccupancyHeight != 0 || t.RoadClearance != 0 || len(t.Floors) > 0 || t.FloorID != "" {
		return true
	}
	for _, child := range t.Devices {
		if portableUsesSpatial(child) {
			return true
		}
	}
	return false
}
func portableUsesGeometry(t portableTile) bool {
	if t.NativeModel || t.Flat || t.AreaKind != "" || t.LocalBounds || t.CenterOffsetX != 0 || t.CenterOffsetZ != 0 || t.PositionOffsetX != 0 || t.PositionOffsetZ != 0 || len(t.Connections) > 0 {
		return true
	}
	for _, child := range t.Devices {
		if portableUsesGeometry(child) {
			return true
		}
	}
	return false
}
func portableTileVersion(t StudioTile) int {
	v := portableVersion
	if t.NativeModel || t.Flat || t.AreaKind != "" || t.LocalBounds || t.CenterOffsetX != 0 || t.CenterOffsetZ != 0 || t.PositionOffsetX != 0 || t.PositionOffsetZ != 0 || len(t.Connections) > 0 {
		v = portableGeometryVersion
	}
	if t.Elevation != 0 || t.OccupancyHeight != 0 || t.RoadClearance != 0 || len(t.Floors) > 0 || t.FloorID != "" {
		v = portableSpatialVersion
	}
	for _, child := range t.Devices {
		v = max(v, portableTileVersion(child))
	}
	return v
}
func portableFactoryVersion(f StudioFactory) int {
	if f.GeoReference != nil || f.Environment != nil || f.BaseMap != nil && (f.BaseMap.Hidden || f.BaseMap.Rotation != 0) {
		return portableGISVersion
	}
	v := portableVersion
	if len(f.Connections) > 0 || f.BaseMap != nil {
		v = portableGeometryVersion
	}
	for _, t := range f.Workshops {
		v = max(v, portableTileVersion(t))
	}
	return v
}
func portableDecodeManifest(raw []byte) (portableManifest, error) {
	var m portableManifest
	if e := portableScanJSON(raw); e != nil {
		return m, e
	}
	var required map[string]json.RawMessage
	if json.Unmarshal(raw, &required) != nil || required["Sample"] == nil || required["Factory"] == nil || required["Assets"] == nil {
		return m, errors.New("清单缺少必须字段 Sample/Factory/Assets")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(&m); e != nil {
		return m, errors.New("清单字段类型或结构不符合便携格式")
	}
	if m.Format != portableFormat || !portableSupportsVersion(m.PackageVersion) {
		return m, errors.New("不支持的项目包格式/版本")
	}
	if m.PackageVersion < portableGISVersion {
		if e := portableScanJSONVersioned(raw, m.PackageVersion); e != nil {
			return m, errors.New("旧版本工程包不能包含更高版本的几何、楼层或 GIS 字段")
		}
	}
	if m.Assets == nil || m.Factory.Workshops == nil {
		return m, errors.New("清单缺少资源或布局数组")
	}
	return m, nil
}

func portableTextOK(s string, n int, nonempty bool) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, '\x00') && utf8.RuneCountInString(s) <= n && (!nonempty || strings.TrimSpace(s) != "")
}

// Build only safe editable fields. Asset/object maps are package-local keys
// during preflight and freshly generated destination IDs during import.
func portableProject(m portableManifest, fid string, objectIDs, assetIDs map[string]string) (StudioFactory, *StudioVisitConfig, error) {
	f := StudioFactory{ID: fid, Name: m.Factory.Name, Description: m.Factory.Description, GroundColor: m.Factory.GroundColor, GroundTexture: assetIDs[m.Factory.GroundTexture], CellSize: m.Factory.CellSize, Revision: 1, Workshops: []StudioTile{}}
	if !portableTextOK(f.Name, 80, true) || !portableTextOK(f.Description, 1000, false) {
		return f, nil, errors.New("工厂名称或说明无效")
	}
	if g := m.Factory.GeoReference; g != nil {
		converted := StudioGeoReference(*g)
		f.GeoReference = &converted
	}
	if e := m.Factory.Environment; e != nil {
		converted := StudioEnvironment(*e)
		f.Environment = &converted
	}
	if b := m.Factory.BaseMap; b != nil {
		if assetIDs[b.Asset] == "" {
			return f, nil, errors.New("底图资源引用无效")
		}
		f.BaseMap = &StudioBaseMap{Asset: assetIDs[b.Asset], X: b.X, Z: b.Z, W: b.W, D: b.D, Opacity: b.Opacity, Locked: b.Locked, ShowOnScreen: b.ShowOnScreen, Rotation: b.Rotation, Hidden: b.Hidden}
	}
	if m.Factory.GroundTexture != "" && f.GroundTexture == "" {
		return f, nil, errors.New("地面贴图项目包引用无效")
	}
	var tile func(portableTile) (StudioTile, error)
	tile = func(t portableTile) (StudioTile, error) {
		id := objectIDs[t.Key]
		if id == "" || !portableTextOK(t.Name, 80, true) || t.Kind != "workshop" && t.Kind != "equipment" || t.Devices == nil {
			return StudioTile{}, errors.New("对象编号、名称、类型或设备数组无效")
		}
		if t.Model != "" && assetIDs[t.Model] == "" || t.Texture != "" && assetIDs[t.Texture] == "" {
			return StudioTile{}, errors.New("对象模型或贴图项目包引用无效")
		}
		o := StudioTile{ID: id, Name: t.Name, Kind: t.Kind, X: t.X, Z: t.Z, W: t.W, D: t.D, Rotation: t.Rotation, Color: t.Color, Model: assetIDs[t.Model], Texture: assetIDs[t.Texture], ModelScale: t.ModelScale, ModelY: t.ModelY, Roughness: t.Roughness, Metalness: t.Metalness, CustomMaterial: t.CustomMaterial, NativeModel: t.NativeModel, CenterOffsetX: t.CenterOffsetX, CenterOffsetZ: t.CenterOffsetZ, PositionOffsetX: t.PositionOffsetX, PositionOffsetZ: t.PositionOffsetZ, Flat: t.Flat, AreaKind: t.AreaKind, LocalBounds: t.LocalBounds, Elevation: t.Elevation, OccupancyHeight: t.OccupancyHeight, RoadClearance: t.RoadClearance, FloorID: t.FloorID, Devices: []StudioTile{}, Points: []StudioPoint{}}
		for _, fl := range t.Floors {
			o.Floors = append(o.Floors, StudioFloor{ID: fl.ID, Name: fl.Name, Elevation: fl.Elevation, Height: fl.Height})
		}
		for _, d := range t.Devices {
			child, e := tile(d)
			if e != nil {
				return StudioTile{}, e
			}
			o.Devices = append(o.Devices, child)
		}
		// Package edges must resolve within this exact child scope, not merely
		// somewhere in the project-wide object map.
		children := map[string]bool{}
		for _, child := range t.Devices {
			children[child.Key] = true
		}
		for _, edge := range t.Connections {
			if !children[edge.From] || !children[edge.To] || objectIDs[edge.From] == "" || objectIDs[edge.To] == "" {
				return StudioTile{}, errors.New("工程包连线端点不属于同一车间")
			}
			o.Connections = append(o.Connections, StudioConnection{From: objectIDs[edge.From], To: objectIDs[edge.To], Kind: edge.Kind})
		}
		return o, nil
	}
	for _, t := range m.Factory.Workshops {
		o, e := tile(t)
		if e != nil {
			return f, nil, e
		}
		f.Workshops = append(f.Workshops, o)
	}
	topIDs := map[string]bool{}
	for _, ws := range m.Factory.Workshops {
		topIDs[ws.Key] = true
	}
	for _, edge := range m.Factory.Connections {
		if !topIDs[edge.From] || !topIDs[edge.To] || objectIDs[edge.From] == "" || objectIDs[edge.To] == "" {
			return f, nil, errors.New("工程包厂区连线端点必须是顶层车间")
		}
		f.Connections = append(f.Connections, StudioConnection{From: objectIDs[edge.From], To: objectIDs[edge.To], Kind: edge.Kind})
	}
	if m.VisitDraft == nil {
		return f, nil, nil
	}
	v := m.VisitDraft
	if v.Stops == nil || v.Route == nil || !portableTextOK(v.Title, 120, false) || !portableTextOK(v.Intro, 2000, false) || v.Photo != "" && assetIDs[v.Photo] == "" {
		return f, nil, errors.New("导览草稿结构或照片引用无效")
	}
	c := &StudioVisitConfig{Revision: 1, Title: v.Title, Intro: v.Intro, Photo: assetIDs[v.Photo], Illustrative: v.Illustrative || m.Sample, GroundTexture: v.GroundTexture, Stops: []StudioVisitStop{}, Route: []string{}}
	for _, st := range v.Stops {
		if objectIDs[st.Key] == "" || st.Photo != "" && assetIDs[st.Photo] == "" || !portableTextOK(st.Name, 100, true) || !portableTextOK(st.Purpose, 240, false) || !portableTextOK(st.Intro, 1200, false) {
			return f, nil, errors.New("导览站点或照片引用无效")
		}
		c.Stops = append(c.Stops, StudioVisitStop{ID: objectIDs[st.Key], Name: st.Name, Purpose: st.Purpose, Intro: st.Intro, Photo: assetIDs[st.Photo], Illustrative: st.Illustrative || m.Sample})
	}
	for _, key := range v.Route {
		if objectIDs[key] == "" {
			return f, nil, errors.New("导览路线引用无效")
		}
		c.Route = append(c.Route, objectIDs[key])
	}
	return f, c, nil
}

// Strict manifest graph/asset reference validation. Every asset is actually
// referenced; arbitrary extra entries cannot be smuggled into an archive.
func portableValidateManifest(m portableManifest) error {
	if m.Format != portableFormat || !portableSupportsVersion(m.PackageVersion) || m.Assets == nil || m.Factory.Workshops == nil || len(m.Assets) > portableMaxAssets {
		return errors.New("项目包清单格式或资源数量无效")
	}
	kinds := map[string]string{}
	assetIDs := map[string]string{}
	entries := map[string]bool{}
	used := map[string]bool{}
	objectIDs := map[string]string{}
	var total int64
	for _, a := range m.Assets {
		expected := portableAssetEntry(a.Ref, a.Kind, a.MIME)
		if expected == "" || a.Entry != expected || entries[a.Entry] || assetIDs[a.Ref] != "" || !portableDigestPattern.MatchString(a.SHA256) || a.Size < 1 || a.Size > studioMaxAsset || a.Kind == "texture" && a.Size > 8<<20 || a.Builtin != "" && !portableBuiltinRef.MatchString(a.Builtin) {
			return errors.New("清单资源编号、类型、条目名或摘要无效/重复")
		}
		total += int64(a.Size)
		if total > portableMaxAssetsBytes {
			return errors.New("清单资源总量超过 96 MiB")
		}
		entries[a.Entry] = true
		assetIDs[a.Ref] = a.Ref
		kinds[a.Ref] = a.Kind
	}
	use := func(ref, kind string) bool {
		if ref == "" {
			return true
		}
		if kinds[ref] != kind {
			return false
		}
		used[ref] = true
		return true
	}
	if !use(m.Factory.GroundTexture, "texture") {
		return errors.New("地面贴图引用无效")
	}
	if m.Factory.BaseMap != nil && !use(m.Factory.BaseMap.Asset, "texture") {
		return errors.New("底图引用无效")
	}
	if m.PackageVersion < portableGISVersion && portableHasGIS(m.Factory) {
		return errors.New("旧版本工程包不能包含GIS或环境字段")
	}
	if m.PackageVersion == portableVersion {
		if len(m.Factory.Connections) > 0 || m.Factory.BaseMap != nil {
			return errors.New("版本1不能包含厂区连接")
		}
		for _, t := range m.Factory.Workshops {
			if portableUsesGeometry(t) {
				return errors.New("版本1工程包不能包含版本2位置或连接字段")
			}
		}
	}
	if m.PackageVersion < portableSpatialVersion {
		for _, t := range m.Factory.Workshops {
			if portableUsesSpatial(t) {
				return errors.New("旧版本工程包不能包含标高或楼层")
			}
		}
	}
	var scan func(portableTile, bool) error
	scan = func(t portableTile, top bool) error {
		if !portableObjectRef.MatchString(t.Key) || objectIDs[t.Key] != "" || len(objectIDs) >= 3000 || t.Devices == nil || !use(t.Model, "model") || !use(t.Texture, "texture") {
			return errors.New("对象编号/数量或模型贴图引用无效")
		}
		if !top && (t.Kind != "equipment" || len(t.Devices) > 0) || t.Kind == "equipment" && len(t.Devices) > 0 {
			return errors.New("设备不能嵌套车间或其他设备")
		}
		objectIDs[t.Key] = t.Key
		for _, ch := range t.Devices {
			if e := scan(ch, false); e != nil {
				return e
			}
		}
		return nil
	}
	for _, t := range m.Factory.Workshops {
		if e := scan(t, true); e != nil {
			return e
		}
	}
	if v := m.VisitDraft; v != nil {
		if !use(v.Photo, "texture") {
			return errors.New("导览封面照片引用无效")
		}
		for _, st := range v.Stops {
			if !use(st.Photo, "texture") {
				return errors.New("导览站点照片引用无效")
			}
		}
	}
	if len(used) != len(kinds) {
		return errors.New("项目包含未引用的资源，禁止额外条目")
	}
	f, v, e := portableProject(m, "portable-preview", objectIDs, assetIDs)
	if e != nil {
		return e
	}
	if e = validateStudioAssets(&f, func(id string) string { return kinds[id] }); e != nil {
		return e
	}
	if v != nil {
		if e = visitValidate(*v, f, false); e != nil {
			return fmt.Errorf("导览草稿：%w", e)
		}
	}
	return nil
}

// The archive is never extracted to disk. Validate EOCD/local headers and
// central names, enforce exact entries, sizes, safe methods and no overlap.
func portableValidateZipEnvelope(raw []byte, z *zip.Reader) error {
	if len(raw) < 22 || len(raw) > portableMaxArchive || len(z.File) < 1 || len(z.File) > portableMaxAssets+1 || z.Comment != "" || !bytes.Equal(raw[:4], []byte("PK\x03\x04")) || !bytes.Equal(raw[len(raw)-22:len(raw)-18], []byte("PK\x05\x06")) {
		return errors.New("ZIP 容器、条目数量或结尾无效")
	}
	eocd := raw[len(raw)-22:]
	if binary.LittleEndian.Uint16(eocd[4:6]) != 0 || binary.LittleEndian.Uint16(eocd[6:8]) != 0 || int(binary.LittleEndian.Uint16(eocd[8:10])) != len(z.File) || int(binary.LittleEndian.Uint16(eocd[10:12])) != len(z.File) || binary.LittleEndian.Uint16(eocd[20:22]) != 0 {
		return errors.New("不支持多卷、ZIP64或带注释的项目包")
	}
	central := int64(binary.LittleEndian.Uint32(eocd[16:20]))
	ncentral := int64(binary.LittleEndian.Uint32(eocd[12:16]))
	if central < 0 || ncentral <= 0 || central+ncentral != int64(len(raw)-22) {
		return errors.New("ZIP 中央目录边界无效")
	}
	type span struct{ start, end int64 }
	spans := []span{}
	pos := central
	for _, f := range z.File {
		if pos < 0 || pos+46 > central+ncentral || !bytes.Equal(raw[pos:pos+4], []byte("PK\x01\x02")) {
			return errors.New("ZIP 中央目录条目无效")
		}
		h := raw[pos : pos+46]
		namelen := int64(binary.LittleEndian.Uint16(h[28:30]))
		extra := int64(binary.LittleEndian.Uint16(h[30:32]))
		comment := int64(binary.LittleEndian.Uint16(h[32:34]))
		if namelen < 1 || namelen > 128 || extra != 0 || comment != 0 || pos+46+namelen+extra > central+ncentral || string(raw[pos+46:pos+46+namelen]) != f.Name {
			return errors.New("ZIP 条目名称或中央目录结构无效")
		}
		if f.NonUTF8 || f.Comment != "" || !f.Mode().IsRegular() || f.Flags & ^uint16(0x080e) != 0 || f.Method != zip.Store && f.Method != zip.Deflate {
			return errors.New("ZIP 仅允许普通未加密文件及 Store/Deflate 压缩")
		}
		if f.UncompressedSize64 > portableMaxAssetsBytes || f.CompressedSize64 > uint64(portableMaxArchive) || f.UncompressedSize64 > 32768 && (f.CompressedSize64 == 0 || f.UncompressedSize64 > f.CompressedSize64*200) {
			return errors.New("ZIP 条目压缩比或解压大小超限")
		}
		loc := int64(binary.LittleEndian.Uint32(h[42:46]))
		if loc < 0 || loc+30 > central || !bytes.Equal(raw[loc:loc+4], []byte("PK\x03\x04")) {
			return errors.New("ZIP 本地条目头无效")
		}
		lh := raw[loc : loc+30]
		ln := int64(binary.LittleEndian.Uint16(lh[26:28]))
		le := int64(binary.LittleEndian.Uint16(lh[28:30]))
		if ln != namelen || le != 0 || loc+30+ln+le > central || string(raw[loc+30:loc+30+ln]) != f.Name || binary.LittleEndian.Uint16(lh[6:8]) != f.Flags || binary.LittleEndian.Uint16(lh[8:10]) != f.Method {
			return errors.New("ZIP 本地与中央条目名称/方法不一致")
		}
		expectedOffset := loc + 30 + ln + le
		actualOffset, e := f.DataOffset()
		if e != nil || actualOffset != expectedOffset {
			return errors.New("ZIP 文件数据偏移无效")
		}
		end := expectedOffset + int64(f.CompressedSize64)
		if end < expectedOffset || end > central {
			return errors.New("ZIP 压缩数据边界无效")
		}
		if f.Flags&8 == 0 {
			if uint64(binary.LittleEndian.Uint32(lh[18:22])) != f.CompressedSize64 || uint64(binary.LittleEndian.Uint32(lh[22:26])) != f.UncompressedSize64 || binary.LittleEndian.Uint32(lh[14:18]) != f.CRC32 {
				return errors.New("ZIP 本地 CRC/大小与中央记录不符")
			}
		} else {
			// Data descriptor may optionally carry its 4-byte signature.
			if end+4 <= central && bytes.Equal(raw[end:end+4], []byte("PK\x07\x08")) {
				end += 4
			}
			if end+12 > central || binary.LittleEndian.Uint32(raw[end:end+4]) != f.CRC32 || uint64(binary.LittleEndian.Uint32(raw[end+4:end+8])) != f.CompressedSize64 || uint64(binary.LittleEndian.Uint32(raw[end+8:end+12])) != f.UncompressedSize64 {
				return errors.New("ZIP 数据描述符不匹配")
			}
			end += 12
		}
		spans = append(spans, span{loc, end})
		pos += 46 + namelen + extra
	}
	if pos != central+ncentral {
		return errors.New("ZIP 中央目录存在额外内容")
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	// No hidden local entries, overlapping bytes, prefixes or trailing junk.
	next := int64(0)
	for _, sp := range spans {
		if sp.start != next {
			return errors.New("ZIP 条目重叠或夹带未声明内容")
		}
		next = sp.end
	}
	if next != central {
		return errors.New("ZIP 存在未声明的文件内容")
	}
	return nil
}
func portableReadEntry(f *zip.File, max int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(max) {
		return nil, errors.New("ZIP 条目解压大小超限")
	}
	r, e := f.Open()
	if e != nil {
		return nil, errors.New("ZIP 条目不可读")
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, max+1))
	if e != nil || int64(len(b)) > max || uint64(len(b)) != f.UncompressedSize64 {
		return nil, errors.New("ZIP 条目 CRC/长度校验失败")
	}
	return b, nil
}
func portableDecode(raw []byte) (portablePackage, error) {
	p := portablePackage{Data: map[string][]byte{}}
	if len(raw) == 0 || len(raw) > portableMaxArchive {
		return p, errors.New("项目包大小无效")
	}
	zr, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		return p, errors.New("不是有效项目 ZIP")
	}
	if e = portableValidateZipEnvelope(raw, zr); e != nil {
		return p, e
	}
	entries := map[string]*zip.File{}
	var expanded uint64
	for _, f := range zr.File {
		// Exact manifest and asset pattern, no arbitrary relative/absolute paths.
		if entries[f.Name] != nil || f.Name != "manifest.json" && !portableAssetEntryPattern.MatchString(f.Name) {
			return p, errors.New("ZIP 含重复、越界或不允许的条目")
		}
		expanded += f.UncompressedSize64
		if expanded > portableMaxAssetsBytes+portableMaxManifest {
			return p, errors.New("ZIP 总解压量超限")
		}
		entries[f.Name] = f
	}
	mf := entries["manifest.json"]
	if mf == nil {
		return p, errors.New("项目包缺少 manifest.json")
	}
	doc, e := portableReadEntry(mf, portableMaxManifest)
	if e != nil {
		return p, e
	}
	p.Manifest, e = portableDecodeManifest(doc)
	if e != nil {
		return p, e
	}
	if e = portableValidateManifest(p.Manifest); e != nil {
		return p, e
	}
	if len(entries) != 1+len(p.Manifest.Assets) {
		return p, errors.New("ZIP 资源条目与清单不一致")
	}
	for _, a := range p.Manifest.Assets {
		f := entries[a.Entry]
		if f == nil {
			return p, errors.New("ZIP 缺少清单资源")
		}
		b, e := portableReadEntry(f, int64(a.Size))
		if e == nil {
			e = portableAssetBytesOK(a, b)
		}
		if e != nil {
			return p, fmt.Errorf("资源 %s：%w", a.Ref, e)
		}
		p.Data[a.Ref] = b
	}
	return p, nil
}
func portableEncode(p portablePackage) ([]byte, error) {
	raw, e := json.Marshal(p.Manifest)
	if e != nil || len(raw) > portableMaxManifest {
		return nil, errors.New("项目清单超限")
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name string, b []byte) error {
		h := &zip.FileHeader{Name: name, Method: zip.Store}
		h.SetMode(0600)
		w, e := z.CreateHeader(h)
		if e != nil {
			return e
		}
		_, e = w.Write(b)
		return e
	}
	if e = add("manifest.json", raw); e != nil {
		return nil, e
	}
	for _, a := range p.Manifest.Assets {
		if e = add(a.Entry, p.Data[a.Ref]); e != nil {
			return nil, e
		}
	}
	if e = z.Close(); e != nil {
		return nil, e
	}
	if buf.Len() > portableMaxArchive {
		return nil, errors.New("项目 ZIP 超限")
	}
	return buf.Bytes(), nil
}
