# Studio 1.4 维护与归档部署补充（优先于旧示例）

Windows建议本目录执行 .\start-platform.ps1 -Visit -Db <独立库>。正式无模拟值、本机127.0.0.1。两个不同的强随机恢复/查看口令；负责人在工作台「访问口令」录入恢复口令后「账号管理」建立1–3名维护账号，密码至少12字符、最多128字节，不能与恢复/查看口令相同。每人从「维护账号登录」日常操作，服务进程重启需重新登录。账号登录要求本机直连或真实HTTPS。实际TLS终止反代只有经IT批准、严格剥离外来转发头并隔离后端时才可显式 TWIN_ACCOUNT_TRUST_HTTPS_PROXY=1；本轮未实测现场网络反代。不开放LAN或注册服务。旧无口令模式仅本机兼容开发。

历史归档：恢复管理员进入「平台运维 → 审核与归档历史」，预览保护/选择范围，明确确认后实际生成并验证完整实例快照及相邻manifest。存放数据库同级release-archives，含全部私有资料、账号密码哈希和上传模型；必须本地ACL保护，不可作为工程包外发。单快照768MiB/目录4GiB/24个文件，磁盘余量不足或异常保守拒绝，无自动删除。归档释放40版/128MiB逻辑历史预算；运行SQLite物理文件不自动缩小。响应丢失只读刷新历史，勿自动重复提交。核对 Get-FileHash SHA256 和manifest，使用同冻结软件及内置资源，studio-maint verify --src <archive.db> 和 studio-maint restore --src <archive.db> --out <全新不同db> 独立恢复，不覆盖在线库，不自动让旧版运行或恢复现行访客审批。旧Schema4不能直接打开Schema5，先备份验证。实际现场、长测、真实数据/AI仍为独立门禁，旧固定V1.0长测不代表1.4。

## 1.4 Windows正式入口与账号归属

最终用户统一在 D:\yili\code\3D（原目录合并完成后）打开 PowerShell；当前目录下执行 .\start-platform.ps1 -Visit -Db .\data\studio.db ，仅选择独立新库或已安全升级并批准的实例库。脚本提示分别输入强恢复口令及不同查看口令并打印本机地址。负责人用恢复口令进入「访问口令」→「账号管理」创建维护账号（英文账号、显示名、密码≥12字符且与恢复/查看口令不同）；维护者从「维护账号登录」进入，右上显示当前签名。以后在工厂项目卡/组态对象属性查看创建人和时间。重设/停用/退出后旧会话不能继续保存，既有已提交结果不回滚；历史缺身份的记录明确未知。既有账号库缺恢复口令启动拒绝，须重新正确配置。查看者仅使用业务查看口令或独立批准参观链接。日常维护者同权，不使用共享恢复口令冒充个人。实际TLS/访问控制由厂方IT部署前审核。

## 1.4 历史归档、私有保管和恢复

运营负责人确认有经批准的本地磁盘ACL、独立备份介质和足够空间，再进入「平台运维 → 审核与归档历史」。按目标工厂只选可归档旧版（当前运行、访客引用和最近备用受保护），生成预览、复核精确选中历史及预计备份，勾选“私有实例数据保管”后按「确认核验并归档」。仅核验和事务成功才释放逻辑容量；错误/超时从归档状态重查，切勿重放。核验后把已批准的数据库及相邻manifest复制到经批准独立维护介质，必须保留同版本软件及内置资源清单。SHA256不一致、核验失败、本地磁盘不足或未经批准，禁止覆盖在线数据库或替换实例。快照数据库含内部资料/账号密码哈希；不HTTP提供下载，不作为跨厂工程包外发；目录预算4GiB/24文件、单份768MiB。不能把释放40历史逻辑容量当作立即缩小物理数据库；没有自动删除。

