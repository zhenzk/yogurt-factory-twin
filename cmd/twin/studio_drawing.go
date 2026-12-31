package main

// Drawing (DWG/DXF) import: parse CAD drawings server-side into sheets,
// layers, texts and preview segments, then generate a skeleton factory
// draft (workshop sized from the sheet, room areas from text labels,
// equipment placeholders from equipment-layer blocks). Uploaded drawings
// are processed in memory / temp dir only and never stored or committed.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const drawingMaxBytes = 20 << 20

type drawingSegment struct {
	Layer string  `json:"layer"`
	Kind  string  `json:"kind"`
	X1    float64 `json:"x1"`
	Y1    float64 `json:"y1"`
	X2    float64 `json:"x2"`
	Y2    float64 `json:"y2"`
}
type drawingText struct {
	Text   string  `json:"text"`
	Layer  string  `json:"layer"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Height float64 `json:"height"`
}
type drawingBlock struct {
	Name  string  `json:"name"`
	Layer string  `json:"layer"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
}
type drawingLayer struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}
type drawingSheet struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Kind        string           `json:"kind"` // structure|architecture|process|other
	Note        string           `json:"note"`
	EntityCount int              `json:"entityCount"`
	MinX        float64          `json:"minX"`
	MinY        float64          `json:"minY"`
	MaxX        float64          `json:"maxX"`
	MaxY        float64          `json:"maxY"`
	WidthM      float64          `json:"widthM"`
	DepthM      float64          `json:"depthM"`
	Layers      []drawingLayer   `json:"layers"`
	Texts       []drawingText    `json:"texts"`
	Blocks      []drawingBlock   `json:"blocks"`
	Segments    []drawingSegment `json:"segments"`
}

func drawingLayerKind(layer string) string {
	u := strings.ToUpper(layer)
	switch {
	case strings.Contains(u, "WALL") || strings.Contains(layer, "墙"):
		return "wall"
	case strings.Contains(u, "AXIS") || strings.Contains(layer, "轴"):
		return "axis"
	case strings.Contains(u, "COLU") || strings.Contains(u, "PKPM") || strings.Contains(layer, "柱"):
		return "column"
	case strings.Contains(u, "BEAM") || strings.Contains(layer, "梁"):
		return "beam"
	case strings.Contains(layer, "设备") || strings.Contains(u, "EQUIP"):
		return "equipment"
	case strings.Contains(layer, "门") || strings.Contains(layer, "窗") || strings.Contains(u, "DOOR") || strings.Contains(u, "WINDOW"):
		return "opening"
	case strings.Contains(u, "DIM") || strings.Contains(layer, "标注") || strings.Contains(layer, "尺寸"):
		return "dimension"
	case strings.Contains(u, "TEXT") || strings.Contains(layer, "文字"):
		return "text"
	default:
		return "other"
	}
}

// decodeDrawingText converts GBK bytes (common in Chinese CAD) to UTF-8
// using a minimal approach: valid UTF-8 passes through; otherwise bytes are
// mapped through the GBK table generated in studio_drawing_gbk.go.
func decodeDrawingText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			sb.WriteByte(c)
			i++
			continue
		}
		if i+1 < len(b) {
			if r, ok := gbkDecodeTable[uint16(c)<<8|uint16(b[i+1])]; ok {
				sb.WriteRune(r)
				i += 2
				continue
			}
		}
		i++
	}
	return sb.String()
}

type dxfEntity struct {
	typ   string
	layer string
	codes map[int][]string
	pts   [][2]float64
}

