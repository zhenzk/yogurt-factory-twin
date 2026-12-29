package studiomqtt

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCapacityGroupAndDiscoveryPages(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	values := map[string]float64{}
	for i := 0; i < 1000; i++ {
		values[fmt.Sprintf(" 原始.点%04d", i)] = float64(i) - 0.25
	}
	raw, _ := json.Marshal(map[string]any{"clientid": "fixture", "time": fmt.Sprint(now.Unix()), "合成组": values})
	env, e := ParseEnvelope(raw, now, time.Hour, time.Minute)
	if e != nil || len(env.Points) != 1000 || len(raw) >= MaxPayloadBytes {
		t.Fatal(e, len(env.Points), len(raw))
	}
	cfg := Config{SourceID: "main", Filters: []string{"fixture"}, MaxRecords: 75000, MaxStreams: 256, StaleAfter: time.Minute, MaxPastAge: time.Hour, FutureSkew: time.Minute, Retention: time.Hour}
	c := newDataCache(cfg)
	c.beginAttempt()
	epoch := c.connected()
	if e = c.ingest(epoch, "fixture", raw, now, false); e != nil {
		t.Fatal(e)
	}
	for page := 0; page < 5; page++ {
		points, total := c.discoverPage(DiscoverFilter{SourceID: "main", Topic: "fixture", ClientID: "fixture", Group: "合成组"}, page*200, 200)
		if total != 1000 || len(points) != 200 || !strings.HasPrefix(points[0].Key, " 原始.") {
			t.Fatal(page, total, len(points))
		}
	}
	points, total := c.discoverPage(DiscoverFilter{Query: " 原始.点0999"}, 0, 200)
	if total != 1 || len(points) != 1 || c.lookup(points[0], now).Value == nil {
		t.Fatal(total, points)
	}
	groups, total := c.groupsPage(DiscoverFilter{}, 0, 20)
	if total != 1 || groups[0].PointCount != 1000 {
		t.Fatal(groups, total)
	}
	values["overflow"] = 1
	raw, _ = json.Marshal(map[string]any{"clientid": "fixture", "time": fmt.Sprint(now.Unix()), "合成组": values})
	if _, e = ParseEnvelope(raw, now, time.Hour, time.Minute); e == nil {
		t.Fatal("1001 was accepted")
	}
	if c.snapshot().Records != 1000 {
		t.Fatal("rejection changed cache")
	}
}
