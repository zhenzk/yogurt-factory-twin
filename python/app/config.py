# -*- coding: utf-8 -*-
"""全局常量与运行时路径。DB_PATH 可由 server.py 启动参数改写。"""
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
START_TIME = time.time()
VERSION = "1.4.0"
SEED_VERSION = "3"  # 并集304版（304行/292唯一）；旧库靠复合键补入新增行，后台已改/禁用行不覆盖
DB_PATH = ROOT / "data" / "twin.db"

# 前端 camelCase 字段 <-> 数据库列名
BINDING_FIELDS = [
    ("workshop", "workshop"), ("deviceId", "device_id"), ("deviceName", "device_name"),
    ("modelNode", "model_node"), ("pointId", "point_id"), ("name", "name"),
    ("unit", "unit"), ("min", "min_value"), ("max", "max_value"),
    ("sourceType", "source_type"), ("topic", "topic"), ("field", "field"),
    ("alias", "alias"), ("iotdbPath", "iotdb_path"), ("behavior", "behavior"),
    ("enabled", "enabled"),
]

WORKSHOPS = ("raw", "fermentation", "filling", "coldstore", "utility")
# CSV/JSON 批量导入的行为枚举（单行后台编辑仍兼容历史 status-color）
IMPORT_BEHAVIORS = ("value", "status", "alarm")


def set_db_path(path):
    global DB_PATH
    DB_PATH = Path(path).expanduser().resolve()
    return DB_PATH
