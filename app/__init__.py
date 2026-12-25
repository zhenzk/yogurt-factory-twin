"""酸奶工厂 3D 数字孪生后端包（零依赖，Python 标准库 + SQLite）。

模块划分：
    config      路径/版本/字段映射等常量
    db          SQLite 连接、建表、种子导入与种子迁移（304 点位）
    bindings    点位绑定 CRUD、批量、CSV/JSON 批量导入校验与 upsert
    datasource  数据源配置读写
    auth        口令鉴权（TWIN_ADMIN_TOKEN / TWIN_VIEW_TOKEN、Render 只读保护）
    audit       配置写操作审计日志
    sim         服务端模拟 MQTT broker（明确模拟，非真实数据）
    http_handler HTTP 路由、静态托管（含 GLB .b64 解码）
入口仍是项目根目录的 server.py（Render / Docker 启动命令不变）。
"""
