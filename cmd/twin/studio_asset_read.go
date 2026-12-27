package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sync/atomic"
	"time"
)

const studioAssetReadLimit = 4
const studioAssetWriteDeadline = 12 * time.Second

var studioAssetReadSlots = make(chan struct{}, studioAssetReadLimit)
var studioAssetReadRejected atomic.Uint64

// Limiting before expensive BLOB materialization protects the single instance.
// This is intentionally separate from uploads, SQLite metadata, health and AI.
func studioAcquireAssetRead(w http.ResponseWriter, r *http.Request) (func(), bool) {
	if r.Context().Err() != nil {
		return nil, false
	}
	select {
	case studioAssetReadSlots <- struct{}{}:
		controller := http.NewResponseController(w)
		_ = controller.SetWriteDeadline(time.Now().Add(studioAssetWriteDeadline))
		return func() { _ = controller.SetWriteDeadline(time.Time{}); <-studioAssetReadSlots }, true
	default:
		studioAssetReadRejected.Add(1)
		w.Header().Set("Retry-After", "1")
		w.Header().Set("Cache-Control", "private,no-store")
		errJSON(w, 429, "资源读取繁忙，请稍后重试；其他页面仍可使用")
		return nil, false
	}
}

type studioAssetQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

var errAssetInvalidMetadata = errors.New("资产元数据或大小不匹配")

type studioReadAsset struct {
	Kind, MIME string
	Blob       []byte
}

func studioReadBoundedAsset(ctx context.Context, q studioAssetQuery, id string, expectedSize int, expectedKind string) (studioReadAsset, error) {
	// length(body) on a SQLite BLOB obtains its stored length without allocating
	// the payload here. Only a valid, bounded row is subsequently materialized.
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var a studioReadAsset
	var size, actual int64
	if e := q.QueryRowContext(c, "SELECT kind,mime,size,length(body) FROM studio_assets WHERE id=?", id).Scan(&a.Kind, &a.MIME, &size, &actual); e != nil {
		return a, e
	}
	if size < 1 || actual != size || size > studioMaxAsset || (expectedSize > 0 && int64(expectedSize) != size) || (expectedKind != "" && expectedKind != a.Kind) {
		return a, errAssetInvalidMetadata
	}
	switch a.Kind {
	case "model":
		if a.MIME != "model/gltf-binary" {
			return a, errAssetInvalidMetadata
		}
	case "texture":
		if size > 8<<20 || (a.MIME != "image/png" && a.MIME != "image/jpeg") {
			return a, errAssetInvalidMetadata
		}
	default:
		return a, errAssetInvalidMetadata
	}
	if e := q.QueryRowContext(c, "SELECT body FROM studio_assets WHERE id=? AND kind=? AND mime=? AND size=? AND length(body)=?", id, a.Kind, a.MIME, size, size).Scan(&a.Blob); e != nil {
		return a, e
	}
	if int64(len(a.Blob)) != size {
		return studioReadAsset{}, errAssetInvalidMetadata
	}
	return a, nil
}
