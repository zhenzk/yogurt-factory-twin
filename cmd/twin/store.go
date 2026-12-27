package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// 前端 camelCase 字段 <-> 数据库列名（与 Python 版一致）
var bindingFields = [][2]string{
	{"workshop", "workshop"}, {"deviceId", "device_id"}, {"deviceName", "device_name"},
	{"modelNode", "model_node"}, {"pointId", "point_id"}, {"name", "name"},
	{"unit", "unit"}, {"min", "min_value"}, {"max", "max_value"},
	{"sourceType", "source_type"}, {"topic", "topic"}, {"field", "field"},
	{"alias", "alias"}, {"iotdbPath", "iotdb_path"}, {"behavior", "behavior"},
	{"enabled", "enabled"},
}

var workshops = map[string]bool{"raw": true, "fermentation": true, "filling": true, "coldstore": true, "utility": true}

func (s *Server) loadJSONFile(rel string, def any) any {
	b, err := os.ReadFile(filepath.Join(s.root, rel))
	if err != nil {
		fmt.Fprintf(os.Stderr, "[warn] 读取 %s 失败: %v\n", rel, err)
		return def
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		fmt.Fprintf(os.Stderr, "[warn] 解析 %s 失败: %v\n", rel, err)
		return def
	}
	return v
}
func (s *Server) seedBindings() []map[string]any {
	if isRender() {
		return nil
	} // Public Studio uses only its sanitized embedded example.
	m, _ := s.loadJSONFile("config/bindings.json", map[string]any{}).(map[string]any)
	rows, _ := m["bindings"].([]any)
	out := []map[string]any{}
	for _, r := range rows {
		if rm, ok := r.(map[string]any); ok {
			out = append(out, rm)
		}
	}
	return out
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	case bool:
		if n {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}
func rowValues(row map[string]any) []any {
	vals := make([]any, len(bindingFields))
	for i, f := range bindingFields {
		v := row[f[0]]
		switch f[0] {
		case "min", "max":
			if v == nil || v == "" {
				vals[i] = nil
			} else if fv, ok := toFloat(v); ok {
				vals[i] = fv
			} else {
				vals[i] = nil
			}
		case "enabled":
			if v == float64(0) || v == false || v == "0" {
				vals[i] = 0
			} else {
				vals[i] = 1
			}
		default:
			if str, ok := v.(string); ok {
				vals[i] = strings.TrimSpace(str)
			} else {
				vals[i] = v
			}
		}
	}
	return vals
}
func colsCSV() string {
	cols := make([]string, len(bindingFields))
	for i, f := range bindingFields {
		cols[i] = f[1]
	}
	return strings.Join(cols, ",")
}
func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }

