# 工厂内网部署手册（酸奶工厂 3D 数字孪生 v1.4.0）

后端零依赖（Python 3.12 标准库 + SQLite），入口 `python3 server.py`。
当前线上/种子口径：304 条绑定（292 唯一 pointId）、数据源为服务端模拟 MQTT
（`/mqtt-sim`，明确模拟，非真实工厂数据）。接真实源前先读「真实 broker 接入」。

## 1. 部署方式（二选一）

### 方式 A：Docker Compose（推荐，工厂服务器）
```bash
# 1) 把本目录拷到内网服务器（不要带 data/*.db、.env 以外的本机文件）
cd yogurt-factory-twin-system
# 2) 设口令：复制模板后改成自设长口令，.env 不提交仓库、不外发
cp .env.example .env        # 编辑 TWIN_ADMIN_TOKEN=...
# 3) 构建并后台启动
docker compose up -d --build
docker compose ps           # 状态应为 healthy
curl http://127.0.0.1:8080/api/health
# 打开 http://<服务器内网IP>:8080/index.html ，后台 /admin.html
```
数据在命名卷 `twin-data`（容器内 `/app/data/twin.db`，含点位、数据源、审计表），
重建镜像/重启容器不丢；`docker compose down -v` 会删卷，**不要**在生产执行。

### 方式 B：裸机 Python（无 Docker 时）
```bash
cd yogurt-factory-twin-system
export TWIN_ADMIN_TOKEN='自设长口令'        # 写进 systemd EnvironmentFile 或启动脚本，勿写进仓库
python3 server.py --host 0.0.0.0 --port 8080 --db data/twin.db
```
长期运行建议用 systemd 托管（`Restart=on-failure`、独立低权限用户、只给
`data/` 目录写权限），或 Windows 任务计划/服务；大屏机器只开浏览器访问，
不要在同一台大屏机上裸跑无口令服务对全网段开放。

## 2. 环境变量

| 变量 | 默认 | 说明 |
|---|---|---|
| `HOST` / `PORT` | `127.0.0.1` / `8080` | 监听地址/端口（Render 由平台注入 `PORT`） |
| `TWIN_DB` | `data/twin.db` | SQLite 文件路径，持久化卷挂载点下 |
| `TWIN_ADMIN_TOKEN` | 未设 | **配置写口令**。设了之后点位增删改/批量/导入、数据源改、恢复默认、审计查看都必须带口令（后台页顶部填，或请求头 `X-Twin-Token` / `Authorization: Bearer`） |
| `TWIN_VIEW_TOKEN` | 未设 | 可选查看口令。未设=查看开放（默认，大屏前端不带口令）。一旦设置，`GET /api/bindings`、`/api/datasource`、模板下载需带 view 或 admin 口令——大屏页面本身不带口令会读不到点位，**仅当反向代理能为大屏注入 `X-Twin-Token` 头时才启用** |
| `RENDER` | 平台注入 | 检测到 Render 且未设 `TWIN_ADMIN_TOKEN` 时自动公网只读（见下） |

### 鉴权规则（health 的 `authMode` 可查当前模式）
- `admin-token`：已设 `TWIN_ADMIN_TOKEN`，写操作必须带对口令，审计记 `admin`。
- `open-local`：未设口令且不在 Render，本地/内网默认可写，审计记
  `anonymous-local`。方便验收，但内网正式部署仍建议设口令——同网段任何人
  都能改点位。
- `readonly-public`：在 Render 且未设口令，写操作一律 403（查看开放），
  避免公网任何人改点位。恢复可写：在 Render 控制台该服务
  Environment 添加 `TWIN_ADMIN_TOKEN` → 保存后服务重启 → 后台页顶部填
  同一口令即可，不会被锁死。
- 口令只存浏览器 `sessionStorage`（关标签页即清），不落库、不进审计
  （审计里的 datasource 密码/auth 类字段自动脱敏为 `***`）。
- `/api/health` 始终开放（健康检查用，只含计数、版本与鉴权模式）。

## 3. 日常配置操作

- 点位维护：`/admin.html` 单行保存/取消、批量启停/改数据源、导出备份、
  从备份恢复（整表覆盖，先确认）。
- CSV 批量导入：后台「下载导入模板」→ 按模板填 → 「CSV批量导入」。
  规则：复合键 `pointId+modelNode` 唯一（同 pointId 可挂多模型节点）；
  必填 workshop/deviceId/modelNode/pointId/name；workshop 只能是
  `raw/fermentation/filling/coldstore/utility`；behavior 只能是
  `value/status/alarm`；量程必须 `min<max`；文件内复合键重复报错。
  **整批校验通过才入库**，任一行有错整批不入库并报行号；通过后按复合键
  upsert（已有更新保留 id/sort，新行追加）。接口：
  `POST /api/bindings/import`（CSV 文本，或 JSON `{"rows":[...]}` /
  `{"csv":"..."}`），模板 `GET /api/bindings/template.csv`。
