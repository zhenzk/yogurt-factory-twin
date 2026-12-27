package main

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
)

const readonlyHint = "公开演示仅供查看；配置及发布操作请使用独立本地或经授权的厂内实例。"
const adminHint = "需要配置口令：请在后台页顶部填入服务端环境变量 TWIN_ADMIN_TOKEN 对应的口令后重试。"
const viewHint = "需要查看口令：服务端已设置 TWIN_VIEW_TOKEN，请带 X-Twin-Token 请求头（view 或 admin 口令）。"

// Render is the public teaching display, not a maintenance instance.
// Ignore old shared demo tokens, including values formerly in Git.
func adminToken() string {
	if isRender() {
		return renderDemoAccountGate
	}
	return strings.TrimSpace(os.Getenv("TWIN_ADMIN_TOKEN"))
}
func viewToken() string { return strings.TrimSpace(os.Getenv("TWIN_VIEW_TOKEN")) }
func isRender() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("RENDER")))
	return v != "" && v != "0" && v != "false" && v != "no" && v != "off"
}
func authMode() string {
	if isRender() && renderDemoAccountGate != "" {
		return "demo-account"
	}
	if adminToken() != "" {
		return "admin-token"
	}
	if isRender() {
		return "readonly-public"
	}
	return "open-local"
}
func extractToken(r *http.Request) string {
	if t := strings.TrimSpace(r.Header.Get("X-Twin-Token")); t != "" {
		return t
	}
	a := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(a) > 7 && strings.EqualFold(a[:7], "bearer ") {
		return strings.TrimSpace(a[7:])
	}
	return ""
}
func match(given, expected string) bool {
	return expected != "" && given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(expected)) == 1
}

type authErr struct {
	status int
	msg    string
	code   string
}

func checkWrite(r *http.Request) (string, *authErr) {
	if !studioAccountActive(r) {
		return "", &authErr{403, errStudioAccountRevoked.Error(), "account_session_revoked"}
	}
	if a, ok := studioAccountWho(r); ok {
		return "account:" + a.Username, nil
	}
	if isRender() {
		return "", &authErr{403, "公开演示：请使用已授权的独立维护账号登录。", "demo_login_required"}
	}
	if adminToken() != "" {
		if match(extractToken(r), adminToken()) {
			return "admin", nil
		}
		return "", &authErr{403, adminHint, "admin_token_required"}
	}
	if isRender() {
		return "", &authErr{403, readonlyHint, "readonly_public"}
	}
	return "anonymous-local", nil
}
func checkRead(r *http.Request) (string, *authErr) {
	if !studioAccountActive(r) {
		return "", &authErr{403, errStudioAccountRevoked.Error(), "account_session_revoked"}
	}
	if a, ok := studioAccountWho(r); ok {
		return "account:" + a.Username, nil
	}
	if viewToken() == "" {
		return "viewer", nil
	}
	t := extractToken(r)
	if match(t, adminToken()) {
		return "admin", nil
	}
	if match(t, viewToken()) {
		return "viewer", nil
	}
	return "", &authErr{403, viewHint, "view_token_required"}
}
func checkAudit(r *http.Request) (string, *authErr) {
	if !studioAccountActive(r) {
		return "", &authErr{403, errStudioAccountRevoked.Error(), "account_session_revoked"}
	}
	if a, ok := studioAccountWho(r); ok {
		return "account:" + a.Username, nil
	}
	if isRender() {
		return "", &authErr{403, "公开演示：请使用已授权的独立维护账号登录。", "demo_login_required"}
	}
	if adminToken() != "" {
		if match(extractToken(r), adminToken()) {
			return "admin", nil
		}
		return "", &authErr{403, adminHint, "admin_token_required"}
	}
	if isRender() {
		return "", &authErr{403, readonlyHint, "readonly_public"}
	}
	return "anonymous-local", nil
}
func deny(w http.ResponseWriter, e *authErr) {
	writeJSON(w, e.status, map[string]any{"ok": false, "error": e.msg, "code": e.code, "authMode": authMode()})
}