func parseDXF(data []byte) ([]dxfEntity, map[string][]dxfEntity, error) {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	type pair struct {
		code int
		val  string
	}
	var pairs []pair
	for i := 0; i+1 < len(lines); i += 2 {
		code, err := strconv.Atoi(strings.TrimSpace(lines[i]))
		if err != nil {
			continue
		}
		pairs = append(pairs, pair{code, strings.TrimRight(lines[i+1], "\r")})
	}
	var entities []dxfEntity
	section := ""
	blockName := ""
	var cur *dxfEntity
	blocks := map[string][]dxfEntity{}
	flush := func() {
		if cur != nil && cur.typ != "" && cur.typ != "BLOCK" && cur.typ != "ENDBLK" {
			if section == "ENTITIES" {
				entities = append(entities, *cur)
			} else if section == "BLOCKS" {
				blocks[blockName] = append(blocks[blockName], *cur)
			}
		}
		cur = nil
	}
	for i := 0; i < len(pairs); i++ {
		p := pairs[i]
		if p.code == 0 && p.val == "SECTION" && i+1 < len(pairs) {
			flush()
			section = pairs[i+1].val
			continue
		}
		if p.code == 0 && p.val == "ENDSEC" {
			flush()
			section = ""
			blockName = ""
			continue
		}
		if section != "ENTITIES" && section != "BLOCKS" {
			continue
		}
		if p.code == 0 {
			if p.val == "VERTEX" && cur != nil {
				continue
			}
			if p.val == "SEQEND" {
				continue
			}
			flush()
			cur = &dxfEntity{typ: p.val, codes: map[int][]string{}}
			continue
		}
		if cur == nil {
			continue
		}
		cur.codes[p.code] = append(cur.codes[p.code], p.val)
		if p.code == 8 && cur.layer == "" {
			cur.layer = decodeDrawingText([]byte(p.val))
		}
		if cur.typ == "BLOCK" && p.code == 2 {
			blockName = p.val
		}
	}
	flush()
	if len(entities) == 0 {
		// LibreDWG DXF has no ENTITIES section: model space is the
		// largest block that no other block inserts.
		inserted := map[string]bool{}
		for _, list := range blocks {
			for _, e := range list {
				if e.typ == "INSERT" && len(e.codes[2]) > 0 {
					inserted[e.codes[2][0]] = true
				}
			}
		}
		best := ""
		for name, list := range blocks {
			if !inserted[name] && len(list) > len(blocks[best]) {
				best = name
			}
		}
		if best == "" {
			for name, list := range blocks {
				if len(list) > len(blocks[best]) {
					best = name
				}
			}
		}
		entities = blocks[best]
	}
	if len(entities) == 0 {
		return nil, nil, errors.New("DXF 中没有可解析的图元")
	}
	return entities, blocks, nil
}

func entFloat(e dxfEntity, code int, idx int) (float64, bool) {
	vals := e.codes[code]
	if idx >= len(vals) {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(vals[idx]), 64)
	return f, err == nil
}

type rawDrawing struct {
	segments []drawingSegment
	texts    []drawingText
	blocks   []drawingBlock
	layers   map[string]int
}

func entitiesToRaw(entities []dxfEntity, blocks map[string][]dxfEntity) rawDrawing {
	raw := rawDrawing{layers: map[string]int{}}
	var walk func(list []dxfEntity, tx, ty, sx, sy, rot float64, depth int)
	count := 0
	walk = func(list []dxfEntity, tx, ty, sx, sy, rot float64, depth int) {
		for _, e := range list {
			if count > 30000 {
				return
			}
			count++
			if e.typ == "INSERT" && depth < 8 && len(e.codes[2]) > 0 && !strings.HasPrefix(e.codes[2][0], "*D") && drawingLayerKind(e.layer) != "dimension" {
				if sub, ok := blocks[e.codes[2][0]]; ok {
					ix, _ := entFloat(e, 10, 0)
					iy, _ := entFloat(e, 20, 0)
					isx, okx := entFloat(e, 41, 0)
					isy, oky := entFloat(e, 42, 0)
					irot, _ := entFloat(e, 50, 0)
					if !okx || isx == 0 {
						isx = 1
					}
					if !oky || isy == 0 {
						isy = 1
					}
					c, sn := math.Cos(rot), math.Sin(rot)
					walk(sub, tx+(ix*c-iy*sn)*sx, ty+(ix*sn+iy*c)*sy, sx*isx, sy*isy, rot+irot*math.Pi/180, depth+1)
					continue
				}
			}
			e = transformEntity(e, tx, ty, sx, sy, rot)
			rawAdd(&raw, e)
		}
	}
	walk(entities, 0, 0, 1, 1, 0, 0)
	return raw
}

