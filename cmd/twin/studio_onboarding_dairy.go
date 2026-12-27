package main

import (
	"math"
	"strings"
)

// A richer, deliberately fictional dairy plant. Public dairy-processing
// handbook chapters inform the generic equipment categories only; all visual
// assets are existing original Blender models. No actual process sequence,
// safety layout, equipment vendor specifications, facility or data is depicted.
const onboardingDairyDescription = "虚构乳品教学样板：生产、公共工程和仓储三个区域，16 台通用教学设备。模型、房间尺寸、设备位置与路线均为可编辑的示意假设，不代表实际工厂、工程设计、安全通道、实际工艺连接、产能或实时数据。永久保持示意标识；真实厂区须另建空白工程并使用经批准的现场资料。"

func onboardingDairyFactory(req studioOnboardingRequest) (StudioFactory, *StudioVisitConfig) {
	f := StudioFactory{ID: "sample-dairy-" + req.RequestID, Name: strings.TrimSpace(req.Name), Description: onboardingDairyDescription, Revision: 1, CellSize: req.CellSize, GroundColor: "#87958e", GroundTexture: studioConcreteTexture, Workshops: []StudioTile{}}
	templates := map[string]StudioTemplate{}
	for _, t := range standardStudioTemplates() {
		templates[strings.TrimPrefix(t.ID, "builtin:")] = t
	}
	type position struct {
		stem, purpose string
		x, z          int
	}
	purposes := map[string]string{}
	cell := func(m float64) int { return max(1, int(math.Ceil(m/req.CellSize))) }
	gap := cell(6)
	workshop := func(id, name, stem, purpose string, x, z int, w, d float64, ps []position) StudioTile {
		t := StudioTile{ID: "sample-dairy-" + id, Name: "示意" + name, Kind: "workshop", X: x, Z: z, W: cell(w), D: cell(d), Color: "#728888", Model: "builtin:" + stem, ModelScale: 1, Devices: []StudioTile{}, Points: []StudioPoint{}}
		purposes[t.ID] = purpose
		for _, p := range ps {
			b := templates[p.stem].Tile
			// Use 1m local workshop cells; copy only dimension and model fields,
			// never the template simulation points or default measurement values.
			dev := StudioTile{ID: "sample-dairy-" + p.stem, Name: "示意" + b.Name, Kind: "equipment", X: p.x, Z: p.z, W: b.W, D: b.D, Color: b.Color, Model: b.Model, ModelScale: 1, Devices: []StudioTile{}, Points: []StudioPoint{}}
			t.Devices = append(t.Devices, dev)
			purposes[dev.ID] = p.purpose
		}
		return t
	}
	a := workshop("production", "乳品生产车间", "factorybuilding", "第1站：认识原料暂存、乳品加工与包装。稳定的流体输送与处理是将原料变为待包装产品的基础；下一站了解这些设备通常依赖的公用工程。", 0, 0, 32, 18, []position{
		{"silo", "原料仓为液体暂存提供空间，帮助把收料与后续加工衔接起来。该模型不代表实际容量。", 2, 2},
		{"sanitaryskid", "卫生泵和阀门用于输送与分配乳品液体；适宜的卫生设计有助于减少污染风险。", 8, 2},
		{"homogenizer", "均质设备常用于使乳品中的脂肪颗粒分布更均匀，有助于改善口感和稳定性。", 14, 2},
		{"pasteurizer", "板式热处理设备使液体进行温度交换，乳品处理常利用温度控制改善食品安全与品质。", 19, 2},
		{"fermenter", "发酵罐为发酵乳品提供受控的容器环境，帮助形成特定风味和质地。", 25, 2},
		{"filler", "灌装机将产品分装到包装容器中，便于后续储存和运输。", 19, 10},
		{"conveyor", "输送设备将包装或物料在工序之间转运，减少重复搬运。", 10, 10},
	})
	b := workshop("utilities", "公共工程车间", "energybuilding", "第2站：认识供热、冷却、压缩空气与清洗为何重要。公用工程为制造过程提供必要条件；下一站了解包装成品通常怎样进入储存与物流。", a.W+gap, 0, 24, 16, []position{
		{"boiler", "锅炉提供通用热能，乳品加工及清洗等环节可能需要稳定的热量。", 2, 2},
		{"aircompressor", "空压机提供压缩空气，可用于支持某些工业设备的气动部件。", 9, 2},
		{"chiller", "冷却机组帮助带走设备或介质的热量，温度控制对乳品品质保存很重要。", 15, 2},
		{"cipdualskid", "原位清洗模块用于在不拆卸部分设备的情况下支持清洗，有助于维护卫生。本示意不是操作指引。", 2, 9},
		{"platecoolerskid", "板式换热模块帮助两种介质隔开流动并交换热量，可用于加热或冷却环节。", 11, 9},
	})
	c := workshop("warehouse", "冷链仓储车间", "warehousebuilding", "第3站：认识冷藏、托盘存放与搬运。包装完成的产品通常需要妥善储存和转运，保障交付过程中的品质；三站到此形成完整教学故事。", 0, max(a.D, b.D)+gap, 30, 20, []position{
		{"coldstore", "冷藏空间有助于维持需要低温储存的物品品质。实际温度与储存要求待现场确认。", 2, 2},
		{"palletrack", "托盘货架有助于分类存放和利用仓库垂直空间，实际承载能力不能从此模型判断。", 13, 2},
		{"palletizer", "码垛设备将包装物品排列到托盘上，便于后续集中搬运。", 13, 10},
		{"agv", "自动搬运车辆可以在适当的场地运输货物。本示意不代表实际车道或调度方案。", 22, 10},
	})
	f.Workshops = []StudioTile{a, b, c}
	v := &StudioVisitConfig{Revision: 1, Title: f.Name + "｜乳品教学示意导览", Intro: "欢迎参观通用乳品教学园区。依次了解生产加工、公用工程和冷链仓储，认识它们通常怎样协同。可按推荐路线参观，也可点击建筑自由探索。此园区为虚构示意，无实际工艺连接或运行数据。", Illustrative: true, GroundTexture: true, Stops: []StudioVisitStop{}, Route: []string{a.ID, b.ID, c.ID}}
	// Approvals are drafts only. Every device and parent can be explicitly
	// reviewed, and only the three chosen workshop stops make up the route.
	stop := func(t StudioTile) StudioVisitStop {
		return StudioVisitStop{ID: t.ID, Name: t.Name, Purpose: purposes[t.ID], Intro: "原创建模示意，非实际设备、厂商资料或工程测量。", Illustrative: true}
	}
	for _, w := range f.Workshops {
		v.Stops = append(v.Stops, stop(w))
		for _, d := range w.Devices {
			v.Stops = append(v.Stops, stop(d))
		}
	}
	return f, v
}