func insertBindings(tx *sql.Tx, rows []map[string]any, sortStart int) error {
	stmt, err := tx.Prepare(fmt.Sprintf("INSERT INTO bindings(%s,sort) VALUES(%s,?)", colsCSV(), placeholders(len(bindingFields))))
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, r := range rows {
		args := append(rowValues(r), sortStart+i)
		if _, err := stmt.Exec(args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) initDB() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS bindings (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			workshop TEXT, device_id TEXT, device_name TEXT, model_node TEXT,
			point_id TEXT, name TEXT, unit TEXT,
			min_value REAL, max_value REAL,
			source_type TEXT, topic TEXT, field TEXT, alias TEXT,
			iotdb_path TEXT, behavior TEXT, enabled INTEGER DEFAULT 1, sort INTEGER DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT, updated_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS audit (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts TEXT NOT NULL DEFAULT (datetime('now','localtime')),
			actor TEXT NOT NULL, action TEXT NOT NULL,
			point_id TEXT, binding_id INTEGER,
			old_value TEXT, new_value TEXT, detail TEXT)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit(ts DESC, id DESC)`,
	}
	for _, q := range stmts {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	// 旧库迁移：补 enabled
	rows, err := tx.Query("PRAGMA table_info(bindings)")
	if err != nil {
		return err
	}
	hasEnabled := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		_ = rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk)
		if name == "enabled" {
			hasEnabled = true
		}
	}
	rows.Close()
	if !hasEnabled {
		if _, err := tx.Exec("ALTER TABLE bindings ADD COLUMN enabled INTEGER DEFAULT 1"); err != nil {
			return err
		}
	}
	var n int
	if err := tx.QueryRow("SELECT COUNT(*) FROM bindings").Scan(&n); err != nil {
		return err
	}
	seed := s.seedBindings()
	if n > 0 {
		have := map[[2]string]bool{}
		r2, err := tx.Query("SELECT point_id, model_node FROM bindings")
		if err != nil {
			return err
		}
		for r2.Next() {
			var pid, node sql.NullString
			_ = r2.Scan(&pid, &node)
			have[[2]string{pid.String, node.String}] = true
		}
		r2.Close()
		var missing []map[string]any
		for _, r := range seed {
			key := [2]string{strOf(r["pointId"]), strOf(r["modelNode"])}
			if !have[key] {
				missing = append(missing, r)
			}
		}
		if len(missing) > 0 {
			var maxSort int
			_ = tx.QueryRow("SELECT COALESCE(MAX(sort),-1)+1 FROM bindings").Scan(&maxSort)
			if err := insertBindings(tx, missing, maxSort); err != nil {
				return err
			}
			fmt.Printf("[seed] bindings 补入新增 %d 条\n", len(missing))
		}
	} else {
		if err := insertBindings(tx, seed, 0); err != nil {
			return err
		}
		fmt.Printf("[seed] bindings 导入 %d 条 <- config/bindings.json\n", len(seed))
	}
	if err := s.migrateSeed(tx, seed); err != nil {
		return err
	}
	// datasource 种子 / 旧种子升级（与 Python 版一致）
	var dsCount int
	_ = tx.QueryRow("SELECT COUNT(*) FROM kv WHERE key='datasource'").Scan(&dsCount)
	seedDS := map[string]any{"mode": "mock"}
	if !isRender() {
		seedDS, _ = s.loadJSONFile("config/datasource.json", seedDS).(map[string]any)
	}
	if dsCount == 0 {
		cfg := seedDS
		url := mqttURL(cfg)
		if os.Getenv("RENDER") != "" && (strings.Contains(url, "127.0.0.1") || strings.Contains(url, "localhost")) {
			cfg = cloneMap(cfg)
			cfg["mode"] = "mock"
		}
		b, _ := json.Marshal(cfg)
		if _, err := tx.Exec("INSERT INTO kv(key,value,updated_at) VALUES('datasource',?,datetime('now','localtime'))", string(b)); err != nil {
			return err
		}
		fmt.Println("[seed] datasource 导入 <- config/datasource.json")
	} else {
		var val string
		_ = tx.QueryRow("SELECT value FROM kv WHERE key='datasource'").Scan(&val)
		var cfg map[string]any
		_ = json.Unmarshal([]byte(val), &cfg)
		url := mqttURL(cfg)
		if cfg["mode"] == "mock" || strings.Contains(url, "127.0.0.1") || strings.Contains(url, "localhost") {
			b, _ := json.Marshal(seedDS)
			if _, err := tx.Exec("UPDATE kv SET value=?,updated_at=datetime('now','localtime') WHERE key='datasource'", string(b)); err != nil {
				return err
			}
			fmt.Println("[seed] datasource 升级为服务端模拟 MQTT（/mqtt-sim，明确模拟）")
		}
	}
	return tx.Commit()
}

func mqttURL(cfg map[string]any) string {
	if cfg == nil {
		return ""
	}
	m, _ := cfg["mqtt"].(map[string]any)
	if m == nil {
		return ""
	}
	return strOf(m["url"])
}
func cloneMap(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}
func strOf(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func (s *Server) migrateSeed(tx *sql.Tx, seed []map[string]any) error {
	var verStr sql.NullString
	_ = tx.QueryRow("SELECT value FROM kv WHERE key='seed_version'").Scan(&verStr)
	if verStr.Valid {
		if v, err := strconv.Atoi(verStr.String); err == nil {
			want, _ := strconv.Atoi(SeedVersion)
			if v >= want {
				return nil
			}
		}
	}
	byKey := map[[2]string]map[string]any{}
	byPoint := map[string][]map[string]any{}
	for _, r := range seed {
		byKey[[2]string{strOf(r["pointId"]), strOf(r["modelNode"])}] = r
		byPoint[strOf(r["pointId"])] = append(byPoint[strOf(r["pointId"])], r)
	}
	type dbRow struct {
		id                    int64
		pid, node, topic, fld string
	}
	var dbRows []dbRow
	r, err := tx.Query("SELECT id, point_id, model_node, topic, field FROM bindings")
	if err != nil {
		return err
	}
	for r.Next() {
		var d dbRow
		var pid, node, topic, fld sql.NullString
		_ = r.Scan(&d.id, &pid, &node, &topic, &fld)
		d.pid, d.node, d.topic, d.fld = pid.String, node.String, topic.String, fld.String
		dbRows = append(dbRows, d)
	}
	r.Close()
	updated, untouched := 0, 0
	for _, d := range dbRows {
		short := ""
		if i := strings.Index(d.pid, "."); i >= 0 {
			short = d.pid[i+1:]
		}
		if short == "" || d.fld != "value" || !strings.HasSuffix(d.topic, "/"+short) {
			untouched++
			continue
		}
		sd := byKey[[2]string{d.pid, d.node}]
		if sd == nil && len(byPoint[d.pid]) == 1 {
			sd = byPoint[d.pid][0]
		}
		if sd == nil {
			untouched++
			continue
		}
		var lo, hi any
		if v, ok := toFloat(sd["min"]); ok && sd["min"] != nil && sd["min"] != "" {
			lo = v
		}
		if v, ok := toFloat(sd["max"]); ok && sd["max"] != nil && sd["max"] != "" {
			hi = v
		}
		if _, err := tx.Exec(`UPDATE bindings SET workshop=?, device_name=?, unit=?, min_value=?, max_value=?,
			topic=?, field=?, iotdb_path=?, behavior=? WHERE id=?`,
			sd["workshop"], sd["deviceName"], sd["unit"], lo, hi,
			sd["topic"], sd["field"], sd["iotdbPath"], sd["behavior"], d.id); err != nil {
			return err
		}
		updated++
	}
	if _, err := tx.Exec(`INSERT INTO kv(key,value,updated_at) VALUES('seed_version',?,datetime('now','localtime'))
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, SeedVersion); err != nil {
		return err
	}
	fmt.Printf("[seed] 点位口径对齐迁移 seed_version=%s：更新 %d 条，未动 %d 条\n", SeedVersion, updated, untouched)
	return nil
}

// ---------- bindings 读写 ----------
func scanBinding(rows *sql.Rows) (map[string]any, error) {
	cols, _ := rows.Columns()
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	raw := map[string]any{}
	for i, c := range cols {
		raw[c] = vals[i]
	}
	item := map[string]any{"id": raw["id"]}
	for _, f := range bindingFields {
		v := raw[f[1]]
		if b, ok := v.([]byte); ok {
			v = string(b)
		}
		if (f[0] == "min" || f[0] == "max") && v != nil {
			if fv, ok := toFloat(v); ok && fv == float64(int64(fv)) {
				v = int64(fv)
			}
		}
		item[f[0]] = v
	}
	return item, nil
}
func (s *Server) readBindings() ([]map[string]any, error) {
	rows, err := s.db.Query("SELECT * FROM bindings ORDER BY sort, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		item, err := scanBinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
func getBindingTx(tx *sql.Tx, id int64) (map[string]any, error) {
	rows, err := tx.Query("SELECT * FROM bindings WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, nil
	}
	return scanBinding(rows)
}

// ---------- audit ----------
var sensitiveKeys = []string{"password", "auth", "token", "secret", "credential"}

func redact(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range t {
			lk := strings.ToLower(k)
			hit := false
			for _, s := range sensitiveKeys {
				if strings.Contains(lk, s) {
					hit = true
				}
			}
			if hit && val != nil && val != "" {
				out[k] = "***"
			} else {
				out[k] = redact(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = redact(e)
		}
		return out
	}
	return v
}
func auditLog(tx *sql.Tx, actor, action string, pointID any, bindingID any, oldV, newV any, detail any) error {
	if actor == "" {
		actor = "anonymous-local"
	}
	dump := func(v any) any {
		if v == nil {
			return nil
		}
		b, _ := json.Marshal(redact(v))
		return string(b)
	}
	_, err := tx.Exec(`INSERT INTO audit(actor,action,point_id,binding_id,old_value,new_value,detail)
		VALUES(?,?,?,?,?,?,?)`, actor, action, pointID, bindingID, dump(oldV), dump(newV), detail)
	return err
}
func (s *Server) listAudit(limit int) ([]map[string]any, error) {
	if limit < 1 {
		limit = 200
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT id,ts,actor,action,point_id,binding_id,old_value,new_value,detail
		FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	parse := func(v sql.NullString) any {
		if !v.Valid {
			return nil
		}
		var out any
		if err := json.Unmarshal([]byte(v.String), &out); err == nil {
			return out
		}
		return v.String
	}
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var ts, actor, action string
		var pid, oldV, newV, detail sql.NullString
		var bid sql.NullInt64
		if err := rows.Scan(&id, &ts, &actor, &action, &pid, &bid, &oldV, &newV, &detail); err != nil {
			return nil, err
		}
		var pidV, bidV, detailV any
		if pid.Valid {
			pidV = pid.String
		}
		if bid.Valid {
			bidV = bid.Int64
		}
		if detail.Valid {
			detailV = detail.String
		}
		out = append(out, map[string]any{
			"id": id, "ts": ts, "actor": actor, "action": action,
			"pointId": pidV, "bindingId": bidV,
			"oldValue": parse(oldV), "newValue": parse(newV), "detail": detailV,
		})
	}
	return out, rows.Err()
}

// ---------- datasource ----------
func (s *Server) readDatasource() map[string]any {
	var val string
	err := s.db.QueryRow("SELECT value FROM kv WHERE key='datasource'").Scan(&val)
	if err != nil {
		return map[string]any{"mode": "mock"}
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(val), &cfg); err != nil {
		return map[string]any{"mode": "mock"}
	}
	return cfg
}

func (s *Server) writeDatasource(cfg map[string]any, actor string, writeAudit bool) error {
	return s.withWriteTx(func(tx *sql.Tx) error {
		var oldVal sql.NullString
		_ = tx.QueryRow("SELECT value FROM kv WHERE key='datasource'").Scan(&oldVal)
		var old any
		if oldVal.Valid {
			_ = json.Unmarshal([]byte(oldVal.String), &old)
		}
		b, _ := json.Marshal(cfg)
		if _, err := tx.Exec(`INSERT INTO kv(key,value,updated_at) VALUES('datasource',?,datetime('now','localtime'))
			ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, string(b)); err != nil {
			return err
		}
		if writeAudit {
			return auditLog(tx, actor, "datasource.update", nil, nil, old, cfg,
				fmt.Sprintf("mode=%v", cfg["mode"]))
		}
		return nil
	})
}
