package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type StudioTemplate struct {
	ID, Name, Category, ModelName, Description, Origin string
	WidthMeters, DepthMeters                           float64
	Tile                                               StudioTile
	Available                                          bool
	Area                                               bool `json:",omitempty"`
}

func (s *Server) initStudioTemplates() error {
	_, e := s.db.Exec("CREATE TABLE IF NOT EXISTS studio_templates(id TEXT PRIMARY KEY,name TEXT NOT NULL,category TEXT NOT NULL,document TEXT NOT NULL)")
	return e
}
func tplPoint(id, name, unit, node string, min, max, base float64) StudioPoint {
	return StudioPoint{ID: id, Name: name, Unit: unit, Node: node, Source: "simulate", Min: min, Max: max, Base: base, PeriodSec: 20, AlarmEnabled: true, AlarmLow: min, AlarmHigh: max}
}
func standardStudioTemplates() []StudioTemplate {
	makeTpl := func(model, name, category, number string, w, d float64, points ...StudioPoint) StudioTemplate {
		return StudioTemplate{ID: "builtin:" + model, Name: name, Category: category, ModelName: number, Description: "自建设备外形与语义节点；尺寸及点位为可编辑的模拟设计默认值，非厂家实测规格。", Origin: "builtin", WidthMeters: w, DepthMeters: d, Available: true, Tile: StudioTile{ID: "prototype", Name: name, Kind: "equipment", W: int(math.Ceil(w)), D: int(math.Ceil(d)), Model: "builtin:" + model, Color: "#84959b", ModelScale: 1, Roughness: .58, Metalness: .28, Points: points}}
	}
	visual := func(model, name, category, number string, w, d float64) StudioTemplate {
		t := makeTpl(model, name, category, number, w, d)
		t.Description = "参考公开工业实物形态自行 Blender 建模，仅为通用设备示意；尺寸是可编辑建模假设，不是厂商规格或实际现场。未接入点位。"
		t.Tile.Points = []StudioPoint{}
		return t
	}
	return []StudioTemplate{
		visual("sanitaryskid", "卫生泵阀工艺撬", "生产设备", "SKID 通用卫生流程", 3.6, 2.2),
		visual("cip-realistic", "CIP 清洗站（工业细节版）", "生产设备", "CIP 通用工业示意", 5.2, 1.7825),
		visual("cipdualskid", "双罐 CIP 清洗模块", "公共工程", "CIP 通用双罐", 4.6, 2.5),
		visual("platecoolerskid", "板式换热循环模块", "公共工程", "HX 通用循环", 4, 2.3),
		visual("palletrack", "三层托盘货架", "厂内物流", "RACK 通用托盘货架", 5.6, 1.405),
		makeTpl("fermenter", "不锈钢发酵罐", "生产设备", "FER 通用罐", 3, 3, tplPoint("temp", "罐内温度", "℃", "FER01_TempProbe", 30, 45, 38), tplPoint("level", "液位", "%", "FER01_LevelGauge", 20, 90, 60), tplPoint("pressure", "罐内压力", "kPa", "FER01_PressureGauge", 0, 200, 75)),
		makeTpl("silo", "原料奶仓", "生产设备", "SIL 通用仓", 4, 4, tplPoint("level", "液位", "%", "SIL01_LevelGauge", 10, 95, 55), tplPoint("speed", "搅拌转速", "rpm", "SIL01_AgitatorMotor", 0, 120, 60)),
		makeTpl("pasteurizer", "板式巴氏杀菌机", "生产设备", "PAS 通用板式", 4, 2, tplPoint("temp", "出料温度", "℃", "PAS01_PlatePack", 65, 95, 78), tplPoint("flow", "流量", "L/min", "PAS01_Pump", 0, 120, 65)),
		makeTpl("homogenizer", "均质机", "生产设备", "HOM 通用", 3, 2, tplPoint("pressure", "均质压力", "MPa", "HOM01_GaugePanel", 0, 30, 18), tplPoint("speed", "电机转速", "rpm", "HOM01_Motor", 0, 1800, 1200)),
		makeTpl("filler", "自动灌装机", "包装产线", "FIL 通用灌装", 6, 3, tplPoint("rate", "灌装速度", "件/min", "FIL01_FillingHead", 20, 160, 100), tplPoint("weight", "检重", "g", "FIL01_Checkweigher", 90, 110, 100)),
		makeTpl("conveyor", "输送机", "包装产线", "CON 通用带式", 6, 2, tplPoint("speed", "带速", "m/s", "CON01_Belt", 0, 2, 1), tplPoint("current", "驱动电流", "A", "CON01_DriveMotor", 0, 12, 6)),
		makeTpl("palletizer", "机器人码垛站", "包装产线", "PAL 通用机器人", 4, 4, tplPoint("cycles", "码垛频率", "次/min", "PAL01_Gripper", 0, 20, 10), tplPoint("angle", "关节角度", "°", "PAL01_UpperArm", 0, 180, 90)),
		makeTpl("agv", "AGV 运输车", "厂内物流", "AGV 通用搬运", 2, 2, tplPoint("battery", "电量", "%", "AGV01_Battery", 15, 100, 75), tplPoint("speed", "行驶速度", "m/s", "AGV01_DriveWheels", 0, 2, 1)),
		makeTpl("truck", "物流货车", "厂内物流", "TRUCK 通用", 9, 3, tplPoint("load", "载荷", "%", "TRUCK_Cargo", 0, 100, 70), tplPoint("speed", "速度", "km/h", "TRUCK_Wheels", 0, 30, 12)),
		makeTpl("car", "厂区车辆", "厂内物流", "CAR 通用", 5, 2, tplPoint("speed", "速度", "km/h", "CAR_Wheels", 0, 25, 10), tplPoint("battery", "电量示意", "%", "CAR_Body", 10, 100, 70)),
		makeTpl("coldstore", "冷库", "冷链设备", "CLD 通用库", 8, 6, tplPoint("temp", "库内温度", "℃", "CLD01_TempProbe", 2, 6, 4), tplPoint("fan", "蒸发器状态", "%", "CLD01_Evaporator", 0, 100, 80)),
		makeTpl("chiller", "冷水机组", "公共工程", "CHL 通用冷机", 4, 3, tplPoint("temp", "出水温度", "℃", "CHL01_Evaporator", 3, 12, 7), tplPoint("speed", "风机转速", "rpm", "CHL01_Fan", 0, 1500, 900)),
		makeTpl("aircompressor", "空气压缩机", "公共工程", "AIR 通用", 3, 2, tplPoint("pressure", "储气压力", "MPa", "AIR01_Tank", 0, .9, .65), tplPoint("current", "电机电流", "A", "AIR01_Motor", 0, 50, 30)),
		makeTpl("boiler", "热水锅炉", "公共工程", "BOI 通用", 5, 3, tplPoint("temp", "壳体温度示意", "℃", "BOI01_Shell", 20, 95, 70), tplPoint("load", "燃烧负荷示意", "%", "BOI01_Burner", 0, 100, 55)),
		makeTpl("cip", "CIP 清洗站", "公共工程", "CIP 通用", 6, 4, tplPoint("temp", "热水罐温度", "℃", "CIP01_HotWaterTank", 20, 90, 65), tplPoint("flow", "清洗流量", "L/min", "CIP01_PumpSet", 0, 160, 80)),
	}
}
func (s *Server) templateAvailable(t StudioTemplate) bool {
	if t.Tile.Model == "" || s.studioAssetKind(t.Tile.Model) != "model" {
		return false
	}
	if strings.HasPrefix(t.Tile.Model, "builtin:") {
		stem := strings.TrimPrefix(t.Tile.Model, "builtin:")
		p := filepath.Join(s.root, "assets", "glb", stem+".glb")
		if _, e := os.Stat(p); e != nil {
			if _, e = os.Stat(p + ".b64"); e != nil {
				return false
			}
		}
	}
	return t.Tile.Texture == "" || s.studioAssetKind(t.Tile.Texture) == "texture"
}