func transformEntity(e dxfEntity, tx, ty, sx, sy, rot float64) dxfEntity {
	if tx == 0 && ty == 0 && sx == 1 && sy == 1 && rot == 0 {
		return e
	}
	out := dxfEntity{typ: e.typ, layer: e.layer, codes: map[int][]string{}}
	for k, v := range e.codes {
		out.codes[k] = append([]string{}, v...)
	}
	c, sn := math.Cos(rot), math.Sin(rot)
	for _, pair := range [][2]int{{10, 20}, {11, 21}, {12, 22}, {13, 23}} {
		xs, ys := out.codes[pair[0]], out.codes[pair[1]]
		for i := 0; i < len(xs) && i < len(ys); i++ {
			x, err1 := strconv.ParseFloat(strings.TrimSpace(xs[i]), 64)
			y, err2 := strconv.ParseFloat(strings.TrimSpace(ys[i]), 64)
			if err1 == nil && err2 == nil {
				xs[i] = strconv.FormatFloat(tx+(x*c-y*sn)*sx, 'f', 3, 64)
				ys[i] = strconv.FormatFloat(ty+(x*sn+y*c)*sy, 'f', 3, 64)
			}
		}
	}
	return out
}

func rawAdd(raw *rawDrawing, e dxfEntity) {
	{
		layer := e.layer
		if layer == "" {
			layer = "0"
		}
		raw.layers[layer]++
		kind := drawingLayerKind(layer)
		switch e.typ {
		case "LINE":
			x1, a := entFloat(e, 10, 0)
			y1, b := entFloat(e, 20, 0)
			x2, c := entFloat(e, 11, 0)
			y2, d := entFloat(e, 21, 0)
			if a && b && c && d {
				raw.segments = append(raw.segments, drawingSegment{layer, kind, x1, y1, x2, y2})
			}
		case "LWPOLYLINE", "POLYLINE":
			xs, ys := e.codes[10], e.codes[20]
			var pts [][2]float64
			for i := 0; i < len(xs) && i < len(ys); i++ {
				x, err1 := strconv.ParseFloat(strings.TrimSpace(xs[i]), 64)
				y, err2 := strconv.ParseFloat(strings.TrimSpace(ys[i]), 64)
				if err1 == nil && err2 == nil {
					pts = append(pts, [2]float64{x, y})
				}
			}
			for i := 1; i < len(pts); i++ {
				raw.segments = append(raw.segments, drawingSegment{layer, kind, pts[i-1][0], pts[i-1][1], pts[i][0], pts[i][1]})
			}
			if closed, ok := entFloat(e, 70, 0); ok && int(closed)&1 == 1 && len(pts) > 2 {
				raw.segments = append(raw.segments, drawingSegment{layer, kind, pts[len(pts)-1][0], pts[len(pts)-1][1], pts[0][0], pts[0][1]})
			}
		case "TEXT", "MTEXT":
			x, a := entFloat(e, 10, 0)
			y, b := entFloat(e, 20, 0)
			h, _ := entFloat(e, 40, 0)
			txt := ""
			for _, v := range e.codes[3] {
				txt += decodeDrawingText([]byte(v))
			}
			for _, v := range e.codes[1] {
				txt += decodeDrawingText([]byte(v))
			}
			txt = cleanDrawingText(txt)
			if a && b && txt != "" {
				raw.texts = append(raw.texts, drawingText{txt, layer, x, y, h})
			}
		case "INSERT":
			x, a := entFloat(e, 10, 0)
			y, b := entFloat(e, 20, 0)
			name := ""
			if len(e.codes[2]) > 0 {
				name = decodeDrawingText([]byte(e.codes[2][0]))
			}
			if a && b {
				raw.blocks = append(raw.blocks, drawingBlock{name, layer, x, y})
			}
		case "CIRCLE", "ARC":
			x, a := entFloat(e, 10, 0)
			y, b := entFloat(e, 20, 0)
			r, c := entFloat(e, 40, 0)
			if a && b && c && r > 0 {
				prev := [2]float64{x + r, y}
				for i := 1; i <= 12; i++ {
					ang := float64(i) * math.Pi / 6
					p := [2]float64{x + r*math.Cos(ang), y + r*math.Sin(ang)}
					raw.segments = append(raw.segments, drawingSegment{layer, kind, prev[0], prev[1], p[0], p[1]})
					prev = p
				}
			}
		}
	}
}

func cleanDrawingText(s string) string {
	s = strings.ReplaceAll(s, "\\P", " ")
	for strings.HasPrefix(s, "\\") {
		i := strings.Index(s, ";")
		if i < 0 || i > 8 {
			break
		}
		s = s[i+1:]
	}
	for strings.Contains(s, "{") {
		i := strings.Index(s, "{")
		j := strings.Index(s[i:], "}")
		if j < 0 {
			break
		}
		s = s[:i] + s[i+j+1:]
	}
	return strings.TrimSpace(s)
}

