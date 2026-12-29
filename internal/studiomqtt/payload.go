package studiomqtt

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxPayloadBytes     = 256 << 10
	MaxGroups           = 32
	MaxPointsPerGroup   = 1000
	MaxPointsPerMessage = 4096
	MaxKeyBytes         = 256
	MaxTopicBytes       = 512
	MaxFilters          = 16
)

var (
	ErrInvalidPayload    = errors.New("invalid MQTT payload")
	ErrExpiredPayload    = errors.New("MQTT source time outside accepted window")
	ErrOutOfOrder        = errors.New("out-of-order MQTT source time")
	ErrTimestampConflict = errors.New("different value for identical source timestamp")
	ErrCacheFull         = errors.New("MQTT cache capacity reached")
	ErrWrongTopic        = errors.New("MQTT topic outside confirmed filters")
	ErrInactive          = errors.New("MQTT source inactive")
)

type Point struct {
	Group  string
	Key    string
	Value  float64
	number string
}
type Envelope struct {
	ClientID   string
	SourceTime time.Time
	Points     []Point
}

func safeText(s string, max int) bool {
	if s == "" || len(s) > max || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '\uFFFD' {
			return false
		}
	}
	return true
}
func validTopic(s string) bool { return safeText(s, MaxTopicBytes) && !strings.ContainsAny(s, "+#") }
func validFilter(s string, broad bool) bool {
	if !safeText(s, MaxTopicBytes) || strings.HasPrefix(s, "$share/") || strings.HasPrefix(s, "$queue/") {
		return false
	}
	parts := strings.Split(s, "/")
	literal := false
	for i, p := range parts {
		switch p {
		case "#":
			if i != len(parts)-1 {
				return false
			}
		case "+":
		default:
			if strings.ContainsAny(p, "+#") {
				return false
			}
			if p != "" {
				literal = true
			}
		}
	}
	return literal || broad
}

// MatchTopic implements MQTT 3.1.1 topic filter semantics, including empty
// levels, wildcard matching only at complete levels, and $-topic isolation.
func MatchTopic(filter, topic string) bool {
	if !validFilter(filter, true) || !validTopic(topic) {
		return false
	}
	f, t := strings.Split(filter, "/"), strings.Split(topic, "/")
	if strings.HasPrefix(topic, "$") && (f[0] == "+" || f[0] == "#") {
		return false
	}
	for i, p := range f {
		if p == "#" {
			return true
		}
		if i >= len(t) || p != "+" && p != t[i] {
			return false
		}
	}
	return len(t) == len(f)
}
func matches(filters []string, topic string) bool {
	for _, f := range filters {
		if MatchTopic(f, topic) {
			return true
		}
	}
	return false
}

func parseTimestamp(n string) (time.Time, error) {
	v, e := strconv.ParseInt(n, 10, 64)
	if e != nil || v <= 0 || strconv.FormatInt(v, 10) != n {
		return time.Time{}, ErrInvalidPayload
	}
	// Contemporary epoch seconds are ten digits; milliseconds thirteen.
	// Reject intermediate/implausible magnitudes, exponent and fractional forms.
	if v >= 1000000000000 && v <= 9999999999999 {
		return time.UnixMilli(v).UTC(), nil
	}
	if v >= 1000000000 && v <= 9999999999 {
		return time.Unix(v, 0).UTC(), nil
	}
	return time.Time{}, ErrInvalidPayload
}
func jsonObjectStart(d *json.Decoder) bool {
	v, e := d.Token()
	return e == nil && v == json.Delim('{')
}
func jsonObjectEnd(d *json.Decoder) bool { v, e := d.Token(); return e == nil && v == json.Delim('}') }