- 审计日志：后台「审计日志」或 `GET /api/audit`（最近 200 条，需配置口令
  或本地未设口令），记谁/何时/动作/点位ID/旧值/新值。排查「谁改了点位」
  先看这里。

## 4. 备份与恢复

备份对象就是 SQLite 一个文件（含 WAL，拷贝时注意一致性）：
```bash
# Compose 部署：在线备份（推荐，sqlite3 .backup 保证一致）
docker compose exec twin python3 -c \
  "import sqlite3;sqlite3.connect('/app/data/twin.db').backup(sqlite3.connect('/tmp/twin-backup.db'))"
docker compose cp twin:/tmp/twin-backup.db ./twin-backup-$(date +%F).db
# 裸机部署：同理把路径换成本地 data/twin.db；或停服后直接拷贝 twin.db（连 -wal/-shm 一起）
```
另建议定期在后台「导出备份」留一份 bindings JSON（与库备份互为冗余）。
恢复：停服 → 用备份文件覆盖 `data/twin.db`（删掉旧的 `-wal`/`-shm`）→
启服 → 查 `/api/health` 的 bindings 数与 `authMode` → 后台抽查点位。
只恢复点位表时可用后台「从备份恢复」导入 JSON（整表覆盖，记审计）。

## 5. 升级与回滚

升级：先按上节备份库 → 拉新代码 → `docker compose up -d --build`
（裸机则换代码重启）。启动时自动建新表/补种子新增行，不覆盖后台已改行；
`seed_version` 迁移只对齐旧式 topic 存量行。
回滚：切回旧代码版本重建/重启；若新版本改过库结构且旧代码不兼容，
停服后用升级前备份覆盖 `twin.db` 再启旧版。回滚后同样查 health 计数
（304/292 或现场实际数）与五页打开情况。
Render 验收环境免费档磁盘临时，重启回种子 304 属预期；正式数据以工厂
内网部署为准，不要把 Render 当生产库。

## 6. 网络分区建议

- 大屏/车间终端网段：只允许访问孪生服务 8080（或反向代理 443），
  不直连 PLC/broker/IoTDB。
- 孪生服务所在服务器：出方向只放行到真实 broker（MQTT over WebSocket
  端口）或 IoTDB REST 端口；入方向只放行大屏网段 + 运维跳板机。
- 配置后台 `/admin.html` 与写接口：靠 `TWIN_ADMIN_TOKEN` + 网段限制
  双控；能加反向代理（Nginx 等）做 TLS 与 IP 白名单更好，口令不要走
  明文公网。孪生服务本身不做 TLS，公网暴露必须经代理。
- 真实 broker/IoTDB 凭据只填现场数据源配置，勿提交公开仓库；
  数据源配置存库里，库备份文件按内部资料保管。

## 7. 真实 broker / IoTDB 接入（替换模拟）

当前默认 `mode=mqtt`、url=`/mqtt-sim` 是服务端模拟 broker（payload 带
`"sim":true`，页眉明示模拟）。接真实源：
1. 先单车间联调：后台核对该车间绑定 topic（设备级
   `yogurt/factory/{车间}/{设备}` 一包多点、field=点位短名）或
   iotdbPath（`root.yogurt.factory.{车间}.{设备}.{点位短名}`）。
2. 改数据源配置（`PUT /api/datasource`，需口令）：mqtt 模式把
   `mqtt.url` 改为现场 broker 的 WebSocket 地址、去掉 `simulated`、
   填现场账号；iotdb 模式填 `iotdb.baseUrl` 与 auth（浏览器直连需
   IoTDB 开 CORS，生产建议经后端/代理转发）。
3. 刷新车间页确认页眉不再显示模拟、数值随现场变化、断连时回退提示
   正常；再逐步扩到全厂。真实值与模拟值不要混在一个画面里不标注。
4. 未验项（如实标注）：真实 broker/PLC/IoTDB 实例、真实工厂布局、
   大屏真机帧率与 24h/72h 长运行，均需现场验收后才能称生产验证。

## 8. 验收清单（每次部署/升级后过一遍）

- [ ] `GET /api/health`：`ok=true`、bindings/uniquePoints 与预期一致
      （种子 304/292）、`authMode` 符合预期（内网建议 `admin-token`）
- [ ] 五页 200 且能打开：总览 `/index.html`、车间
      `/workshop.html?id=filling`（及其余车间）、设备爆炸图
      `/device.html`、后台 `/admin.html`
- [ ] 未带口令写操作被拒（设口令时 403；Render 未设口令时
      `readonly-public` 403），带口令保存一行成功
- [ ] 后台审计日志能看到刚才的写操作（actor/动作/点位正确）
- [ ] CSV 模板能下载；故意导入一行坏数据被整批拦下且计数不变
- [ ] 数据源模式与页眉标注一致（模拟就明示模拟，真实源断连有回退提示）
- [ ] 备份文件已生成且能恢复（至少在测试机验一次恢复流程）
- [ ] 容器/服务重启后数据仍在（Compose 卷或 `TWIN_DB` 路径正确）
