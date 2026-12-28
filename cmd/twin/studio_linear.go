package main

import "math"

// Ordinary objects retain the original 64-cell limit. Only explicitly linear
// area categories can extend to 512 m, up to 512 grid cells, with width <=64 m.
// Never invalidate older layouts that were already legal at a coarse cell size.
func studioIsLinear(t StudioTile) bool {
	switch t.AreaKind {
	case "fence", "wall", "road", "piperack", "trestle", "gate":
		return true
	}
	return false
}
func studioLinearLimit(t StudioTile, unit float64) int {
	if !studioIsLinear(t) || float64(min(t.W, t.D))*unit > 64 {
		return 64
	}
	if unit <= 0 || math.IsNaN(unit) || math.IsInf(unit, 0) {
		return 64
	}
	return max(64, min(512, int(math.Floor(512/unit))))
}
func studioTileDimensionsValid(t StudioTile, unit float64) bool {
	return t.W >= 1 && t.D >= 1 && min(t.W, t.D) <= 64 && max(t.W, t.D) <= studioLinearLimit(t, unit)
}

type studioFootprint struct{ x, z, ux, uz, vx, vz, hw, hd float64 }

func studioFootprintOf(t StudioTile) studioFootprint {
	f := studioFootprint{x: float64(t.X) + float64(t.W)/2 + t.PositionOffsetX, z: float64(t.Z) + float64(t.D)/2 + t.PositionOffsetZ, ux: 1, vz: 1, hw: float64(t.W) / 2, hd: float64(t.D) / 2}
	if studioIsLinear(t) {
		r := float64(t.Rotation) * math.Pi / 180
		c, s := math.Cos(r), math.Sin(r)
		f.x += t.CenterOffsetX
		f.z += t.CenterOffsetZ
		f.ux = c
		f.uz = -s
		f.vx = s
		f.vz = c
	}
	return f
}
func (f studioFootprint) radius(x, z float64) float64 {
	return f.hw*math.Abs(x*f.ux+z*f.uz) + f.hd*math.Abs(x*f.vx+z*f.vz)
}

// Only explicitly classified walls/fences are eligible, including custom GLB
// area templates. Name, asset source and model height do not determine joints.
func studioIsBoundary(t StudioTile) bool {
	return t.Kind != "equipment" && (t.AreaKind == "wall" || t.AreaKind == "fence")
}

type studioBoundaryPort struct{ x, z, dx, dz float64 }

func studioBoundaryPorts(t StudioTile, f studioFootprint) [2]studioBoundaryPort {
	dx, dz, half := f.ux, f.uz, f.hw
	if t.W < t.D {
		dx, dz, half = f.vx, f.vz, f.hd
	}
	return [2]studioBoundaryPort{{f.x - half*dx, f.z - half*dz, -dx, -dz}, {f.x + half*dx, f.z + half*dz, dx, dz}}
}

// A boundary corner may have a small overlapping footprint, because both
// rectangular strips end on the same centre-line point. Exempt ONLY a unique
// coincident endpoint pair with a turn of at least 45 degrees between outward
// axes. Require sufficiently long/narrow strips so overlap is localized to
// the shared end, never an overlapping short/square object or crossing middle.
// This is an editor footprint allowance, not a structural/engineering joint.
func studioBoundaryEndJoint(a, b StudioTile, f, g studioFootprint) bool {
	if !studioIsBoundary(a) || !studioIsBoundary(b) || (a.ID != "" && a.ID == b.ID) || math.Abs(a.Elevation-b.Elevation) > 1e-6 {
		return false
	}
	aw, bw := min(a.W, a.D), min(b.W, b.D)
	if aw <= 0 || bw <= 0 || max(a.W, a.D) < 2*max(aw, bw) || max(b.W, b.D) < 2*max(aw, bw) {
		return false
	}
	const tol, angleTol = 1e-6, 1e-8
	matches, turnOK := 0, false
	for _, u := range studioBoundaryPorts(a, f) {
		for _, v := range studioBoundaryPorts(b, g) {
			if math.Hypot(u.x-v.x, u.z-v.z) <= tol {
				matches++
				turnOK = u.dx*v.dx+u.dz*v.dz <= math.Sqrt2/2+angleTol
			}
		}
	}
	return matches == 1 && turnOK
}

func studioFootprintsOverlap(a, b StudioTile) bool {
	if !studioIsLinear(a) && !studioIsLinear(b) && a.PositionOffsetX == 0 && a.PositionOffsetZ == 0 && b.PositionOffsetX == 0 && b.PositionOffsetZ == 0 {
		return a.X < b.X+b.W && b.X < a.X+a.W && a.Z < b.Z+b.D && b.Z < a.Z+a.D
	}
	u, v := studioFootprintOf(a), studioFootprintOf(b)
	for _, axis := range [][2]float64{{u.ux, u.uz}, {u.vx, u.vz}, {v.ux, v.uz}, {v.vx, v.vz}} {
		x, z := axis[0], axis[1]
		if math.Abs((u.x-v.x)*x+(u.z-v.z)*z) >= u.radius(x, z)+v.radius(x, z)-1e-7 {
			return false
		}
	}
	return !studioBoundaryEndJoint(a, b, u, v)
}
func studioInsideLocalBounds(t StudioTile, w, d int) bool {
	if !studioIsLinear(t) && t.PositionOffsetX == 0 && t.PositionOffsetZ == 0 {
		return t.X >= 0 && t.Z >= 0 && t.X+t.W <= w && t.Z+t.D <= d
	}
	f := studioFootprintOf(t)
	rx, rz := f.radius(1, 0), f.radius(0, 1)
	return f.x-rx >= -1e-7 && f.z-rz >= -1e-7 && f.x+rx <= float64(w)+1e-7 && f.z+rz <= float64(d)+1e-7
}

// Keep procedural region geometry on export, release and explicitly approved visit projections.
// An explicit GLB always wins; a no-model procedural area is not a generic hall.
func studioUsesProceduralArea(t StudioTile) bool {
	if t.Flat {
		return true
	}
	switch t.AreaKind {
	case "fence", "wall", "gate", "lamp", "tree", "pool", "chimney", "solar", "solarcarport", "windturbine", "coolingtower", "wastewater", "substation", "firepool", "piperack", "trestle", "silos", "charger", "road", "parking", "green":
		return true
	}
	return false
}