// studioAreaTemplateType constrains reusable user-uploaded areas to actual 3D
// building or linear infrastructure geometry. Other legacy scene kinds are not
// implicitly allowed in this library.
func studioAreaTemplateType(kind string) (building, linear bool) {
	switch kind {
	case "workshop", "energy", "warehouse", "coldstore", "office":
		return true, false
	case "piperack", "trestle", "road", "fence", "wall", "gate":
		return false, true
	}
	return false, false
}
func validateStudioAreaTemplate(t StudioTemplate) error {
	b, l := studioAreaTemplateType(t.Tile.AreaKind)
	if t.Tile.Kind != "workshop" || (!b && !l) {
		return errors.New("请选择有效的区域模板类型")
	}
	if len(t.Tile.Devices) > 0 || len(t.Tile.Points) > 0 || len(t.Tile.Connections) > 0 || t.Tile.DataTag != nil || t.Tile.Flat || t.Tile.LegacyDeviceID != "" || t.Tile.NativeModel || t.Tile.SimMode != "" || t.Tile.SimCycleSec != 0 || t.Tile.SimSeed != 0 {
		return errors.New("区域模板只含三维几何，不得包含设备、点位、连接、旧设备标识、数据标签或模拟配置")
	}
	if t.Tile.LocalBounds && !b {
		return errors.New("仅建筑区域可启用车间内部边界")
	}
	if l && (math.Max(t.WidthMeters, t.DepthMeters) > 512 || math.Min(t.WidthMeters, t.DepthMeters) > 64) {
		return errors.New("线性区域模板最长512米、横向最宽64米")
	}
	return nil
}

