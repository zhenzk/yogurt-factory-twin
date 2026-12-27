# -*- coding: utf-8 -*-
"""点位绑定：CRUD、批量启停/改数据源、CSV/JSON 批量导入（整批校验后 upsert）。

导入口径：
- 复合键 pointId+modelNode 唯一（同 pointId 可挂多个模型节点，304 行/292 唯一）；
  文件内复合键重复、必填缺失、workshop/behavior/sourceType 枚举不对、
  量程不是 min<max，任一行有错整批不入库，返回行号错误清单。
- 通过后按复合键 upsert：已有行更新（保留 id/sort），新行追加。
"""
import csv
import io

from . import audit, db
from .config import BINDING_FIELDS as FIELDS
from .config import IMPORT_BEHAVIORS, WORKSHOPS

REQUIRED = [("workshop", "车间"), ("deviceId", "设备ID"), ("modelNode", "模型节点"),
            ("pointId", "点位ID"), ("name", "名称")]
CSV_COLUMNS = [k for k, _ in FIELDS]


class ImportValidationError(ValueError):
    def __init__(self, errors):
        super().__init__(f"导入校验失败 {len(errors)} 处，未入库")
        self.errors = errors


def row_to_dict(r):
    item = {"id": r["id"]}
    for js_key, col in FIELDS:
        v = r[col]
        if js_key in ("min", "max") and v is not None:
            v = int(v) if float(v).is_integer() else v
        item[js_key] = v
    return item


def read_bindings():
    with db.connect() as conn:
        rows = conn.execute("SELECT * FROM bindings ORDER BY sort, id").fetchall()
    return [row_to_dict(r) for r in rows]


def _get(conn, bid):
    r = conn.execute("SELECT * FROM bindings WHERE id=?", (bid,)).fetchone()
    return row_to_dict(r) if r else None


def write_bindings(rows, actor=None, write_audit=True):
    """整表替换（备份恢复用），事务。"""
    if not isinstance(rows, list):
        raise ValueError("bindings 必须是数组")
    with db.connect() as conn:
        old_count = conn.execute("SELECT COUNT(*) FROM bindings").fetchone()[0]
        conn.execute("DELETE FROM bindings")
        db.insert_bindings(conn, rows)
        if write_audit:
            audit.log(actor, "bindings.replace", old={"count": old_count},
                      new={"count": len(rows)}, detail="整表替换（备份恢复）", conn=conn)
    return len(rows)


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


def create_binding(row, actor=None):
    with db.connect() as conn:
        validate_binding(row, conn)
        cols = [c for _, c in FIELDS]
        sort = conn.execute("SELECT COALESCE(MAX(sort),-1)+1 FROM bindings").fetchone()[0]
        cur = conn.execute(
            f"INSERT INTO bindings({','.join(cols)},sort) VALUES({','.join('?' * len(cols))},?)",
            (*row_values(row), sort))
        new = _get(conn, cur.lastrowid)
        audit.log(actor, "binding.create", point_id=new["pointId"],
                  binding_id=new["id"], new=new, conn=conn)
        return cur.lastrowid


def update_binding(bid, row, actor=None):
    with db.connect() as conn:
        old = _get(conn, bid)
        if not old:
            raise LookupError("绑定不存在，可能已被删除")
        validate_binding(row, conn, exclude_id=bid, original_point_id=old["pointId"])
        if not row.get("deviceName"):  # 后台单行保存不带 deviceName，保留旧设备名不写空
            row = {**row, "deviceName": old.get("deviceName")}
        cols = [c for _, c in FIELDS]
        conn.execute(f"UPDATE bindings SET {','.join(c + '=?' for c in cols)} WHERE id=?",
                     (*row_values(row), bid))
        new = _get(conn, bid)
        audit.log(actor, "binding.update", point_id=new["pointId"],
                  binding_id=bid, old=old, new=new, conn=conn)


def delete_binding(bid, actor=None):
    with db.connect() as conn:
        old = _get(conn, bid)
        if not old:
            raise LookupError("绑定不存在，可能已被删除")
        conn.execute("DELETE FROM bindings WHERE id=?", (bid,))
        audit.log(actor, "binding.delete", point_id=old["pointId"],
                  binding_id=bid, old=old, conn=conn)


