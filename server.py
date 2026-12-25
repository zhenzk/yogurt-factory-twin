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
    PUT  /api/bindings    保存点位绑定（整表替换，事务；仅备份恢复用）
    POST /api/bindings    新增单条绑定（校验必填/点位ID不重复）
    PUT  /api/bindings/<id>    保存单条绑定
    DELETE /api/bindings/<id>  删除单条绑定
    POST /api/bindings/batch   批量启用/禁用/改数据源 {ids,action,sourceType}
    GET  /api/datasource  读数据源配置（首次导入 config/datasource.json）
    PUT  /api/datasource  保存数据源配置
    POST /api/reset       恢复默认（从 config/*.json 重新导入）

注意：无鉴权，仅适合内网/单机部署；上公网前需加反向代理鉴权。
"""
import argparse
import base64
import hashlib
import random
import struct
import threading
import time
import json
import mimetypes
import os
import socket as _socket
import sqlite3
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import unquote, urlparse

ROOT = Path(__file__).resolve().parent
START_TIME = time.time()
VERSION = "1.3.0"
SEED_VERSION = "3"  # 并集304版（304行/292唯一）；旧库靠复合键补入新增行，后台已改/禁用行不覆盖
DB_PATH = ROOT / "data" / "twin.db"

# 前端 camelCase 字段 <-> 数据库列名
FIELDS = [
    ("workshop", "workshop"), ("deviceId", "device_id"), ("deviceName", "device_name"),
    ("modelNode", "model_node"), ("pointId", "point_id"), ("name", "name"),
    ("unit", "unit"), ("min", "min_value"), ("max", "max_value"),
    ("sourceType", "source_type"), ("topic", "topic"), ("field", "field"),
    ("alias", "alias"), ("iotdbPath", "iotdb_path"), ("behavior", "behavior"),
    ("enabled", "enabled"),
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
                 iotdb_path TEXT, behavior TEXT, enabled INTEGER DEFAULT 1, sort INTEGER DEFAULT 0)"""
        )
        cols = [r[1] for r in conn.execute("PRAGMA table_info(bindings)")]
        if "enabled" not in cols:  # 旧库迁移：补启用字段，存量默认启用
            conn.execute("ALTER TABLE bindings ADD COLUMN enabled INTEGER DEFAULT 1")
        conn.execute(
            "CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT, updated_at TEXT)"
        )
        n = conn.execute("SELECT COUNT(*) FROM bindings").fetchone()[0]
        if n > 0:  # 种子新增点位（如新区域设备）补入旧库，不覆盖后台已改配置
            have = {(r[0], r[1]) for r in conn.execute("SELECT point_id, model_node FROM bindings")}
            seed = load_json_file(ROOT / "config" / "bindings.json", {}).get("bindings", [])
            missing = [r for r in seed if (r.get("pointId"), r.get("modelNode")) not in have]
            if missing:
                insert_bindings(conn, missing)
                print(f"[seed] bindings 补入新增 {len(missing)} 条")
        if n == 0:
            rows = load_json_file(ROOT / "config" / "bindings.json", {}).get("bindings", [])
            insert_bindings(conn, rows)
            print(f"[seed] bindings 导入 {len(rows)} 条 <- config/bindings.json")
        migrate_bindings_seed(conn)
        if conn.execute("SELECT COUNT(*) FROM kv WHERE key='datasource'").fetchone()[0] == 0:
            cfg = load_json_file(ROOT / "config" / "datasource.json", {"mode": "mock"})
            seed_url = str((cfg.get("mqtt") or {}).get("url") or "")
            if os.environ.get("RENDER") and ("127.0.0.1" in seed_url or "localhost" in seed_url):
                # Render 上连不到本地 broker 才降 mock；/mqtt-sim 是同源服务端模拟 broker，
                # 在 Render 上可达，不能降——免费档磁盘临时、重启即全新库，降了就永远 mock
                cfg = {**cfg, "mode": "mock"}
            conn.execute(
                "INSERT INTO kv(key,value,updated_at) VALUES('datasource',?,datetime('now','localtime'))",
                (json.dumps(cfg, ensure_ascii=False),),
            )
            print("[seed] datasource 导入 <- config/datasource.json")
        else:
            # 旧种子（mock / 本地 broker 地址）升级为服务端模拟 MQTT 持续发布；真实配置（非本地地址）不动
            row = conn.execute("SELECT value FROM kv WHERE key='datasource'").fetchone()
            try:
                cfg = json.loads(row[0]) if row else {}
            except Exception:
                cfg = {}
            url = str((cfg.get("mqtt") or {}).get("url") or "")
            if cfg.get("mode") == "mock" or "127.0.0.1" in url or "localhost" in url:
                cfg = load_json_file(ROOT / "config" / "datasource.json", cfg)
                conn.execute("UPDATE kv SET value=?,updated_at=datetime('now','localtime') WHERE key='datasource'",
                             (json.dumps(cfg, ensure_ascii=False),))
                print("[seed] datasource 升级为服务端模拟 MQTT（/mqtt-sim，明确模拟）")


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
            if js_key == "enabled":
                v = 0 if v in (0, False, "0") else 1
            vals.append(v)
        data.append((*vals, i))
    conn.executemany(sql, data)


def migrate_bindings_seed(conn):
    """一次性种子对齐迁移（kv.seed_version 记版本，跑过不再跑）。

    旧库存量行若仍是旧式点位级 topic（topic 以 /{点位短名} 结尾且 field=value），
    按新种子更新 workshop/deviceName/unit/min/max/topic/field/iotdbPath/behavior，
    保留 id/sort/enabled 与名称等其余字段；后台已改过（topic 已非旧式）的行不覆盖。
    按 pointId+modelNode 对种子（同 pointId 有多模型节点行），无复合命中且 pointId
    在种子中唯一时才按 pointId 兜底。
    """
    row = conn.execute("SELECT value FROM kv WHERE key='seed_version'").fetchone()
    try:
        if row and int(row[0]) >= int(SEED_VERSION):
            return
    except (TypeError, ValueError):
        pass
    seed = load_json_file(ROOT / "config" / "bindings.json", {}).get("bindings", [])
    by_key = {(r.get("pointId"), r.get("modelNode")): r for r in seed}
    by_point = {}
    for r in seed:
        by_point.setdefault(r.get("pointId"), []).append(r)
    updated = untouched = 0
    for db in conn.execute("SELECT id, point_id, model_node, topic, field FROM bindings").fetchall():
        pid = db["point_id"] or ""
        short = pid.split(".", 1)[1] if "." in pid else ""
        if not short or db["field"] != "value" or not (db["topic"] or "").endswith("/" + short):
            untouched += 1  # 后台已改过或已是新口径，不覆盖
            continue
        s = by_key.get((pid, db["model_node"]))
        if s is None and len(by_point.get(pid, [])) == 1:
            s = by_point[pid][0]
        if s is None:
            untouched += 1
            continue
        conn.execute(
            "UPDATE bindings SET workshop=?, device_name=?, unit=?, min_value=?, max_value=?, "
            "topic=?, field=?, iotdb_path=?, behavior=? WHERE id=?",
            (s.get("workshop"), s.get("deviceName"), s.get("unit"),
             None if s.get("min") in (None, "") else float(s["min"]),
             None if s.get("max") in (None, "") else float(s["max"]),
             s.get("topic"), s.get("field"), s.get("iotdbPath"), s.get("behavior"), db["id"]))
        updated += 1
    conn.execute(
        "INSERT INTO kv(key,value,updated_at) VALUES('seed_version',?,datetime('now','localtime')) "
        "ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at",
        (SEED_VERSION,))
    print(f"[seed] 点位口径对齐迁移 seed_version={SEED_VERSION}：更新 {updated} 条，未动 {untouched} 条")


def read_bindings():
    with connect() as conn:
        rows = conn.execute("SELECT * FROM bindings ORDER BY sort, id").fetchall()
    out = []
    for r in rows:
        item = {"id": r["id"]}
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


REQUIRED = [("workshop", "车间"), ("deviceId", "设备ID"), ("modelNode", "模型节点"),
            ("pointId", "点位ID"), ("name", "名称")]


def validate_binding(row, conn, exclude_id=None, original_point_id=None):
    """单行校验：必填、枚举、量程、点位ID防重复（存量历史重复行未改ID时不误伤）。"""
    if not isinstance(row, dict):
        raise ValueError("绑定必须是对象")
    for key, label in REQUIRED:
        if not str(row.get(key) or "").strip():
            raise ValueError(f"{label}不能为空")
    if row.get("sourceType") not in ("mqtt", "iotdb"):
        raise ValueError("数据源必须是 mqtt 或 iotdb")
    if row.get("behavior") not in ("value", "status-color", "alarm", "status"):
        raise ValueError("行为必须是 value/status-color/alarm/status")
    if row["sourceType"] == "mqtt" and not str(row.get("topic") or "").strip():
        raise ValueError("MQTT 数据源必须填 topic")
    if row["sourceType"] == "iotdb" and not str(row.get("iotdbPath") or "").strip():
        raise ValueError("IoTDB 数据源必须填 IoTDB 路径")
    lo, hi = row.get("min"), row.get("max")
    for v, label in ((lo, "下限"), (hi, "上限")):
        if v not in (None, ""):
            try:
                float(v)
            except (TypeError, ValueError):
                raise ValueError(f"{label}必须是数字")
    if lo not in (None, "") and hi not in (None, "") and float(lo) > float(hi):
        raise ValueError("下限不能大于上限")
    pid = str(row["pointId"]).strip()
    if pid != original_point_id:  # 新增或改了点位ID才查重复
        q = "SELECT COUNT(*) FROM bindings WHERE point_id=?"
        args = [pid]
        if exclude_id is not None:
            q += " AND id<>?"
            args.append(exclude_id)
        if conn.execute(q, args).fetchone()[0]:
            raise ValueError(f"点位ID已存在：{pid}，请换一个")


def row_values(row):
    vals = []
    for js_key, _ in FIELDS:
        v = row.get(js_key)
        if js_key in ("min", "max"):
            v = None if v in (None, "") else float(v)
        elif js_key == "enabled":
            v = 0 if v in (0, False, "0") else 1
        elif isinstance(v, str):
            v = v.strip()
        vals.append(v)
    return vals


def create_binding(row):
    with connect() as conn:
        validate_binding(row, conn)
        cols = [c for _, c in FIELDS]
        sort = conn.execute("SELECT COALESCE(MAX(sort),-1)+1 FROM bindings").fetchone()[0]
        cur = conn.execute(
            f"INSERT INTO bindings({','.join(cols)},sort) VALUES({','.join('?' * len(cols))},?)",
            (*row_values(row), sort))
        return cur.lastrowid


def update_binding(bid, row):
    with connect() as conn:
        old = conn.execute("SELECT point_id FROM bindings WHERE id=?", (bid,)).fetchone()
        if not old:
            raise LookupError("绑定不存在，可能已被删除")
        validate_binding(row, conn, exclude_id=bid, original_point_id=old[0])
        cols = [c for _, c in FIELDS]
        conn.execute(f"UPDATE bindings SET {','.join(c + '=?' for c in cols)} WHERE id=?",
                     (*row_values(row), bid))


def delete_binding(bid):
    with connect() as conn:
        cur = conn.execute("DELETE FROM bindings WHERE id=?", (bid,))
        if cur.rowcount == 0:
            raise LookupError("绑定不存在，可能已被删除")


def batch_bindings(ids, action, source_type=None):
    ids = [int(i) for i in ids if str(i).isdigit()]
    if not ids:
        raise ValueError("未选择已保存的绑定")
    with connect() as conn:
        marks = ",".join("?" * len(ids))
        if action in ("enable", "disable"):
            cur = conn.execute(f"UPDATE bindings SET enabled=? WHERE id IN ({marks})",
                               (1 if action == "enable" else 0, *ids))
        elif action == "source":
            if source_type not in ("mqtt", "iotdb"):
                raise ValueError("数据源必须是 mqtt 或 iotdb")
            cur = conn.execute(f"UPDATE bindings SET source_type=? WHERE id IN ({marks})",
                               (source_type, *ids))
        else:
            raise ValueError("未知批量操作")
        return cur.rowcount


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


# ---------- 服务端模拟 MQTT broker（真 MQTT 3.1.1 over WebSocket，数据明确模拟）----------
# 持续按设备 topic 发布多点位消息：yogurt/factory/{workshop}/{deviceId}
# payload {"sim":true,"ts":...,"seq":n,"data":{pointCode:value}}，前端按绑定表截取。
# 不是真实 broker、不是真实工厂数据；接真实源时改 datasource 配置指向现场 broker。
SIM = {"seq": 0, "published": 0, "clients": 0, "values": {}, "snapshot": None, "snapshot_at": 0}
SIM_LOCK = threading.Lock()

def sim_snapshot():
    """每秒生成一帧全厂模拟值（多客户端共享同一帧，避免各看各的）。"""
    now = int(time.time())
    with SIM_LOCK:
        if SIM["snapshot"] is not None and SIM["snapshot_at"] == now:
            return SIM["snapshot"]
        SIM["seq"] += 1
        groups = {}
        for b in read_bindings():
            if b.get("enabled") in (0, False):
                continue
            pid = b["pointId"]; code = pid.split(".")[-1]
            topic = f"yogurt/factory/{b['workshop']}/{b['deviceId']}"
            v = SIM["values"].get(pid)
            if b.get("behavior") == "status" or code in ("RUN", "M01_RUN", "FAN01"):
                if v is None or random.random() < 0.015:
                    r = random.random(); v = 1 if r < 0.85 else (2 if r < 0.95 else 0)
            elif "ALARM" in code or "ESTOP" in code:
                v = 0
            else:
                lo = b["min"] if b["min"] is not None else 0
                hi = b["max"] if b["max"] is not None else 100
                if v is None:
                    v = lo + (hi - lo) * (0.35 + random.random() * 0.3)
                else:
                    v += (random.random() - 0.5) * (hi - lo) * 0.02
                v = round(max(lo, min(hi, v)), 2)
            SIM["values"][pid] = v
            groups.setdefault(topic, {})[code] = v
        msgs = [(t, json.dumps({"sim": True, "ts": now * 1000, "seq": SIM["seq"], "data": d},
                                ensure_ascii=False).encode()) for t, d in sorted(groups.items())]
        SIM["snapshot"], SIM["snapshot_at"] = msgs, now
        return msgs

def _mqtt_packet(ptype, body):
    out = bytearray([ptype]); n = len(body)
    while True:
        d = n % 128; n //= 128
        if n: d |= 0x80
        out.append(d)
        if not n: break
    return bytes(out) + body

def _ws_send(sock, payload, opcode=2):
    head = bytearray([0x80 | opcode]); n = len(payload)
    if n < 126: head.append(n)
    elif n < 65536: head.append(126); head += struct.pack(">H", n)
    else: head.append(127); head += struct.pack(">Q", n)
    sock.sendall(bytes(head) + payload)

def _read_exact(rfile, n):
    buf = b""
    while len(buf) < n:
        chunk = rfile.read(n - len(buf))
        if not chunk: raise ConnectionError("closed")
        buf += chunk
    return buf

def _ws_recv(rfile):
    """读一帧客户端 WebSocket（处理掩码/分片长度）；返回 (opcode, payload)。"""
    b1, b2 = _read_exact(rfile, 2)
    opcode, masked, n = b1 & 0x0F, b2 & 0x80, b2 & 0x7F
    if n == 126: n = struct.unpack(">H", _read_exact(rfile, 2))[0]
    elif n == 127: n = struct.unpack(">Q", _read_exact(rfile, 8))[0]
    mask = _read_exact(rfile, 4) if masked else b"\0\0\0\0"
    data = bytearray(_read_exact(rfile, n)) if n else bytearray()
    for i in range(len(data)): data[i] ^= mask[i % 4]
    return opcode, bytes(data)


class Handler(BaseHTTPRequestHandler):
    server_version = "TwinServer/1.0"
    protocol_version = "HTTP/1.1"  # WebSocket 升级需要 1.1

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
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("X-Frame-Options", "SAMEORIGIN")
        self.send_header("Referrer-Policy", "no-referrer")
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
                    n, uniq = conn.execute("SELECT COUNT(*), COUNT(DISTINCT point_id) FROM bindings").fetchone()
                    beh = {r[0]: r[1] for r in conn.execute("SELECT behavior, COUNT(*) FROM bindings GROUP BY behavior")}
                ds = read_datasource()
                return self.send_json({"ok": True, "version": VERSION, "uptimeSec": int(time.time()-START_TIME),
                                       "bindings": n, "uniquePoints": uniq, "behavior": beh,
                                       "datasourceMode": ds.get("mode"), "seedVersion": SEED_VERSION})
            if path == "/api/bindings":
                rows = read_bindings()
                return self.send_json({"version": 1, "source": "sqlite",
                                       "count": len(rows), "bindings": rows})
            if path == "/api/sim/status":
                return self.send_json({"ok": True, "simulated": True, "broker": "server-sim-mqtt",
                    "seq": SIM["seq"], "published": SIM["published"], "clients": SIM["clients"],
                    "note": "服务端模拟MQTT持续发布，非真实broker/工厂数据"})
            if path == "/mqtt-sim":
                return self.serve_sim_mqtt()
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
            if path.startswith("/api/bindings/"):
                bid = int(path.rsplit("/", 1)[1])
                update_binding(bid, body.get("binding", body))
                return self.send_json({"ok": True, "source": "sqlite", "id": bid})
            if path == "/api/sim/status":
                return self.send_json({"ok": True, "simulated": True, "broker": "server-sim-mqtt",
                    "seq": SIM["seq"], "published": SIM["published"], "clients": SIM["clients"],
                    "note": "服务端模拟MQTT持续发布，非真实broker/工厂数据"})
            if path == "/mqtt-sim":
                return self.serve_sim_mqtt()
            if path == "/api/datasource":
                write_datasource(body)
                return self.send_json({"ok": True, "source": "sqlite"})
            return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except LookupError as e:
            return self.send_json({"ok": False, "error": str(e)}, 404)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 400)

    def do_DELETE(self):
        path = urlparse(self.path).path
        try:
            if path.startswith("/api/bindings/"):
                bid = int(path.rsplit("/", 1)[1])
                delete_binding(bid)
                return self.send_json({"ok": True, "source": "sqlite", "id": bid})
            return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except LookupError as e:
            return self.send_json({"ok": False, "error": str(e)}, 404)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 400)

    def do_POST(self):
        path = urlparse(self.path).path
        try:
            body = self.read_body_json() if path.startswith("/api/bindings") else {}
            if path == "/api/bindings":
                bid = create_binding(body.get("binding", body))
                return self.send_json({"ok": True, "source": "sqlite", "id": bid}, 201)
            if path == "/api/bindings/batch":
                n = batch_bindings(body.get("ids", []), body.get("action"), body.get("sourceType"))
                return self.send_json({"ok": True, "source": "sqlite", "count": n})
            if path == "/api/reset":
                rows = load_json_file(ROOT / "config" / "bindings.json", {}).get("bindings", [])
                n = write_bindings(rows)
                write_datasource(load_json_file(ROOT / "config" / "datasource.json", {"mode": "mock"}))
                return self.send_json({"ok": True, "source": "sqlite", "count": n})
            return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except ValueError as e:
            return self.send_json({"ok": False, "error": str(e)}, 400)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 500)


    def serve_sim_mqtt(self):
        """WebSocket 升级 + 最小 MQTT broker：CONNECT/SUBSCRIBE/PING，订阅后每秒持续发布模拟消息。"""
        key = self.headers.get("Sec-WebSocket-Key")
        if not key:
            return self.send_json({"ok": False, "error": "websocket required"}, 400)
        accept = base64.b64encode(hashlib.sha1(
            (key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest()).decode()
        self.send_response(101)
        self.send_header("Upgrade", "websocket"); self.send_header("Connection", "Upgrade")
        self.send_header("Sec-WebSocket-Accept", accept)
        if "mqtt" in (self.headers.get("Sec-WebSocket-Protocol") or ""):
            self.send_header("Sec-WebSocket-Protocol", "mqtt")
        self.end_headers()
        self.close_connection = True
        sock = self.connection
        sock.settimeout(2)
        with SIM_LOCK: SIM["clients"] += 1
        buf, subscribed, last_pub = b"", False, 0.0
        try:
            while True:
                try:
                    opcode, data = _ws_recv(self.rfile)
                except (TimeoutError, _socket.timeout):
                    opcode, data = None, b""
                if opcode == 8: break
                if opcode == 9: _ws_send(sock, data, opcode=10)
                elif opcode in (1, 2):
                    buf += data
                    while len(buf) >= 2:  # 解析 MQTT 包（可能粘包）
                        ln, mult, i = 0, 1, 1
                        while i < len(buf):
                            d = buf[i]; i += 1; ln += (d & 127) * mult; mult *= 128
                            if not d & 128: break
                        if len(buf) < i + ln: break
                        ptype, body = buf[0] >> 4, buf[i:i + ln]; buf = buf[i + ln:]
                        if ptype == 1:    # CONNECT -> CONNACK
                            _ws_send(sock, _mqtt_packet(0x20, b"\x00\x00"))
                        elif ptype == 8:  # SUBSCRIBE -> SUBACK，开始持续发布
                            pid = body[:2] if len(body) >= 2 else b"\x00\x01"
                            _ws_send(sock, _mqtt_packet(0x90, pid + b"\x00"))
                            subscribed = True
                        elif ptype == 12: # PINGREQ -> PINGRESP
                            _ws_send(sock, _mqtt_packet(0xD0, b""))
                        elif ptype == 14:
                            return
                if subscribed and time.time() - last_pub >= 1.0:
                    last_pub = time.time()
                    for topic, payload in sim_snapshot():
                        tb = topic.encode()
                        _ws_send(sock, _mqtt_packet(0x30, struct.pack(">H", len(tb)) + tb + payload))
                        with SIM_LOCK: SIM["published"] += 1
        except Exception:
            pass
        finally:
            with SIM_LOCK: SIM["clients"] = max(0, SIM["clients"] - 1)

    # ---------- 静态文件 ----------
    def serve_static(self, url_path):
        rel = unquote(url_path).lstrip("/") or "index.html"
        target = (ROOT / rel).resolve()
        if ROOT not in target.parents and target != ROOT:
            return self.send_json({"ok": False, "error": "forbidden"}, 403)
        # 数据库与后端源码不对外提供下载
        if target.suffix in (".db", ".db-wal", ".db-shm", ".py", ".pyc") or "data" in target.relative_to(ROOT).parts:
            return self.send_json({"ok": False, "error": "forbidden"}, 403)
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
        if target.is_dir():
            target = target / "index.html"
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
