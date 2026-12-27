# -*- coding: utf-8 -*-
"""SQLite 连接、建表、种子导入与一次性种子迁移。

种子口径：config/bindings.json 304 条（292 唯一 pointId，复合键
pointId+modelNode 唯一）。旧库启动时只补入缺失复合键行、不覆盖后台已改行；
seed_version 迁移只对齐仍是旧式点位级 topic 的存量行。
"""
import json
import os
import sqlite3
import sys

from . import config
from .config import BINDING_FIELDS as FIELDS
from .config import ROOT, SEED_VERSION


def connect():
    config.DB_PATH.parent.mkdir(parents=True, exist_ok=True)
    conn = sqlite3.connect(config.DB_PATH, timeout=10)
    conn.row_factory = sqlite3.Row
    conn.execute("PRAGMA journal_mode=WAL")
    conn.execute("PRAGMA busy_timeout=5000")
    return conn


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


def init_db():
    """建表；表为空时从 config/*.json 导入种子数据。"""
    from . import audit  # 延迟导入，避免 db<->audit 循环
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
        audit.ensure_table(conn)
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
    for db_row in conn.execute("SELECT id, point_id, model_node, topic, field FROM bindings").fetchall():
        pid = db_row["point_id"] or ""
        short = pid.split(".", 1)[1] if "." in pid else ""
        if not short or db_row["field"] != "value" or not (db_row["topic"] or "").endswith("/" + short):
            untouched += 1  # 后台已改过或已是新口径，不覆盖
            continue
        s = by_key.get((pid, db_row["model_node"]))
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
             s.get("topic"), s.get("field"), s.get("iotdbPath"), s.get("behavior"), db_row["id"]))
        updated += 1
    conn.execute(
        "INSERT INTO kv(key,value,updated_at) VALUES('seed_version',?,datetime('now','localtime')) "
        "ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at",
        (SEED_VERSION,))
    print(f"[seed] 点位口径对齐迁移 seed_version={SEED_VERSION}：更新 {updated} 条，未动 {untouched} 条")
