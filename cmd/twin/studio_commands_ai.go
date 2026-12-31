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
	"math"
	"net/http"
	"strings"
	"time"
)

// studioAIUndoReceipt is a bounded, server-only one-shot compensation receipt.
// The owning AI plan cache governs its lifetime and must not expose its content
// to the browser or reconstruct it from client input. The caller holds writeMu
// for both commit and undo; the normal document save is still the single CAS +
// validation + transactional audit implementation.
type studioAIUndoReceipt struct {
	planID          string
	AppliedRevision int `json:"-"`
	before          StudioFactory
	afterHash       [sha256.Size]byte
	used            bool
}

func (s *Server) readStudioAIDraft(id string) (StudioFactory, string, *studioDraftError) {
	var f StudioFactory
	var raw string
	var rev int
	err := s.db.QueryRow("SELECT revision,document FROM studio_factories WHERE id=?", id).Scan(&rev, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return f, "", draftError(404, "工厂不存在")
	}
	if err != nil {
		return f, "", draftError(500, "读取工厂失败")
	}
	if len(raw) > studioSceneMaxBytes {
		return f, "", draftError(413, "该工厂文档超过 AI 场景编辑的 2 MiB 上限，请使用手动组态")
	}
	if json.Unmarshal([]byte(raw), &f) != nil || f.ID != id || f.Revision != rev || rev < 1 {
		return f, "", draftError(500, "工厂数据损坏或版本不一致")
	}
	return f, raw, nil
}

// commitStudioAIPlanLocked accepts only a server-held, normalized plan and its
// confirmed preview hash. The AI handler applies its own scope/command policy
// before creating/storing this plan, then calls this helper under writeMu.
func (s *Server) commitStudioAIPlanLocked(r *http.Request, id, planID string, req studioSceneRequest) (studioSceneResult, *studioAIUndoReceipt, *studioDraftError) {
	var result studioSceneResult
	if !studioIDPattern.MatchString(id) || !sceneAIHex(planID, 16) || req.Revision < 1 || req.Revision >= math.MaxInt-1 || len(req.Commands) < 1 || len(req.Commands) > studioSceneMaxCommands {
		return result, nil, draftError(400, "AI 场景计划格式无效")
	}
	if req.ProtocolVersion != nil && *req.ProtocolVersion != studioSceneProtocolVersion {
		return result, nil, draftError(400, "不支持的场景命令协议版本")
	}
	if len(req.PreviewHash) != 64 {
		return result, nil, draftError(400, "提交需确认有效预览")
	}
	if _, err := hex.DecodeString(req.PreviewHash); err != nil {
		return result, nil, draftError(400, "预览校验值无效")
	}
	size := 0
	for _, c := range req.Commands {
		size += len(c)
		if size > studioSceneMaxBytes || sceneJSONUnique(c) != nil {
			return result, nil, draftError(400, "AI 场景计划 JSON 无效或超出限制")
		}
	}
	before, _, problem := s.readStudioAIDraft(id)
	if problem != nil {
		return result, nil, problem
	}
	if before.Revision != req.Revision {
		return result, nil, draftError(409, "工厂草稿已更新，请重新生成并预览")
	}
	result, problem = s.sceneAIProposal(id, req)
	if problem != nil {
		return studioSceneResult{}, nil, problem
	}
	if subtle.ConstantTimeCompare([]byte(req.PreviewHash), []byte(result.PreviewHash)) != 1 {
		return studioSceneResult{}, nil, draftError(409, "预览已变化，请重新预览并确认")
	}
	beforeDoc, err := json.Marshal(before)
	if err != nil {
		return studioSceneResult{}, nil, draftError(500, "草稿无法保存撤销凭据")
	}
	candidateDoc, err := json.Marshal(result.Factory)
	if err != nil {
		return studioSceneResult{}, nil, draftError(400, "候选草稿格式无效")
	}
	if bytes.Equal(beforeDoc, candidateDoc) {
		return studioSceneResult{}, nil, draftError(400, "计划未改变草稿，不需要提交")
	}
	// Calculate the digest before committing. saveStudioDraftLocked serializes
	// the identical document with the next revision. No fallible work remains
	// after the transaction succeeds, so a success cannot be misreported.
	next := result.Factory
	next.Revision++
	nextDoc, err := json.Marshal(next)
	if err != nil || len(nextDoc) > studioSceneMaxBytes {
		return studioSceneResult{}, nil, draftError(400, "候选草稿超过限制")
	}
	receipt := &studioAIUndoReceipt{planID: planID, AppliedRevision: next.Revision, before: before, afterHash: sha256.Sum256(nextDoc)}
	if problem = s.saveStudioDraftWithHookLocked(r, &result.Factory, "scene-ai-apply", func(tx *sql.Tx, f StudioFactory, data []byte) *studioDraftError {
		return sceneAIPersistApply(tx, planID, f, data, req.PreviewHash, time.Now().UTC())
	}); problem != nil {
		return studioSceneResult{}, nil, problem
	}
	result.Revision = result.Factory.Revision
	return result, receipt, nil
}

