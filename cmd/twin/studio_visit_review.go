package main

import (
	"database/sql"
	"encoding/json"
	"reflect"
)

type studioVisitReviewItem struct {
	ID, Name, Kind, WorkshopID, Reason string
	Changes                            []string
}
type studioVisitReview struct {
	Required, Available, GroundChanged                                     bool
	PreviousVersion, CurrentVersion, PreviousGeneration, CurrentGeneration int
	Added, Removed, Changed                                                []studioVisitReviewItem
}

func visitReviewItem(i studioVisitIndexed, changes []string) studioVisitReviewItem {
	reason := ""
	if len(changes) > 0 {
		reason = changes[0]
	}
	return studioVisitReviewItem{i.Tile.ID, i.Tile.Name, i.Kind, i.Parent, reason, changes}
}
func visitDiff(a, b studioVisitIndexed) (r []string) {
	x, y := a.Tile, b.Tile
	if x.Name != y.Name {
		r = append(r, "对象名称变化")
	}
	if a.Parent != b.Parent || a.Kind != b.Kind || x.AreaKind != y.AreaKind || x.Flat != y.Flat {
		r = append(r, "所属区域或类型变化")
	}
	if x.X != y.X || x.Z != y.Z || x.W != y.W || x.D != y.D || x.Rotation != y.Rotation || x.ModelScale != y.ModelScale || x.ModelY != y.ModelY || x.CenterOffsetX != y.CenterOffsetX || x.CenterOffsetZ != y.CenterOffsetZ || x.PositionOffsetX != y.PositionOffsetX || x.PositionOffsetZ != y.PositionOffsetZ {
		r = append(r, "位置、尺寸或姿态变化")
	}
	if x.Model != y.Model {
		r = append(r, "模型资产变化")
	}
	if x.Texture != y.Texture {
		r = append(r, "贴图资产变化")
	}
	if x.Color != y.Color || x.CustomMaterial != y.CustomMaterial || x.Roughness != y.Roughness || x.Metalness != y.Metalness {
		r = append(r, "颜色或材质变化")
	}
	return
}

// A comparison is descriptive only. No changed/new object is automatically
// approved, even when old and current documents are identical but their
// publication generations differ.
func studioVisitReviewFor(tx *sql.Tx, id string, row studioVisitRow, h StudioHead, current StudioFactory) studioVisitReview {
	r := studioVisitReview{CurrentVersion: h.ActiveVersion, CurrentGeneration: h.Generation, Added: []studioVisitReviewItem{}, Removed: []studioVisitReviewItem{}, Changed: []studioVisitReviewItem{}}
	base := row.Config
	if row.PublishedDocument != "" && row.Published.ReleaseVersion > 0 {
		var old StudioVisitConfig
		if json.Unmarshal([]byte(row.PublishedDocument), &old) == nil {
			base = old
		}
	}
	r.PreviousVersion = base.ReleaseVersion
	r.PreviousGeneration = base.ReleaseGeneration
	r.Required = base.ReleaseVersion > 0 && (base.ReleaseVersion != h.ActiveVersion || base.ReleaseGeneration != h.Generation)
	if !r.Required {
		r.Available = true
		return r
	}
	if h.ActiveVersion <= 0 {
		return r
	}
	var raw string
	var oldFactory StudioFactory
	if e := tx.QueryRow("SELECT document FROM studio_releases WHERE factory_id=? AND version=?", id, base.ReleaseVersion).Scan(&raw); e != nil || json.Unmarshal([]byte(raw), &oldFactory) != nil {
		return r
	}
	r.Available = true
	oldIndex, oldList := visitIndex(oldFactory)
	newIndex, newList := visitIndex(current)
	approved := map[string]bool{}
	for _, x := range base.Stops {
		approved[x.ID] = true
	}
	for _, x := range newList {
		if _, ok := oldIndex[x.ID]; !ok {
			r.Added = append(r.Added, visitReviewItem(newIndex[x.ID], []string{"新增对象，尚未批准"}))
		}
	}
	for _, x := range oldList {
		if !approved[x.ID] {
			continue
		}
		a := oldIndex[x.ID]
		b, ok := newIndex[x.ID]
		if !ok {
			r.Removed = append(r.Removed, visitReviewItem(a, []string{"原批准对象已移除"}))
			continue
		}
		if d := visitDiff(a, b); len(d) > 0 {
			r.Changed = append(r.Changed, visitReviewItem(b, d))
		}
	}
	r.GroundChanged = !reflect.DeepEqual([]any{oldFactory.GroundColor, oldFactory.GroundTexture, oldFactory.CellSize}, []any{current.GroundColor, current.GroundTexture, current.CellSize})
	return r
}
