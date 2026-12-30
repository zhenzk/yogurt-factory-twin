package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

// Resolve against point definitions, never the subset that happens to be online.
// A legacy ID with two owners stays invalid even when only one owner is online.
// Store at most 16 positions, so a label does not duplicate a large point list.
type studioTagPosition struct {
	tileID, pointID string
	index           int
	value           *float64
}

type studioTagPlan struct {
	result    StudioTagValue
	formula   string
	positions []studioTagPosition
}

func resolveStudioTag(t StudioTile) (*studioTagPlan, error) {
	tag := t.DataTag
	if tag == nil {
		return nil, nil
	}
	n := len(tag.PointIDs) + len(tag.Refs)
	if utf8.RuneCountInString(tag.Label) > 40 || utf8.RuneCountInString(tag.Unit) > 16 || n < 1 || n > 16 || len(tag.PointIDs) > 0 && len(tag.Refs) > 0 {
		return nil, errors.New("数据标签须选择 1–16 个点位，不能混用新旧引用。请检查名称或单位长度")
	}
	switch tag.Formula {
	case "", "avg", "sum", "max", "min", "first":
	default:
		return nil, errors.New("数据标签计算方式无效")
	}
	plan := &studioTagPlan{result: StudioTagValue{Label: tag.Label, Expected: n, Quality: "incomplete"}, formula: tag.Formula, positions: make([]studioTagPosition, n)}
	lookup := map[string][]int{}
	seen := map[StudioDashboardRef]bool{}
	for i := range n {
		var ref StudioDashboardRef
		if len(tag.Refs) > 0 {
			ref = tag.Refs[i]
			if !studioIDPattern.MatchString(ref.TileID) {
				return nil, errors.New("数据标签来源对象无效")
			}
		} else {
			ref.PointID = tag.PointIDs[i]
		}
		if !studioIDPattern.MatchString(ref.PointID) || seen[ref] {
			return nil, errors.New("数据标签点位编号无效或重复")
		}
		seen[ref] = true
		lookup[ref.PointID] = append(lookup[ref.PointID], i)
	}
	matched := 0
	visit := func(owner StudioTile) error {
		for idx, p := range owner.Points {
			for _, i := range lookup[p.ID] {
				if len(tag.Refs) > 0 && tag.Refs[i].TileID != owner.ID {
					continue
				}
				if plan.positions[i].tileID != "" {
					return errors.New("数据标签点位归属不唯一，请按对象重新选择")
				}
				unit := strings.TrimSpace(p.Unit)
				if matched > 0 && unit != plan.result.Unit || n > 1 && unit == "" {
					return errors.New("数据标签多个点位需要明确且完全一致的单位，不进行换算")
				}
				plan.result.Unit = unit
				plan.positions[i] = studioTagPosition{tileID: owner.ID, pointID: p.ID, index: idx}
				matched++
			}
		}
		return nil
	}
	if e := visit(t); e != nil {
		return nil, e
	}
	for _, d := range t.Devices {
		if e := visit(d); e != nil {
			return nil, e
		}
	}
	if matched != n {
		return nil, errors.New("数据标签点位已失效，请重新选择本区域或直属设备的点位")
	}
	if unit := strings.TrimSpace(tag.Unit); unit != "" && unit != plan.result.Unit {
		return nil, errors.New("数据标签单位与来源点位不一致")
	}
	return plan, nil
}

func validateStudioDataTag(t StudioTile) error {
	_, err := resolveStudioTag(t)
	return err
}

func validateReleaseDataTags(f StudioFactory) error {
	var invalid error
	dashboardTiles(f, func(t StudioTile) {
		if invalid == nil && t.DataTag != nil {
			if e := validateStudioDataTag(t); e != nil {
				invalid = fmt.Errorf("%s：%w", t.Name, e)
			}
		}
	})
	return invalid
}

// Historical snapshots remain readable. Invalid definitions and incomplete
// sampling have separate states. Neither can produce an aggregate.
func runtimeStudioTag(t StudioTile) *studioTagPlan {
	plan, err := resolveStudioTag(t)
	if err != nil {
		return &studioTagPlan{result: StudioTagValue{Label: t.DataTag.Label, Quality: "invalid", Expected: len(t.DataTag.Refs) + len(t.DataTag.PointIDs)}}
	}
	return plan
}

func currentStudioValue(r StudioReading) bool {
	return r.Value != nil && (r.Quality == "online" || r.Quality == "模拟" || r.Quality == "模拟HTTP") && !math.IsNaN(*r.Value) && !math.IsInf(*r.Value, 0)
}

func (p *studioTagPlan) collect(s StudioSample) {
	if p == nil {
		return
	}
	for i := range p.positions {
		pos := &p.positions[i]
		if pos.tileID != s.State.TileID || pos.index >= len(s.Readings) {
			continue
		}
		r := s.Readings[pos.index]
		if pos.pointID == r.ID && currentStudioValue(r) && pos.value == nil {
			pos.value = r.Value
			p.result.Count++
		}
	}
}

func (p *studioTagPlan) finish() *StudioTagValue {
	if p == nil {
		return nil
	}
	out := &p.result
	if len(p.positions) == 0 || out.Count != out.Expected {
		return out
	}
	v := *p.positions[0].value
	for _, pos := range p.positions[1:] {
		switch p.formula {
		case "max":
			v = math.Max(v, *pos.value)
		case "min":
			v = math.Min(v, *pos.value)
		case "first": // Keep the first selected value, including zero.
		default:
			v += *pos.value
		}
	}
	if p.formula == "" || p.formula == "avg" {
		v /= float64(out.Count)
	}
	v = math.Round(v*100) / 100
	if math.IsInf(v, 0) || math.IsNaN(v) {
		out.Quality = "invalid"
		return out
	}
	out.Value = &v
	out.Quality = "valid"
	return out
}