def batch_bindings(ids, action, source_type=None, actor=None):
    ids = [int(i) for i in ids if str(i).isdigit()]
    if not ids:
        raise ValueError("未选择已保存的绑定")
    with db.connect() as conn:
        marks = ",".join("?" * len(ids))
        old = [{"id": r["id"], "pointId": r["point_id"], "enabled": r["enabled"],
                "sourceType": r["source_type"]}
               for r in conn.execute(
                   f"SELECT id,point_id,enabled,source_type FROM bindings WHERE id IN ({marks})", ids)]
        if action in ("enable", "disable"):
            cur = conn.execute(f"UPDATE bindings SET enabled=? WHERE id IN ({marks})",
                               (1 if action == "enable" else 0, *ids))
            new = {"action": action, "enabled": 1 if action == "enable" else 0,
                   "pointIds": [o["pointId"] for o in old]}
        elif action == "source":
            if source_type not in ("mqtt", "iotdb"):
                raise ValueError("数据源必须是 mqtt 或 iotdb")
            cur = conn.execute(f"UPDATE bindings SET source_type=? WHERE id IN ({marks})",
                               (source_type, *ids))
            new = {"action": action, "sourceType": source_type,
                   "pointIds": [o["pointId"] for o in old]}
        else:
            raise ValueError("未知批量操作")
        audit.log(actor, "bindings.batch", old=old, new=new,
                  detail=f"批量{action} {cur.rowcount} 条", conn=conn)
        return cur.rowcount


# ---------- CSV / JSON 批量导入 ----------
def template_csv():
    """导入模板：表头 + 两行示例（示例行导入前请改成真实点位或删掉）。"""
    out = io.StringIO()
    w = csv.writer(out, lineterminator="\n")
    w.writerow(CSV_COLUMNS)
    w.writerow(["filling", "FIL01", "灌装机", "FIL01_FillingHead", "FIL01.EXAMPLE_TEMP",
                "示例温度（改我）", "℃", 0, 100, "mqtt", "yogurt/factory/filling/FIL01",
                "EXAMPLE_TEMP", "EXAMPLE_TEMP",
                "root.yogurt.factory.filling.FIL01.EXAMPLE_TEMP", "value", 1])
    w.writerow(["filling", "FIL01", "灌装机", "FIL01_Body", "FIL01.EXAMPLE_RUN",
                "示例运行状态（改我）", "-", 0, 1, "mqtt", "yogurt/factory/filling/FIL01",
                "EXAMPLE_RUN", "EXAMPLE_RUN",
                "root.yogurt.factory.filling.FIL01.EXAMPLE_RUN", "status", 1])
    return out.getvalue()


def parse_csv(text):
    """CSV 文本 -> [(行号, dict)]。行号含表头（表头=1，第一条数据=2）。"""
    text = (text or "").lstrip("\ufeff")
    reader = csv.DictReader(io.StringIO(text))
    if not reader.fieldnames:
        raise ImportValidationError([{"row": 1, "field": None, "message": "CSV 为空或缺表头"}])
    headers = [(h or "").strip() for h in reader.fieldnames]
    missing = [k for k, _ in REQUIRED if k not in headers]
    if missing:
        raise ImportValidationError([{"row": 1, "field": ",".join(missing),
                                      "message": f"表头缺必填列：{','.join(missing)}"
                                                 f"（请用模板下载的表头）"}])
    rows = []
    for i, raw in enumerate(reader):
        row = {(k or "").strip(): (v.strip() if isinstance(v, str) else v)
               for k, v in raw.items() if k}
        if not any(str(v or "").strip() for v in row.values()):
            continue  # 空行跳过
        rows.append((i + 2, row))
    if not rows:
        raise ImportValidationError([{"row": 2, "field": None, "message": "CSV 没有数据行"}])
    return rows


def _parse_enabled(v):
    if v in (None, ""):
        return 1
    if isinstance(v, bool):
        return 1 if v else 0
    s = str(v).strip().lower()
    if s in ("1", "true", "yes", "y", "启用", "是"):
        return 1
    if s in ("0", "false", "no", "n", "禁用", "否"):
        return 0
    return None