// splitSheets clusters segments/texts/blocks by spatial proximity; one DWG
// file often holds many sheets side by side in model space.
func splitSheets(raw rawDrawing) []drawingSheet {
	type item struct {
		x, y float64
		seg  *drawingSegment
		txt  *drawingText
		blk  *drawingBlock
	}
	var items []item
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	add := func(x, y float64) {
		minX, minY = math.Min(minX, x), math.Min(minY, y)
		maxX, maxY = math.Max(maxX, x), math.Max(maxY, y)
	}
	for i := range raw.segments {
		s := &raw.segments[i]
		cx, cy := (s.X1+s.X2)/2, (s.Y1+s.Y2)/2
		items = append(items, item{cx, cy, s, nil, nil})
		add(s.X1, s.Y1)
		add(s.X2, s.Y2)
	}
	for i := range raw.texts {
		t := &raw.texts[i]
		items = append(items, item{t.X, t.Y, nil, t, nil})
		add(t.X, t.Y)
	}
	for i := range raw.blocks {
		b := &raw.blocks[i]
		items = append(items, item{b.X, b.Y, nil, nil, b})
		add(b.X, b.Y)
	}
	if len(items) == 0 {
		return nil
	}
	span := math.Max(maxX-minX, maxY-minY)
	cell := span / 30
	if span > 1000 {
		cell = 5000 // mm drawings: 5 m grid, sheets sit farther apart
	}
	if cell <= 0 {
		cell = 1
	}
	type key struct{ x, y int }
	cells := map[key][]int{}
	for i, it := range items {
		k := key{int((it.x - minX) / cell), int((it.y - minY) / cell)}
		cells[k] = append(cells[k], i)
	}
	visited := map[key]bool{}
	var clusters [][]int
	for k := range cells {
		if visited[k] {
			continue
		}
		var cluster []int
		queue := []key{k}
		visited[k] = true
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			cluster = append(cluster, cells[cur]...)
			for dx := -3; dx <= 3; dx++ {
				for dy := -3; dy <= 3; dy++ {
					nk := key{cur.x + dx, cur.y + dy}
					if _, ok := cells[nk]; ok && !visited[nk] {
						visited[nk] = true
						queue = append(queue, nk)
					}
				}
			}
		}
		clusters = append(clusters, cluster)
	}
	sort.Slice(clusters, func(i, j int) bool { return len(clusters[i]) > len(clusters[j]) })
	// Merge tiny clusters into one "其他" sheet.
	var groups [][]int
	var rest []int
	for _, c := range clusters {
		if len(c) >= 30 || len(groups) == 0 {
			groups = append(groups, c)
		} else {
			rest = append(rest, c...)
		}
	}
	if len(rest) > 0 {
		if len(groups) == 1 {
			groups[0] = append(groups[0], rest...)
		} else {
			groups = append(groups, rest)
		}
	}
	if len(groups) > 24 {
		extra := []int{}
		for _, g := range groups[24:] {
			extra = append(extra, g...)
		}
		groups = append(groups[:24], extra)
	}
	unit := 1.0 // to meters
	if span > 1000 {
		unit = 0.001 // drawing units are mm
	}
	sheets := []drawingSheet{}
	for gi, group := range groups {
		sh := drawingSheet{ID: fmt.Sprintf("sheet-%d", gi+1), MinX: math.Inf(1), MinY: math.Inf(1), MaxX: math.Inf(-1), MaxY: math.Inf(-1)}
		layerCount := map[string]int{}
		for _, idx := range group {
			it := items[idx]
			sh.EntityCount++
			switch {
			case it.seg != nil:
				layerCount[it.seg.Layer]++
				if len(sh.Segments) < 8000 {
					sh.Segments = append(sh.Segments, *it.seg)
				}
				sh.MinX, sh.MinY = math.Min(sh.MinX, math.Min(it.seg.X1, it.seg.X2)), math.Min(sh.MinY, math.Min(it.seg.Y1, it.seg.Y2))
				sh.MaxX, sh.MaxY = math.Max(sh.MaxX, math.Max(it.seg.X1, it.seg.X2)), math.Max(sh.MaxY, math.Max(it.seg.Y1, it.seg.Y2))
			case it.txt != nil:
				layerCount[it.txt.Layer]++
				sh.Texts = append(sh.Texts, *it.txt)
				sh.MinX, sh.MinY = math.Min(sh.MinX, it.txt.X), math.Min(sh.MinY, it.txt.Y)
				sh.MaxX, sh.MaxY = math.Max(sh.MaxX, it.txt.X), math.Max(sh.MaxY, it.txt.Y)
			case it.blk != nil:
				layerCount[it.blk.Layer]++
				if len(sh.Blocks) < 600 {
					sh.Blocks = append(sh.Blocks, *it.blk)
				}
				sh.MinX, sh.MinY = math.Min(sh.MinX, it.blk.X), math.Min(sh.MinY, it.blk.Y)
				sh.MaxX, sh.MaxY = math.Max(sh.MaxX, it.blk.X), math.Max(sh.MaxY, it.blk.Y)
			}
		}
		for name, count := range layerCount {
			sh.Layers = append(sh.Layers, drawingLayer{name, drawingLayerKind(name), count})
		}
		sort.Slice(sh.Layers, func(i, j int) bool { return sh.Layers[i].Count > sh.Layers[j].Count })
		if len(sh.Layers) > 40 {
			sh.Layers = sh.Layers[:40]
		}
		// Robust bounds: stray far-away entities must not shrink the sheet.
		if len(sh.Segments) > 100 {
			var xs, ys []float64
			for _, sg := range sh.Segments {
				xs = append(xs, sg.X1, sg.X2)
				ys = append(ys, sg.Y1, sg.Y2)
			}
			sort.Float64s(xs)
			sort.Float64s(ys)
			lo := len(xs) / 200
			hi := len(xs) - 1 - lo
			sh.MinX, sh.MaxX = xs[lo], xs[hi]
			sh.MinY, sh.MaxY = ys[lo], ys[hi]
		}
		sort.Slice(sh.Texts, func(i, j int) bool {
			ci, cj := hasChinese(sh.Texts[i].Text), hasChinese(sh.Texts[j].Text)
			if ci != cj {
				return ci
			}
			return sh.Texts[i].Height > sh.Texts[j].Height
		})
		if len(sh.Texts) > 600 {
			sh.Texts = sh.Texts[:600]
		}
		sh.WidthM = math.Round((sh.MaxX-sh.MinX)*unit*10) / 10
		sh.DepthM = math.Round((sh.MaxY-sh.MinY)*unit*10) / 10
		sh.Title, sh.Kind, sh.Note = sheetTitleKind(sh, gi)
		if sh.Segments == nil {
			sh.Segments = []drawingSegment{}
		}
		if sh.Texts == nil {
			sh.Texts = []drawingText{}
		}
		if sh.Blocks == nil {
			sh.Blocks = []drawingBlock{}
		}
		sheets = append(sheets, sh)
	}
	return sheets
}

