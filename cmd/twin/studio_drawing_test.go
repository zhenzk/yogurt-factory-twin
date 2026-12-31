package main

import (
	"strings"
	"testing"
)

const testDXF = `0
SECTION
2
ENTITIES
0
LINE
8
WALL
10
0
20
0
11
60000
21
0
0
LINE
8
WALL
10
60000
20
0
11
60000
21
24000
0
LINE
8
AXIS
10
0
20
12000
11
60000
21
12000
0
TEXT
8
TEXT
10
10000
20
18000
40
800
1
发酵车间
0
TEXT
8
TEXT
10
40000
20
6000
40
800
1
成品冷库
0
TEXT
8
TEXT
10
30000
20
22000
40
1200
1
一层建筑平面图
0
INSERT
8
设备层
2
FERMENTER
10
15000
20
15000
0
ENDSEC
0
EOF
`

func TestDrawingParseAndGenerate(t *testing.T) {
	entities, blocks, err := parseDXF([]byte(testDXF))
	if err != nil {
		t.Fatal(err)
	}
	raw := entitiesToRaw(entities, blocks)
	sheets := splitSheets(raw)
	if len(sheets) != 1 {
		t.Fatalf("sheets=%d", len(sheets))
	}
	sh := sheets[0]
	if sh.WidthM != 60 || sh.DepthM != 24 {
		t.Fatalf("size %v x %v", sh.WidthM, sh.DepthM)
	}
	if !strings.Contains(sh.Title, "平面图") {
		t.Fatalf("title %q", sh.Title)
	}
	factory, _ := drawingToFactory(sh, "")
	if len(factory.Workshops) != 1 || factory.Workshops[0].W != 60 {
		t.Fatalf("factory %+v", factory.Workshops)
	}
	names := map[string]bool{}
	for _, d := range factory.Workshops[0].Devices {
		names[d.Name] = true
	}
	if !names["发酵车间"] || !names["成品冷库"] || !names["FERMENTER"] {
		t.Fatalf("devices %v", names)
	}
}

func TestDrawingGBK(t *testing.T) {
	// 发酵车间 in GBK
	b := []byte{0xB7, 0xA2, 0xBD, 0xCD, 0xB3, 0xB5, 0xBC, 0xE4}
	if got := decodeDrawingText(b); got != "发酵车间" {
		t.Fatalf("gbk %q", got)
	}
}
