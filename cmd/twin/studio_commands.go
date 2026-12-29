package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

const studioSceneProtocolVersion = 1
const studioSceneMaxCommands = 100
const studioSceneMaxBytes = 2 << 20

type studioSceneRequest struct {
	ProtocolVersion *int              `json:"protocolVersion,omitempty"`
	Revision        int               `json:"revision"`
	Commands        []json.RawMessage `json:"commands"`
	PreviewHash     string            `json:"previewHash,omitempty"`
}

type studioSceneResult struct {
	ProtocolVersion int           `json:"protocolVersion"`
	Revision        int           `json:"revision"`
	PreviewHash     string        `json:"previewHash"`
	Factory         StudioFactory `json:"factory"`
	Changes         []string      `json:"changes"`
	CommandCount    int           `json:"commandCount"`
}

type studioDraftError struct {
	status  int
	message string
}

func (e *studioDraftError) Error() string { return e.message }
func draftError(status int, message string) *studioDraftError {
	return &studioDraftError{status, message}
}

// Caller holds writeMu. Both document PUT and command commit use this validator,
// revision CAS, bounded JSON serialization and single transaction/audit path.
func (s *Server) saveStudioDraftLocked(r *http.Request, f *StudioFactory, action string) *studioDraftError {
	return s.saveStudioDraftWithHookLocked(r, f, action, nil)
}

// The optional AI audit receipt hook executes in the same transaction; it
// receives the exact serialized committed document, never a second write.
func (s *Server) saveStudioDraftWithHookLocked(r *http.Request, f *StudioFactory, action string, hook func(*sql.Tx, StudioFactory, []byte) *studioDraftError) *studioDraftError {
	if !studioAccountActive(r) {
		return draftError(403, errStudioAccountRevoked.Error())
	}
	if f.Revision < 1 || f.Revision == math.MaxInt || !studioIDPattern.MatchString(f.ID) {
		return draftError(400, "工厂 ID/版本无效")
	}
	if e := s.validateStudio(f); e != nil {
		return draftError(400, e.Error())
	}
	old := f.Revision
	next := *f
	next.Revision++
	data, e := json.Marshal(next)
	if e != nil || len(data) > studioFactoryMaxBytes {
		return draftError(400, "工厂文档超出 32 MiB 或格式无效")
	}
	tx, e := s.db.Begin()
	if e != nil {
		return draftError(500, "无法开始事务")
	}
	defer tx.Rollback()
	var previousRaw string
	var prior StudioFactory
	if e = tx.QueryRow("SELECT document FROM studio_factories WHERE id=? AND revision=?", next.ID, old).Scan(&previousRaw); errors.Is(e, sql.ErrNoRows) {
		return draftError(409, "该工厂已在另一页面更新，请刷新再编辑")
	} else if e != nil || json.Unmarshal([]byte(previousRaw), &prior) != nil {
		return draftError(500, "原草稿读取失败")
	}
	if e = studioRecordCreation(tx, r, next, &prior); e != nil {
		return draftError(500, "创建归属记录失败，保存未提交")
	}
	res, e := tx.Exec("UPDATE studio_factories SET name=?,revision=?,document=?,updated_at=? WHERE id=? AND revision=?", next.Name, next.Revision, string(data), time.Now().UTC().Format(time.RFC3339), next.ID, old)
	if e != nil {
		return draftError(500, "保存失败")
	}
	n, e := res.RowsAffected()
	if e != nil {
		return draftError(500, "保存失败")
	}
	if n != 1 {
		return draftError(409, "该工厂已在另一页面更新，请刷新再编辑")
	}
	if e = studioAudit(tx, r, action, next.ID, next.Revision, 0); e != nil {
		return draftError(500, "审计失败，保存未提交")
	}
	if hook != nil {
		if problem := hook(tx, next, data); problem != nil {
			return problem
		}
	}
	if e = tx.Commit(); e != nil {
		return draftError(500, "保存未提交")
	}
	*f = next
	return nil
}