func sheetTitleKind(sh drawingSheet, idx int) (string, string, string) {
	best, bestH := "", -1.0
	for _, t := range sh.Texts {
		if (strings.Contains(t.Text, "图") || strings.Contains(t.Text, "说明")) && t.Height >= bestH && utf8.RuneCountInString(t.Text) <= 40 {
			best, bestH = t.Text, t.Height
		}
	}
	if best == "" {
		best = fmt.Sprintf("图纸 %d", idx+1)
	}
	all := best
	for _, t := range sh.Texts {
		all += " " + t.Text
	}
	switch {
	case strings.Contains(all, "配筋") || strings.Contains(all, "梁板") || strings.Contains(all, "柱") && strings.Contains(all, "结构"):
		return best, "structure", "结构图：只能定厂房骨架（柱网/跨度/层高），没有房间和设备位置"
	case strings.Contains(all, "建筑") || strings.Contains(all, "平面图") && hasRoomText(sh):
		return best, "architecture", "建筑图：墙体和房间名可生成区域，设备需再确认"
	case strings.Contains(all, "工艺") || strings.Contains(all, "设备布置"):
		return best, "process", "工艺/设备图：设备位置可生成占位，模型对应需确认"
	default:
		return best, "other", "按墙/柱网尺寸生成骨架，房间和设备在编辑器里用 AI 对话调整"
	}
}

func hasChinese(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}
func hasRoomText(sh drawingSheet) bool {
	for _, t := range sh.Texts {
		if isRoomName(t.Text) {
			return true
		}
	}
	return false
}

