#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""酸奶工厂 3D 数字孪生 — 薄后端（零依赖，Python 标准库 + SQLite）。

职责只有两件：托管静态文件 + 配置持久化 API。
点位绑定与数据源配置存 SQLite，浏览器关掉、换电脑都不丢；
前端优先读 API，API 不可用时自动回退 localStorage / config/*.json 并明示。

启动：
    python3 server.py                 # http://127.0.0.1:8080/index.html
    python3 server.py --host 0.0.0.0 --port 8080   # 内网访问
    python3 server.py --db data/twin.db            # 指定数据库文件

API：
    GET  /api/health      健康检查
    GET  /api/bindings    读点位绑定（首次自动建表并导入 config/bindings.json）
    PUT  /api/bindings    保存点位绑定（整表替换，事务）
    GET  /api/datasource  读数据源配置（首次导入 config/datasource.json）
    PUT  /api/datasource  保存数据源配置
    POST /api/reset       恢复默认（从 config/*.json 重新导入）

注意：无鉴权，仅适合内网/单机部署；上公网前需加反向代理鉴权。
"""
import argparse
import base64
import json
import mimetypes
import os
import sqlite3
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import unquote, urlparse

ROOT = Path(__file__).resolve().parent
DB_PATH = ROOT / "data" / "twin.db"

# 前端 camelCase 字段 <-> 数据库列名
FIELDS = [
    ("workshop", "workshop"), ("deviceId", "device_id"), ("deviceName", "device_name"),
    ("modelNode", "model_node"), ("pointId", "point_id"), ("name", "name"),
    ("unit", "unit"), ("min", "min_value"), ("max", "max_value"),
    ("sourceType", "source_type"), ("topic", "topic"), ("field", "field"),
    ("alias", "alias"), ("iotdbPath", "iotdb_path"), ("behavior", "behavior"),
]


def connect():
    DB_PATH.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(DB_PATH, timeout=10)
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA journal_mode=WAL")
    conn.execute("PRAGMA busy_timeout=5000")
    return conn


def init_db():
    """建表；表为空时从 config/*.json 导入种子数据。"""
    with connect() as conn:
        conn.execute(
            """CREATE TABLE IF NOT EXISTS bindings (
                 id INTEGER PRIMARY KEY AUTOINCREMENT,
                 workshop TEXT, device_id TEXT, device_name TEXT, model_node TEXT,
                 point_id TEXT, name TEXT, unit TEXT,
                 min_value REAL, max_value REAL,
                 source_type TEXT, topic TEXT, field TEXT, alias TEXT,
                 iotdb_path TEXT, behavior TEXT, sort INTEGER DEFAULT 0)"""
        )
        conn.execute(
            "CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT, updated_at TEXT)"
        )
        n = conn.execute("SELECT COUNT(*) FROM bindings").fetchone()[0]
        if n == 0:
            rows = load_json_file(ROOT / "config" / "bindings.json", {}).get("bindings", [])
            insert_bindings(conn, rows)
            print(f"[seed] bindings 导入 {len(rows)} 条 <- config/bindings.json")
        if conn.execute("SELECT COUNT(*) FROM kv WHERE key='datasource'").fetchone()[0] == 0:
            cfg = load_json_file(ROOT / "config" / "datasource.json", {"mode": "mock"})
            if os.environ.get("RENDER"):
                # Render 上没有本地 broker，种子直接 mock 明示，避免每次打开等连接超时回退
                cfg = {**cfg, "mode": "mock"}
            conn.execute(
                "INSERT INTO kv(key,value,updated_at) VALUES('datasource',?,datetime('now','localtime'))",
                (json.dumps(cfg, ensure_ascii=False),),
            )
            print("[seed] datasource 导入 <- config/datasource.json")


def load_json_file(path, default):
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except Exception as e:
        print(f"[warn] 读取 {path} 失败: {e}", file=sys.stderr)
        return default


def insert_bindings(conn, rows):
    cols = [c for _, c in FIELDS]
    sql = f"INSERT INTO bindings({','.join(cols)},sort) VALUES({','.join('?' * len(cols))},?)"
    data = []
    for i, r in enumerate(rows):
        vals = []
        for js_key, _ in FIELDS:
            v = r.get(js_key)
            if js_key in ("min", "max"):
                v = None if v in (None, "") else float(v)
            vals.append(v)
        data.append((*vals, i))
    conn.executemany(sql, data)


def read_bindings():
    with connect() as conn:
        rows = conn.execute("SELECT * FROM bindings ORDER BY sort, id").fetchall()
    out = []
    for r in rows:
        item = {}
        for js_key, col in FIELDS:
            v = r[col]
            if js_key in ("min", "max") and v is not None:
                v = int(v) if float(v).is_integer() else v
            item[js_key] = v
        out.append(item)
    return out


def write_bindings(rows):
    if not isinstance(rows, list):
        raise ValueError("bindings 必须是数组")
    with connect() as conn:
        conn.execute("DELETE FROM bindings")
        insert_bindings(conn, rows)
    return len(rows)


def read_datasource():
    with connect() as conn:
        row = conn.execute("SELECT value FROM kv WHERE key='datasource'").fetchone()
    return json.loads(row[0]) if row else {"mode": "mock"}


def write_datasource(cfg):
    if not isinstance(cfg, dict):
        raise ValueError("datasource 必须是对象")
    with connect() as conn:
        conn.execute(
            "INSERT INTO kv(key,value,updated_at) VALUES('datasource',?,datetime('now','localtime')) "
            "ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at",
            (json.dumps(cfg, ensure_ascii=False),),
        )


class Handler(BaseHTTPRequestHandler):
    server_version = "TwinServer/1.0"

    def log_message(self, fmt, *args):  # 精简日志：只打 API 与错误
        if "/api/" in (self.path or "") or (args and str(args[1])[:1] in "45"):
            sys.stderr.write(f"{self.address_string()} {fmt % args}\n")

    # ---------- helpers ----------
    def send_json(self, obj, status=200):
        body = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.end_headers()
        self.wfile.write(body)

    def read_body_json(self):
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b"{}"
        return json.loads(raw.decode("utf-8"))

    # ---------- API ----------
    def do_GET(self):
        path = urlparse(self.path).path
        try:
            if path == "/api/health":
                with connect() as conn:
                    n = conn.execute("SELECT COUNT(*) FROM bindings").fetchone()[0]
                return self.send_json({"ok": True, "db": str(DB_PATH), "bindings": n})
            if path == "/api/bindings":
                rows = read_bindings()
                return self.send_json({"version": 1, "source": "sqlite",
                                       "count": len(rows), "bindings": rows})
            if path == "/api/datasource":
                return self.send_json(read_datasource())
            if path.startswith("/api/"):
                return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 500)
        self.serve_static(path)

    def do_PUT(self):
        path = urlparse(self.path).path
        try:
            body = self.read_body_json()
            if path == "/api/bindings":
                n = write_bindings(body.get("bindings", body if isinstance(body, list) else []))
                return self.send_json({"ok": True, "source": "sqlite", "count": n})
            if path == "/api/datasource":
                write_datasource(body)
                return self.send_json({"ok": True, "source": "sqlite"})
            return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 400)

    def do_POST(self):
        path = urlparse(self.path).path
        try:
            if path == "/api/reset":
                rows = load_json_file(ROOT / "config" / "bindings.json", {}).get("bindings", [])
                n = write_bindings(rows)
                write_datasource(load_json_file(ROOT / "config" / "datasource.json", {"mode": "mock"}))
                return self.send_json({"ok": True, "source": "sqlite", "count": n})
            return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 500)

    # ---------- 静态文件 ----------
    def serve_static(self, url_path):
        rel = unquote(url_path).lstrip("/") or "index.html"
        target = (ROOT / rel).resolve()
        if ROOT not in target.parents and target != ROOT:
            return self.send_json({"ok": False, "error": "forbidden"}, 403)
        # 数据库与后端源码不对外提供下载
        if target.suffix in (".db", ".db-wal", ".db-shm", ".py", ".pyc") or "data" in target.relative_to(ROOT).parts:
            return self.send_json({"ok": False, "error": "forbidden"}, 403)
        if target.is_dir():
            target = target / "index.html"
        # GLB 在仓库中以 .glb.b64 文本存放（连接器只支持 UTF-8），此处解码返回二进制
        if target.suffix == ".glb" and not target.is_file():
            b64 = target.with_suffix(".glb.b64")
            if b64.is_file():
                data = base64.b64decode(b64.read_bytes())
                self.send_response(200)
                self.send_header("Content-Type", "model/gltf-binary")
                self.send_header("Content-Length", str(len(data)))
                self.send_header("Cache-Control", "max-age=3600")
                self.end_headers()
                self.wfile.write(data)
                return
        if not target.is_file():
            self.send_response(404)
            self.end_headers()
            self.wfile.write(b"404 not found")
            return
        ctype = mimetypes.guess_type(target.name)[0] or "application/octet-stream"
        if target.suffix in (".html", ".js", ".css", ".json"):
            ctype += "; charset=utf-8"
        data = target.read_bytes()
        self.send_response(200)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        # 配置/页面不缓存，保证改完即生效；GLB 等大文件可缓存
        self.send_header("Cache-Control",
                         "no-store" if target.suffix in (".html", ".js", ".json") else "max-age=3600")
        self.end_headers()
        self.wfile.write(data)


def main():
    global DB_PATH
    ap = argparse.ArgumentParser(description="酸奶工厂 3D 数字孪生薄后端（静态文件 + SQLite 配置 API）")
    ap.add_argument("--host", default=os.environ.get("HOST", "127.0.0.1"),
                    help="监听地址，内网/Render 用 0.0.0.0（也可设 HOST 环境变量）")
    ap.add_argument("--port", type=int, default=int(os.environ.get("PORT", "8080")),
                    help="端口，Render 通过 PORT 环境变量注入")
    ap.add_argument("--db", default=os.environ.get("TWIN_DB", str(DB_PATH)),
                    help="SQLite 数据库文件路径（也可设 TWIN_DB 环境变量）")
    args = ap.parse_args()
    DB_PATH = Path(args.db).expanduser().resolve()
    init_db()
    httpd = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"酸奶工厂数字孪生已启动: http://{args.host}:{args.port}/index.html")
    print(f"点位后台: http://{args.host}:{args.port}/admin.html  数据库: {DB_PATH}")
    try:
        httpd.serve_forever()
    except KeyboardInterrupt:
        print("\n已停止")


if __name__ == "__main__":
    main()