// ParseEnvelope accepts only one bounded strict JSON object containing exact
// clientid/time and one or more named numeric groups. Point names are literal
// strings (no whitespace trimming, dot path splitting, case-fold or guesses).
// Invalid payloads are rejected atomically, never partially ingested.
func ParseEnvelope(payload []byte, received time.Time, maxPast, future time.Duration) (Envelope, error) {
	var out Envelope
	if len(payload) == 0 || len(payload) > MaxPayloadBytes || !utf8.Valid(payload) || received.IsZero() || maxPast <= 0 || future < 0 {
		return out, ErrInvalidPayload
	}
	d := json.NewDecoder(bytes.NewReader(payload))
	d.UseNumber()
	if !jsonObjectStart(d) {
		return out, ErrInvalidPayload
	}
	seen := map[string]bool{}
	groups := 0
	for d.More() {
		k, e := d.Token()
		key, ok := k.(string)
		if e != nil || !ok || !safeText(key, MaxKeyBytes) || seen[key] {
			return Envelope{}, ErrInvalidPayload
		}
		seen[key] = true
		switch key {
		case "clientid":
			v, e := d.Token()
			s, ok := v.(string)
			if e != nil || !ok || !safeText(s, MaxKeyBytes) {
				return Envelope{}, ErrInvalidPayload
			}
			out.ClientID = s
		case "time":
			v, e := d.Token()
			if e != nil {
				return Envelope{}, ErrInvalidPayload
			}
			var stamp string
			switch n := v.(type) {
			case json.Number:
				stamp = string(n)
			case string:
				stamp = n
			default:
				return Envelope{}, ErrInvalidPayload
			}
			out.SourceTime, e = parseTimestamp(stamp)
			if e != nil {
				return Envelope{}, e
			}
		default:
			groups++
			if groups > MaxGroups || !jsonObjectStart(d) {
				return Envelope{}, ErrInvalidPayload
			}
			keys := map[string]bool{}
			count := 0
			for d.More() {
				k, e := d.Token()
				s, ok := k.(string)
				if e != nil || !ok || !safeText(s, MaxKeyBytes) || keys[s] {
					return Envelope{}, ErrInvalidPayload
				}
				keys[s] = true
				count++
				if count > MaxPointsPerGroup || len(out.Points) >= MaxPointsPerMessage {
					return Envelope{}, ErrInvalidPayload
				}
				v, e := d.Token()
				n, ok := v.(json.Number)
				if e != nil || !ok {
					return Envelope{}, ErrInvalidPayload
				}
				num, canonical, e := canonicalNumber(n)
				if e != nil {
					return Envelope{}, ErrInvalidPayload
				}
				out.Points = append(out.Points, Point{key, s, num, canonical})
			}
			if count == 0 || !jsonObjectEnd(d) {
				return Envelope{}, ErrInvalidPayload
			}
		}
	}
	if !jsonObjectEnd(d) || out.ClientID == "" || out.SourceTime.IsZero() || len(out.Points) == 0 {
		return Envelope{}, ErrInvalidPayload
	}
	if _, e := d.Token(); e != io.EOF {
		return Envelope{}, ErrInvalidPayload
	}
	if out.SourceTime.Before(received.Add(-maxPast)) || out.SourceTime.After(received.Add(future)) {
		return Envelope{}, ErrExpiredPayload
	}
	return out, nil
}

// Canonical decimal distinguishes different source numbers even when float64
// rounds them to the same value. Equivalent JSON spellings deduplicate.
func canonicalNumber(n json.Number) (float64, string, error) {
	raw := string(n)
	if len(raw) > 64 {
		return 0, "", ErrInvalidPayload
	}
	value, e := n.Float64()
	if e != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, "", ErrInvalidPayload
	}
	str := raw
	sign := ""
	if strings.HasPrefix(str, "-") {
		sign = "-"
		str = str[1:]
	}
	exp := 0
	if i := strings.IndexAny(str, "eE"); i >= 0 {
		exp, e = strconv.Atoi(str[i+1:])
		if e != nil || exp < -400 || exp > 400 {
			return 0, "", ErrInvalidPayload
		}
		str = str[:i]
	}
	if i := strings.IndexByte(str, '.'); i >= 0 {
		exp -= len(str) - i - 1
		str = str[:i] + str[i+1:]
	}
	str = strings.TrimLeft(str, "0")
	if str == "" {
		return 0, "0", nil
	}
	if value == 0 {
		return 0, "", ErrInvalidPayload
	} // underflow must not fabricate zero
	for strings.HasSuffix(str, "0") {
		str = str[:len(str)-1]
		exp++
	}
	return value, sign + str + "e" + strconv.Itoa(exp), nil
}

// IoTDBField is optional display metadata for the referenced LM formatter.
// Raw MQTT key identity never depends on this lossy mapping. No SQL/forward/
// write connection exists in this package.
type IoTDBField struct {
	Mapped   bool   `json:"mapped"`
	Database string `json:"database,omitempty"`
	Table    string `json:"table,omitempty"`
	Field    string `json:"field,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

func splitFive(s string) []string {
	parts := strings.Split(s, "_")
	for len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	} // Java String.split default
	if len(parts) != 5 {
		return nil
	}
	return parts
}
func IoTDBMapping(group, key string) IoTDBField {
	if strings.Contains(key, ".") {
		return IoTDBField{Reason: "formatter_skips_literal_dot"}
	}
	if strings.EqualFold(group, "calculate") {
		p := splitFive(key)
		if p == nil {
			return IoTDBField{Reason: "formatter_requires_five_segments"}
		}
		return IoTDBField{Mapped: true, Database: p[0] + "_" + p[1], Table: p[2] + "_" + p[3], Field: p[4]}
	}
	p := splitFive(group)
	if p == nil {
		return IoTDBField{Reason: "formatter_requires_five_segments"}
	}
	return IoTDBField{Mapped: true, Database: p[0] + "_" + p[1], Table: p[2] + "_" + p[3] + "_" + p[4], Field: key}
}
