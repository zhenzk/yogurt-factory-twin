package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/") {
		// The independent legacy demo keeps its original explicit-token contract.
		if strings.HasPrefix(path, "/api/studio/") && !strings.HasPrefix(path, "/api/studio/visit/") {
			var cleanup func()
			r, cleanup = s.studioAccountContext(r)
			defer cleanup()
		}
		if e := studioHTTPBoundary(r); e != nil {
			deny(w, e)
			return
		}
	}
	if strings.HasPrefix(path, "/api/studio/account/") {
		s.studioAccountRoute(w, r, strings.Trim(strings.TrimPrefix(path, "/api/studio"), "/"))
		return
	}
	// Guest paths deliberately do not inherit the business view token.
	if strings.HasPrefix(path, "/visit/") {
		s.studioVisitPageRoute(w, r, path)
		return
	}
	if strings.HasPrefix(path, "/api/studio/visit/") {
		s.studioVisitPublicRoute(w, r, path)
		return
	}
	if strings.HasPrefix(path, "/api/studio/visit-config/") {
		s.studioVisitConfigRoute(w, r, path)
		return
	}

	// The legacy example is available only under an explicitly started demo server.
	if !s.studioDemo && (path == "/mqtt-sim" || (strings.HasPrefix(path, "/api/") && path != "/api/health" && !strings.HasPrefix(path, "/api/studio/"))) {
		errJSON(w, 404, "当前实例未开启演示示例")
		return
	}
	if r.Method == http.MethodGet && (path == "/factory.html" || path == "/studio-workshop.html") && r.URL.Query().Get("edit") != "1" {
		s.serveStatic(w, r, "/studio-runtime-page.html")
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/runtime/") {
		p := strings.TrimPrefix(path, "/runtime/")
		if strings.HasPrefix(p, "workshops/") {
			parts := strings.Split(strings.TrimPrefix(p, "workshops/"), "/")
			if len(parts) == 2 && studioIDPattern.MatchString(parts[0]) && strings.HasSuffix(parts[1], ".html") && studioIDPattern.MatchString(strings.TrimSuffix(parts[1], ".html")) {
				s.serveStatic(w, r, "/studio-runtime-page.html")
				return
			}
		} else if strings.HasSuffix(p, ".html") && studioIDPattern.MatchString(strings.TrimSuffix(p, ".html")) {
			s.serveStatic(w, r, "/studio-runtime-page.html")
			return
		}
		errJSON(w, 404, "运行路径无效")
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/workshops/") {
		parts := strings.Split(strings.TrimPrefix(path, "/workshops/"), "/")
		if len(parts) == 2 && studioIDPattern.MatchString(parts[0]) && strings.HasSuffix(parts[1], ".html") && studioIDPattern.MatchString(strings.TrimSuffix(parts[1], ".html")) {
			if r.URL.Query().Get("edit") == "1" {
				s.serveStatic(w, r, "/studio-workshop.html")
			} else {
				s.serveStatic(w, r, "/studio-runtime-page.html")
			}
			return
		}
		errJSON(w, 404, "车间路径无效")
		return
	}
	if path == "/" {
		http.Redirect(w, r, "/platform.html", http.StatusFound)
		return
	}
	if strings.HasPrefix(path, "/api/studio/") {
		s.studioRoute(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.doGet(w, r, path)
	case http.MethodPut:
		s.doPut(w, r, path)
	case http.MethodPost:
		s.doPost(w, r, path)
	case http.MethodDelete:
		s.doDelete(w, r, path)
	default:
		errJSON(w, 404, "unknown api")
	}
}

func readJSONBody(r *http.Request) (any, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return v, nil
}
func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}
func bindingFromBody(body any) map[string]any {
	m := asMap(body)
	if inner, ok := m["binding"].(map[string]any); ok {
		return inner
	}
	return m
}

