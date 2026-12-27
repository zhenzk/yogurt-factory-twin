// Package studioai defines the only geometry plan accepted by the local builder.
// Plans are data, never executable code, and use metres in Blender Z-up coordinates.
package studioai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxPlanBytes = 65536
const MaxParts = 32
const MaxGLBBytes = 8 << 20
const MaxTriangles = 24000

type Plan struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Components  []Component `json:"components"`
}

type Component struct {
	Name      string    `json:"name"`
	Shape     string    `json:"shape"`
	Size      []float64 `json:"size"`
	Position  []float64 `json:"position"`
	RotationZ float64   `json:"rotationZ"`
	Color     string    `json:"color"`
	Roughness float64   `json:"roughness"`
	Metalness float64   `json:"metalness"`
}

var hexColor = regexp.MustCompile("(?i)^#[0-9a-f]{6}$")

func number(v, min, max float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= min && v <= max
}
func semanticName(s string) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) < 1 || utf8.RuneCountInString(s) > 80 || strings.TrimSpace(s) != s {
		return false
	}
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			hasLetter = true
			continue
		}
		if strings.ContainsRune(" -_().", r) {
			continue
		}
		return false
	}
	return hasLetter
}
func textValid(s string) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > 500 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}

// Bounds gives the conservative rotated AABB span in metres, or zeros for malformed geometry.
func Bounds(p Plan) [3]float64 {
	lo, hi := limits(p)
	var out [3]float64
	for i := 0; i < 3; i++ {
		if !number(lo[i], -200, 200) || !number(hi[i], -200, 200) || hi[i] < lo[i] {
			return [3]float64{}
		}
		out[i] = hi[i] - lo[i]
	}
	return out
}
func limits(p Plan) (lo, hi [3]float64) {
	for i := 0; i < 3; i++ {
		lo[i] = math.Inf(1)
		hi[i] = math.Inf(-1)
	}
	for _, c := range p.Components {
		if len(c.Size) != 3 || len(c.Position) != 3 {
			return
		}
		a := c.RotationZ * math.Pi / 180
		cs, sn := math.Abs(math.Cos(a)), math.Abs(math.Sin(a))
		half := [3]float64{(cs*c.Size[0] + sn*c.Size[1]) / 2, (sn*c.Size[0] + cs*c.Size[1]) / 2, c.Size[2] / 2}
		for i := 0; i < 3; i++ {
			lo[i] = math.Min(lo[i], c.Position[i]-half[i])
			hi[i] = math.Max(hi[i], c.Position[i]+half[i])
		}
	}
	return
}
func ValidatePlan(p Plan) error {
	if !semanticName(p.Name) || !textValid(p.Description) {
		return errors.New("invalid plan name or description")
	}
	if len(p.Components) < 1 || len(p.Components) > MaxParts {
		return errors.New("components count must be 1–32")
	}
	used := map[string]bool{}
	for i, c := range p.Components {
		fail := func(s string) error { return fmt.Errorf("component %d: %s", i+1, s) }
		key := strings.ToLower(c.Name)
		if !semanticName(c.Name) || used[key] {
			return fail("invalid or duplicate semantic name")
		}
		used[key] = true
		switch c.Shape {
		case "box", "cylinder", "cone", "sphere":
		default:
			return fail("unsupported shape")
		}
		if len(c.Size) != 3 || len(c.Position) != 3 {
			return fail("size and position must have exactly 3 numbers")
		}
		for j := 0; j < 3; j++ {
			if !number(c.Size[j], .02, 50) || !number(c.Position[j], -100, 100) {
				return fail("geometry outside size/position bounds")
			}
		}
		if c.Position[2]-c.Size[2]/2 < -0.000001 {
			return fail("geometry must not extend below ground Z=0")
		}
		if !number(c.RotationZ, -360, 360) || !number(c.Roughness, 0, 1) || !number(c.Metalness, 0, 1) || !hexColor.MatchString(c.Color) {
			return fail("invalid rotation, material or #RRGGBB color")
		}
	}
	lo, hi := limits(p)
	for i := 0; i < 3; i++ {
		if !number(lo[i], -100, 100) || !number(hi[i], -100, 100) || !number(hi[i]-lo[i], .02-1e-9, 100) {
			return errors.New("total model bounds must stay inside ±100 m with span ≤100 m")
		}
	}
	return nil
}

