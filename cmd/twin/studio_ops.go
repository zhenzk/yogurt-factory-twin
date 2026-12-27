package main

import (
	"database/sql"
	"net/http"
	"os"
	"runtime"
	"time"
)

const studioAuditKeep = 5000

func (s *Server) initStudioOps() error {
	_, e := s.db.Exec("CREATE TABLE IF NOT EXISTS studio_audit(seq INTEGER PRIMARY KEY AUTOINCREMENT,at TEXT NOT NULL,action TEXT NOT NULL,target TEXT NOT NULL,actor TEXT NOT NULL,revision INTEGER NOT NULL,generation INTEGER NOT NULL)")
	return e
}

type studioExec interface {
	Exec(string, ...any) (sql.Result, error)
}

func studioAudit(q studioExec, r *http.Request, action, target string, rev, gen int) error {
	if !studioAccountActive(r) {
		return errStudioAccountRevoked
	}
	actor := "local-editor"
	if adminToken() != "" && match(extractToken(r), adminToken()) {
		actor = "administrator"
	}
	if who, ok := studioAccountWho(r); ok {
		actor = who.Name + "（" + who.Username + "）"
	}
	if _, e := q.Exec("INSERT INTO studio_audit(at,action,target,actor,revision,generation) VALUES(?,?,?,?,?,?)", time.Now().UTC().Format(time.RFC3339Nano), action, target, actor, rev, gen); e != nil {
		return e
	}
	_, e := q.Exec("DELETE FROM studio_audit WHERE seq <= (SELECT coalesce(max(seq),0)-? FROM studio_audit)", studioAuditKeep)
	return e
}
func (s *Server) studioOpsRoute(w http.ResponseWriter, r *http.Request) {
	if e := studioWriteAccess(r); e != nil {
		deny(w, e)
		return
	}
	if r.Method != http.MethodGet {
		errJSON(w, 405, "运维指标只读")
		return
	}
	var factories, assets, assetBytes, releases, active, templates, auditCount, pages, pageSize int64
	if e := s.db.QueryRow("SELECT (SELECT count(*) FROM studio_factories),(SELECT count(*) FROM studio_assets),(SELECT coalesce(sum(size),0) FROM studio_assets),(SELECT count(*) FROM studio_releases),(SELECT count(*) FROM studio_release_heads WHERE active_version>0),(SELECT count(*) FROM studio_templates),(SELECT count(*) FROM studio_audit)").Scan(&factories, &assets, &assetBytes, &releases, &active, &templates, &auditCount); e != nil {
		errJSON(w, 500, "运维数据库指标读取失败")
		return
	}
	_ = s.db.QueryRow("PRAGMA page_count").Scan(&pages)
	_ = s.db.QueryRow("PRAGMA page_size").Scan(&pageSize)
	var seq int
	var name, path string
	var diskBytes, walBytes int64
	if s.db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path) == nil {
		if x, e := os.Stat(path); e == nil {
			diskBytes = x.Size()
		}
		if x, e := os.Stat(path + "-wal"); e == nil {
			walBytes = x.Size()
		}
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	stats := s.db.Stats()
	rows, e := s.db.Query("SELECT seq,at,action,target,actor,revision,generation FROM studio_audit ORDER BY seq DESC LIMIT 40")
	if e != nil {
		errJSON(w, 500, "审计读取失败")
		return
	}
	defer rows.Close()
	audit := []map[string]any{}
	for rows.Next() {
		var n, rev, gen int
		var at, act, target, actor string
		if e = rows.Scan(&n, &at, &act, &target, &actor, &rev, &gen); e != nil {
			errJSON(w, 500, "审计读取失败")
			return
		}
		audit = append(audit, map[string]any{"Seq": n, "At": at, "Action": act, "Target": target, "Actor": actor, "Revision": rev, "Generation": gen})
	}
	if rows.Err() != nil {
		errJSON(w, 500, "审计读取失败")
		return
	}
	capacity := studioCapacity(s.db, path, assets, assetBytes, auditCount)
	writeJSON(w, 200, map[string]any{"Capacity": capacity, "Metrics": map[string]any{"UptimeSec": int(time.Since(startTime).Seconds()), "HeapBytes": mem.HeapAlloc, "GoSysBytes": mem.Sys, "Goroutines": runtime.NumGoroutine(), "DBOpen": stats.OpenConnections, "DBInUse": stats.InUse, "DBWaitCount": stats.WaitCount, "DBLogicalBytes": pages * pageSize, "DBFileBytes": diskBytes, "WALBytes": walBytes, "Factories": factories, "Assets": assets, "AssetBytes": assetBytes, "Releases": releases, "Active": active, "Templates": templates, "AuditCount": auditCount}, "Audit": audit, "AuditRetention": studioAuditKeep, "AssetLimitBytes": studioMaxTotal, "ReleaseLimitBytes": studioReleaseBytes, "Mode": s.studioModeName(), "Version": StudioVersion, "SchemaVersion": studioSchemaVersion, "SceneProtocolVersion": studioSceneProtocolVersion, "Role": "instance-admin"})
}
