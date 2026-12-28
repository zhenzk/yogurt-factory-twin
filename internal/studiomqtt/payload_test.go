package studiomqtt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func syntheticReport(t *testing.T, stamp any) []byte {
	t.Helper()
	out := map[string]any{"clientid": "fixture-client", "time": stamp}
	for g := 0; g < 11; g++ {
		count := 20
		if g == 0 {
			count = 176
		} else if g <= 5 {
			count = 21
		}
		vals := map[string]any{}
		for i := 0; i < count; i++ {
			key := fmt.Sprintf("metric_%03d", i)
			if i == 0 {
				key = "same"
			}
			if g == 0 && i >= 1 && i <= 8 {
				key = " " + key
			}
			if g == 0 && i >= 9 && i <= 24 {
				key = "literal." + key
			}
			vals[key] = float64(g*1000+i) / 10
		}
		out[fmt.Sprintf("Division_Factory_Line_Stage_Device%02d", g)] = vals
	}
	raw, e := json.Marshal(out)
	if e != nil {
		t.Fatal(e)
	}
	return raw
}
func TestParseEnvelopeSyntheticScale(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, stamp := range []any{now.Unix(), fmt.Sprint(now.Unix()), now.UnixMilli(), fmt.Sprint(now.UnixMilli())} {
		env, e := ParseEnvelope(syntheticReport(t, stamp), now, 10*time.Minute, time.Minute)
		if e != nil || len(env.Points) != 381 || env.ClientID != "fixture-client" || !env.SourceTime.Equal(now) {
			t.Fatal(e, len(env.Points))
		}
		spaces, dots, same := 0, 0, 0
		groups := map[string]int{}
		for _, p := range env.Points {
			groups[p.Group]++
			if strings.HasPrefix(p.Key, " ") {
				spaces++
			}
			if strings.Contains(p.Key, ".") {
				dots++
			}
			if p.Key == "same" {
				same++
			}
		}
		if len(groups) != 11 || groups["Division_Factory_Line_Stage_Device00"] != 176 || spaces != 8 || dots != 16 || same != 11 {
			t.Fatal(groups, spaces, dots, same)
		}
	}
	m := IoTDBMapping("Division_Factory_Line_Stage_Device00", " raw")
	if !m.Mapped || m.Database != "Division_Factory" || m.Table != "Line_Stage_Device00" || m.Field != " raw" {
		t.Fatal(m)
	}
	m = IoTDBMapping("CALCULATE", "A_B_C_D_E")
	if !m.Mapped || m.Database != "A_B" || m.Table != "C_D" || m.Field != "E" {
		t.Fatal(m)
	}
	if m = IoTDBMapping("A_B_C_D_E", "literal.dot"); m.Mapped || m.Reason != "formatter_skips_literal_dot" {
		t.Fatal(m)
	}
	if IoTDBMapping("bad_group", "field").Mapped {
		t.Fatal("unexpected mapping")
	}
}
func TestParserRejectAndExactTopic(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	n := fmt.Sprint(now.Unix())
	good := `{"clientid":"c","time":` + n + `,"g":{"x":1}}`
	cases := []string{
		`null`, `[]`, good + "{}", `{"clientid":"c","time":` + n + `,"time":` + n + `,"g":{"x":1}}`,
		`{"clientid":"c","clientid":"d","time":` + n + `,"g":{"x":1}}`,
		`{"clientid":"c","time":` + n + `,"g":{"x":1},"g":{"y":2}}`,
		`{"clientid":"c","time":` + n + `,"g":{"x":1,"\u0078":2}}`,
		`{"clientid":"c","time":` + n + `,"g":{"x":null}}`, `{"clientid":"c","time":` + n + `,"g":{"x":"1"}}`,
		`{"clientid":"c","time":` + n + `,"g":{"x":true}}`, `{"clientid":"c","time":` + n + `,"g":{"x":[]}}`,
		`{"clientid":"c","time":` + n + `,"g":{"x":{"v":1}}}`, `{"clientid":"c","time":` + n + `,"g":{"x":1e309}}`,
		`{"clientid":"c","time":` + n + `,"g":{"x":1e-400}}`, `{"clientid":"c","time":` + n + `,"g":{"x":NaN}}`,
		`{"clientid":"c","time":"` + n + `.0","g":{"x":1}}`, `{"clientid":"c","time":` + n + `,"g":{}}`,
		`{"clientid":"c","time":` + n + `,"g":1}`, `{"clientid":"c","time":` + n + `,"g":{"\ud800":1}}`,
		`{"clientid":"c","time":` + n + `,"g":{"\u0000":1}}`,
	}
	for i, s := range cases {
		if _, e := ParseEnvelope([]byte(s), now, time.Minute, time.Second); e == nil {
			t.Errorf("accepted bad fixture %d", i)
		}
	}
	for _, stamp := range []int64{now.Add(-2 * time.Minute).Unix(), now.Add(3 * time.Second).Unix()} {
		p := []byte(fmt.Sprintf(`{"clientid":"c","time":%d,"g":{"x":1}}`, stamp))
		if _, e := ParseEnvelope(p, now, time.Minute, time.Second); !errors.Is(e, ErrExpiredPayload) {
			t.Fatal(e)
		}
	}
	over := bytes.Repeat([]byte(" "), MaxPayloadBytes+1)
	if _, e := ParseEnvelope(over, now, time.Minute, time.Second); e == nil {
		t.Fatal("oversize")
	}
	groups := map[string]any{"clientid": "c", "time": now.Unix()}
	for i := 0; i < MaxGroups+1; i++ {
		groups[fmt.Sprint(i)] = map[string]any{"x": 1}
	}
	p, _ := json.Marshal(groups)
	if _, e := ParseEnvelope(p, now, time.Minute, time.Second); e == nil {
		t.Fatal("group overflow")
	}
	points := map[string]any{}
	for i := 0; i < MaxPointsPerGroup+1; i++ {
		points[fmt.Sprint(i)] = i
	}
	p, _ = json.Marshal(map[string]any{"clientid": "c", "time": now.Unix(), "g": points})
	if _, e := ParseEnvelope(p, now, time.Minute, time.Second); e == nil {
		t.Fatal("point overflow")
	}
	for _, v := range []struct {
		filter, topic string
		yes           bool
	}{{"a/#", "a", true}, {"a/+", "a/", true}, {"a/+", "a", false}, {"a/#", "ab/x", false}, {"a/+/z", "a//z", true}, {"#", "$SYS/secret", false}, {"$SYS/#", "$SYS/secret", true}, {"a/+/z", "a/+ /z", false}, {"a+", "a", false}, {"A/#", "a/z", false}} {
		if MatchTopic(v.filter, v.topic) != v.yes {
			t.Errorf("topic semantics %+v", v)
		}
	}
}
func TestCacheAtomicOrderingQualityIsolation(t *testing.T) {
	cfg, _, e := normalise(Config{SourceID: "source-a", Broker: "mqtt://127.0.0.1:1883", Filters: []string{"fixture/#"}, MaxRecords: 3, MaxStreams: 2, StaleAfter: 2 * time.Second, MaxPastAge: time.Minute})
	if e != nil {
		t.Fatal(e)
	}
	c := newDataCache(cfg)
	c.setState("connecting", "")
	epoch := c.connected()
	now := time.Now().UTC().Truncate(time.Second)
	packet := func(stamp time.Time, points string) []byte {
		return []byte(fmt.Sprintf(`{"clientid":"c","time":%d,"g":{%s}}`, stamp.UnixMilli(), points))
	}
	key := PointKey{"source-a", "fixture/topic", "c", "g", " literal.dot"}
	if e = c.ingest(epoch, key.Topic, packet(now, `" literal.dot":9007199254740992,"same":0`), now, false); e != nil {
		t.Fatal(e)
	}
	r := c.lookup(key, now)
	if r.Quality != QualityOnline || r.Value == nil || *r.Value != 9007199254740992 {
		t.Fatal(r)
	}
	zero := key
	zero.Key = "same"
	if z := c.lookup(zero, now); z.Value == nil || *z.Value != 0 || z.Quality != QualityOnline {
		t.Fatal(z)
	}
	if e = c.ingest(epoch, key.Topic, packet(now, `" literal.dot":9007199254740992.0`), now.Add(time.Second), false); e != nil || c.snapshot().DuplicatePackets != 1 {
		t.Fatal(e)
	}
	if !c.lookup(key, now).ReceivedAt.Equal(now) {
		t.Fatal("duplicate refreshed time")
	}
	if e = c.ingest(epoch, key.Topic, packet(now, `" literal.dot":9007199254740993,"new":1`), now.Add(time.Second), false); !errors.Is(e, ErrTimestampConflict) || c.snapshot().Records != 2 {
		t.Fatal(e)
	}
	if e = c.ingest(epoch, key.Topic, packet(now.Add(-time.Second), `"new":2`), now, false); !errors.Is(e, ErrOutOfOrder) {
		t.Fatal(e)
	}
	if e = c.ingest(epoch, key.Topic, packet(now.Add(time.Second), `"new":3,"extra":4`), now.Add(time.Second), false); !errors.Is(e, ErrCacheFull) || c.snapshot().Records != 2 {
		t.Fatal(e)
	}
	if e = c.ingest(epoch, "other/topic", packet(now, `"x":1`), now, false); !errors.Is(e, ErrWrongTopic) {
		t.Fatal(e)
	}
	if q := c.lookup(key, now.Add(3*time.Second)); q.Quality != QualityStale || q.Value != nil || q.LastValue == nil {
		t.Fatal(q)
	}
	c.setState("reconnecting", "mqtt_connection_lost")
	if q := c.lookup(key, now); q.Quality != QualityOffline || q.Value != nil {
		t.Fatal(q)
	}
	epoch = c.connected()
	if q := c.lookup(key, now); q.Quality != QualityStale || q.Value != nil {
		t.Fatal(q)
	}
	if e = c.ingest(epoch, key.Topic, packet(now.Add(time.Second), `" literal.dot":3`), now.Add(time.Second), false); e != nil {
		t.Fatal(e)
	}
	if q := c.lookup(key, now.Add(time.Second)); q.Quality != QualityOnline || q.Value == nil || *q.Value != 3 {
		t.Fatal(q)
	}
	cross := key
	cross.SourceID = "source-b"
	if q := c.lookup(cross, now); q.Quality != QualityUnconnected || q.LastValue != nil {
		t.Fatal(q)
	}
	if len(c.discover(1)) != 1 || len(c.groups(100)) != 1 {
		t.Fatal("bounded discovery")
	}
	c.setState("stopping", "")
	c.setState("connecting", "")
	if c.snapshot().State != "stopping" {
		t.Fatal("stop race")
	}
	c.setState("stopped", "")
	if q := c.lookup(key, now); q.Value != nil || q.Quality != QualityUnconnected {
		t.Fatal(q)
	}
}
func encodeLength(n int) []byte {
	out := []byte{}
	for {
		b := byte(n % 128)
		n /= 128
		if n > 0 {
			b |= 128
		}
		out = append(out, b)
		if n == 0 {
			return out
		}
	}
}
func TestIncomingPacketCapBeforeBody(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := newBoundedConn(context.Background(), a)
	defer c.Close()
	go func() { _, _ = b.Write(append([]byte{0x30}, encodeLength(maxIncomingPacket+1)...)) }()
	if _, e := c.Read(make([]byte, 8)); e == nil {
		t.Fatal("oversized packet header permitted")
	}
	a, b = net.Pipe()
	defer b.Close()
	c = newBoundedConn(context.Background(), a)
	defer c.Close()
	want := []byte{0xd0, 0, 0x20, 2, 0, 0}
	go func() { _, _ = b.Write(want); _ = b.Close() }()
	got, e := io.ReadAll(c)
	if e != nil || !bytes.Equal(got, want) {
		t.Fatal(got, e)
	}
}

