#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""酸奶工厂 3D 数字孪生 — 薄后端入口（零依赖，Python 标准库 + SQLite）。

实现拆在 app/ 包里（bindings/datasource/sim/audit/auth/db/http_handler），
本文件只做参数解析与组装启动；Render / Docker 启动命令不变（python server.py）。

启动：
    python3 server.py                 # http://127.0.0.1:8080/index.html
    python3 server.py --host 0.0.0.0 --port 8080   # 内网访问
    python3 server.py --db data/twin.db            # 指定数据库文件

API：
    GET  /api/health                  健康检查（含 authMode）
    GET  /api/bindings                读点位绑定（首次自动建表并导入 config/bindings.json）
    PUT  /api/bindings                保存点位绑定（整表替换，事务；仅备份恢复用）
    POST /api/bindings                新增单条绑定（校验必填/点位ID不重复）
    PUT  /api/bindings/<id>           保存单条绑定
    DELETE /api/bindings/<id>         删除单条绑定
    POST /api/bindings/batch          批量启用/禁用/改数据源 {ids,action,sourceType}
    POST /api/bindings/import         CSV/JSON 批量导入（整批校验，复合键 upsert）
    GET  /api/bindings/template.csv   导入模板下载
    GET  /api/datasource              读数据源配置（首次导入 config/datasource.json）
    PUT  /api/datasource              保存数据源配置
    POST /api/reset                   恢复默认（从 config/*.json 重新导入）
    GET  /api/audit                   审计日志最近 200 条
    GET  /api/sim/status              服务端模拟 MQTT 状态（明确模拟）
    GET  /mqtt-sim                    服务端模拟 MQTT broker（WebSocket）

鉴权：查看开放；配置写操作按 TWIN_ADMIN_TOKEN / Render 只读保护控制，
规则见 app/auth.py 与 DEPLOY_FACTORY.md。写操作全部记审计日志。
"""
import argparse
import os
from http.server import ThreadingHTTPServer
from pathlib import Path

from app import auth, config, db
from app.config import VERSION
from app.http_handler import Handler

__all__ = ["Handler", "VERSION", "main"]


def main():
    ap = argparse.ArgumentParser(description="酸奶工厂 3D 数字孪生薄后端（静态文件 + SQLite 配置 API）")
    ap.add_argument("--host", default=os.environ.get("HOST", "127.0.0.1"),
                    help="监听地址，内网/Render 用 0.0.0.0（也可设 HOST 环境变量）")
    ap.add_argument("--port", type=int, default=int(os.environ.get("PORT", "8080")),
                    help="端口，Render 通过 PORT 环境变量注入")
    ap.add_argument("--db", default=os.environ.get("TWIN_DB", str(config.DB_PATH)),
                    help="SQLite 数据库文件路径（也可设 TWIN_DB 环境变量）")
    args = ap.parse_args()
    db_path = config.set_db_path(Path(args.db))
    db.init_db()
    httpd = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"酸奶工厂数字孪生 v{VERSION} 已启动: http://{args.host}:{args.port}/index.html")
    print(f"点位后台: http://{args.host}:{args.port}/admin.html  数据库: {db_path}")
    print(f"鉴权模式 authMode={auth.auth_mode()}"
          + ("（公网只读：设 TWIN_ADMIN_TOKEN 后可写）" if auth.auth_mode() == "readonly-public" else ""))
    try:
        httpd.serve_forever()
    except KeyboardInterrupt:
        print("\n已停止")


if __name__ == "__main__":
    main()
