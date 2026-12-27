package studioai

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

const good = `{"name":"发酵罐","description":"meter scale","components":[{"name":"罐体","shape":"cylinder","size":[2,2,4],"position":[0,0,2],"rotationZ":0,"color":"#83949A","roughness":0.3,"metalness":0.8},{"name":"底座","shape":"box","size":[3,2,0.2],"position":[0,0,0.1],"rotationZ":90,"color":"#234567","roughness":0,"metalness":0}]}`

func TestPlan(t *testing.T) {
	p, e := DecodePlan([]byte(good))
	if e != nil {
		t.Fatal(e)
	}
	b := Bounds(p)
	for i, want := range []float64{2, 3, 4} {
		if math.Abs(b[i]-want) > 1e-8 {
			t.Fatalf("bounds %v", b)
		}
	}
	if _, e = json.Marshal(Schema()); e != nil {
		t.Fatal(e)
	}
	cases := []string{
		strings.Replace(good, "\"description\":\"meter scale\",", "", 1),
		strings.Replace(good, "\"description\":\"meter scale\"", "\"description\":null", 1),
		strings.Replace(good, "\"shape\":\"cylinder\"", "\"shape\":\"script\"", 1),
		strings.Replace(good, "\"shape\":\"cylinder\"", "\"shape\":\"cylinder\",\"shape\":\"box\"", 1),
		strings.Replace(good, "\"metalness\":0.8", "\"metalness\":0.8,\"python\":\"x\"", 1),
		strings.Replace(good, "\"metalness\":0.8", "\"metalness\":null", 1),
		strings.Replace(good, "[2,2,4]", "[2,2,4,5]", 1),
		strings.Replace(good, "[2,2,4]", "[2,2,51]", 1),
		strings.Replace(good, "[0,0,2]", "[0,0,-2]", 1),
		strings.Replace(good, "\"#83949A\"", "\"file:///x\"", 1),
		strings.Replace(good, "\"底座\"", "\"罐体\"", 1),
		strings.Replace(good, "\"罐体\"", "\"../script\"", 1),
		good + "{}",
	}
	for i, s := range cases {
		if _, e = DecodePlan([]byte(s)); e == nil {
			t.Fatalf("case %d accepted %s", i, s)
		}
	}
	p.Components[0].Position[0] = math.NaN()
	if e = ValidatePlan(p); e == nil {
		t.Fatal("NaN accepted")
	}
}
