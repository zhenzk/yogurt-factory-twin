package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Assets are immutable through the platform. Hash the actual bytes so restored
// or externally changed databases cannot reuse a stale result. Cache is bounded
// to the instance asset limit and stores only small digests/error strings.
type studioModelQualityEntry struct {
	Digest [32]byte
	Err    string
}
type studioModelQualityCache struct {
	mu      sync.Mutex
	entries map[string]studioModelQualityEntry
}

func (s *Server) studioAssetQuality(id string, blob []byte) error {
	if len(blob) == 0 || len(blob) > studioMaxAsset {
		return errors.New("模型文件大小无效，请替换或重新导出")
	}
	digest := sha256.Sum256(blob)
	c := &s.qualityCache
	c.mu.Lock()
	prev, ok := c.entries[id]
	if ok && prev.Digest == digest {
		c.mu.Unlock()
		if prev.Err != "" {
			return errors.New(prev.Err)
		}
		return nil
	}
	e := studioCheckGLB(blob)
	msg := ""
	if e != nil {
		msg = "模型结构校验未通过，请替换或重新从 Blender 导出：" + e.Error()
	}
	if c.entries == nil || len(c.entries) >= 500 {
		c.entries = make(map[string]studioModelQualityEntry)
	}
	c.entries[id] = studioModelQualityEntry{digest, msg}
	c.mu.Unlock()
	if msg != "" {
		return errors.New(msg)
	}
	return nil
}

func (s *Server) studioStoredModelQuality(q studioRowQuery, id string) error {
	if id == "" {
		return nil
	}
	// Shipped, individually reviewed, immutable generic resources are validated
	// in the release regression. Uploaded assets (including AI generated GLB)
	// must pass the same validator at publication, even if admitted by 0.8.
	if s.studioAssetKindBuiltin(id) {
		return nil
	}
	var name, kind, mime string
	var size int
	var blob []byte
	if e := q.QueryRow("SELECT name,kind,mime,size,body FROM studio_assets WHERE id=?", id).Scan(&name, &kind, &mime, &size, &blob); e != nil || kind != "model" || mime != "model/gltf-binary" || size != len(blob) {
		return fmt.Errorf("模型 %s 缺失或文件信息不符，请替换资产后重新发布", id)
	}
	if e := s.studioAssetQuality(id, blob); e != nil {
		return fmt.Errorf("资产 %s（%s）：%s", name, id, e)
	}
	return nil
}

func (*Server) studioAssetKindBuiltin(id string) bool {
	for _, n := range studioBuiltins {
		if id == "builtin:"+n {
			return true
		}
	}
	return false
}
func (s *Server) studioValidateReleaseModels(q studioRowQuery, f StudioFactory) error {
	used := map[string]bool{}
	for _, t := range f.Workshops {
		if t.Model != "" {
			used[t.Model] = true
		}
		for _, d := range t.Devices {
			if d.Model != "" {
				used[d.Model] = true
			}
		}
	}
	ids := make([]string, 0, len(used))
	for id := range used {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if e := s.studioStoredModelQuality(q, id); e != nil {
			return e
		}
	}
	return nil
}
func (s *Server) studioValidateVisitModels(q studioRowQuery, a []StudioAsset) error {
	for _, asset := range a {
		if asset.Kind == "model" {
			if e := s.studioStoredModelQuality(q, asset.ID); e != nil {
				return e
			}
		}
	}
	return nil
}

func studioVisitEnabled(q studioRowQuery, id string, h StudioHead) (bool, error) {
	if !visitAccessReady() || h.ActiveVersion <= 0 {
		return false, nil
	}
	var n int
	e := q.QueryRow("SELECT count(*) FROM studio_visits WHERE factory_id=? AND enabled=1 AND release_version=? AND release_generation=?", id, h.ActiveVersion, h.Generation).Scan(&n)
	return n > 0, e
}
