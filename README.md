# 酸奶工厂 3D 数字孪生系统骨架

v1.4.0 后端工厂部署整理：server.py 拆为 app/ 包（bindings/datasource/sim/audit/auth），
配置写口令鉴权（TWIN_ADMIN_TOKEN；Render 未设口令时公网只读）、审计日志、
CSV 点位批量导入（整批校验+复合键 upsert）、Docker/compose 健康检查与数据卷、
工厂部署手册 DEPLOY_FACTORY.md。接口兼容 v1.3.0，304 点位与模拟 MQTT 不变。
v1.3.0 模型展示修复：发酵六罐双排（FER04-06）与灌装五线（FIL02-05）按 304 点位摆出；
8 类参数化模型降饱和重建（节点名不变）；车间密度（灯带/立柱/围栏/地坪分区/货架/冷却塔）；
爆炸图中文部件名+相机适配；AGV 车道移出库门、箱体不穿码垛围栏、总览待机箭头防误报。

总览 → 车间多页系统，GLB/JS/HTML 分离，不再单文件内嵌。原版单文件未改动。

## 启动
```bash
cd yogurt-factory-twin-system
python3 server.py                 # 薄后端：静态文件 + SQLite 配置 API（零依赖，标准库）
# 打开 http://127.0.0.1:8080/index.html ，点位后台 /admin.html
python3 server.py --host 0.0.0.0 --port 8080   # 内网访问
```
不能双击 file:// 打开（fetch GLB/配置会被浏览器拦截），必须 http 服务。
只想静态托管也可以 `python3 -m http.server 8080`，但那样没有数据库，
后台配置只能存浏览器 localStorage（换电脑/清缓存会丢）。
鉴权：查看开放；配置写操作（点位增删改/批量/导入、数据源、恢复默认）按
`TWIN_ADMIN_TOKEN` 控制——设了必须带口令（后台页顶部填），未设时本地/内网可写，
Render 公网未设口令则只读 403（health `authMode=readonly-public`，在 Render
Environment 加 `TWIN_ADMIN_TOKEN` 后重启即恢复可写）。工厂内网部署、备份恢复、
回滚、网络分区与验收清单见 DEPLOY_FACTORY.md。

## 结构
```
index.html            工厂总览（点车间建筑/卡片进车间）
workshop.html?id=     车间页 fermentation|filling|coldstore，点设备看点位，返回总览
admin.html            点位绑定小后台（增删改、CSV 批量导入、备份/恢复、审计日志、口令输入）
server.py             薄后端入口（零依赖）：只做参数解析与组装，启动命令不变
app/                  后端包：bindings（CRUD/导入）/ datasource / sim（模拟MQTT）/
                      auth（口令鉴权）/ audit（审计日志）/ db（SQLite/种子304）/ http_handler（路由/静态/GLB .b64 解码）
DEPLOY_FACTORY.md     工厂内网部署手册（环境变量、备份恢复、回滚、网络分区、真实 broker 接入、验收清单）
Dockerfile / docker-compose.yml  容器部署（数据卷 twin-data、healthcheck、restart；口令走 .env，见 .env.example）
data/twin.db          SQLite 数据库（首次启动自动建表并导入 config 种子，勿手动删；备份=拷贝此文件）
css/app.css
js/vendor/three.bundle.js   Three.js 库（本地，不依赖 CDN）
js/workshops.js       车间/设备布局配置（加车间改这里）
js/scene.js           场景层：原配方（脏色、曝光0.95、只抬不锈钢）、GLB 独立文件加载、拾取、长运行防卡
js/points-registry.js 统一点位注册表（来源=绑定配置）
js/data.js            数据层：mock / MQTT / IoTDB 三驱动，断连回退 mock 明示
js/perf.js            小齿轮运行自检（FPS/资源/堆/降级）
assets/glb/           7 类设备 GLB 独立文件
config/datasource.json 数据源配置（示例，无真实凭据）
config/bindings.json  点位绑定表（304 条（292 唯一），双ID映射）
config/points/        各设备原始点位表（绑定表来源）
tools/sim-publish.py  MQTT 模拟数据发布（明确模拟）
```

## 点位绑定（后台）
双 ID 映射：业务设备 ID（FIL01）↔ 模型节点（FIL01_FillingHead）。
每条绑定：车间/设备ID/模型节点/点位ID/名称/单位/上下限/数据源/MQTT topic/字段路径/别名/IoTDB 路径/行为（value 数值、status-color 状态色、alarm 告警）。
后台保存写入后端 SQLite（`data/twin.db`），关浏览器、换电脑都不丢，车间页刷新生效；
后端不可用时自动回退 localStorage 并在后台明示。导出 JSON 可备份，
覆盖 `config/bindings.json` 后点「恢复默认」即以新文件重新导入数据库。
CSV 批量导入：后台下载模板（`GET /api/bindings/template.csv`）填写后导入
（`POST /api/bindings/import`，CSV 文本或 JSON rows），整批校验（必填、车间/
behavior 枚举、量程 min<max、文件内 pointId+modelNode 复合键重复）通过才入库，
失败返回行号错误清单且不入库；通过后按复合键 upsert。所有配置写操作记审计
日志（SQLite audit 表，谁/何时/动作/点位/旧值/新值，datasource 凭据脱敏），
后台「审计日志」或 `GET /api/audit` 查看最近 200 条。

## 数据源
数据源配置存数据库（首次导入 `config/datasource.json`），API：`GET/PUT /api/datasource`；
改 `mode`：
- `mock`：模拟驱动，页眉标注「模拟数据」。
- `mqtt`：MQTT over WebSocket（内置最小 MQTT 3.1.1 客户端，无需 mqtt.js）。topic 为设备级
  `yogurt/factory/{车间}/{设备}`，一条消息含该设备多点位，绑定 field 填点位短名截取。
