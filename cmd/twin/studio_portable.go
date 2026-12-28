package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var portableSlots = make(chan struct{}, 1)

func (s *Server) portableBuiltinBytes(id string) (StudioAsset, string, []byte, error) {
	a, ok := s.studioBuiltinMeta(id)
	if !ok || !studioBuiltinPublic(a.URL) {
		return a, "", nil, errors.New("内置资源不存在")
	}
	var mime string
	switch filepath.Ext(a.URL) {
	case ".glb":
		mime = "model/gltf-binary"
	case ".png":
		mime = "image/png"
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	default:
		return a, "", nil, errors.New("内置资源格式不支持")
	}
	b, e := readStudioStatic(s.root, a.URL)
	if errors.Is(e, os.ErrNotExist) && studioBuiltinFallbacks[a.URL] {
		var raw []byte
		raw, e = readStudioStatic(s.root, a.URL+".b64")
		if e == nil {
			b, e = base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		}
	}
	if e != nil {
		return a, mime, nil, errors.New("内置模型或贴图文件不可读")
	}
	return a, mime, b, nil
}

// Read one consistent draft+visit snapshot; raw releases, points, bindings,
// approval state and runtime metadata are deliberately never serialized.
func (s *Server) portableCollect(ctx context.Context, id string) (portablePackage, portableSummary, error) {
	pkg := portablePackage{Manifest: portableManifest{Format: portableFormat, PackageVersion: portableVersion, Sample: strings.HasPrefix(id, "sample-"), Assets: []portableAsset{}}, Data: map[string][]byte{}}
	var summary portableSummary
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return pkg, summary, e
	}
	defer tx.Rollback()
	var doc, name string
	var rev int
	if e = tx.QueryRow("SELECT name,revision,document FROM studio_factories WHERE id=?", id).Scan(&name, &rev, &doc); e != nil {
		return pkg, summary, e
	}
	var f StudioFactory
	if json.Unmarshal([]byte(doc), &f) != nil || f.ID != id || f.Name != name || f.Revision != rev {
		return pkg, summary, errors.New("工厂草稿数据无效")
	}
	h, e := studioReadHead(tx, id)
	if e != nil {
		return pkg, summary, e
	}
	v, e := visitReadRow(tx, id, h)
	if e != nil {
		return pkg, summary, e
	}
	assetRefs := map[string]string{}
	objectRefs := map[string]string{}
	var assetBytes int64
	assetRef := func(id, kind string) (string, error) {
		if id == "" {
			return "", nil
		}
		if ref := assetRefs[id]; ref != "" {
			for _, a := range pkg.Manifest.Assets {
				if a.Ref == ref && a.Kind != kind {
					return "", errors.New("同一资源引用类型冲突")
				}
			}
			return ref, nil
		}
		if len(pkg.Manifest.Assets) >= portableMaxAssets {
			return "", errors.New("便携包最多包含 128 个资源")
		}
		ref := fmt.Sprintf("a%04d", len(pkg.Manifest.Assets)+1)
		a := portableAsset{Ref: ref, Kind: kind}
		var b []byte
		if strings.HasPrefix(id, "builtin:") {
			meta, mime, data, e := s.portableBuiltinBytes(id)
			if e != nil {
				return "", e
			}
			if meta.Kind != kind {
				return "", errors.New("内置资源类型无效")
			}
			a.MIME, a.Builtin, b = mime, id, data
		} else {
			if !studioIDPattern.MatchString(id) {
				return "", errors.New("资源引用无效")
			}
			var foundKind, mime string
			var size, length int64
			if e := tx.QueryRow("SELECT kind,mime,size,length(body) FROM studio_assets WHERE id=?", id).Scan(&foundKind, &mime, &size, &length); e != nil || kind != foundKind || size != length || size < 1 || size > studioMaxAsset || kind == "texture" && size > 8<<20 {
				return "", errors.New("稿件引用的模型或图片缺失或无效，请更换资源")
			}
			if assetBytes+size > portableMaxAssetsBytes {
				return "", errors.New("便携包资源总量超过 96 MiB")
			}
			if e := tx.QueryRow("SELECT body FROM studio_assets WHERE id=?", id).Scan(&b); e != nil || int64(len(b)) != size {
				return "", errors.New("资源读取失败")
			}
			a.MIME = mime
		}
		a.Size = len(b)
		assetBytes += int64(a.Size)
		if assetBytes > portableMaxAssetsBytes {
			return "", errors.New("便携包资源总量超过 96 MiB")
		}
		a.Entry = portableAssetEntry(ref, a.Kind, a.MIME)
		a.SHA256 = portableSHA(b)
		if a.Entry == "" {
			return "", errors.New("资源格式不支持")
		}
		if e := portableAssetBytesOK(a, b); e != nil {
			return "", fmt.Errorf("资源 %s 质量门禁未通过，请替换：%w", ref, e)
		}
		assetRefs[id] = ref
		pkg.Manifest.Assets = append(pkg.Manifest.Assets, a)
		pkg.Data[ref] = b
		return ref, nil
	}
	pkg.Manifest.PackageVersion = portableFactoryVersion(f)
	pf := portableFactory{Name: f.Name, Description: f.Description, GroundColor: f.GroundColor, CellSize: f.CellSize, Workshops: []portableTile{}}
	if g := f.GeoReference; g != nil {
		converted := portableGeoReference(*g)
		pf.GeoReference = &converted
	}
	if env := f.Environment; env != nil {
		converted := portableEnvironment(*env)
		pf.Environment = &converted
	}
	if pf.GroundTexture, e = assetRef(f.GroundTexture, "texture"); e != nil {
		return pkg, summary, e
	}
	if b := f.BaseMap; b != nil {
		ref, qe := assetRef(b.Asset, "texture")
		if qe != nil {
			return pkg, summary, qe
		}
		pf.BaseMap = &portableBaseMap{Asset: ref, X: b.X, Z: b.Z, W: b.W, D: b.D, Opacity: b.Opacity, Locked: b.Locked, ShowOnScreen: b.ShowOnScreen, Rotation: b.Rotation, Hidden: b.Hidden}
	}
	var convert func(StudioTile, bool) (portableTile, error)
	convert = func(t StudioTile, top bool) (portableTile, error) {
		if objectRefs[t.ID] != "" || len(objectRefs) >= 3000 || !studioIDPattern.MatchString(t.ID) {
			return portableTile{}, errors.New("稿件对象 ID 无效或重复")
		}
		key := fmt.Sprintf("o%04d", len(objectRefs)+1)
		objectRefs[t.ID] = key
		kind := "equipment"
		if top && t.Kind != "equipment" {
			kind = "workshop"
		}
		o := portableTile{Key: key, Name: t.Name, Kind: kind, X: t.X, Z: t.Z, W: t.W, D: t.D, Rotation: t.Rotation, Color: t.Color, ModelScale: t.ModelScale, ModelY: t.ModelY, Roughness: t.Roughness, Metalness: t.Metalness, CustomMaterial: t.CustomMaterial, NativeModel: t.NativeModel, CenterOffsetX: t.CenterOffsetX, CenterOffsetZ: t.CenterOffsetZ, PositionOffsetX: t.PositionOffsetX, PositionOffsetZ: t.PositionOffsetZ, Flat: t.Flat, AreaKind: t.AreaKind, LocalBounds: t.LocalBounds, Elevation: t.Elevation, OccupancyHeight: t.OccupancyHeight, RoadClearance: t.RoadClearance, FloorID: t.FloorID, Devices: []portableTile{}}
		for _, fl := range t.Floors {
			o.Floors = append(o.Floors, portableFloor{ID: fl.ID, Name: fl.Name, Elevation: fl.Elevation, Height: fl.Height})
		}
		if o.Model, e = assetRef(t.Model, "model"); e != nil {
			return o, e
		}
		// The implied generic workshop building is rendered by the release path.
		// Carry it as a real resource so a target with a changed built-in asset
		// still imports the same geometry rather than silently substituting.
		if kind == "workshop" && o.Model == "" && !studioUsesProceduralArea(t) {
			if o.Model, e = assetRef("builtin:factorybuilding", "model"); e != nil {
				return o, e
			}
		}
		if o.Texture, e = assetRef(t.Texture, "texture"); e != nil {
			return o, e
		}
		for _, d := range t.Devices {
			child, e := convert(d, false)
			if e != nil {
				return o, e
			}
			o.Devices = append(o.Devices, child)
		}
		// Children have already received fresh package-local IDs. Never serialize
		// the original equipment IDs or allow references outside the current scope.
		children := map[string]bool{}
		for _, child := range t.Devices {
			children[child.ID] = true
		}
		for _, edge := range t.Connections {
			if !children[edge.From] || !children[edge.To] || objectRefs[edge.From] == "" || objectRefs[edge.To] == "" {
				return o, errors.New("导出失败：连线端点不属于同一车间")
			}
			o.Connections = append(o.Connections, portableConnection{From: objectRefs[edge.From], To: objectRefs[edge.To], Kind: edge.Kind})
		}
		return o, nil
	}
	for _, t := range f.Workshops {
		o, e := convert(t, true)
		if e != nil {
			return pkg, summary, e
		}
		pf.Workshops = append(pf.Workshops, o)
	}
	topIDs := map[string]bool{}
	for _, ws := range f.Workshops {
		topIDs[ws.ID] = true
	}
	for _, edge := range f.Connections {
		if !topIDs[edge.From] || !topIDs[edge.To] || objectRefs[edge.From] == "" || objectRefs[edge.To] == "" {
			return pkg, summary, errors.New("导出失败：厂区连线端点不属于顶层车间")
		}
		pf.Connections = append(pf.Connections, portableConnection{From: objectRefs[edge.From], To: objectRefs[edge.To], Kind: edge.Kind})
	}
	pkg.Manifest.Factory = pf
	if v.Config.Revision > 0 {
		c := v.Config
		pv := &portableVisit{Title: c.Title, Intro: c.Intro, Illustrative: c.Illustrative || pkg.Manifest.Sample, GroundTexture: c.GroundTexture, Stops: []portableVisitStop{}, Route: []string{}}
		if pv.Photo, e = assetRef(c.Photo, "texture"); e != nil {
			return pkg, summary, e
		}
		for _, st := range c.Stops {
			key := objectRefs[st.ID]
			if key == "" {
				return pkg, summary, errors.New("导览草稿含已删除对象，请先在参观配置中修订，再导出")
			}
			ps := portableVisitStop{Key: key, Name: st.Name, Purpose: st.Purpose, Intro: st.Intro, Illustrative: st.Illustrative || pkg.Manifest.Sample}
			if ps.Photo, e = assetRef(st.Photo, "texture"); e != nil {
				return pkg, summary, e
			}
			pv.Stops = append(pv.Stops, ps)
		}
		for _, id := range c.Route {
			key := objectRefs[id]
			if key == "" {
				return pkg, summary, errors.New("导览路线含已删除对象，请先修订")
			}
			pv.Route = append(pv.Route, key)
		}
		pkg.Manifest.VisitDraft = pv
	}
	if e = portableValidateManifest(pkg.Manifest); e != nil {
		return pkg, summary, e
	}
	if e = tx.Commit(); e != nil {
		return pkg, summary, e
	}
	summary = portablePackageSummary(pkg.Manifest)
	summary.Revision = rev
	summary.VisitRevision = v.Config.Revision
	return pkg, summary, nil
}
func (s *Server) portableReusable(pkg portablePackage) (map[string]string, int, int64) {
	out := map[string]string{}
	n := 0
	var size int64
	for _, a := range pkg.Manifest.Assets {
		if a.Builtin != "" {
			meta, mime, blob, e := s.portableBuiltinBytes(a.Builtin)
			if e == nil && meta.Kind == a.Kind && mime == a.MIME && len(blob) == a.Size && portableSHA(blob) == a.SHA256 {
				out[a.Ref] = a.Builtin
				continue
			}
		}
		n++
		size += int64(a.Size)
	}
	return out, n, size
}
func portableCapacity(q studioRowQuery, assets int, assetBytes int64) error {
	var count, assetCount int
	var bytesUsed int64
	if e := q.QueryRow("SELECT (SELECT count(*) FROM studio_factories),(SELECT count(*) FROM studio_assets),(SELECT coalesce(sum(max(size,length(body))),0) FROM studio_assets)").Scan(&count, &assetCount, &bytesUsed); e != nil {
		return errors.New("目标实例容量读取失败")
	}
	if count >= 200 {
		return errors.New("本实例已达 200 座工厂上限")
	}
	if assetCount+assets > 500 || assetBytes > studioMaxTotal || bytesUsed > studioMaxTotal-assetBytes {
		return errors.New("本实例剩余资源容量不足（512 MiB / 500 个）")
	}
	return nil
}
func portableReceipt(q studioRowQuery, key string) (fid, digest string, e error) {
	e = q.QueryRow("SELECT factory_id,digest FROM studio_portable_imports WHERE request_id=?", key).Scan(&fid, &digest)
	return
}
func (s *Server) portableRecovery(ctx context.Context, key string) (portableResult, error) {
	out := portableResult{Existing: true}
	tx, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	fid, digest, e := portableReceipt(tx, key)
	if e != nil {
		return out, e
	}
	if !portableDigestPattern.MatchString(digest) || !studioIDPattern.MatchString(fid) {
		return out, errors.New("导入回执无效")
	}
	out.FactoryID = fid
	var raw string
	if e = tx.QueryRow("SELECT document FROM studio_factories WHERE id=?", fid).Scan(&raw); e != nil {
		return out, errors.New("导入回执对应项目不可读")
	}
	var f StudioFactory
	if json.Unmarshal([]byte(raw), &f) != nil || f.ID != fid {
		return out, errors.New("导入回执对应项目无效")
	}
	h, e := studioReadHead(tx, fid)
	if e != nil {
		return out, e
	}
	v, e := visitReadRow(tx, fid, h)
	if e != nil {
		return out, e
	}
	sm := portableSummary{PackageVersion: portableFactoryVersion(f), Name: f.Name, Sample: strings.HasPrefix(fid, "sample-"), SHA256: digest, Revision: f.Revision, VisitRevision: v.Config.Revision, VisitDraft: v.Config.Revision > 0, VisitStopCount: len(v.Config.Stops), VisitRouteCount: len(v.Config.Route), Warnings: append(portableWarnings(), "这是已存在项目的恢复回执，统计为当前草稿；重复请求不会覆盖您后续的编辑。")}
	ids := map[string]bool{}
	add := func(id string) {
		if id != "" {
			ids[id] = true
		}
	}
	add(f.GroundTexture)
	for _, t := range f.Workshops {
		if t.Kind == "equipment" {
			sm.DeviceCount++
		} else {
			sm.WorkshopCount++
			sm.DeviceCount += len(t.Devices)
			if t.Model == "" && !studioUsesProceduralArea(t) {
				add("builtin:factorybuilding")
			}
		}
		add(t.Model)
		add(t.Texture)
		for _, d := range t.Devices {
			add(d.Model)
			add(d.Texture)
		}
	}
	if v.Config.Revision > 0 {
		add(v.Config.Photo)
		for _, st := range v.Config.Stops {
			add(st.Photo)
		}
	}
	sm.ObjectCount = sm.DeviceCount + sm.WorkshopCount
	sm.AssetCount = len(ids)
	for id := range ids {
		if a, ok := s.studioBuiltinMeta(id); ok {
			sm.AssetBytes += int64(a.Size)
			continue
		}
		var size int64
		if tx.QueryRow("SELECT length(body) FROM studio_assets WHERE id=?", id).Scan(&size) == nil {
			sm.AssetBytes += size
		}
	}
	if e = tx.Commit(); e != nil {
		return out, e
	}
	out.Summary = sm
	return out, nil
}
func (s *Server) portableImport(r *http.Request, key, digest string, pkg portablePackage) (portableResult, int, error) {
	out := portableResult{}
	reusable, assetCount, assetBytes := s.portableReusable(pkg)
	sm := portablePackageSummary(pkg.Manifest)
	sm.SHA256 = digest
	sm.ImportAssetCount = assetCount
	sm.ImportAssetBytes = assetBytes
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !studioAccountActive(r) {
		return out, 403, errStudioAccountRevoked
	}
	fid, old, e := portableReceipt(s.db, key)
	if e == nil {
		if old != digest {
			return out, 409, errors.New("该导入请求编号已用于不同的项目包，请用新的请求编号")
		}
		rec, e := s.portableRecovery(r.Context(), key)
		if e != nil {
			return out, 500, errors.New("已提交的导入回执读取失败，请勿重复创建")
		}
		rec.FactoryID = fid
		return rec, 200, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return out, 500, errors.New("导入回执读取失败")
	}
	tx, e := s.db.BeginTx(r.Context(), nil)
	if e != nil {
		return out, 500, errors.New("无法开始导入事务")
	}
	defer tx.Rollback()
	if e = portableCapacity(tx, assetCount, assetBytes); e != nil {
		return out, 409, e
	}
	newID := func(table, prefix string) (string, error) {
		// Only these hard-coded internal SQL table identifiers are passed.
		if table != "studio_factories" && table != "studio_assets" {
			return "", errors.New("invalid id table")
		}
		for i := 0; i < 5; i++ {
			x, e := studioID()
			if e != nil {
				return "", e
			}
			x = prefix + x
			var n int
			if e = tx.QueryRow("SELECT count(*) FROM "+table+" WHERE id=?", x).Scan(&n); e != nil {
				return "", e
			}
			if n == 0 {
				return x, nil
			}
		}
		return "", errors.New("生成唯一编号失败")
	}
	prefix := "import-"
	if pkg.Manifest.Sample {
		prefix = "sample-"
	}
	fid, e = newID("studio_factories", prefix)
	if e != nil {
		return out, 500, errors.New("创建目标工厂编号失败")
	}
	assetIDs := map[string]string{}
	kinds := map[string]string{}
	pending := map[string]bool{}
	for _, a := range pkg.Manifest.Assets {
		id := reusable[a.Ref]
		if id == "" {
			for tries := 0; tries < 5; tries++ {
				id, e = newID("studio_assets", "")
				if e != nil || !pending[id] {
					break
				}
				id = ""
			}
			if e != nil || id == "" {
				return out, 500, errors.New("创建新资源编号失败")
			}
			pending[id] = true
		}
		assetIDs[a.Ref] = id
		kinds[id] = a.Kind
	}
	objectIDs := map[string]string{}
	used := map[string]bool{}
	var makeIDs func(portableTile) error
	makeIDs = func(t portableTile) error {
		for tries := 0; tries < 5; tries++ {
			x, e := studioID()
			if e != nil {
				return e
			}
			if !used[x] {
				used[x] = true
				objectIDs[t.Key] = x
				break
			}
		}
		if objectIDs[t.Key] == "" {
			return errors.New("生成对象编号失败")
		}
		for _, d := range t.Devices {
			if e := makeIDs(d); e != nil {
				return e
			}
		}
		return nil
	}
	for _, t := range pkg.Manifest.Factory.Workshops {
		if e = makeIDs(t); e != nil {
			return out, 500, e
		}
	}
	f, v, e := portableProject(pkg.Manifest, fid, objectIDs, assetIDs)
	if e != nil {
		return out, 422, e
	}
	// Resolver is strictly the validated imported asset map, not a nested DB query.
	if e = validateStudioAssets(&f, func(id string) string { return kinds[id] }); e != nil {
		return out, 422, e
	}
	if v != nil {
		if e = visitValidate(*v, f, false); e != nil {
			return out, 422, e
		}
	}
	data, e := json.Marshal(f)
	if e != nil {
		return out, 500, errors.New("目标草稿生成失败")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, a := range pkg.Manifest.Assets {
		if reusable[a.Ref] != "" {
			continue
		}
		// Never copy source asset filenames, which can reveal private identifiers.
		name := "导入模型 " + a.Ref + ".glb"
		if a.Kind == "texture" {
			name = "导入图片 " + a.Ref + filepath.Ext(a.Entry)
		}
		if _, e = tx.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", assetIDs[a.Ref], name, a.Kind, a.MIME, pkg.Data[a.Ref], a.Size, now); e != nil {
			return out, 500, errors.New("导入资源失败，全部回滚")
		}
	}
	if _, e = tx.Exec("INSERT INTO studio_factories VALUES(?,?,?,?,?)", f.ID, f.Name, f.Revision, string(data), now); e != nil {
		return out, 500, errors.New("目标工厂写入失败，全部回滚")
	}
	if v != nil {
		raw, e := json.Marshal(v)
		if e != nil {
			return out, 500, errors.New("导览草稿生成失败，全部回滚")
		}
		if _, e = tx.Exec("INSERT INTO studio_visits VALUES(?,?,?,'',0,0,0,0)", f.ID, v.Revision, string(raw)); e != nil {
			return out, 500, errors.New("导览草稿写入失败，全部回滚")
		}
	}
	if e = studioRecordCreation(tx, r, f, nil); e != nil {
		return out, 500, errors.New("归属记录失败，全部回滚")
	}
	if e = studioAudit(tx, r, "portable-import", f.ID, 1, 0); e != nil {
		return out, 500, errors.New("导入审计失败，全部回滚")
	}
	if _, e = tx.Exec("INSERT INTO studio_portable_imports(request_id,digest,factory_id) VALUES(?,?,?)", key, digest, f.ID); e != nil {
		return out, 500, errors.New("导入回执写入失败，全部回滚")
	}
	if e = tx.Commit(); e != nil {
		return out, 500, errors.New("导入事务未提交")
	}
	sm.Revision = 1
	if v != nil {
		sm.VisitRevision = 1
	}
	return portableResult{FactoryID: f.ID, Existing: false, Summary: sm}, 201, nil
}
func portableReadBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if r.ContentLength > portableMaxArchive {
		return nil, errors.New("项目包超过 128 MiB")
	}
	r.Body = http.MaxBytesReader(w, r.Body, portableMaxArchive)
	b, e := io.ReadAll(r.Body)
	if e != nil {
		return nil, errors.New("项目包超过 128 MiB 或上传中断")
	}
	return b, nil
}
func (s *Server) studioPortableRoute(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "no-store")
	if e := studioWriteAccess(r); e != nil {
		deny(w, e)
		return
	}
	parts := strings.Split(p, "/")
	if len(parts) == 3 && parts[1] == "request" {
		if r.Method != http.MethodGet {
			errJSON(w, 405, "导入回执只读")
			return
		}
		if !portableRequestPattern.MatchString(parts[2]) {
			errJSON(w, 404, "导入回执不存在")
			return
		}
		result, e := s.portableRecovery(r.Context(), parts[2])
		if errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 404, "导入回执不存在")
			return
		}
		if e != nil {
			errJSON(w, 500, "导入回执读取失败")
			return
		}
		writeJSON(w, 200, result)
		return
	}
	select {
	case portableSlots <- struct{}{}:
		defer func() { <-portableSlots }()
	default:
		errJSON(w, 429, "便携项目操作繁忙，请稍后重试")
		return
	}
	if len(parts) == 3 && (parts[2] == "preview" || parts[2] == "export") {
		if r.Method != http.MethodGet {
			errJSON(w, 405, "草稿导出需要 GET")
			return
		}
		if !studioIDPattern.MatchString(parts[1]) {
			errJSON(w, 404, "工厂不存在")
			return
		}
		if parts[2] == "export" {
			rev, e1 := strconv.Atoi(r.URL.Query().Get("revision"))
			vrev, e2 := strconv.Atoi(r.URL.Query().Get("visitRevision"))
			if e1 != nil || e2 != nil || rev < 1 || vrev < 0 {
				errJSON(w, 400, "请先预览草稿并确认导出修订")
				return
			}
			// Reject stale expected revision even if newer draft has invalid assets.
			var current, visit int
			e := s.db.QueryRow("SELECT f.revision,coalesce(v.draft_revision,0) FROM studio_factories f LEFT JOIN studio_visits v ON v.factory_id=f.id WHERE f.id=?", parts[1]).Scan(&current, &visit)
			if errors.Is(e, sql.ErrNoRows) {
				errJSON(w, 404, "工厂不存在")
				return
			}
			if e != nil {
				errJSON(w, 500, "草稿修订读取失败")
				return
			}
			if rev != current || vrev != visit {
				errJSON(w, 409, "草稿或导览候选已改变，请重新预览导出")
				return
			}
		}
		pkg, sm, e := s.portableCollect(r.Context(), parts[1])
		if errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 404, "工厂不存在")
			return
		}
		if e != nil {
			errJSON(w, 422, e.Error())
			return
		}
		if parts[2] == "preview" {
			writeJSON(w, 200, sm)
			return
		}
		rev, _ := strconv.Atoi(r.URL.Query().Get("revision"))
		vr, _ := strconv.Atoi(r.URL.Query().Get("visitRevision"))
		if rev != sm.Revision || vr != sm.VisitRevision {
			errJSON(w, 409, "草稿或导览候选已改变，请重新预览导出")
			return
		}
		raw, e := portableEncode(pkg)
		if e != nil {
			errJSON(w, 422, e.Error())
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment; filename=studio-project.zip")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Studio-Package-SHA256", portableSHA(raw))
		w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		// Bound a slow or abandoned download holding the single package slot.
		rc := http.NewResponseController(w)
		if rc.SetWriteDeadline(time.Now().Add(90*time.Second)) == nil {
			defer rc.SetWriteDeadline(time.Time{})
		}
		w.WriteHeader(200)
		_, _ = w.Write(raw)
		return
	}
	if p != "portable/preflight" && p != "portable/import" {
		errJSON(w, 404, "便携项目接口不存在")
		return
	}
	if r.Method != http.MethodPost {
		errJSON(w, 405, "请上传项目 ZIP")
		return
	}
	key, confirmed := "", ""
	if p == "portable/import" {
		key = r.Header.Get("X-Studio-Import-Request-ID")
		confirmed = r.Header.Get("X-Studio-Package-SHA256")
		if !portableRequestPattern.MatchString(key) || !portableDigestPattern.MatchString(confirmed) {
			errJSON(w, 400, "请先预检并确认项目包摘要、导入请求编号")
			return
		}
	}
	raw, e := portableReadBody(w, r)
	if e != nil {
		errJSON(w, 413, e.Error())
		return
	}
	digest := portableSHA(raw)
	if confirmed != "" && confirmed != digest {
		errJSON(w, 409, "项目包与确认摘要不一致，请重新预检")
		return
	}
	if key != "" {
		_, old, e := portableReceipt(s.db, key)
		if e == nil {
			if old != digest {
				errJSON(w, 409, "该导入请求编号已用于不同的项目包，请使用新编号")
				return
			}
			result, e := s.portableRecovery(r.Context(), key)
			if e != nil {
				errJSON(w, 500, "导入已提交，回执读取异常，请勿重试创建")
				return
			}
			writeJSON(w, 200, result)
			return
		}
		if !errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 500, "导入回执查询失败")
			return
		}
	}
	pkg, e := portableDecode(raw)
	if e != nil {
		errJSON(w, 422, e.Error())
		return
	}
	if p == "portable/preflight" {
		sm := portablePackageSummary(pkg.Manifest)
		sm.SHA256 = digest
		_, count, size := s.portableReusable(pkg)
		sm.ImportAssetCount = count
		sm.ImportAssetBytes = size
		if e = portableCapacity(s.db, count, size); e != nil {
			errJSON(w, 409, e.Error())
			return
		}
		writeJSON(w, 200, sm)
		return
	}
	result, status, e := s.portableImport(r, key, digest, pkg)
	if e != nil {
		errJSON(w, status, e.Error())
		return
	}
	writeJSON(w, status, result)
}
