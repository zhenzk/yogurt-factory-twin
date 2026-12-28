package main

import (
	"errors"
	"fmt"
	"math"
)

const (
	studioSpatialEPS        = 1e-7
	studioRoadClearance     = 4.5 // illustrative planning clearance only; not an engineering/safety certification
	studioFlatDefaultHeight = .2
	studioMaxFloors         = 12
)

// StudioFloor describes a workshop's usable floor range in metres relative to
// the workshop's structural base. Device IDs and point bindings do not change.
type StudioFloor struct {
	ID, Name          string
	Elevation, Height float64
}

func studioFiniteSpatial(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func studioSpatialSurface(t StudioTile) bool {
	return t.Flat || t.AreaKind == "road"
}

// Elevation/OccupancyHeight describe the declared occupied volume; the old
// ModelY is visual-only and must never imply clearance.
func studioSpatialHeight(t StudioTile) float64 {
	if t.OccupancyHeight > 0 {
		return t.OccupancyHeight
	}
	if studioSpatialSurface(t) {
		return studioFlatDefaultHeight
	}
	if len(t.Floors) != 0 {
		f := t.Floors[len(t.Floors)-1]
		return f.Elevation + f.Height
	}
	return 0 // unknown legacy height: keep conservative planar occupancy
}

func studioRoadGap(t StudioTile) float64 {
	if t.RoadClearance > 0 {
		return t.RoadClearance
	}
	return studioRoadClearance
}

func studioSpatialOverlapAllowed(a, b StudioTile) bool {
	// Retain the existing ground-plane decoration exception only at ground.
	// Raising even a decoration over a road requires an explicit upper volume.
	if a.Elevation == 0 && b.Elevation == 0 &&
		((studioIsDecor(a) && b.Flat) || (studioIsDecor(b) && a.Flat)) {
		return true
	}
	ah, bh := studioSpatialHeight(a), studioSpatialHeight(b)
	if ah <= 0 || bh <= 0 {
		return false
	}
	if studioSpatialSurface(a) || studioSpatialSurface(b) {
		if studioSpatialSurface(a) && studioSpatialSurface(b) {
			return false
		}
		if studioSpatialSurface(a) {
			return b.Elevation >= a.Elevation+ah+studioRoadGap(b)-studioSpatialEPS
		}
		return a.Elevation >= b.Elevation+bh+studioRoadGap(a)-studioSpatialEPS
	}
	return a.Elevation+ah <= b.Elevation+studioSpatialEPS || b.Elevation+bh <= a.Elevation+studioSpatialEPS
}

func studioFloorID(t StudioTile, floors []StudioFloor) string {
	if t.FloorID != "" {
		return t.FloorID
	}
	if len(floors) > 0 {
		return floors[0].ID
	}
	return ""
}

// Validate explicit fields only. Historical documents with zero fields and no
// floors keep exactly their original data and collision semantics.
func validateStudioSpatial(t StudioTile, top bool, floors []StudioFloor) error {
	if !studioFiniteSpatial(t.Elevation) || !studioFiniteSpatial(t.OccupancyHeight) ||
		t.Elevation < 0 || t.Elevation > 200 ||
		t.OccupancyHeight < 0 || (t.OccupancyHeight > 0 && t.OccupancyHeight < .1) ||
		t.Elevation+t.OccupancyHeight > 250 ||
		(t.Elevation > 0 && t.OccupancyHeight == 0) {
		return errors.New("标高或占用高度无效：标高须为 0–200 米，显式占用高度至少 0.1 米，顶部最多 250 米；架空构件必须填写占用高度")
	}
	if !studioFiniteSpatial(t.RoadClearance) || (t.RoadClearance != 0 && (t.RoadClearance < .5 || t.RoadClearance > 30 || !top || studioSpatialSurface(t))) {
		return errors.New("道路设计净空可在厂区非平面构件设置为 0.5–30 米；0 使用默认值 4.5 米")
	}
	if studioSpatialSurface(t) && (t.Elevation != 0 || t.OccupancyHeight > 1) {
		return errors.New("道路/平面区域须位于本层地面，显式厚度最多 1 米")
	}
	if top {
		if t.FloorID != "" {
			return errors.New("顶层厂区对象不能指定车间楼层")
		}
		if len(t.Floors) > 0 {
			if t.Kind == "equipment" || studioSpatialSurface(t) || studioIsLinear(t) {
				return errors.New("只有车间建筑才能设置多层布局")
			}
			if len(t.Floors) > studioMaxFloors {
				return fmt.Errorf("每车间最多 %d 层", studioMaxFloors)
			}
			seen := map[string]bool{}
			var lastTop float64
			for i, f := range t.Floors {
				if !studioIDPattern.MatchString(f.ID) || seen[f.ID] || !studioName(f.Name, 80) ||
					!studioFiniteSpatial(f.Elevation) || !studioFiniteSpatial(f.Height) ||
					f.Elevation < 0 || f.Elevation > 200 || f.Height < .5 || f.Height > 100 ||
					f.Elevation+f.Height+t.Elevation > 250 ||
					(i == 0 && f.Elevation != 0) ||
					(i > 0 && f.Elevation < lastTop-studioSpatialEPS) {
					return errors.New("楼层需唯一编号及名称、从 0 米起按标高排列且不得重叠；层高 0.5–100 米")
				}
				seen[f.ID] = true
				lastTop = f.Elevation + f.Height
			}
			if t.OccupancyHeight > 0 && t.OccupancyHeight < lastTop-studioSpatialEPS {
				return errors.New("车间占用高度不能小于最高楼层顶部")
			}
		}
		return nil
	}
	if len(t.Floors) != 0 {
		return errors.New("设备不能再嵌套楼层")
	}
	if len(floors) == 0 {
		if t.FloorID != "" {
			return errors.New("车间尚未配置楼层，设备不能指定楼层")
		}
		return nil
	}
	id := studioFloorID(t, floors)
	for _, f := range floors {
		if id != f.ID {
			continue
		}
		// Unknown legacy height occupies this floor conservatively for planar
		// collisions. An explicit volume may not escape its allocated floor.
		h := studioSpatialHeight(t)
		if t.Elevation+h > f.Height+studioSpatialEPS {
			return fmt.Errorf("设备 %s 超出楼层 %s 的设计层高", t.Name, f.Name)
		}
		return nil
	}
	return fmt.Errorf("设备 %s 引用了不存在的楼层，移除楼层前请先移动该设备", t.Name)
}