- `iotdb`：REST `/rest/v2/query` 轮询 last，测点路径取绑定表 iotdbPath
  （`root.yogurt.factory.{车间}.{设备}.{点位短名}`）。浏览器直连需 IoTDB 开 CORS，生产建议后端代理；auth 现场填，勿提交公开仓库。
真实源连不上/断连自动回退 mock 并在页眉明示，不冒充真实值。

### PLC 多点位消息截取
一条消息含多点位时按绑定表截取，支持：
- 对象映射 `{"FIL01.QTY01":99.1,"CNT01":1234}`（键可用完整点位ID、点位代码或别名）
- 数组 `[{"id":"QTY01","value":98.5,"ts":...}]`
- 嵌套 `{"data":{...}}` / `{"data":[...]}`
- 单点 `{"value":4.2}` 或纯数字（topic 精确到点位时）
- 字段路径：绑定 field 填 `data.weight`、`$.data[0].v` 等简版 JSONPath，从整条消息截取
- 别名：绑定 alias 填 PLC 原始名（如中文名），消息用别名也能匹配
- 设备级 topic（如 `yogurt/factory/filling/FIL01`）发多点，自动匹配其下全部绑定
- 异常字段（非数字/缺失/坏 JSON）跳过不崩；批量更新经注册表 250ms 合并刷新，不每条重绘

### 模拟测试（已实测链路）
```bash
pip install amqtt paho-mqtt playwright   # 测试工具，非系统依赖
# 本地 broker（TCP 18883 + WebSocket 18083），发布模拟数据：
python3 tools/sim-publish.py 127.0.0.1 18883
# datasource.json 改 mode=mqtt、url=ws://127.0.0.1:18083/ 后刷新车间页
```
模拟数据 payload 带 `"sim":true`，明确模拟，非真实工厂数据。IoTDB 本机未装（较重），查询适配用模拟 HTTP 验证。

## 长运行防卡策略
- 渲染帧率上限 30fps；页面不可见暂停渲染。
- 同型号 GLB 克隆共享几何/材质；车间切换是页面跳转，pagehide 时显式 dispose 几何/材质/纹理/渲染器并清理定时器、监听器、数据连接。
- 点位趋势环形缓冲每点限 120 条；MQTT 消息节流合并刷新（250ms）。
- 小齿轮自检面板：FPS、运行时长、几何/纹理/程序计数、JS 堆、降级状态，可手动降级。
- 持续低帧（<18fps 超 15s）自动降级：关阴影、像素比降到 1。
- 未验：24h 真机 soak、真机 GPU 帧率/内存曲线。生产上线前需在目标大屏机器跑 24h 观察自检面板。

## 生产可用判定边界
骨架与链路已自测（见 TEST_REPORT.md），但真实工厂数据源（真实 broker/PLC/IoTDB 实例与账号）、真实工厂布局素材、Windows/大屏真机、24h soak 均未验，不能称完全生产验证。接真实源时：改 datasource.json + 后台核对绑定 topic/路径，先小范围一个车间联调再全厂。

## 本轮扩展（2026-12-24）
- 服务端模拟 MQTT broker：`server.py` 内置 MQTT 3.1.1 over WebSocket（`/mqtt-sim`），每秒按设备 topic
  `yogurt/factory/{车间}/{设备}` 持续发布多点位消息，payload 带 `"sim":true`，页眉明示
  「模拟MQTT持续发布（服务端模拟broker，非真实数据）」；状态查 `/api/sim/status`。接真实 broker 改 datasource 配置。
- 多页面：工厂总览 / 原料预处理 / 发酵 / 灌装包装 / 冷库物流 / CIP·动力 / 单设备爆炸图 / 点位后台，页眉导航互通。
- 产线连通：各区域设备按工艺顺序以不锈钢管道/输送桥连接，物料流动按上游设备状态启停。
- 单设备页 `device.html?ws=&id=`：滑杆爆炸图展开部件，点部件看对应点位值/上下限/状态/趋势。
- 新增 Blender 参数化自建 GLB（`tools/build_models.py` 可复现，无第三方模型/许可证问题）：
  奶仓/巴氏杀菌/均质/锅炉/空压机/冷水机/货车/汽车；总览车辆与厂房按公开绿色工厂风格
  （蓝白厂房、屋顶光伏、超洁净灌装、智能码垛）参考，模拟布局非真实厂区。
- 点位绑定 304 条（292 唯一）（新增原料/动力 38 条），旧库启动自动补入新增种子点位；点位口径已与
  v10 映射表 v2 对齐（设备级 topic、field=点位短名、iotdbPath 带 factory 层），旧库启动时
  按 kv `seed_version` 做一次性迁移，后台已改过的行不覆盖。
- 模型朝向/产线连接全面检查（2026-12-24）：修复新模型部件原点在地面导致电机/风机动画绕原点公转
  （均质电机、空压电机/侧风机、冷水双顶风机改为枢轴原点，`tools/build_models.py` 可复现）；
  冷库蒸发器风机误加到冷水机已去除；辊筒整排合并节点不再翻滚。
  产线按物料形态连接：原料/发酵液体走后侧工艺管道（支管+阀门+输送泵，流向环示意），
  灌装杯子输送→装箱→箱体码垛，冷库箱体输送→码垛托盘站→AGV 车道托盘转运到冷库门（朝向跟随路线），
  动力站走架空公用工程管廊（蒸汽/压缩空气/冷水/CIP 四管+支管下接），不再误连杯子输送线。