维护机 PowerShell 示意（变量必须填真实获准归档路径和全新不同恢复路径）：
- Get-FileHash -LiteralPath $snapshot -Algorithm SHA256，与清单/归档记录比对。
- .\studio-maint.exe verify --src $snapshot，核对Integrity、Schema及SHA。
- .\studio-maint.exe restore --src $snapshot --out $restored，拒绝覆盖已有数据；再用 .\start-platform.ps1 -Visit -Db $restored -Port 18081 在审批的独立空闲回环端口演练。检查历史版本、已发布业务/访客批准、实际本地模型/纹理，完成即停止恢复实例。旧版运维归档不自动恢复到在线当前项目。
- 每厂迁移只用授权后的工程包（不含账号/源创建归属/旧审批）或明确批准的完整私有一致备份（用于同厂灾备）；两者不能混用。

# 历史说明：Studio 1.3 部署补充

Schema4为AI应用/撤销持久最小回执加表；保留旧1.2源码及程序在独立备份，先真实一致性快照、干净目录恢复升级，旧版拒绝打开未来库，不覆盖运行进程。回执7日/1000条有界、重启可确认结果但不恢复撤销快照，不存prompt/Key/原模型输出；禁止重放写。公网/内网真实部署须另行IT许可、强口令与实际TLS/合法Host同源，沿用1.2安全边界；不部署开放无口令反代。

动态上传资源与批准/运行素材共4读槽，12秒专用响应期限、繁忙429，不影响正常健康/业务，客户端有限重试再降级。单厂最多40版本、全局历史128MiB和资产512MiB/500件，80%预警、备份卷和数据库本地卷空间可见；守护最近已核验/故障/过期有界报告，备份空间不足不盲目启动新备份，不自动删除历史/备份。用维护工具核验备份并授权复制/隔离恢复，超过版本上限需管理员人工审查归档策略，本版无自动释放历史的删除功能。详见 STUDIO_README 和 STABILITY_RUNBOOK。乳品3车间16设备3站及新园区装饰是永久教学示意，实际尺寸/用途、真实生产数据和现场72h未验证。固定1.0长测不是1.3验收。

# 历史说明：Studio 1.2 部署补充

仍单厂单实例、Go/SQLite/Three.js/本地Blender MCP 可选。正式默认 production、没有模拟值。第三通用乳品样板入口只提供永久标记的非实际厂教学数据；创建样板不自动发布，工厂真实建厂用空白入口。1.2 Schema3不变；升级仍先一致性备份、离线干净目录核验SHA、恢复到独立库并实测，不能覆盖在运行的程序或把旧审批复制到他厂。AI选区与本地上传模型由管理员审查同意外发最小别名及几何，回执最长20分钟同4候选共享内存，丢响应先只读查询，过期/重启未知则刷新当前草稿，不能重复提交。无AI或Blender不影响正常运行。

可选回环合成协议仅明确 Demo 与 TWIN_STUDIO_MOCK_HTTP_PORT 数字端口共同启用；不要在真实生产配置中设置。固定 GET 路径，无写功能、无外部/真实设备网络目标；失败不伪造在线或回退，正式即使残留配置也不请求。检查 health.studioAcquisition 与运行状态分别理解。模拟源测试见 tools/studio-http-mock-smoke.cjs，部署包无需Node，测试源码不随默认运行目录发布。固定1.0独立72h不计入1.2、真实现场；实际工厂素材未提供，目标设备/现场IT/LAN/用户/生产72h待验。


# Studio 1.1 部署补充（优先于旧示例说明）

Windows默认回环，按 STUDIO_README.md 使用 `tools/build-studio-offline.ps1 -OutputDir <源外全新目录>` 可生成干净离线运行目录，必要前端/EXE与真实审核资产逐件SHA，空合成旧示例种子，不带正式数据/凭据/审批；实际生产仍需厂方IT安全配置、独立管理员/业务查看口令和目标环境授权。AI布局助手仅管理侧显式候选-确认-草稿，不控制设备、不自动发布，候选失效不影响当前业务。固定1.0回环72h试验正在独立实例运行，允许离线受控演练，不是现场验收。所有更新先独立备份/恢复新库，不覆盖在线数据，实际现场门禁不减少。