// Uploaded and built-in area assets are actual locally validated GLB bytes.
// Check stored metadata before materializing BLOB; studioSlots bounds heavy work.
func (s *Server) studioAreaTemplateModelValid(id string) bool {
	if s.studioAssetKindBuiltin(id) {
		_, mime, body, e := s.portableBuiltinBytes(id)
		return e == nil && mime == "model/gltf-binary" && s.studioAssetQuality(id, body) == nil
	}
	var body []byte
	var size int
	if e := s.db.QueryRow("SELECT size,body FROM studio_assets WHERE id=? AND kind='model' AND mime='model/gltf-binary' AND size BETWEEN 20 AND ? AND length(body)=size", id, studioMaxAsset).Scan(&size, &body); e != nil || len(body) != size {
		return false
	}
	return s.studioAssetQuality(id, body) == nil
}
func (s *Server) studioTemplateRoute(w http.ResponseWriter, r *http.Request) {
	if e := studioWriteAccess(r); e != nil {
		deny(w, e)
		return
	}
	switch r.Method {
	case http.MethodGet:
		out := standardStudioTemplates()
		for i := range out {
			out[i].Available = s.templateAvailable(out[i])
		}
		rows, e := s.db.Query("SELECT document FROM studio_templates ORDER BY name LIMIT 100")
		if e != nil {
			errJSON(w, 500, "模板读取失败")
			return
		}
		defer rows.Close()
		// Read rows completely before checking referenced assets, avoiding connection recursion.
		custom := []StudioTemplate{}
		for rows.Next() {
			var raw string
			if e = rows.Scan(&raw); e != nil {
				rows.Close()
				errJSON(w, 500, "模板读取失败")
				return
			}
			var t StudioTemplate
			if json.Unmarshal([]byte(raw), &t) != nil {
				rows.Close()
				errJSON(w, 500, "模板数据损坏")
				return
			}
			custom = append(custom, t)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			errJSON(w, 500, "模板读取失败")
			return
		}
		for _, t := range custom {
			t.Available = s.templateAvailable(t)
			out = append(out, t)
		}
		writeJSON(w, 200, map[string]any{"templates": out})
	case http.MethodPost:
		var t StudioTemplate
		if e := studioReadJSON(w, r, &t); e != nil {
			errJSON(w, 400, e.Error())
			return
		}
		if !studioName(t.Name, 80) || !studioName(t.Category, 40) || utf8.RuneCountInString(t.ModelName) > 80 || utf8.RuneCountInString(t.Description) > 500 || t.WidthMeters < .1 || t.WidthMeters > 6400 || t.DepthMeters < .1 || t.DepthMeters > 6400 || math.IsNaN(t.WidthMeters+t.DepthMeters) {
			errJSON(w, 400, "名称、分类、型号、说明或标准尺寸无效")
			return
		}
		if t.Area && isRender() {
			errJSON(w, 403, "Public demo uses built-in areas only")
			return
		}
		if t.Area {
			if e := validateStudioAreaTemplate(t); e != nil {
				errJSON(w, 400, e.Error())
				return
			}
		} else if len(t.Tile.Devices) > 0 || t.Tile.Kind == "workshop" {
			errJSON(w, 400, "仅可保存单个设备为模板；区域请使用区域模板")
			return
		}
		if !s.templateAvailable(t) {
			errJSON(w, 400, "请选择存在的 GLB 模型和贴图")
			return
		}
		if t.Area {
			select {
			case studioSlots <- struct{}{}:
			default:
				errJSON(w, 429, "模型校验繁忙，请稍后重试")
				return
			}
			valid := s.studioAreaTemplateModelValid(t.Tile.Model)
			<-studioSlots
			if !valid {
				errJSON(w, 422, "区域模板的 GLB 模型未通过安全校验，请重新上传或选择有效模型")
				return
			}
		}
		t.ID = ""
		t.Origin = "custom"
		t.Available = true
		t.Tile.ID = "prototype"
		if !t.Area {
			t.Tile.Kind = "equipment"
		}
		t.Tile.X = 0
		t.Tile.Z = 0
		t.Tile.Name = t.Name
		t.Tile.W = 1
		t.Tile.D = 1
		f := StudioFactory{Name: "template", CellSize: 1, GroundColor: "#889999", Workshops: []StudioTile{t.Tile}}
		if e := s.validateStudio(&f); e != nil {
			errJSON(w, 400, e.Error())
			return
		}
		id, e := studioID()
		if e != nil {
			errJSON(w, 500, "模板 ID 生成失败")
			return
		}
		t.ID = "custom-" + id
		raw, _ := json.Marshal(t)
		if len(raw) > 64<<10 {
			errJSON(w, 400, "模板配置超出 64 KiB")
			return
		}
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		if !studioAccountRecheck(w, r) {
			return
		}
		var count int
		if e = s.db.QueryRow("SELECT count(*) FROM studio_templates").Scan(&count); e != nil && !errors.Is(e, sql.ErrNoRows) {
			errJSON(w, 500, "模板数量读取失败")
			return
		}
		if count >= 100 {
			errJSON(w, 409, "自定义模板上限100")
			return
		}
		tx, e := s.db.Begin()
		if e != nil {
			errJSON(w, 500, "无法开始事务")
			return
		}
		defer tx.Rollback()
		if _, e = tx.Exec("INSERT INTO studio_templates VALUES(?,?,?,?)", t.ID, t.Name, t.Category, string(raw)); e != nil {
			errJSON(w, 500, "模板保存失败")
			return
		}
		if e = studioAudit(tx, r, "create-template", t.ID, 0, 0); e != nil {
			errJSON(w, 500, "审计失败，模板未提交")
			return
		}
		if e = tx.Commit(); e != nil {
			errJSON(w, 500, "模板未提交")
			return
		}
		writeJSON(w, 201, t)
	default:
		errJSON(w, 405, "不支持的方法")
	}
}
