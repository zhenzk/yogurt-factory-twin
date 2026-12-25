# -*- coding: utf-8 -*-
"""配置写操作审计日志（SQLite audit 表）。

记：谁（actor=admin / anonymous-local）、何时、动作、点位ID、
旧值/新值 JSON。datasource 里的 password/auth/token 类字段写入前脱敏，
审计表里不落真实凭据。
"""
import json

from . import db

_SENSITIVE = ("password", "auth", "token", "secret", "credential")


def ensure_table(conn):
    conn.execute(
        """CREATE TABLE IF NOT EXISTS audit (
             id INTEGER PRIMARY KEY AUTOINCREMENT,
             ts TEXT NOT NULL DEFAULT (datetime('now','localtime')),
             actor TEXT NOT NULL,
             action TEXT NOT NULL,
             point_id TEXT,
             binding_id INTEGER,
             old_value TEXT,
             new_value TEXT,
             detail TEXT)"""
    )
    conn.execute("CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit(ts DESC, id DESC)")


def redact(obj):
    if isinstance(obj, dict):
        return {k: ("***" if any(s in k.lower() for s in _SENSITIVE) and v else redact(v))
                for k, v in obj.items()}
    if isinstance(obj, list):
        return [redact(v) for v in obj]
    return obj


def _dump(obj):
    if obj is None:
        return None
    return json.dumps(redact(obj), ensure_ascii=False)


def log(actor, action, point_id=None, binding_id=None, old=None, new=None,
        detail=None, conn=None):
    """写一条审计。传 conn 时与业务写同事务；不传则自开连接。"""
    sql = ("INSERT INTO audit(actor,action,point_id,binding_id,old_value,new_value,detail) "
           "VALUES(?,?,?,?,?,?,?)")
    args = (actor or "anonymous-local", action, point_id, binding_id,
            _dump(old), _dump(new), detail)
    if conn is not None:
        ensure_table(conn)
        conn.execute(sql, args)
    else:
        with db.connect() as c:
            ensure_table(c)
            c.execute(sql, args)


def _parse(text):
    if not text:
        return None
    try:
        return json.loads(text)
    except Exception:
        return text


def list_audit(limit=200):
    limit = max(1, min(int(limit or 200), 200))
    with db.connect() as conn:
        ensure_table(conn)
        rows = conn.execute(
            "SELECT id,ts,actor,action,point_id,binding_id,old_value,new_value,detail "
            "FROM audit ORDER BY id DESC LIMIT ?", (limit,)).fetchall()
    return [{"id": r["id"], "ts": r["ts"], "actor": r["actor"], "action": r["action"],
             "pointId": r["point_id"], "bindingId": r["binding_id"],
             "oldValue": _parse(r["old_value"]), "newValue": _parse(r["new_value"]),
             "detail": r["detail"]} for r in rows]