func isRoomName(s string) bool {
	if utf8.RuneCountInString(s) < 2 || utf8.RuneCountInString(s) > 16 {
		return false
	}
	for _, bad := range []string{"图", "说明", "标高", "比例", "尺寸", "详图", "节点", "配筋", "混凝土", "钢筋"} {
		if strings.Contains(s, bad) {
			return false
		}
	}
	for _, kw := range []string{"车间", "冷库", "仓库", "间", "区", "站", "房", "厅", "室", "库", "线"} {
		if strings.HasSuffix(s, kw) {
			return true
		}
	}
	return false
}

func convertDWG(data []byte) ([]byte, error) {
	bin := os.Getenv("TWIN_DWG2DXF")
	if bin == "" {
		p, err := exec.LookPath("dwg2dxf")
		if err != nil {
			return nil, errors.New("服务器没有 DWG 转换器（LibreDWG）。请在 CAD 里另存为 DXF 再上传，或在服务器安装 libredwg-utils")
		}
		bin = p
	}
	dir, err := os.MkdirTemp("", "twin-dwg-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in.dwg")
	out := filepath.Join(dir, "out.dxf")
	if err := os.WriteFile(in, data, 0600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--as", "r2000", "-o", out, in)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("DWG 转换失败（%v）：%s", err, strings.TrimSpace(stderr.String()))
	}
	return os.ReadFile(out)
}

func (s *Server) studioDrawingRoute(w http.ResponseWriter, r *http.Request, p string) {
	switch {
	case p == "drawing/parse" && r.Method == http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, drawingMaxBytes)
		if err := r.ParseMultipartForm(drawingMaxBytes); err != nil {
			errJSON(w, 400, "文件太大或格式不对（上限 20MB）")
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			errJSON(w, 400, "请选择 .dwg 或 .dxf 图纸文件")
			return
		}
		defer file.Close()
		data := make([]byte, 0, header.Size)
		buf := make([]byte, 64<<10)
		for {
			n, e := file.Read(buf)
			data = append(data, buf[:n]...)
			if e != nil {
				break
			}
			if len(data) > drawingMaxBytes {
				errJSON(w, 400, "文件超过 20MB")
				return
			}
		}
		name := header.Filename
		ext := strings.ToLower(filepath.Ext(name))
		format := strings.TrimPrefix(ext, ".")
		if ext == ".dwg" {
			dxf, err := convertDWG(data)
			if err != nil {
				errJSON(w, 422, err.Error())
				return
			}
			data = dxf
		} else if ext != ".dxf" {
			errJSON(w, 400, "只支持 .dwg / .dxf 图纸")
			return
		}
		entities, blocks, err := parseDXF(data)
		if err != nil {
			errJSON(w, 422, "图纸解析失败："+err.Error())
			return
		}
		raw := entitiesToRaw(entities, blocks)
		sheets := splitSheets(raw)
		writeJSON(w, 200, map[string]any{
			"fileName": name, "format": format, "totalEntities": len(entities),
			"layerCount": len(raw.layers), "sheets": sheets,
			"note": "图纸只在服务器临时解析，不保存原文件；生成的是骨架草稿，房间/设备对应关系请在编辑器里确认",
		})
	case p == "drawing/generate" && r.Method == http.MethodPost:
		var req struct {
			Sheet drawingSheet `json:"sheet"`
			Name  string       `json:"name"`
		}
		body := http.MaxBytesReader(w, r.Body, 8<<20)
		if err := json.NewDecoder(body).Decode(&req); err != nil {
			errJSON(w, 400, "请求格式不对")
			return
		}
		factory, note := drawingToFactory(req.Sheet, req.Name)
		if err := s.validateStudio(&factory); err != nil {
			errJSON(w, 400, "生成草稿校验未过："+err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"factory": factory, "note": note})
	default:
		errJSON(w, 404, "图纸接口不存在")
	}
}