// Reject duplicate JSON keys (including differently-cased variants), excessive
// nesting and malformed/trailing data before any typed decoding.
func sceneJSONUnique(raw []byte) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var walk func(int) error
	tokens := 0
	walk = func(depth int) error {
		tokens++
		if depth > 32 || tokens > 200000 {
			return errors.New("JSON 结构过深或过大")
		}
		v, e := d.Token()
		if e != nil {
			return e
		}
		switch v {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return e
				}
				key, ok := k.(string)
				if !ok {
					return errors.New("JSON 对象键无效")
				}
				key = strings.ToLower(key)
				if seen[key] {
					return errors.New("JSON 不允许重复字段")
				}
				seen[key] = true
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
			end, e := d.Token()
			if e != nil || end != json.Delim('}') {
				return errors.New("JSON 对象未闭合")
			}
		case json.Delim('['):
			for d.More() {
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
			end, e := d.Token()
			if e != nil || end != json.Delim(']') {
				return errors.New("JSON 数组未闭合")
			}
		}
		return nil
	}
	if e := walk(0); e != nil {
		return e
	}
	if _, e := d.Token(); e != io.EOF {
		return errors.New("请求必须是单个 JSON 对象")
	}
	return nil
}

func sceneDecode(raw []byte, dst any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(dst); e != nil {
		return e
	}
	var tail any
	if e := d.Decode(&tail); e != io.EOF {
		return errors.New("请求必须是单个 JSON 对象")
	}
	return nil
}

func sceneFields(raw []byte, allowed ...string) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if e := json.Unmarshal(raw, &obj); e != nil || obj == nil {
		return nil, errors.New("命令必须是 JSON 对象")
	}
	valid := map[string]bool{}
	for _, k := range allowed {
		valid[k] = true
	}
	for k, v := range obj {
		if !valid[k] {
			return nil, fmt.Errorf("不支持的字段：%s", k)
		}
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return nil, fmt.Errorf("字段 %s 不允许 null", k)
		}
	}
	return obj, nil
}

func sceneFind(f *StudioFactory, id string) *StudioTile {
	for i := range f.Workshops {
		t := &f.Workshops[i]
		if t.ID == id {
			return t
		}
		for j := range t.Devices {
			if t.Devices[j].ID == id {
				return &t.Devices[j]
			}
		}
	}
	return nil
}

// Protocol 1 has no floor scope or floor-aware command addressing. The
// regular manual draft path is the only path that edits explicit floor devices.
func sceneFloorDevice(f *StudioFactory, id string) bool {
	for _, ws := range f.Workshops {
		if len(ws.Floors) == 0 {
			continue
		}
		for _, d := range ws.Devices {
			if d.ID == id {
				return true
			}
		}
	}
	return false
}
func sceneRemove(f *StudioFactory, id string) error {
	if sceneFloorDevice(f, id) {
		return errors.New("多楼层设备请切换到指定楼层后手工编辑；批调暂不支持楼层范围")
	}

	for i := range f.Workshops {
		t := &f.Workshops[i]
		if t.ID == id {
			if len(t.Devices) > 0 {
				return errors.New("不能删除仍有设备的车间")
			}
			kept := f.Connections[:0]
			for _, edge := range f.Connections {
				if edge.From != id && edge.To != id {
					kept = append(kept, edge)
				}
			}
			f.Connections = kept
			f.Workshops = append(f.Workshops[:i], f.Workshops[i+1:]...)
			return nil
		}
		for j := range t.Devices {
			if t.Devices[j].ID == id {
				// A deleted device cannot remain a connector endpoint. Preserve all
				// unrelated links and make this explicit in the command preview.
				kept := t.Connections[:0]
				for _, edge := range t.Connections {
					if edge.From != id && edge.To != id {
						kept = append(kept, edge)
					}
				}
				t.Connections = kept
				t.Devices = append(t.Devices[:j], t.Devices[j+1:]...)
				return nil
			}
		}
	}
	return errors.New("对象 ID 不存在")
}
func sceneTarget(f *StudioFactory, id string) (*StudioTile, error) {
	if !studioIDPattern.MatchString(id) {
		return nil, errors.New("对象 ID 无效")
	}
	if sceneFloorDevice(f, id) {
		return nil, errors.New("多楼层设备请切换到指定楼层后手工编辑；批调暂不支持楼层范围")
	}
	t := sceneFind(f, id)
	if t == nil {
		return nil, errors.New("对象 ID 不存在")
	}
	return t, nil
}

