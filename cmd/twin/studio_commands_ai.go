package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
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
	result, problem = s.sceneProposal(id, req)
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