def _validate_import_rows(numbered_rows):
    """整批校验，返回 (清洗后行列表, 错误清单)。不查库内重复——upsert 语义。"""
    errors, cleaned, seen = [], [], {}
    for lineno, raw in numbered_rows:
        if not isinstance(raw, dict):
            errors.append({"row": lineno, "field": None, "message": "该行不是对象/列数不对"})
            continue
        row = {}
        for k in CSV_COLUMNS:
            v = raw.get(k)
            row[k] = v.strip() if isinstance(v, str) else v
        row["sourceType"] = row.get("sourceType") or "mqtt"
        row["behavior"] = row.get("behavior") or "value"
        for key, label in REQUIRED:
            if not str(row.get(key) or "").strip():
                errors.append({"row": lineno, "field": key, "message": f"{label}不能为空"})
        if row.get("workshop") and row["workshop"] not in WORKSHOPS:
            errors.append({"row": lineno, "field": "workshop",
                           "message": f"车间必须是 {'/'.join(WORKSHOPS)} 之一，收到：{row['workshop']}"})
        if row["behavior"] not in IMPORT_BEHAVIORS:
            errors.append({"row": lineno, "field": "behavior",
                           "message": f"行为必须是 {'/'.join(IMPORT_BEHAVIORS)} 之一，收到：{row['behavior']}"})
        if row["sourceType"] not in ("mqtt", "iotdb"):
            errors.append({"row": lineno, "field": "sourceType",
                           "message": f"数据源必须是 mqtt 或 iotdb，收到：{row['sourceType']}"})
        elif row["sourceType"] == "mqtt" and not str(row.get("topic") or "").strip():
            errors.append({"row": lineno, "field": "topic", "message": "MQTT 数据源必须填 topic"})
        elif row["sourceType"] == "iotdb" and not str(row.get("iotdbPath") or "").strip():
            errors.append({"row": lineno, "field": "iotdbPath", "message": "IoTDB 数据源必须填 IoTDB 路径"})
        lo = hi = None
        for key, label in (("min", "下限"), ("max", "上限")):
            v = row.get(key)
            if v not in (None, ""):
                try:
                    row[key] = float(v)
                    if key == "min":
                        lo = row[key]
                    else:
                        hi = row[key]
                except (TypeError, ValueError):
                    errors.append({"row": lineno, "field": key, "message": f"{label}必须是数字，收到：{v}"})
        if lo is not None and hi is not None and not lo < hi:
            errors.append({"row": lineno, "field": "min",
                           "message": f"量程必须 min<max，收到 min={lo} max={hi}"})
        enabled = _parse_enabled(row.get("enabled"))
        if enabled is None:
            errors.append({"row": lineno, "field": "enabled",
                           "message": f"enabled 必须是 1/0，收到：{row.get('enabled')}"})
        else:
            row["enabled"] = enabled
        key = (str(row.get("pointId") or "").strip(), str(row.get("modelNode") or "").strip())
        if all(key):
            if key in seen:
                errors.append({"row": lineno, "field": "pointId",
                               "message": f"复合键 pointId+modelNode 与第 {seen[key]} 行重复："
                                          f"{key[0]} + {key[1]}"})
            else:
                seen[key] = lineno
        cleaned.append(row)
    return cleaned, errors


def import_rows(numbered_rows, actor=None):
    """整批校验通过才入库（upsert 复合键）；失败抛 ImportValidationError 不入库。"""
    cleaned, errors = _validate_import_rows(numbered_rows)
    if errors:
        raise ImportValidationError(errors)
    created = updated = 0
    with db.connect() as conn:
        cols = [c for _, c in FIELDS]
        sort = conn.execute("SELECT COALESCE(MAX(sort),-1)+1 FROM bindings").fetchone()[0]
        for row in cleaned:
            exist = conn.execute(
                "SELECT id, device_name FROM bindings WHERE point_id=? AND model_node=?",
                (str(row["pointId"]).strip(), str(row["modelNode"]).strip())).fetchone()
            if exist and not row.get("deviceName"):
                row = {**row, "deviceName": exist[1]}
            if exist:
                conn.execute(f"UPDATE bindings SET {','.join(c + '=?' for c in cols)} WHERE id=?",
                             (*row_values(row), exist[0]))
                updated += 1
            else:
                conn.execute(
                    f"INSERT INTO bindings({','.join(cols)},sort) VALUES({','.join('?' * len(cols))},?)",
                    (*row_values(row), sort))
                sort += 1
                created += 1
        total = conn.execute("SELECT COUNT(*) FROM bindings").fetchone()[0]
        audit.log(actor, "bindings.import",
                  new={"created": created, "updated": updated,
                       "pointIds": [r["pointId"] for r in cleaned]},
                  detail=f"批量导入 {len(cleaned)} 行（新增 {created}，更新 {updated}）",
                  conn=conn)
    return {"created": created, "updated": updated, "count": len(cleaned), "total": total}
