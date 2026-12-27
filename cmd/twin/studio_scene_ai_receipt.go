package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"strings"
	"time"
)

const sceneAIReceiptTTL = 7 * 24 * time.Hour
const sceneAIReceiptLimit = 1000

// Persist only opaque IDs, bounded revisions, state, expiry and hashes.
// resultHash hashes the exact applied/compensated draft bytes, not provider
// output. The original undo snapshot exists only in the <=20min memory cache.
type sceneAIDurableReceipt struct {
	planID, factoryID, state, previewHash, resultHash string
	baseRevision, appliedRevision                     int
	expiresAt                                         int64
}

func sceneAIHex(s string, size int) bool {
	if len(s) != size*2 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func sceneAIReadDurable(q studioRowQuery, id, planID string, now time.Time) (sceneAIDurableReceipt, bool, error) {
	var d sceneAIDurableReceipt
	err := q.QueryRow("SELECT plan_id,factory_id,base_revision,applied_revision,state,expires_at,preview_hash,result_hash FROM studio_scene_ai_receipts WHERE plan_id=? AND factory_id=? AND expires_at>?", planID, id, now.Unix()).Scan(&d.planID, &d.factoryID, &d.baseRevision, &d.appliedRevision, &d.state, &d.expiresAt, &d.previewHash, &d.resultHash)
	if errors.Is(err, sql.ErrNoRows) {
		return d, false, nil
	}
	if err != nil {
		return d, false, err
	}
	if !sceneAIHex(d.planID, 16) || !studioIDPattern.MatchString(d.factoryID) || d.baseRevision < 1 || d.baseRevision >= math.MaxInt-1 || d.appliedRevision != d.baseRevision+1 || (d.state != "applied" && d.state != "undone") || !sceneAIHex(d.previewHash, 32) || !sceneAIHex(d.resultHash, 32) {
		return d, false, errors.New("invalid durable AI receipt")
	}
	return d, true, nil
}
func sceneAIPersistApply(tx *sql.Tx, planID string, next StudioFactory, data []byte, previewHash string, now time.Time) *studioDraftError {
	if !sceneAIHex(planID, 16) || !sceneAIHex(previewHash, 32) || next.Revision < 2 {
		return draftError(400, "AI 回执标识或预览无效")
	}
	// Never reuse even an extant expired plan ID; ordinary expired history is
	// cleared only on a successful new action, within the same transaction.
	var exists int
	if err := tx.QueryRow("SELECT count(*) FROM studio_scene_ai_receipts WHERE plan_id=?", planID).Scan(&exists); err != nil {
		return draftError(500, "回执核对失败，保存未提交")
	}
	if exists != 0 {
		return draftError(409, "此候选已有提交回执，请核对草稿，不要重复操作")
	}
	if _, err := tx.Exec("DELETE FROM studio_scene_ai_receipts WHERE expires_at<=?", now.Unix()); err != nil {
		return draftError(500, "回执清理失败，保存未提交")
	}
	digest := sha256.Sum256(data)
	if _, err := tx.Exec("INSERT INTO studio_scene_ai_receipts VALUES(?,?,?,?,?,?,?,?)", planID, next.ID, next.Revision-1, next.Revision, "applied", now.Add(sceneAIReceiptTTL).Unix(), previewHash, hex.EncodeToString(digest[:])); err != nil {
		return draftError(500, "回执保存失败，草稿和审计均未提交")
	}
	// Hard cap, newest first; exclude the new receipt even if many share a timestamp.
	if _, err := tx.Exec("DELETE FROM studio_scene_ai_receipts WHERE plan_id IN (SELECT plan_id FROM studio_scene_ai_receipts WHERE plan_id<>? ORDER BY expires_at DESC, plan_id DESC LIMIT -1 OFFSET ?)", planID, sceneAIReceiptLimit-1); err != nil {
		return draftError(500, "回执限额维护失败，保存未提交")
	}
	return nil
}
func sceneAIPersistUndo(tx *sql.Tx, receipt *studioAIUndoReceipt, next StudioFactory, data []byte, now time.Time) *studioDraftError {
	digest := sha256.Sum256(data)
	res, err := tx.Exec("UPDATE studio_scene_ai_receipts SET state='undone',result_hash=? WHERE plan_id=? AND factory_id=? AND base_revision=? AND applied_revision=? AND state='applied' AND expires_at>? AND result_hash=?", hex.EncodeToString(digest[:]), receipt.planID, next.ID, receipt.AppliedRevision-1, receipt.AppliedRevision, now.Unix(), hex.EncodeToString(receipt.afterHash[:]))
	if err != nil {
		return draftError(500, "撤销回执保存失败，草稿和审计均未提交")
	}
	n, err := res.RowsAffected()
	if err != nil {
		return draftError(500, "撤销回执核对失败，保存未提交")
	}
	if n != 1 {
		return draftError(409, "持久回执已过期、淘汰或状态不符，不能撤销；保留当前草稿")
	}
	return nil
}