// undoStudioAIPlanLocked restores the previous DRAFT as a new revision only.
// It cannot roll back publication, visitor approvals or a subsequent manual
// or AI edit. It consumes the receipt only after successful transaction/audit.
func (s *Server) undoStudioAIPlanLocked(r *http.Request, id string, receipt *studioAIUndoReceipt) (StudioFactory, *studioDraftError) {
	var none StudioFactory
	if receipt == nil || receipt.used || !sceneAIHex(receipt.planID, 16) || receipt.before.ID != id || !studioIDPattern.MatchString(id) || receipt.before.Revision < 1 || receipt.AppliedRevision != receipt.before.Revision+1 {
		return none, draftError(409, "撤销记录已失效、已使用或不可用")
	}
	current, raw, problem := s.readStudioAIDraft(id)
	if problem != nil {
		return none, problem
	}
	digest := sha256.Sum256([]byte(raw))
	if current.Revision != receipt.AppliedRevision || subtle.ConstantTimeCompare(digest[:], receipt.afterHash[:]) != 1 {
		return none, draftError(409, "草稿已修改，不能撤销此 AI 操作；请保留当前编辑")
	}
	restored := receipt.before
	restored.Revision = current.Revision
	if problem = s.saveStudioDraftWithHookLocked(r, &restored, "scene-ai-undo", func(tx *sql.Tx, f StudioFactory, data []byte) *studioDraftError {
		return sceneAIPersistUndo(tx, receipt, f, data, time.Now().UTC())
	}); problem != nil {
		return none, problem
	}
	receipt.used = true
	// No other code needs the old document after a successful undo.
	receipt.before = StudioFactory{}
	receipt.afterHash = [sha256.Size]byte{}
	return restored, nil
}