func (s *Server) doGet(w http.ResponseWriter, r *http.Request, path string) {
	switch path {
	case "/api/health":
		// Runtime health validates local Studio storage only. Optional AI/Blender
		// and disconnected real data sources cannot turn a working release unhealthy.
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		var studioFactories, studioAssets, schema int
		if err := s.db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM studio_factories),(SELECT count(*) FROM studio_assets),(SELECT version FROM studio_schema WHERE id=1)").Scan(&studioFactories, &studioAssets, &schema); err != nil || schema != studioSchemaVersion {
			errJSON(w, 503, "platform database/schema check failed")
			return
		}
		health := map[string]any{
			"ok": true, "version": Version, "studioVersion": StudioVersion, "studioSchemaVersion": schema, "sceneProtocolVersion": studioSceneProtocolVersion, "studioMode": s.studioModeName(), "studioFactories": studioFactories, "studioAssets": studioAssets, "uptimeSec": int(time.Since(startTime).Seconds()),
			"databaseReady": true, "datasourceMode": "unconnected", "legacyDemoAvailable": s.studioDemo,
			"authMode": authMode(), "adminTokenConfigured": adminToken() != "",
			"viewTokenConfigured": viewToken() != "",
		}
		health["studioAcquisition"] = "unconnected"
		if s.studioDemo {
			health["studioAcquisition"] = "synthetic-local"
		}
		if s.studioDemo && s.studioMock != nil {
			health["studioAcquisition"] = "synthetic-http-mock"
		}
		if s.studioDemo {
			var n, uniq int
			if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*), COUNT(DISTINCT point_id) FROM bindings").Scan(&n, &uniq); err != nil {
				errJSON(w, 503, "legacy demo database check failed")
				return
			}
			beh := map[string]int{}
			rows, err := s.db.QueryContext(ctx, "SELECT behavior, COUNT(*) FROM bindings GROUP BY behavior")
			if err == nil {
				for rows.Next() {
					var b string
					var c int
					_ = rows.Scan(&b, &c)
					beh[b] = c
				}
				rows.Close()
			}
			ds := s.readDatasource()
			health["bindings"], health["uniquePoints"], health["behavior"], health["datasourceMode"], health["seedVersion"] = n, uniq, beh, ds["mode"], SeedVersion
		}
		writeJSON(w, 200, health)
	case "/api/bindings":
		if _, e := checkRead(r); e != nil {
			deny(w, e)
			return
		}
		rows, err := s.readBindings()
		if err != nil {
			errJSON(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"version": 1, "source": "sqlite", "count": len(rows), "bindings": rows})
	case "/api/bindings/template.csv":
		if _, e := checkRead(r); e != nil {
			deny(w, e)
			return
		}
		body := "\ufeff" + templateCSV()
		h := w.Header()
		h.Set("Content-Type", "text/csv; charset=utf-8")
		h.Set("Content-Disposition", `attachment; filename="bindings-template.csv"`)
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		_, _ = io.WriteString(w, body)
	case "/api/audit":
		if _, e := checkAudit(r); e != nil {
			deny(w, e)
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit == 0 {
			limit = 200
		}
		rows, err := s.listAudit(limit)
		if err != nil {
			errJSON(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "count": len(rows), "audit": rows})
	case "/api/sim/status":
		writeJSON(w, 200, s.sim.status())
	case "/mqtt-sim":
		s.sim.serve(w, r)
	case "/api/datasource":
		if _, e := checkRead(r); e != nil {
			deny(w, e)
			return
		}
		writeJSON(w, 200, s.readDatasource())
	default:
		if strings.HasPrefix(path, "/api/") {
			errJSON(w, 404, "unknown api")
			return
		}
		s.serveStatic(w, r, path)
	}
}

func (s *Server) doPut(w http.ResponseWriter, r *http.Request, path string) {
	if path != "/api/bindings" && path != "/api/datasource" && !strings.HasPrefix(path, "/api/bindings/") {
		errJSON(w, 404, "unknown api")
		return
	}
	role, e := checkWrite(r)
	if e != nil {
		deny(w, e)
		return
	}
	body, err := readJSONBody(r)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	switch {
	case path == "/api/bindings":
		var rows []map[string]any
		if arr, ok := body.([]any); ok {
			for _, it := range arr {
				rows = append(rows, asMap(it))
			}
		} else if arr, ok := asMap(body)["bindings"].([]any); ok {
			for _, it := range arr {
				rows = append(rows, asMap(it))
			}
		}
		n, err := s.writeBindings(rows, role, true)
		if err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "source": "sqlite", "count": n})
	case strings.HasPrefix(path, "/api/bindings/"):
		id, err := strconv.ParseInt(path[strings.LastIndex(path, "/")+1:], 10, 64)
		if err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		if err := s.updateBinding(id, bindingFromBody(body), role); err != nil {
			if errors.Is(err, errNotFound) {
				errJSON(w, 404, err.Error())
			} else {
				errJSON(w, 400, err.Error())
			}
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "source": "sqlite", "id": id})
	case path == "/api/datasource":
		cfg, ok := body.(map[string]any)
		if !ok {
			errJSON(w, 400, "datasource 必须是对象")
			return
		}
		if err := s.writeDatasource(cfg, role, true); err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "source": "sqlite"})
	}
}

