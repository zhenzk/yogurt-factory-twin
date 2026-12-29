# React / Ant Design 迁移候选

唯一正式项目仍为 `D:\yili\code\3D`。本目录目前只是在独立云端精确公开版本 1806f54422dafc4aec9c1bfba26d69157ffe9fd5 上开发的候选，不能直接上线或覆盖正式数据。所有验收用合成库及回环。未经全功能对照与批准，不删除既有用户数据、配置、模型、日志与旧兼容代码。

## 可重现构建
- 固定 React 19.3.1、Ant Design 6.7.5、icons 6.3.4、Vite 6.4.6，`package-lock.json` 为唯一依赖锁。开发者在 frontend 执行 `npm ci --ignore-scripts`、`npm run check`；活化需明确 `npm run activate`。服务运行时无需 Node、外部CDN或网络依赖。
- Vite独立构建五个原路径页面；激活将生成的入口及 `ui/` 静态资源复制到候选根，生成 `cmd/twin/studio_frontend_assets.go` 逐文件准确允许列表和 `frontend/release-manifest.json` SHA-256。重新编译 Go 才能使用此精确版本的 bundle。不存在任意静态目录访问，frontend源码、npm包、未列入bundle仍不可读。
- 保留 Three.js、studio-renderer.js、studio-runtime.js 作为独立渲染/数据服务；React和AntD拥有可交互UI，旧活动UI脚本不得同页运行。仍使用服务端现有权限、空间验证、草稿修订、发布版本、访客审批、AI会话、MQTT与资产边界。当前Schema8无迁移。
- 生产部署仍需遵循原安全、备份和稳定性说明，先临时库复验。此迁移候选不等于真实厂区上线许可。

## 清理策略
当前候选中的旧UI控制器仅作为验收对照，不由新页面加载。待所有原操作验收和故障模式完整通过，并实际确认用户已备份后，检查静态白名单、旧独立示例、历史工程包、管理与渲染依赖，才按精确文件清单安全移除。绝不目录级删除，不处理实例数据和保密配置。尚未完成旧UI删除；原正式Windows路径未连接。
