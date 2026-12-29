package main

import (
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// API boundary precedes every business/admin/visit/legacy handler. No-token
// development is only direct loopback, not a trusted reverse proxy or DNS name.
// Authenticated LAN clients retain normal hostnames and explicit credentials.
func studioAuthority(authority, scheme string) (string, string, bool) {
	if authority == "" || strings.TrimSpace(authority) != authority || strings.HasSuffix(authority, ":") {
		return "", "", false
	}
	u, e := url.Parse(scheme + "://" + authority)
	if e != nil || u.User != nil || u.Host != authority || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
		return "", "", false
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	n, e := strconv.Atoi(port)
	if e != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return "", "", false
	}
	return host, port, true
}
func studioDirectLoopback(r *http.Request) bool {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host, port, ok := studioAuthority(r.Host, scheme)
	ip := net.ParseIP(host)
	if !ok || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
		return false
	}
	remote, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil || net.ParseIP(remote) == nil || !net.ParseIP(remote).IsLoopback() {
		return false
	}
	if l, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
		_, actual, e := net.SplitHostPort(l.String())
		if e != nil || port != actual {
			return false
		}
	}
	// A reverse proxy needs an explicitly configured administrator token.
	for _, key := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Port", "X-Real-IP"} {
		if len(r.Header.Values(key)) > 0 {
			return false
		}
	}
	return true
}
func studioSameBrowserOrigin(r *http.Request) bool {
	site := r.Header.Values("Sec-Fetch-Site")
	if len(site) > 1 || (len(site) == 1 && !strings.EqualFold(strings.TrimSpace(site[0]), "same-origin")) {
		return false
	}
	origins := r.Header.Values("Origin")
	if len(origins) == 0 {
		return true
	} // local CLI / server-side client, not ambient browser authority
	if len(origins) != 1 {
		return false
	}
	origin := origins[0]
	u, e := url.Parse(origin)
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Host == "" || origin != u.Scheme+"://"+u.Host {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	// Only explicitly authenticated reverse proxies may signal TLS termination.
	// This is not used as authentication and never enables anonymous proxy writes.
	if scheme == "http" && adminToken() != "" && (match(extractToken(r), adminToken()) || (strings.HasPrefix(r.URL.Path, "/api/studio/account/") && studioApprovedAccountTransport(r)) || studioAccountAuthenticatedProxy(r)) && len(r.Header.Values("X-Forwarded-Proto")) == 1 && r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	oh, op, ok := studioAuthority(u.Host, u.Scheme)
	rh, rp, valid := studioAuthority(r.Host, scheme)
	return ok && valid && u.Scheme == scheme && oh == rh && op == rp
}
func studioHTTPBoundary(r *http.Request) *authErr {
	if isRender() {
		p := r.URL.Path
		if renderDemoShared {
			if strings.HasPrefix(p, "/api/studio/portable") || (p == "/api/studio/assets" && r.Method != http.MethodGet && r.Method != http.MethodHead) {
				return &authErr{403, "共享演示不允许上传模型或导入导出项目包，请使用本机独立实例", "demo_upload_disabled"}
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && p != "/api/studio/account/logout" {
				if _, ok := studioAccountWho(r); ok && !renderDemoAllowWrite(time.Now()) {
					return &authErr{429, "共享演示写入频率达到上限，请一分钟后重试", "demo_write_limit"}
				}
			}
		}
		if strings.HasPrefix(p, "/api/studio/release-archive/") || (!strings.HasPrefix(p, "/api/studio/") && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions) {
			return &authErr{403, "公开演示不启用私有实例归档或旧数据写入", "demo_feature_disabled"}
		}
	}
	if adminToken() == "" && !isRender() && !studioDirectLoopback(r) {
		return &authErr{403, "无管理口令仅允许本机直连，禁止异常Host或反代；内网/反代请配置管理口令", "local_host_required"}
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return nil
	}
	if !studioSameBrowserOrigin(r) {
		return &authErr{403, "拒绝跨源或跨站API请求", "cross_origin_rejected"}
	}
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return nil
	}
	types := r.Header.Values("Content-Type")
	if len(types) != 1 {
		return &authErr{415, "请求必须声明有效的内容类型", "unsupported_content_type"}
	}
	kind, _, e := mime.ParseMediaType(types[0])
	if e != nil {
		return &authErr{415, "请求内容类型无效", "unsupported_content_type"}
	}
	path := strings.TrimRight(r.URL.Path, "/")
	valid := kind == "application/json"
	switch path {
	case "/api/studio/assets":
		valid = kind == "application/octet-stream" || kind == "model/gltf-binary" || kind == "image/png" || kind == "image/jpeg"
	case "/api/studio/portable/import", "/api/studio/portable/preflight":
		valid = kind == "application/zip" || kind == "application/octet-stream"
	case "/api/bindings/import":
		valid = kind == "text/csv" || kind == "application/csv" || kind == "application/json"
	}
	if r.Method == http.MethodPut && studioThumbnailAssetID(strings.TrimPrefix(path, "/api/studio/")) != "" && strings.HasPrefix(path, "/api/studio/assets/") {
		valid = kind == "image/png" || kind == "image/jpeg"
	}
	if !valid {
		return &authErr{415, "请求内容类型与接口不匹配", "unsupported_content_type"}
	}
	return nil
}