func rejectDuplicate(d *json.Decoder, depth int) error {
	if depth > 10 {
		return errors.New("JSON too deeply nested")
	}
	tok, e := d.Token()
	if e != nil {
		return e
	}
	switch tok {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return e
			}
			key, ok := k.(string)
			if !ok || seen[key] {
				return errors.New("duplicate or invalid JSON key")
			}
			seen[key] = true
			if e = rejectDuplicate(d, depth+1); e != nil {
				return e
			}
		}
		_, e = d.Token()
		return e
	case json.Delim('['):
		for d.More() {
			if e = rejectDuplicate(d, depth+1); e != nil {
				return e
			}
		}
		_, e = d.Token()
		return e
	default:
		return nil
	}
}
func keys(m map[string]json.RawMessage, want ...string) bool {
	if len(m) != len(want) {
		return false
	}
	for _, k := range want {
		v, ok := m[k]
		if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return false
		}
	}
	return true
}

// DecodePlan rejects unknown/missing/duplicate/null fields and trailing JSON before validation.
func DecodePlan(raw []byte) (Plan, error) {
	var p Plan
	if len(raw) == 0 || len(raw) > MaxPlanBytes || !utf8.Valid(raw) {
		return p, errors.New("plan JSON exceeds bounds or is not UTF-8")
	}
	first := json.NewDecoder(bytes.NewReader(raw))
	if e := rejectDuplicate(first, 0); e != nil {
		return p, errors.New("invalid or duplicate JSON")
	}
	if _, e := first.Token(); e != io.EOF {
		return p, errors.New("trailing JSON")
	}
	var obj map[string]json.RawMessage
	if e := json.Unmarshal(raw, &obj); e != nil || !keys(obj, "name", "description", "components") {
		return p, errors.New("plan fields must be exactly name, description, components")
	}
	var parts []map[string]json.RawMessage
	if e := json.Unmarshal(obj["components"], &parts); e != nil {
		return p, errors.New("components must be an array")
	}
	if len(parts) < 1 || len(parts) > MaxParts {
		return p, errors.New("components count must be 1–32")
	}
	for _, c := range parts {
		if !keys(c, "name", "shape", "size", "position", "rotationZ", "color", "roughness", "metalness") {
			return p, errors.New("component fields missing, unknown or null")
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if e := d.Decode(&p); e != nil {
		return Plan{}, errors.New("invalid plan field type")
	}
	if e := ValidatePlan(p); e != nil {
		return Plan{}, e
	}
	return p, nil
}

// Schema is the strict JSON schema exposed as the build_model tool's plan property.
func Schema() map[string]any {
	n := func(lo, hi float64) map[string]any {
		return map[string]any{"type": "number", "minimum": lo, "maximum": hi}
	}
	vector := func(lo, hi float64) map[string]any {
		return map[string]any{"type": "array", "minItems": 3, "maxItems": 3, "items": n(lo, hi)}
	}
	name := func() map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": 80, "description": "Unique semantic name, letters, numbers, spaces, -_()."}
	}
	component := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"name", "shape", "size", "position", "rotationZ", "color", "roughness", "metalness"}, "properties": map[string]any{
		"name": name(), "shape": map[string]any{"type": "string", "enum": []string{"box", "cylinder", "cone", "sphere"}},
		"size": vector(.02, 50), "position": vector(-100, 100), "rotationZ": n(-360, 360), "color": map[string]any{"type": "string", "pattern": "^#[0-9a-fA-F]{6}$"}, "roughness": n(0, 1), "metalness": n(0, 1),
	}}
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"name", "description", "components"}, "properties": map[string]any{"name": name(), "description": map[string]any{"type": "string", "maxLength": 500}, "components": map[string]any{"type": "array", "minItems": 1, "maxItems": MaxParts, "items": component}}}
}