// --- Expanded AI canonical commands -------------------------------------
// The wire commands the model may emit (addObjects, duplicateObject,
// duplicateWorkshop, bindPoints, setAlarmLimits, renumberObjects,
// connectObjects) are validated and expanded by sceneAINormalize into the
// canonical commands below plus the original scene ops. Only server-held
// plans reach this applier; the manual scene protocol is unchanged.
// Canonical AI ops:
//
//	aiDuplicateObject {parentID,tile}  tile may carry devices/connections
//	aiBindPoints      {id,points}      simulated preset points, merged by name
//	aiSetAlarm        {id,pointName,alarmLow?,alarmHigh?}
//	aiConnect         {parentID,from,to,kind}
func applySceneAICommand(f *StudioFactory, raw []byte) (string, error) {
	var head struct {
		Op string `json:"op"`
	}
	if json.Unmarshal(raw, &head) != nil || head.Op == "" {
		return "", errors.New("缺少命令 op")
	}
	switch head.Op {
	case "aiDuplicateObject":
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
		ids := map[string]bool{}
		var walk func(t *StudioTile) error
		walk = func(t *StudioTile) error {
			if !studioIDPattern.MatchString(t.ID) || ids[t.ID] || sceneFind(f, t.ID) != nil {
				return errors.New("复制对象 ID 无效或已存在")
			}
			ids[t.ID] = true
			if t.Elevation != 0 || t.OccupancyHeight != 0 || t.RoadClearance != 0 || len(t.Floors) > 0 || t.FloorID != "" {
				return errors.New("标高与楼层请通过手工场景编辑复制")
			}
			for i := range t.Devices {
				if len(t.Devices[i].Devices) > 0 {
					return errors.New("复制对象嵌套层级过深")
				}
				if e := walk(&t.Devices[i]); e != nil {
					return e
				}
			}
			return nil
		}
		if e := walk(&c.Tile); e != nil {
			return "", e
		}
		if c.ParentID == "" {
			f.Workshops = append(f.Workshops, c.Tile)
		} else {
			if c.Tile.Kind != "equipment" || len(c.Tile.Devices) > 0 {
				return "", errors.New("车间内只能复制设备")
			}
			var parent *StudioTile
			for i := range f.Workshops {
				if f.Workshops[i].ID == c.ParentID {
					parent = &f.Workshops[i]
					break
				}
			}
			if parent == nil || parent.Kind == "equipment" || len(parent.Floors) > 0 {
				return "", errors.New("父对象必须是已存在的顶层车间")
			}
			parent.Devices = append(parent.Devices, c.Tile)
		}
		return "复制对象 " + c.Tile.Name, nil
	case "aiBindPoints":
		if _, e := sceneFields(raw, "op", "id", "points"); e != nil {
			return "", e
		}
		var c struct {
			Op     string        `json:"op"`
			ID     string        `json:"id"`
			Points []StudioPoint `json:"points"`
		}
		if e := sceneDecode(raw, &c); e != nil {
			return "", e
		}
		if len(c.Points) < 1 || len(c.Points) > 32 {
			return "", errors.New("绑点位数量无效")
		}
		t, e := sceneTarget(f, c.ID)
		if e != nil {
			return "", e
		}
		have := map[string]bool{}
		for _, p := range t.Points {
			have[p.Name] = true
		}
		added := 0
		for _, p := range c.Points {
			if p.Source != "simulate" || p.Address != "" || p.Topic != "" {
				return "", errors.New("AI 只能绑定模拟点位，真实源请手工接入")
			}
			if e := validateStudioPoint(p); e != nil {
				return "", e
			}
			if !have[p.Name] {
				t.Points = append(t.Points, p)
				have[p.Name] = true
				added++
			}
		}
		if len(t.Points) > studioMaxObjectPoints {
			return "", errors.New("每个对象最多 1000 个数据点")
		}
		return fmt.Sprintf("给 %s 绑点位 %d 个", t.Name, added), nil
	case "aiSetAlarm":
		if _, e := sceneFields(raw, "op", "id", "pointName", "alarmLow", "alarmHigh"); e != nil {
			return "", e
		}
		var c struct {
			Op        string   `json:"op"`
			ID        string   `json:"id"`
			PointName string   `json:"pointName"`
			AlarmLow  *float64 `json:"alarmLow"`
			AlarmHigh *float64 `json:"alarmHigh"`
		}
		if e := sceneDecode(raw, &c); e != nil {
			return "", e
		}
		if c.AlarmLow == nil && c.AlarmHigh == nil {
			return "", errors.New("至少指定一个报警限值")
		}
		for _, v := range []*float64{c.AlarmLow, c.AlarmHigh} {
			if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0) || math.Abs(*v) > 1e6) {
				return "", errors.New("报警限值越界")
			}
		}
		t, e := sceneTarget(f, c.ID)
		if e != nil {
			return "", e
		}
		for i := range t.Points {
			p := &t.Points[i]
			if p.Name != c.PointName {
				continue
			}
			low, high := p.AlarmLow, p.AlarmHigh
			if c.AlarmLow != nil {
				low = *c.AlarmLow
			}
			if c.AlarmHigh != nil {
				high = *c.AlarmHigh
			}
			if low >= high {
				return "", errors.New("报警下限必须低于上限")
			}
			p.AlarmLow, p.AlarmHigh, p.AlarmEnabled = low, high, true
			if p.Source == "simulate" {
				p.Min = math.Min(p.Min, low)
				p.Max = math.Max(p.Max, high)
				if p.Min >= p.Max {
					p.Max = p.Min + 1
				}
				p.Base = math.Min(math.Max(p.Base, p.Min), p.Max)
			}
			return fmt.Sprintf("改 %s %s 报警限值 %g–%g", t.Name, p.Name, low, high), nil
		}
		return "", errors.New("报警点位不存在，请先绑点位")
	case "aiConnect":
		if _, e := sceneFields(raw, "op", "parentID", "from", "to", "kind"); e != nil {
			return "", e
		}
		var c struct {
			Op       string `json:"op"`
			ParentID string `json:"parentID"`
			From     string `json:"from"`
			To       string `json:"to"`
			Kind     string `json:"kind"`
		}
		if e := sceneDecode(raw, &c); e != nil {
			return "", e
		}
		switch c.Kind {
		case "pipe", "conveyor", "agv", "utility":
		default:
			return "", errors.New("连线类型无效")
		}
		if c.From == c.To || !studioIDPattern.MatchString(c.From) || !studioIDPattern.MatchString(c.To) {
			return "", errors.New("连线端点无效")
		}
		owner := f
		var tiles []StudioTile
		if c.ParentID == "" {
			tiles = f.Workshops
		} else {
			for i := range f.Workshops {
				if f.Workshops[i].ID == c.ParentID {
					tiles = f.Workshops[i].Devices
					break
				}
			}
			if tiles == nil {
				return "", errors.New("连线父车间不存在")
			}
		}
		found := map[string]bool{}
		for _, t := range tiles {
			found[t.ID] = true
		}
		if !found[c.From] || !found[c.To] {
			return "", errors.New("连线端点不在同一层级")
		}
		links := &owner.Connections
		if c.ParentID != "" {
			for i := range f.Workshops {
				if f.Workshops[i].ID == c.ParentID {
					links = &f.Workshops[i].Connections
				}
			}
		}
		for _, l := range *links {
			if l.From == c.From && l.To == c.To {
				return "连线已存在", nil
			}
		}
		*links = append(*links, StudioConnection{From: c.From, To: c.To, Kind: c.Kind})
		return "新增连线", nil
	default:
		if strings.HasPrefix(head.Op, "ai") {
			return "", errors.New("不支持的 AI 场景命令")
		}
		return applySceneCommand(f, raw)
	}
}

// sceneAIProposal mirrors sceneProposal (same revision check, full-document
// validation and preview hash) but applies the expanded AI canonical ops.
func (s *Server) sceneAIProposal(id string, req studioSceneRequest) (studioSceneResult, *studioDraftError) {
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
		change, e := applySceneAICommand(&f, c)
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
