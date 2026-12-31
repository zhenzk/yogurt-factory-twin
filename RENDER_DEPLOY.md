# Render 部署说明

## 现状
部署包已准备好（`render.yaml` 使用 Go 单二进制 `cmd/twin`，支持 `PORT`/`HOST`/`TWIN_DB` 环境变量），
但**尚未真正上线**：Render 需要账号登录并连接 GitHub 仓库，这一步必须账号本人操作，
助手没有 Render 账号凭据，不能代登。

## 上线步骤（本人操作，约 5 分钟）
1. 把 `yogurt-factory-twin-system` 目录推到一个 GitHub 仓库（`data/*.db` 已在 .gitignore，不会入库）。
2. 打开 https://render.com 登录（可用 GitHub 账号）。
3. New → Blueprint → 选择该仓库 → Apply。Render 读取 `render.yaml` 自动建服务。
   - 若仓库根目录不是本目录，Blueprint 的 rootDir 需指向本目录；或改用 New → Web Service 手动填：
     - Runtime: Go
     - Build Command: `for f in assets/glb/*.glb.b64 assets/thumbnails/*.png.b64 assets/textures/*.jpg.b64; do base64 -d "$f" > "${f%.b64}"; done && go build -trimpath -ldflags='-s -w' -o twin ./cmd/twin`
     - Start Command: `./twin --host 0.0.0.0`
     - Health Check Path: `/api/health`
4. 等部署完成，打开分配的 `https://yogurt-factory-twin.onrender.com/index.html`。

## 必须知道的限制
- **免费档文件系统临时**：SQLite 配置在重新部署/实例重启后回到种子数据（304 条（292 唯一）默认绑定）。
  演示够用；要长期保存后台修改，需付费 Persistent Disk，把 `render.yaml` 里注释的
  `disk` 与 `TWIN_DB=/var/data/twin.db` 打开。
- **免费档会休眠**：15 分钟无访问后休眠，首次打开要等约 30–60 秒唤醒。
- **数据源**：Render 上没有工厂 broker，种子自动切 `mock` 并在页眉明示「模拟数据」；
  接真实 MQTT/IoTDB 需公网可达的 broker/接口地址，后台或 API 改数据源配置。
- **无鉴权**：后台 `/admin.html` 公网可打开可改。演示期建议尽快加鉴权或只短期公开。

## 上线后验收清单
- [ ] `/api/health` 返回 ok、bindings=304
- [ ] 总览 → 三个车间可进入，GLB 加载正常
- [ ] 后台改一条点位保存，刷新车间页生效
- [ ] 页眉数据源明示正确（mock 不冒充真实）
- [ ] 手机/不同分辨率打开不溢出
