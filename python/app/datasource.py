# -*- coding: utf-8 -*-
"""数据源配置读写（kv 表 datasource 键）。写操作记审计，凭据字段脱敏。"""
import json

from . import audit, db


def read_datasource():
    with db.connect() as conn:
        row = conn.execute("SELECT value FROM kv WHERE key='datasource'").fetchone()
    return json.loads(row[0]) if row else {"mode": "mock"}


def write_datasource(cfg, actor=None, write_audit=True):
    if not isinstance(cfg, dict):
        raise ValueError("datasource 必须是对象")
    with db.connect() as conn:
        old_row = conn.execute("SELECT value FROM kv WHERE key='datasource'").fetchone()
        try:
            old = json.loads(old_row[0]) if old_row else None
        except Exception:
            old = None
        conn.execute(
            "INSERT INTO kv(key,value,updated_at) VALUES('datasource',?,datetime('now','localtime')) "
            "ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at",
            (json.dumps(cfg, ensure_ascii=False),),
        )
        if write_audit:
            audit.log(actor, "datasource.update", old=old, new=cfg,
                      detail=f"mode={cfg.get('mode')}", conn=conn)