# 数字孪生工厂 Studio 1.0 部署须知（本段优先于后面的旧示例手册）

Studio 1.0.0 / Schema3 / 场景协议1。Windows本地运行 `.\start-platform.ps1 -Visit` 默认127.0.0.1（无需注册系统服务或修改网络）；生产模式默认未接入真实数据，不显示模拟值。实际内网前必须由厂方IT批准地址、端口、网络隔离、TLS、管理及业务查看强口令并执行 STUDIO_README.md、docs/STABILITY_RUNBOOK.md 的现场验收。每厂独立配置实例数据库、访问与备份；旧项目迁移前先一致快照和0.9可逆备份。ZIP工程包只用于经过审查的布局/模型/贴图及导览草稿新建复制，不等于完整数据库备份或审批/发布迁移；不得携带凭据、点位绑定或实际生产信息，完整素材/自由文本仍需人工授权。导入默认未发布，独立发布业务并重新审批访客；永久示意样板不可冒充真实工厂。先离线回环模拟验证，不将通用参考尺寸/贴图当作真实厂区。真实首厂素材、目标硬件、真实终端/LAN和72h上线验收仍待用户批准。后面的旧酸奶工厂 v1.4/v1.5 示例部署、模拟点位和入口属于独立历史说明，禁止据此把Studio生产模式配置成默认公网或模拟生产。


> v1.5.0 起后端为 Go 单二进制（cmd/twin），接口/数据库与 Python 版兼容；Python 版在 python/ 目录可回滚。

# 工厂内网部署手册（酸奶工厂 3D 数字孪生 v1.4.0）

后端零依赖（Python 3.12 标准库 + SQLite），入口 `./twin`。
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
./twin --host 0.0.0.0 --port 8080 --db data/twin.db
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


## 1.2 HTTP 边界修复（最终冻结版）

独立架构评审与QA在虚构无口令临时库确证跨站/异常Host可写；本版末次修复后，所有API的无管理口令非Render实例只允许实际监听端口、Host为localhost或回环IP、RemoteAddr直连回环且不可携带反代头。拒绝跨源/Origin:null/跨站Sec-Fetch-Site及不匹配的媒体类型；合法同源网页和无Origin CLI JSON保留，资产GLB/PNG/JPEG原二进制、ZIP和旧Demo CSV/JSON合法类型保持。局域网须明确管理口令，不经开放无口令反代；若授权TLS终止反代，管理员有效token且可信反代保持Host/HTTPS Origin一致，未提供真实反代/现场网络验收。实际部署另需IT访问、TLS/权限和目标容量验收。HTTP mock固定五字段精确JSON，重复/未知/空字段也拒绝且不回退合成值。点位与总览轮询周期不同，短暂保守离线→陈旧状态有界收敛，不把陈旧当实时；实际稳定画面一致。资产上传既有2并发槽与体积限制保留；匿名模型读取全blob、容量告警/备份保留策略另做性能/运维压测。

V1.4 撤权事务门禁：启用过个人账号的已有库如果未提供恢复口令 TWIN_ADMIN_TOKEN，则启动前拒绝，不退为无口令本机写入；空白开发库仍兼容。个人会话撤权与写事务使用同一线性化边界，正文读取不占共享写锁。已完整提交并返回的操作不会被撤销；停用、重设、退出返回成功后尚未提交的旧请求必须拒绝，不能使用此前入站身份签名。AI外部请求可取消；已经发送到批准服务的内容无法追回，结果不再应用，后台Blender未完成作业取消，实际模型入库仍需有效账号确认。旧独立demo采用原显式恢复/查看口令，不接受个人cookie写入其历史示例接口。真正现场TLS、并发长测和外部供应商还未验。