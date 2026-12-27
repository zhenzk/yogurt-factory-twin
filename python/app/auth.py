# -*- coding: utf-8 -*-
"""口令鉴权。

规则（查看开放、配置写操作受控）：
- 设了 TWIN_ADMIN_TOKEN：所有配置写操作必须带对口令
  （请求头 X-Twin-Token，或 Authorization: Bearer <口令>），角色 admin。
- 未设 TWIN_ADMIN_TOKEN 且不在 Render：本地/内网默认允许写，角色
  anonymous-local（方便单机/内网验收；审计日志会记这个角色）。
- 未设 TWIN_ADMIN_TOKEN 但检测到 Render 环境（RENDER=true）：公网只读，
  写操作一律 403，health 标注 authMode=readonly-public，避免任何人改点位；
  管理员在 Render 控制台 Environment 里加 TWIN_ADMIN_TOKEN 后重启即可恢复写，
  不会把自己锁死。
- 可选 TWIN_VIEW_TOKEN：默认不设、查看开放（大屏前端不带口令）。
  一旦设置，GET /api/bindings、/api/datasource、模板下载需带 view 或 admin
  口令——只应在反向代理能为大屏注入 X-Twin-Token 头时启用，见 DEPLOY_FACTORY.md。
  /api/health 始终开放（健康检查用，只含计数与模式）；审计日志不接受 view 口令。
"""
import hmac
import os

READONLY_HINT = ("公网只读模式：服务端未设置 TWIN_ADMIN_TOKEN，配置写操作已被拒绝。"
                 "请在 Render 控制台该服务的 Environment 中添加环境变量 "
                 "TWIN_ADMIN_TOKEN（自设口令）并重启/重新部署，然后在后台页顶部"
                 "填入同一口令再保存。")
ADMIN_HINT = ("需要配置口令：请在后台页顶部填入服务端环境变量 "
              "TWIN_ADMIN_TOKEN 对应的口令后重试。")
VIEW_HINT = ("需要查看口令：服务端已设置 TWIN_VIEW_TOKEN，"
             "请带 X-Twin-Token 请求头（view 或 admin 口令）。")


def _env(name):
    return (os.environ.get(name) or "").strip()


def admin_token():
    return _env("TWIN_ADMIN_TOKEN")


def view_token():
    return _env("TWIN_VIEW_TOKEN")


def is_render():
    v = _env("RENDER").lower()
    return v not in ("", "0", "false", "no", "off")


def auth_mode():
    if admin_token():
        return "admin-token"
    if is_render():
        return "readonly-public"
    return "open-local"


def extract_token(headers):
    token = (headers.get("X-Twin-Token") or "").strip()
    if token:
        return token
    auth = (headers.get("Authorization") or "").strip()
    if auth.lower().startswith("bearer "):
        return auth[7:].strip()
    return ""


def _match(given, expected):
    return bool(expected) and bool(given) and hmac.compare_digest(given, expected)


def check_write(headers):
    """返回 (role, error)。role 非空表示放行；error 为 (status, message, code)。"""
    token = extract_token(headers)
    if admin_token():
        if _match(token, admin_token()):
            return "admin", None
        return None, (403, ADMIN_HINT, "admin_token_required")
    if is_render():
        return None, (403, READONLY_HINT, "readonly_public")
    return "anonymous-local", None


def check_read(headers):
    """配置类 GET：未设 view 口令时开放；设了则需 view 或 admin 口令。"""
    if not view_token():
        return "viewer", None
    token = extract_token(headers)
    if _match(token, admin_token()):
        return "admin", None
    if _match(token, view_token()):
        return "viewer", None
    return None, (403, VIEW_HINT, "view_token_required")


def check_audit(headers):
    """审计日志：需配置口令，或本地/内网未设口令时放行；Render 未设口令时拒绝。"""
    token = extract_token(headers)
    if admin_token():
        if _match(token, admin_token()):
            return "admin", None
        return None, (403, ADMIN_HINT, "admin_token_required")
    if is_render():
        return None, (403, READONLY_HINT, "readonly_public")
    return "anonymous-local", None
