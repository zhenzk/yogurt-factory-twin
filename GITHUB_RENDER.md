# GitHub 与 Render 部署说明

## 线上地址
- GitHub 仓库：https://github.com/zhenzk/yogurt-factory-twin （公开仓）
- Render 线上：https://yogurt-factory-twin.onrender.com
- 健康检查：https://yogurt-factory-twin.onrender.com/api/health

## 当前线上状态（2026-12-26）
- 线上跑的是 Python 版 v1.4.0，304 点位绑定，数据源配置为模拟 MQTT（前端回退 mock 待修）。
- Go 版 v1.5.0 代码已在本目录 `cmd/twin/`，本地全验，尚未推送上线。
- Render 免费档：冷启动约 1 分钟，SQLite 重启回种子数据，只作验收，生产迁内网。

## Render 怎么部署
1. Render 里 New → Blueprint，连接 GitHub 仓库 zhenzk/yogurt-factory-twin。
2. 仓库根目录 `render.yaml` 已写好服务配置，Connect / Apply 即可。
3. 之后每次 push 到 main，Render 自动重新部署。

## 后台可写口令
线上未设口令时公网只读（保存返回 403）。恢复可写：
Render 服务 → Environment → 新增 `TWIN_ADMIN_TOKEN` = 自己定的口令 → 保存后后台页顶部填同一口令。

## 推送说明
- GLB 模型在仓库里存 `.glb.b64` 文本，后端启动解码；本目录同时有 `.glb` 原件。
- 改代码后 push main 即触发 Render 部署；部署完查 /api/health 版本号确认。
- Go 版上线：把 `cmd/`、`go.mod`、`go.sum`、Dockerfile、render.yaml（runtime: go）推上 main。

## 本地/工厂部署
见 DEPLOY_FACTORY.md（Docker、内网、备份、真实 MQTT/IoTDB 接入、验收清单）。
