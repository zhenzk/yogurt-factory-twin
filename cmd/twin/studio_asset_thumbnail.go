package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

const studioThumbnailMax = 512 << 10
const studioThumbnailMaxEdge = 512
const studioThumbnailMaxTotal = 64 << 20

// Thumbnails are separate derived picker data, not assets exposed by visitor
// projections or packed into engineering ZIPs. Only maintenance credentials
// authorized for the underlying asset endpoint can read or replace them.
func studioThumbnailAssetID(p string) string {
	parts := strings.Split(p, "/")
	if len(parts) == 3 && parts[0] == "assets" && parts[2] == "thumbnail" && studioIDPattern.MatchString(parts[1]) {
		return parts[1]
	}
	return ""
}
func (s *Server) studioThumbnailRoute(w http.ResponseWriter, r *http.Request, id string) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.studioThumbnailRead(w, r, id)
	case http.MethodPut:
		// Even a maintenance login in the public shared demonstration cannot
		// upload new private imagery. Formal/offline local mode is unchanged.
		if isRender() {
			errJSON(w, 403, "公开演示不允许上传模型缩略图")
			return
		}
		s.studioThumbnailPut(w, r, id)
	default:
		errJSON(w, 405, "不支持的缩略图操作")
	}
}

func (s *Server) studioThumbnailRead(w http.ResponseWriter, r *http.Request, id string) {
	release, ok := studioAcquireAssetRead(w, r)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	var kind string
	var size, actual, width, height int
	e := s.db.QueryRowContext(ctx, "SELECT t.mime,t.size,length(t.body),t.width,t.height FROM studio_asset_thumbnails t JOIN studio_assets a ON a.id=t.asset_id WHERE t.asset_id=? AND a.kind='model' AND a.mime='model/gltf-binary'", id).Scan(&kind, &size, &actual, &width, &height)
	if errors.Is(e, sql.ErrNoRows) {
		errJSON(w, 404, "模型缩略图不存在")
		return
	}
	if e != nil {
		errJSON(w, 500, "缩略图读取失败")
		return
	}
	if size < 1 || size > studioThumbnailMax || actual != size || width < 1 || width > studioThumbnailMaxEdge || height < 1 || height > studioThumbnailMaxEdge || (kind != "image/png" && kind != "image/jpeg") {
		errJSON(w, 422, "缩略图元数据无效，请重新生成")
		return
	}
	var body []byte
	e = s.db.QueryRowContext(ctx, "SELECT t.body FROM studio_asset_thumbnails t JOIN studio_assets a ON a.id=t.asset_id WHERE t.asset_id=? AND a.kind='model' AND a.mime='model/gltf-binary' AND t.mime=? AND t.size=? AND length(t.body)=? AND t.width=? AND t.height=?", id, kind, size, size, width, height).Scan(&body)
	if errors.Is(e, sql.ErrNoRows) {
		errJSON(w, 404, "缩略图已变更，请刷新")
		return
	}
	if e != nil || len(body) != size {
		errJSON(w, 500, "缩略图读取失败")
		return
	}
	// A replaceable, private derivative is never cached publicly or served
	// on a visitor route. Browser may retain only the already fetched image.
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	w.Header().Set("Cache-Control", "private,no-store")
	http.ServeContent(w, r, id, time.Time{}, bytes.NewReader(body))
}

func (s *Server) studioThumbnailPut(w http.ResponseWriter, r *http.Request, id string) {
	select {
	case studioSlots <- struct{}{}:
		defer func() { <-studioSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		errJSON(w, 429, "缩略图上传繁忙，请稍后重试")
		return
	}
	declared, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || (declared != "image/png" && declared != "image/jpeg") {
		errJSON(w, 415, "缩略图仅支持 PNG/JPEG")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, studioThumbnailMax)
	raw, e := io.ReadAll(r.Body)
	if e != nil {
		errJSON(w, 413, "缩略图最多 512 KiB")
		return
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || (format != "png" && format != "jpeg") || declared != "image/"+format || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > studioThumbnailMaxEdge || cfg.Height > studioThumbnailMaxEdge {
		errJSON(w, 400, "缩略图仅支持不超过 512×512 的有效 PNG/JPEG")
		return
	}
	im, actualFormat, e := image.Decode(bytes.NewReader(raw))
	if e != nil || actualFormat != format || im.Bounds().Dx() != cfg.Width || im.Bounds().Dy() != cfg.Height {
		errJSON(w, 400, "缩略图内容损坏")
		return
	}
	// Re-encode rather than retain metadata or arbitrary trailing bytes.
	var encoded bytes.Buffer
	if format == "png" {
		e = png.Encode(&encoded, im)
	} else {
		e = jpeg.Encode(&encoded, im, &jpeg.Options{Quality: 85})
	}
	if e != nil || encoded.Len() == 0 || encoded.Len() > studioThumbnailMax {
		errJSON(w, 413, "缩略图压缩后超过 512 KiB")
		return
	}

	// Validate actual GLB, not merely an arbitrary caller-selected id or a
	// texture row. Asset IDs are immutable, and the transaction checks the
	// parent again before committing in case it was removed while decoding.
	a, e := studioReadBoundedAsset(r.Context(), s.db, id, 0, "model")
	if errors.Is(e, sql.ErrNoRows) || errors.Is(e, errAssetInvalidMetadata) {
		errJSON(w, 404, "模型资产不存在或无效")
		return
	}
	if e != nil {
		errJSON(w, 500, "模型读取失败")
		return
	}
	if e = s.studioAssetQuality(id, a.Blob); e != nil {
		errJSON(w, 422, "模型无效，不能保存缩略图")
		return
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !studioAccountRecheck(w, r) {
		return
	}
	tx, e := s.db.BeginTx(r.Context(), nil)
	if e != nil {
		errJSON(w, 500, "无法开始缩略图事务")
		return
	}
	defer tx.Rollback()
	var modelCount int
	if e = tx.QueryRow("SELECT count(*) FROM studio_assets WHERE id=? AND kind='model' AND mime='model/gltf-binary' AND size=? AND length(body)=?", id, len(a.Blob), len(a.Blob)).Scan(&modelCount); e != nil {
		errJSON(w, 500, "模型状态检查失败")
		return
	}
	if modelCount != 1 {
		errJSON(w, 404, "模型资产不存在或无效")
		return
	}
	var total int64
	if e = tx.QueryRow("SELECT coalesce(sum(size),0) FROM studio_asset_thumbnails WHERE asset_id<>?", id).Scan(&total); e != nil {
		errJSON(w, 500, "无法读取缩略图容量")
		return
	}
	if total < 0 || total+int64(encoded.Len()) > studioThumbnailMaxTotal {
		errJSON(w, 409, "缩略图累计容量上限 64 MiB")
		return
	}
	kind := "image/" + format
	_, e = tx.Exec("INSERT INTO studio_asset_thumbnails(asset_id,mime,body,size,width,height,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(asset_id) DO UPDATE SET mime=excluded.mime,body=excluded.body,size=excluded.size,width=excluded.width,height=excluded.height,updated_at=excluded.updated_at", id, kind, encoded.Bytes(), encoded.Len(), cfg.Width, cfg.Height, time.Now().UTC().Format(time.RFC3339))
	if e != nil || studioAudit(tx, r, "thumbnail-model", id, 0, 0) != nil || tx.Commit() != nil {
		errJSON(w, 500, "缩略图未提交")
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "mime": kind, "size": encoded.Len(), "width": cfg.Width, "height": cfg.Height})
}