// drawingToFactory builds a skeleton draft: one workshop sized from the
// sheet, room areas from room-name texts, equipment placeholders from
// equipment-layer blocks. Positions are scaled from drawing coordinates.
func drawingToFactory(sh drawingSheet, name string) (StudioFactory, string) {
	wM, dM := sh.WidthM, sh.DepthM
	if wM < 8 {
		wM = 40
	}
	if dM < 8 {
		dM = 24
	}
	if wM > 300 {
		wM = 300
	}
	if dM > 300 {
		dM = 300
	}
	cellSize := math.Max(1, math.Ceil(math.Max(wM, dM)/64))
	W, D := int(math.Ceil(wM/cellSize)), int(math.Ceil(dM/cellSize))
	if name == "" {
		name = strings.TrimSpace(sh.Title)
		if name == "" || strings.HasPrefix(name, "图纸") {
			name = "图纸导入工厂"
		}
	}
	if utf8.RuneCountInString(name) > 40 {
		name = string([]rune(name)[:40])
	}
	scaleX := func(x float64) int {
		if sh.MaxX <= sh.MinX {
			return 0
		}
		return int(math.Round((x - sh.MinX) / (sh.MaxX - sh.MinX) * float64(W)))
	}
	scaleZ := func(y float64) int {
		if sh.MaxY <= sh.MinY {
			return 0
		}
		// CAD Y up, editor Z down: flip.
		return int(math.Round((sh.MaxY - y) / (sh.MaxY - sh.MinY) * float64(D)))
	}
	var devices []StudioTile
	seenRoom := map[string]bool{}
	roomCount := 0
	for _, t := range sh.Texts {
		if roomCount >= 12 || !isRoomName(t.Text) || seenRoom[t.Text] {
			continue
		}
		seenRoom[t.Text] = true
		roomCount++
		rw, rd := maxInt(int(8/cellSize), 2), maxInt(int(6/cellSize), 2)
		x := clampInt(scaleX(t.X)-rw/2, 0, maxInt(W-rw, 0))
		z := clampInt(scaleZ(t.Y)-rd/2, 0, maxInt(D-rd, 0))
		devices = append(devices, StudioTile{
			ID: fmt.Sprintf("room-%d", roomCount), Name: t.Text, Kind: "equipment",
			X: x, Z: z, W: rw, D: rd, Color: "#879bab", ModelScale: 1,
			Devices: []StudioTile{}, Points: []StudioPoint{},
		})
	}
	eqCount := 0
	for _, b := range sh.Blocks {
		if eqCount >= 40 || drawingLayerKind(b.Layer) != "equipment" {
			continue
		}
		eqCount++
		label := b.Name
		if label == "" || strings.HasPrefix(label, "*") {
			label = fmt.Sprintf("设备占位%d", eqCount)
		}
		x := clampInt(scaleX(b.X)-1, 0, maxInt(W-3, 0))
		z := clampInt(scaleZ(b.Y)-1, 0, maxInt(D-3, 0))
		devices = append(devices, StudioTile{
			ID: fmt.Sprintf("eq-%d", eqCount), Name: label, Kind: "equipment",
			X: x, Z: z, W: 3, D: 3, Color: "#7d8b99", ModelScale: 1,
			Devices: []StudioTile{}, Points: []StudioPoint{},
		})
	}
	if devices == nil {
		devices = []StudioTile{}
	}
	// De-overlap placeholders crudely by nudging right/down.
	for i := range devices {
		for j := 0; j < i; j++ {
			if rectsOverlap(devices[i], devices[j]) {
				devices[i].X = clampInt(devices[j].X+devices[j].W+1, 0, maxInt(W-devices[i].W, 0))
				if rectsOverlap(devices[i], devices[j]) {
					devices[i].Z = clampInt(devices[j].Z+devices[j].D+1, 0, maxInt(D-devices[i].D, 0))
				}
			}
		}
	}
	wsName := name
	note := sh.Note
	if note == "" {
		note = "骨架草稿：尺寸按图纸缩放，房间/设备为占位，请用右边 AI 对话调整"
	}
	factory := StudioFactory{
		Name: name, Description: "由 CAD 图纸导入的骨架草稿（" + sh.Title + "），尺寸为图纸缩放示意，未发布前请核对。",
		CellSize: cellSize, GroundColor: "#68757a", Revision: 1,
		Workshops: []StudioTile{{
			ID: "workshop-1", Name: wsName, Kind: "workshop", AreaKind: "workshop",
			X: 0, Z: 0, W: W, D: D, Color: "#879bab", ModelScale: 1, LocalBounds: true,
			Devices: devices, Points: []StudioPoint{},
		}},
	}
	return factory, note
}

func rectsOverlap(a, b StudioTile) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Z < b.Z+b.D && b.Z < a.Z+a.D
}
func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