func (s *Server) doDelete(w http.ResponseWriter, r *http.Request, path string) {
	if !strings.HasPrefix(path, "/api/bindings/") {
		errJSON(w, 404, "unknown api")
		return
	}
	role, e := checkWrite(r)
	if e != nil {
		deny(w, e)
		return
	}
	id, err := strconv.ParseInt(path[strings.LastIndex(path, "/")+1:], 10, 64)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	if err := s.deleteBinding(id, role); err != nil {
		if errors.Is(err, errNotFound) {
			errJSON(w, 404, err.Error())
		} else {
			errJSON(w, 400, err.Error())
		}
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "source": "sqlite", "id": id})
}

func (s *Server) doPost(w http.ResponseWriter, r *http.Request, path string) {
	if path != "/api/bindings" && path != "/api/bindings/batch" && path != "/api/bindings/import" && path != "/api/reset" {
		errJSON(w, 404, "unknown api")
		return
	}
	role, e := checkWrite(r)
	if e != nil {
		deny(w, e)
		return
	}
	if path == "/api/bindings/import" {
		s.doImport(w, r, role)
		return
	}
	if path == "/api/reset" {
		rows := s.seedBindings()
		n, err := s.writeBindings(rows, role, false)
		if err != nil {
			errJSON(w, 500, err.Error())
			return
		}
		ds, _ := s.loadJSONFile("config/datasource.json", map[string]any{"mode": "mock"}).(map[string]any)
		_ = s.writeDatasource(ds, role, false)
		// 审计 reset（单独事务）
		s.writeMu.Lock()
		tx, err := s.db.Begin()
		if err == nil {
			_ = auditLog(tx, role, "reset", nil, nil, nil, map[string]any{"count": n}, "恢复默认（config/*.json 重新导入）")
			_ = tx.Commit()
		}
		s.writeMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "source": "sqlite", "count": n})
		return
	}
	body, err := readJSONBody(r)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	if path == "/api/bindings" {
		id, err := s.createBinding(bindingFromBody(body), role)
		if err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		writeJSON(w, 201, map[string]any{"ok": true, "source": "sqlite", "id": id})
		return
	}
	// batch
	m := asMap(body)
	var ids []int64
	if arr, ok := m["ids"].([]any); ok {
		for _, it := range arr {
			if f, ok := toFloat(it); ok {
				ids = append(ids, int64(f))
			} else if n, err := strconv.ParseInt(strOf(it), 10, 64); err == nil {
				ids = append(ids, n)
			}
		}
	}
	n, err := s.batchBindings(ids, strOf(m["action"]), strOf(m["sourceType"]), role)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "source": "sqlite", "count": n})
}

func (s *Server) doImport(w http.ResponseWriter, r *http.Request, role string) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ctype := strings.ToLower(r.Header.Get("Content-Type"))
	text := strings.TrimPrefix(string(raw), "\ufeff")
	trimmed := strings.TrimSpace(text)
	var numbered []numberedRow
	if strings.Contains(ctype, "csv") || (trimmed != "" && !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[")) {
		numbered, err = parseCSV(text)
	} else {
		var body any
		if trimmed != "" {
			if err := json.Unmarshal([]byte(text), &body); err != nil {
				errJSON(w, 400, err.Error())
				return
			}
		}
		if m, ok := body.(map[string]any); ok {
			if csvText, ok := m["csv"].(string); ok {
				numbered, err = parseCSV(csvText)
			}
		}
		if numbered == nil && err == nil {
			var arr []any
			if a, ok := body.([]any); ok {
				arr = a
			} else if m, ok := body.(map[string]any); ok {
				if a, ok := m["rows"].([]any); ok {
					arr = a
				} else if a, ok := m["bindings"].([]any); ok {
					arr = a
				}
			}
			if len(arr) == 0 {
				errJSON(w, 400, `导入内容为空：请传 CSV 文本，或 JSON {rows:[...]} / {csv:"..."}`)
				return
			}
			for i, it := range arr {
				numbered = append(numbered, numberedRow{i + 1, asMap(it)})
			}
		}
	}
	if err != nil {
		var ie *importError
		if errors.As(err, &ie) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": ie.Error(), "errors": ie.Errors})
		} else {
			errJSON(w, 400, err.Error())
		}
		return
	}
	result, err := s.importRows(numbered, role)
	if err != nil {
		var ie *importError
		if errors.As(err, &ie) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": ie.Error(), "errors": ie.Errors})
		} else {
			errJSON(w, 400, err.Error())
		}
		return
	}
	out := map[string]any{"ok": true, "source": "sqlite"}
	for k, v := range result {
		out[k] = v
	}
	writeJSON(w, 200, out)
}