func TestExactCompositePointIdentity(t *testing.T) {
	cfg, _, e := normalise(Config{SourceID: "s", Broker: "mqtt://127.0.0.1:1883", Filters: []string{"fixture/#"}})
	if e != nil {
		t.Fatal(e)
	}
	c := newDataCache(cfg)
	c.setState("connecting", "")
	epoch := c.connected()
	now := time.Now().UTC().Truncate(time.Second)
	for i, item := range []struct{ topic, client, group, key string }{{"fixture/a", "A", "g", "x"}, {"fixture/b", "A", "g", "x"}, {"fixture/a", "B", "g", "x"}, {"fixture/a", "A", "h", "x"}, {"fixture/a", "A", "g", " x"}, {"fixture/a", "A", "g", "x.y"}} {
		p, e := json.Marshal(map[string]any{"clientid": item.client, "time": now.Unix(), item.group: map[string]int{item.key: i}})
		if e != nil {
			t.Fatal(e)
		}
		if e = c.ingest(epoch, item.topic, p, now, false); e != nil {
			t.Fatal(e)
		}
	}
	if c.snapshot().Records != 6 || len(c.groups(20)) != 4 {
		t.Fatal(c.snapshot())
	}
	for i, k := range []PointKey{{"s", "fixture/a", "A", "g", "x"}, {"s", "fixture/b", "A", "g", "x"}, {"s", "fixture/a", "B", "g", "x"}, {"s", "fixture/a", "A", "h", "x"}, {"s", "fixture/a", "A", "g", " x"}, {"s", "fixture/a", "A", "g", "x.y"}} {
		r := c.lookup(k, now)
		if r.Value == nil || *r.Value != float64(i) {
			t.Fatal(i, r)
		}
	}
}