type sceneTransform struct {
	Op         string   `json:"op"`
	ID         string   `json:"id"`
	X          *int     `json:"x"`
	Z          *int     `json:"z"`
	W          *int     `json:"w"`
	D          *int     `json:"d"`
	Rotation   *int     `json:"rotation"`
	ModelScale *float64 `json:"modelScale"`
	ModelY     *float64 `json:"modelY"`
}
type sceneAppearance struct {
	Op             string   `json:"op"`
	ID             string   `json:"id"`
	Name           *string  `json:"name"`
	Color          *string  `json:"color"`
	Model          *string  `json:"model"`
	Texture        *string  `json:"texture"`
	CustomMaterial *bool    `json:"customMaterial"`
	Roughness      *float64 `json:"roughness"`
	Metalness      *float64 `json:"metalness"`
}
type sceneGround struct {
	Op            string   `json:"op"`
	Name          *string  `json:"name"`
	Description   *string  `json:"description"`
	CellSize      *float64 `json:"cellSize"`
	GroundColor   *string  `json:"groundColor"`
	GroundTexture *string  `json:"groundTexture"`
}

func sceneSet[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

func applySceneCommand(f *StudioFactory, raw []byte) (string, error) {
	var fields map[string]json.RawMessage
	if e := json.Unmarshal(raw, &fields); e != nil || fields == nil {
		return "", errors.New("命令必须是 JSON 对象")
	}
	var op string
	if e := json.Unmarshal(fields["op"], &op); e != nil {
		return "", errors.New("缺少命令 op")
	}
	switch op {
	case "setTransform":
		obj, e := sceneFields(raw, "op", "id", "x", "z", "w", "d", "rotation", "modelScale", "modelY")
		if e != nil {
			return "", e
		}
		if len(obj) <= 2 {
			return "", errors.New("至少指定一个变换属性")
		}
		var c sceneTransform
		if e = sceneDecode(raw, &c); e != nil {
			return "", e
		}
		t, e := sceneTarget(f, c.ID)
		if e != nil {
			return "", e
		}
		sceneSet(&t.X, c.X)
		sceneSet(&t.Z, c.Z)
		sceneSet(&t.W, c.W)
		sceneSet(&t.D, c.D)
		sceneSet(&t.Rotation, c.Rotation)
		sceneSet(&t.ModelScale, c.ModelScale)
		sceneSet(&t.ModelY, c.ModelY)
		return "变换对象 " + c.ID, nil
	case "setAppearance":
		obj, e := sceneFields(raw, "op", "id", "name", "color", "model", "texture", "customMaterial", "roughness", "metalness")
		if e != nil {
			return "", e
		}
		if len(obj) <= 2 {
			return "", errors.New("至少指定一个外观属性")
		}
		var c sceneAppearance
		if e = sceneDecode(raw, &c); e != nil {
			return "", e
		}
		t, e := sceneTarget(f, c.ID)
		if e != nil {
			return "", e
		}
		sceneSet(&t.Name, c.Name)
		sceneSet(&t.Color, c.Color)
		sceneSet(&t.Model, c.Model)
		sceneSet(&t.Texture, c.Texture)
		sceneSet(&t.CustomMaterial, c.CustomMaterial)
		sceneSet(&t.Roughness, c.Roughness)
		sceneSet(&t.Metalness, c.Metalness)
		return "调整外观 " + c.ID, nil
	case "addObject":
		if _, e := sceneFields(raw, "op", "parentID", "tile"); e != nil {
			return "", e
		}
		var c struct {
			Op       string     `json:"op"`
			ParentID string     `json:"parentID"`
			Tile     StudioTile `json:"tile"`
		}
		if e := sceneDecode(raw, &c); e != nil {
			return "", e
		}
		if !studioIDPattern.MatchString(c.Tile.ID) || sceneFind(f, c.Tile.ID) != nil {
			return "", errors.New("新增对象 ID 无效或已存在")
		}
		if c.Tile.Elevation != 0 || c.Tile.OccupancyHeight != 0 || c.Tile.RoadClearance != 0 || len(c.Tile.Floors) > 0 || c.Tile.FloorID != "" {
			return "", errors.New("标高与楼层请通过手工场景编辑配置；批调协议暂不支持")
		}
		if len(c.Tile.Devices) > 0 {
			return "", errors.New("新增对象不得包含嵌套设备")
		}
		if c.ParentID == "" {
			f.Workshops = append(f.Workshops, c.Tile)
		} else {
			var parent *StudioTile
			for i := range f.Workshops {
				if f.Workshops[i].ID == c.ParentID {
					parent = &f.Workshops[i]
					break
				}
			}
			if parent == nil || parent.Kind == "equipment" {
				return "", errors.New("父对象必须是已存在的顶层车间")
			}
			if len(parent.Floors) > 0 {
				return "", errors.New("请选择指定楼层后手工添加设备；批调暂不支持楼层范围")
			}
			parent.Devices = append(parent.Devices, c.Tile)
		}
		return "新增对象 " + c.Tile.ID, nil
	case "removeObject":
		if _, e := sceneFields(raw, "op", "id"); e != nil {
			return "", e
		}
		var c struct {
			Op string `json:"op"`
			ID string `json:"id"`
		}
		if e := sceneDecode(raw, &c); e != nil {
			return "", e
		}
		if !studioIDPattern.MatchString(c.ID) {
			return "", errors.New("对象 ID 无效")
		}
		var removedEdges int
		for _, edge := range f.Connections {
			if edge.From == c.ID || edge.To == c.ID {
				removedEdges++
			}
		}
		for _, ws := range f.Workshops {
			for _, edge := range ws.Connections {
				if edge.From == c.ID || edge.To == c.ID {
					removedEdges++
				}
			}
		}
		if e := sceneRemove(f, c.ID); e != nil {
			return "", e
		}
		change := "删除对象 " + c.ID
		if removedEdges > 0 {
			change += fmt.Sprintf("（同时解除 %d 条关联连线）", removedEdges)
		}
		return change, nil
	case "setGround":
		obj, e := sceneFields(raw, "op", "name", "description", "cellSize", "groundColor", "groundTexture")
		if e != nil {
			return "", e
		}
		if len(obj) <= 1 {
			return "", errors.New("至少指定一个工厂或地面属性")
		}
		var c sceneGround
		if e = sceneDecode(raw, &c); e != nil {
			return "", e
		}
		sceneSet(&f.Name, c.Name)
		sceneSet(&f.Description, c.Description)
		sceneSet(&f.CellSize, c.CellSize)
		sceneSet(&f.GroundColor, c.GroundColor)
		sceneSet(&f.GroundTexture, c.GroundTexture)
		return "调整工厂/地面", nil
	default:
		return "", errors.New("不支持的场景命令")
	}
}

func (s *Server) sceneProposal(id string, req studioSceneRequest) (studioSceneResult, *studioDraftError) {
	var result studioSceneResult
	var raw string
	var revision int
	e := s.db.QueryRow("SELECT revision,document FROM studio_factories WHERE id=?", id).Scan(&revision, &raw)
	if errors.Is(e, sql.ErrNoRows) {
		return result, draftError(404, "工厂不存在")
	}
	if e != nil {
		return result, draftError(500, "读取工厂失败")
	}
	if req.Revision != revision {
		return result, draftError(409, "该工厂已更新，请刷新并重新预览")
	}
	var f StudioFactory
	if len(raw) > studioFactoryMaxBytes || json.Unmarshal([]byte(raw), &f) != nil || f.ID != id || f.Revision != revision {
		return result, draftError(500, "工厂数据损坏或版本不一致")
	}
	changes := make([]string, 0, len(req.Commands))
	for i, c := range req.Commands {
		change, e := applySceneCommand(&f, c)
		if e != nil {
			return result, draftError(400, fmt.Sprintf("第 %d 条命令：%s", i+1, e))
		}
		changes = append(changes, change)
	}
	if e = s.validateStudio(&f); e != nil {
		return result, draftError(400, e.Error())
	}
	doc, e := json.Marshal(f)
	if e != nil || len(doc) > studioFactoryMaxBytes {
		return result, draftError(400, "工厂文档超出 32 MiB 或格式无效")
	}
	// Canonical object keys plus ordered operations bind the preview to both
	// resulting document and the exact command sequence/revision.
	commands := make([]any, 0, len(req.Commands))
	for _, c := range req.Commands {
		d := json.NewDecoder(bytes.NewReader(c))
		d.UseNumber()
		var v any
		if e = d.Decode(&v); e != nil {
			return result, draftError(400, "命令格式错误")
		}
		commands = append(commands, v)
	}
	digestDoc, e := json.Marshal(struct {
		ProtocolVersion int           `json:"protocolVersion"`
		Factory         StudioFactory `json:"factory"`
		Commands        []any         `json:"commands"`
	}{studioSceneProtocolVersion, f, commands})
	if e != nil {
		return result, draftError(400, "命令格式错误")
	}
	hash := sha256.Sum256(digestDoc)
	result = studioSceneResult{ProtocolVersion: studioSceneProtocolVersion, Revision: revision, PreviewHash: hex.EncodeToString(hash[:]), Factory: f, Changes: changes, CommandCount: len(req.Commands)}
	return result, nil
}

func (s *Server) studioSceneRoute(w http.ResponseWriter, r *http.Request, p string) {
	if e := studioWriteAccess(r); e != nil {
		deny(w, e)
		return
	}
	if r.Method != http.MethodPost {
		errJSON(w, 405, "场景命令仅接受 POST")
		return
	}
	parts := strings.Split(strings.TrimPrefix(p, "scene/"), "/")
	if len(parts) != 2 || !studioIDPattern.MatchString(parts[0]) || (parts[1] != "preview" && parts[1] != "commit") {
		errJSON(w, 404, "场景命令路由不存在")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, studioSceneMaxBytes)
	raw, e := io.ReadAll(r.Body)
	if e != nil || sceneJSONUnique(raw) != nil {
		errJSON(w, 400, "场景命令 JSON 无效、重复字段或超过限制")
		return
	}
	if _, e = sceneFields(raw, "protocolVersion", "revision", "commands", "previewHash"); e != nil {
		errJSON(w, 400, e.Error())
		return
	}
	var req studioSceneRequest
	if e = sceneDecode(raw, &req); e != nil || req.Revision < 1 || req.Revision == math.MaxInt || len(req.Commands) < 1 || len(req.Commands) > studioSceneMaxCommands {
		errJSON(w, 400, "revision/commands 无效，每批 1–100 条命令")
		return
	}
	if req.ProtocolVersion != nil && *req.ProtocolVersion != studioSceneProtocolVersion {
		errJSON(w, 400, "不支持的场景命令协议版本，请使用 v1")
		return
	}
	if !studioAccountRecheck(w, r) {
		return
	}
	if parts[1] == "preview" {
		if req.PreviewHash != "" {
			errJSON(w, 400, "预览请求不得携带 previewHash")
			return
		}
		result, e := s.sceneProposal(parts[0], req)
		if e != nil {
			errJSON(w, e.status, e.message)
			return
		}
		writeJSON(w, 200, result)
		return
	}
	if len(req.PreviewHash) != 64 {
		errJSON(w, 400, "提交需提供有效 previewHash")
		return
	}
	if _, e := hex.DecodeString(req.PreviewHash); e != nil {
		errJSON(w, 400, "previewHash 格式无效")
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !studioAccountRecheck(w, r) {
		return
	}
	result, problem := s.sceneProposal(parts[0], req)
	if problem != nil {
		errJSON(w, problem.status, problem.message)
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.PreviewHash), []byte(result.PreviewHash)) != 1 {
		errJSON(w, 409, "预览已变化，请重新预览并确认")
		return
	}
	if e := s.saveStudioDraftLocked(r, &result.Factory, "scene-commit"); e != nil {
		errJSON(w, e.status, e.message)
		return
	}
	result.Revision = result.Factory.Revision
	writeJSON(w, 200, result)
}
