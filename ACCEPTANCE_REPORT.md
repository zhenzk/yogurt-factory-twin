# Render 上线前多轮验收报告（2026-12-23）

本报告记录 2026-12-23 的历史 Python 版本验收，原命令为
`RENDER=true PORT=18080 HOST=0.0.0.0 TWIN_DB=<临时库> python3 server.py`。
旧 Python 服务已从当前工程删除。当前验收请使用 Go 单二进制
`./twin --host 0.0.0.0 --port 18080 --db <临时库>`，真实 Render 尚未上线，卡点见 RENDER_DEPLOY.md。

## 第 1 轮 功能
- /api/health ok，bindings=143；数据源种子在 Render 环境自动 mock 明示
- index/workshop/admin/GLB/JS/CSS 静态 200；db 下载 403
- **发现并修复**：server.py 源码可静态下载 → .py/.pyc 一律 403，复测通过
- 真实性核对：车间分布 发酵61/灌装51/冷库31，9 台设备，topic 全 ISA-95 层级，
  模型节点无缺失；冷库库温/探头 2–6℃（蒸发温度 -12–0℃ 为制冷侧，正确）
- 6 个重复 pointId 为共用点位映射两个部件（液位/罐温），注册表去重后 137 点，属设计

## 第 2 轮 美感/真实（Playwright 真实等待截图，SwiftShader 软件渲染）
- 总览/三车间/后台均渲染，mock 明示，AABB 穿模: 无，KPI 实时变化
- **发现并修复**：PCFSoftShadowMap 已移除警告 → PCFShadowMap；favicon 404 → 内联空图标；
  标签黑条过宽过大 → 按文字收窄圆角铭牌并调尺寸；总览厂房素盒子 → 加卷帘门/窗带/屋脊/屋顶风机/勒脚
- 车间 GLB 直摆原配方：脏色低饱和、不锈钢亮银、地面墙面未洗白、无人、无卡通玩具色
- 剩余观感短板（如实）：总览厂房仍是程序化建筑块、车间设备密度偏疏，
  与原版单文件满密度大屏有差距；真实布局素材到位后替换坐标加密度

## 第 3 轮 复测 + 持久化 + 长运行粗测
- 修复后复测：console error 为 none，三页正常
- 后台改名 PUT 保存 → 停服务 → 重启 → 修改仍在（143 条）；reset 恢复默认
- 车间来回切换 6 次 JS 堆 22MB，无报错；低帧自动降级触发（软件渲染 1–2fps 口径）
- API 200 次 health 请求 0.60s
- 未验：真机 GPU 帧率、24h soak、真实 MQTT/IoTDB、Render 真实部署（需本人账号）

## 结论
部署包可上线演示；生产可用边界不变：真实数据源/布局/真机/24h 未验，
免费档 SQLite 临时文件系统 + 休眠 + 后台无鉴权三项限制见 RENDER_DEPLOY.md。
