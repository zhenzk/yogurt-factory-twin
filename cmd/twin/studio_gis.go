package main

import (
	"errors"
	"math"
)

// StudioGeoReference is a local engineering reference, not a surveyed GIS
// transformation. AnchorX/Z are metres in the immutable scene coordinate system.
// NorthAngle is clockwise from grid-up (-Z). Local references have no GPS datum.
type StudioGeoReference struct {
	CRS                                               string
	AnchorX, AnchorZ, Latitude, Longitude, NorthAngle float64
	ShowOnScreen                                      bool
}

type StudioEnvironment struct{ Preset string }

func validateStudioGeo(f *StudioFactory) error {
	if g := f.GeoReference; g != nil {
		for _, v := range []float64{g.AnchorX, g.AnchorZ, g.Latitude, g.Longitude, g.NorthAngle} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return errors.New("地理参考坐标或北向角无效")
			}
		}
		if math.Abs(g.AnchorX) > 10000000 || math.Abs(g.AnchorZ) > 10000000 || math.Abs(g.NorthAngle) > 180 {
			return errors.New("地理参考锚点或北向角超限")
		}
		switch g.CRS {
		case "local":
			if g.Latitude != 0 || g.Longitude != 0 {
				return errors.New("本地坐标系不能包含 GPS 经纬度")
			}
		case "WGS84":
			if isRender() {
				return errors.New("公开演示仅允许局部米制参考，不保存真实经纬度")
			}
			if math.Abs(g.Latitude) > 85 || math.Abs(g.Longitude) > 180 {
				return errors.New("WGS84 纬经度超限（纬度±85°，经度±180°）")
			}
		default:
			return errors.New("地理参考坐标系只能是 local 或 WGS84")
		}
	}
	if e := f.Environment; e != nil {
		switch e.Preset {
		case "neutral", "daylight", "overcast":
		default:
			return errors.New("环境预设无效")
		}
	}
	return nil
}
