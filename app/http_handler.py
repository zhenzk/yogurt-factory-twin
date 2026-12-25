# -*- coding: utf-8 -*-
"""HTTP 路由与静态托管。接口与拆分前保持兼容，新增：
GET  /api/audit                     审计日志最近 200 条（配置口令或本地）
POST /api/bindings/import           CSV 文本 / JSON rows 批量导入（整批校验）
GET  /api/bindings/template.csv     导入模板下载
写操作鉴权见 app/auth.py；health 新增 authMode 等字段（原字段不变）。
"""
import base64
import json
import mimetypes
import sys
import time
from http.server import BaseHTTPRequestHandler
from urllib.parse import parse_qs, unquote, urlparse

from . import audit, auth, bindings, datasource, db, sim
from .config import ROOT, SEED_VERSION, START_TIME, VERSION

_FORBIDDEN_NAMES = {"dockerfile", "docker-compose.yml", "docker-compose.yaml",
                    "render.yaml", ".env", ".env.example"}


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

    def read_body_raw(self):
        length = int(self.headers.get("Content-Length") or 0)
        return self.rfile.read(length) if length else b""

    def read_body_json(self):
        raw = self.read_body_raw()
        return json.loads(raw.decode("utf-8")) if raw else {}

    def _deny(self, error):
        status, message, code = error
        self.send_json({"ok": False, "error": message, "code": code,
                        "authMode": auth.auth_mode()}, status)
        return None

    def require_write(self):
        role, error = auth.check_write(self.headers)
        return role if not error else self._deny(error)

    def require_read(self):
        role, error = auth.check_read(self.headers)
        return role if not error else self._deny(error)

    # ---------- API ----------
    def do_GET(self):
        parsed = urlparse(self.path)
        path = parsed.path
        try:
            if path == "/api/health":
                with db.connect() as conn:
                    n, uniq = conn.execute(
                        "SELECT COUNT(*), COUNT(DISTINCT point_id) FROM bindings").fetchone()
                    beh = {r[0]: r[1] for r in conn.execute(
                        "SELECT behavior, COUNT(*) FROM bindings GROUP BY behavior")}
                ds = datasource.read_datasource()
                return self.send_json({
                    "ok": True, "version": VERSION, "uptimeSec": int(time.time() - START_TIME),
                    "bindings": n, "uniquePoints": uniq, "behavior": beh,
                    "datasourceMode": ds.get("mode"), "seedVersion": SEED_VERSION,
                    "authMode": auth.auth_mode(),
                    "adminTokenConfigured": bool(auth.admin_token()),
                    "viewTokenConfigured": bool(auth.view_token())})
            if path == "/api/bindings":
                if not self.require_read():
                    return
                rows = bindings.read_bindings()
                return self.send_json({"version": 1, "source": "sqlite",
                                       "count": len(rows), "bindings": rows})
            if path == "/api/bindings/template.csv":
                if not self.require_read():
                    return
                body = ("\ufeff" + bindings.template_csv()).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "text/csv; charset=utf-8")
                self.send_header("Content-Disposition",
                                 'attachment; filename="bindings-template.csv"')
                self.send_header("Content-Length", str(len(body)))
                self.send_header("Cache-Control", "no-store")
                self.end_headers()
                self.wfile.write(body)
                return
            if path == "/api/audit":
                role, error = auth.check_audit(self.headers)
                if error:
                    return self._deny(error)
                limit = (parse_qs(parsed.query).get("limit") or ["200"])[0]
                rows = audit.list_audit(int(limit) if str(limit).isdigit() else 200)
                return self.send_json({"ok": True, "count": len(rows), "audit": rows})
            if path == "/api/sim/status":
                return self.send_json(sim.sim_status())
            if path == "/mqtt-sim":
                return sim.serve_sim_mqtt(self)
            if path == "/api/datasource":
                if not self.require_read():
                    return
                return self.send_json(datasource.read_datasource())
            if path.startswith("/api/"):
                return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 500)
        self.serve_static(path)

    def do_PUT(self):
        path = urlparse(self.path).path
        try:
            if path not in ("/api/bindings", "/api/datasource") \
                    and not path.startswith("/api/bindings/"):
                self.read_body_raw()
                return self.send_json({"ok": False, "error": "unknown api"}, 404)
            role = self.require_write()
            if not role:
                self.read_body_raw()  # 排空请求体，保持连接可用
                return
            body = self.read_body_json()
            if path == "/api/bindings":
                n = bindings.write_bindings(
                    body.get("bindings", body if isinstance(body, list) else []), actor=role)
                return self.send_json({"ok": True, "source": "sqlite", "count": n})
            if path.startswith("/api/bindings/"):
                bid = int(path.rsplit("/", 1)[1])
                bindings.update_binding(bid, body.get("binding", body), actor=role)
                return self.send_json({"ok": True, "source": "sqlite", "id": bid})
            if path == "/api/datasource":
                datasource.write_datasource(body, actor=role)
                return self.send_json({"ok": True, "source": "sqlite"})
            return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except LookupError as e:
            return self.send_json({"ok": False, "error": str(e)}, 404)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 400)

    def do_DELETE(self):
        path = urlparse(self.path).path
        try:
            if not path.startswith("/api/bindings/"):
                return self.send_json({"ok": False, "error": "unknown api"}, 404)
            role = self.require_write()
            if not role:
                return
            if path.startswith("/api/bindings/"):
                bid = int(path.rsplit("/", 1)[1])
                bindings.delete_binding(bid, actor=role)
                return self.send_json({"ok": True, "source": "sqlite", "id": bid})
            return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except LookupError as e:
            return self.send_json({"ok": False, "error": str(e)}, 404)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 400)

    def do_POST(self):
        path = urlparse(self.path).path
        try:
            if path not in ("/api/bindings", "/api/bindings/batch",
                            "/api/bindings/import", "/api/reset"):
                self.read_body_raw()
                return self.send_json({"ok": False, "error": "unknown api"}, 404)
            role = self.require_write()
            if not role:
                self.read_body_raw()
                return
            if path == "/api/bindings/import":
                return self._import(role)
            body = self.read_body_json() if path.startswith("/api/bindings") else {}
            if path == "/api/bindings":
                bid = bindings.create_binding(body.get("binding", body), actor=role)
                return self.send_json({"ok": True, "source": "sqlite", "id": bid}, 201)
            if path == "/api/bindings/batch":
                n = bindings.batch_bindings(body.get("ids", []), body.get("action"),
                                            body.get("sourceType"), actor=role)
                return self.send_json({"ok": True, "source": "sqlite", "count": n})
            if path == "/api/reset":
                rows = db.load_json_file(ROOT / "config" / "bindings.json", {}).get("bindings", [])
                n = bindings.write_bindings(rows, actor=role, write_audit=False)
                datasource.write_datasource(
                    db.load_json_file(ROOT / "config" / "datasource.json", {"mode": "mock"}),
                    actor=role, write_audit=False)
                audit.log(role, "reset", new={"count": n},
                          detail="恢复默认（config/*.json 重新导入）")
                return self.send_json({"ok": True, "source": "sqlite", "count": n})
            return self.send_json({"ok": False, "error": "unknown api"}, 404)
        except bindings.ImportValidationError as e:
            return self.send_json({"ok": False, "error": str(e), "errors": e.errors}, 400)
        except ValueError as e:
            return self.send_json({"ok": False, "error": str(e)}, 400)
        except Exception as e:
            return self.send_json({"ok": False, "error": str(e)}, 500)

    def _import(self, role):
        raw = self.read_body_raw()
        ctype = (self.headers.get("Content-Type") or "").lower()
        text = raw.decode("utf-8-sig", errors="replace")
        numbered = None
        if "csv" in ctype or (text.strip() and not text.lstrip().startswith(("{", "["))):
            numbered = bindings.parse_csv(text)
        else:
            body = json.loads(text) if text.strip() else {}
            if isinstance(body, dict) and isinstance(body.get("csv"), str):
                numbered = bindings.parse_csv(body["csv"])
            else:
                rows = body if isinstance(body, list) else (
                    body.get("rows") or body.get("bindings") or [])
                if not isinstance(rows, list) or not rows:
                    raise ValueError("导入内容为空：请传 CSV 文本，或 JSON {rows:[...]} / {csv:\"...\"}")
                numbered = [(i + 1, r) for i, r in enumerate(rows)]
        result = bindings.import_rows(numbered, actor=role)
        return self.send_json({"ok": True, "source": "sqlite", **result})

    # ---------- 静态文件 ----------
    def serve_static(self, url_path):
        rel = unquote(url_path).lstrip("/") or "index.html"
        target = (ROOT / rel).resolve()
        if ROOT not in target.parents and target != ROOT:
            return self.send_json({"ok": False, "error": "forbidden"}, 403)
        # 数据库、后端源码与部署文件不对外提供下载
        parts = target.relative_to(ROOT).parts
        if (target.suffix in (".db", ".db-wal", ".db-shm", ".py", ".pyc")
                or "data" in parts or "app" in parts
                or target.name.lower() in _FORBIDDEN_NAMES):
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
