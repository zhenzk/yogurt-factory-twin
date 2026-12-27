package main

import (
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var errNotFound = errors.New("绑定不存在，可能已被删除")

var requiredFields = [][2]string{
	{"workshop", "车间"}, {"deviceId", "设备ID"}, {"modelNode", "模型节点"},
	{"pointId", "点位ID"}, {"name", "名称"},
}

func validateBinding(tx *sql.Tx, row map[string]any, excludeID int64, originalPointID string) error {
	for _, f := range requiredFields {
		if strings.TrimSpace(strOf(row[f[0]])) == "" {
			return fmt.Errorf("%s不能为空", f[1])
		}
	}
	if st := strOf(row["sourceType"]); st != "mqtt" && st != "iotdb" {
		return errors.New("数据源必须是 mqtt 或 iotdb")
	}
	switch strOf(row["behavior"]) {
	case "value", "status-color", "alarm", "status":
	default:
		return errors.New("行为必须是 value/status-color/alarm/status")
	}
	if strOf(row["sourceType"]) == "mqtt" && strings.TrimSpace(strOf(row["topic"])) == "" {
		return errors.New("MQTT 数据源必须填 topic")
	}
	if strOf(row["sourceType"]) == "iotdb" && strings.TrimSpace(strOf(row["iotdbPath"])) == "" {
		return errors.New("IoTDB 数据源必须填 IoTDB 路径")
	}
	var lo, hi *float64
	for _, p := range []struct {
		key, label string
		out        **float64
	}{{"min", "下限", &lo}, {"max", "上限", &hi}} {
		v := row[p.key]
		if v != nil && v != "" {
			f, ok := toFloat(v)
			if !ok {
				return fmt.Errorf("%s必须是数字", p.label)
			}
			*p.out = &f
		}
	}
	if lo != nil && hi != nil && *lo > *hi {
		return errors.New("下限不能大于上限")
	}
	pid := strings.TrimSpace(strOf(row["pointId"]))
	if pid != originalPointID {
		var cnt int
		var err error
		if excludeID > 0 {
			err = tx.QueryRow("SELECT COUNT(*) FROM bindings WHERE point_id=? AND id<>?", pid, excludeID).Scan(&cnt)
		} else {
			err = tx.QueryRow("SELECT COUNT(*) FROM bindings WHERE point_id=?", pid).Scan(&cnt)
		}
		if err != nil {
			return err
		}
		if cnt > 0 {
			return fmt.Errorf("点位ID已存在：%s，请换一个", pid)
		}
	}
	return nil
}

func (s *Server) withWriteTx(fn func(tx *sql.Tx) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) createBinding(row map[string]any, actor string) (int64, error) {
	var id int64
	err := s.withWriteTx(func(tx *sql.Tx) error {
		if err := validateBinding(tx, row, 0, ""); err != nil {
			return err
		}
		var sort int
		_ = tx.QueryRow("SELECT COALESCE(MAX(sort),-1)+1 FROM bindings").Scan(&sort)
		res, err := tx.Exec(fmt.Sprintf("INSERT INTO bindings(%s,sort) VALUES(%s,?)", colsCSV(), placeholders(len(bindingFields))),
			append(rowValues(row), sort)...)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		nw, _ := getBindingTx(tx, id)
		return auditLog(tx, actor, "binding.create", nw["pointId"], id, nil, nw, nil)
	})
	return id, err
}
func (s *Server) updateBinding(id int64, row map[string]any, actor string) error {
	return s.withWriteTx(func(tx *sql.Tx) error {
		old, err := getBindingTx(tx, id)
		if err != nil {
			return err
		}
		if old == nil {
			return errNotFound
		}
		if err := validateBinding(tx, row, id, strOf(old["pointId"])); err != nil {
			return err
		}
		if strOf(row["deviceName"]) == "" {
			row["deviceName"] = old["deviceName"]
		}
		sets := make([]string, len(bindingFields))
		for i, f := range bindingFields {
			sets[i] = f[1] + "=?"
		}
		if _, err := tx.Exec(fmt.Sprintf("UPDATE bindings SET %s WHERE id=?", strings.Join(sets, ",")),
			append(rowValues(row), id)...); err != nil {
			return err
		}
		nw, _ := getBindingTx(tx, id)
		return auditLog(tx, actor, "binding.update", nw["pointId"], id, old, nw, nil)
	})
}
func (s *Server) deleteBinding(id int64, actor string) error {
	return s.withWriteTx(func(tx *sql.Tx) error {
		old, err := getBindingTx(tx, id)
		if err != nil {
			return err
		}
		if old == nil {
			return errNotFound
		}
		if _, err := tx.Exec("DELETE FROM bindings WHERE id=?", id); err != nil {
			return err
		}
		return auditLog(tx, actor, "binding.delete", old["pointId"], id, old, nil, nil)
	})
}
func (s *Server) writeBindings(rows []map[string]any, actor string, writeAudit bool) (int, error) {
	err := s.withWriteTx(func(tx *sql.Tx) error {
		var oldCount int
		_ = tx.QueryRow("SELECT COUNT(*) FROM bindings").Scan(&oldCount)
		if _, err := tx.Exec("DELETE FROM bindings"); err != nil {
			return err
		}
		if err := insertBindings(tx, rows, 0); err != nil {
			return err
		}
		if writeAudit {
			return auditLog(tx, actor, "bindings.replace",
				nil, nil, map[string]any{"count": oldCount}, map[string]any{"count": len(rows)}, "整表替换（备份恢复）")
		}
		return nil
	})
	return len(rows), err
}
func (s *Server) batchBindings(ids []int64, action, sourceType, actor string) (int64, error) {
	if len(ids) == 0 {
		return 0, errors.New("未选择已保存的绑定")
	}
	var affected int64
	err := s.withWriteTx(func(tx *sql.Tx) error {
		marks := placeholders(len(ids))
		args := make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
		}
		rows, err := tx.Query(fmt.Sprintf("SELECT id,point_id,enabled,source_type FROM bindings WHERE id IN (%s)", marks), args...)
		if err != nil {
			return err
		}
		var old []map[string]any
		var pointIDs []any
		for rows.Next() {
			var id, enabled int64
			var pid, st sql.NullString
			_ = rows.Scan(&id, &pid, &enabled, &st)
			old = append(old, map[string]any{"id": id, "pointId": pid.String, "enabled": enabled, "sourceType": st.String})
			pointIDs = append(pointIDs, pid.String)
		}
		rows.Close()
		var nw map[string]any
		var res sql.Result
		switch action {
		case "enable", "disable":
			en := 0
			if action == "enable" {
				en = 1
			}
			res, err = tx.Exec(fmt.Sprintf("UPDATE bindings SET enabled=? WHERE id IN (%s)", marks), append([]any{en}, args...)...)
			nw = map[string]any{"action": action, "enabled": en, "pointIds": pointIDs}
		case "source":
			if sourceType != "mqtt" && sourceType != "iotdb" {
				return errors.New("数据源必须是 mqtt 或 iotdb")
			}
			res, err = tx.Exec(fmt.Sprintf("UPDATE bindings SET source_type=? WHERE id IN (%s)", marks), append([]any{sourceType}, args...)...)
			nw = map[string]any{"action": action, "sourceType": sourceType, "pointIds": pointIDs}
		default:
			return errors.New("未知批量操作")
		}
		if err != nil {
			return err
		}
		affected, _ = res.RowsAffected()
		return auditLog(tx, actor, "bindings.batch", nil, nil, old, nw,
			fmt.Sprintf("批量%s %d 条", action, affected))
	})
	return affected, err
}

// ---------- CSV / JSON 批量导入 ----------
type importError struct {
	Errors []map[string]any
}

func (e *importError) Error() string {
	return fmt.Sprintf("导入校验失败 %d 处，未入库", len(e.Errors))
}

func csvColumns() []string {
	cols := make([]string, len(bindingFields))
	for i, f := range bindingFields {
		cols[i] = f[0]
	}
	return cols
}
func templateCSV() string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write(csvColumns())
	_ = w.Write([]string{"filling", "FIL01", "灌装机", "FIL01_FillingHead", "FIL01.EXAMPLE_TEMP",
		"示例温度（改我）", "℃", "0", "100", "mqtt", "yogurt/factory/filling/FIL01",
		"EXAMPLE_TEMP", "EXAMPLE_TEMP", "root.yogurt.factory.filling.FIL01.EXAMPLE_TEMP", "value", "1"})
	_ = w.Write([]string{"filling", "FIL01", "灌装机", "FIL01_Body", "FIL01.EXAMPLE_RUN",
		"示例运行状态（改我）", "-", "0", "1", "mqtt", "yogurt/factory/filling/FIL01",
		"EXAMPLE_RUN", "EXAMPLE_RUN", "root.yogurt.factory.filling.FIL01.EXAMPLE_RUN", "status", "1"})
	w.Flush()
	return b.String()
}

type numberedRow struct {
	line int
	row  map[string]any
}

func parseCSV(text string) ([]numberedRow, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil || len(records) == 0 {
		return nil, &importError{[]map[string]any{{"row": 1, "field": nil, "message": "CSV 为空或缺表头"}}}
	}
	headers := make([]string, len(records[0]))
	for i, h := range records[0] {
		headers[i] = strings.TrimSpace(h)
	}
	var missing []string
	for _, f := range requiredFields {
		found := false
		for _, h := range headers {
			if h == f[0] {
				found = true
			}
		}
		if !found {
			missing = append(missing, f[0])
		}
	}
	if len(missing) > 0 {
		return nil, &importError{[]map[string]any{{"row": 1, "field": strings.Join(missing, ","),
			"message": fmt.Sprintf("表头缺必填列：%s（请用模板下载的表头）", strings.Join(missing, ","))}}}
	}
	var out []numberedRow
	for i, rec := range records[1:] {
		row := map[string]any{}
		empty := true
		for j, h := range headers {
			if h == "" {
				continue
			}
			v := ""
			if j < len(rec) {
				v = strings.TrimSpace(rec[j])
			}
			row[h] = v
			if v != "" {
				empty = false
			}
		}
		if empty {
			continue
		}
		out = append(out, numberedRow{i + 2, row})
	}
	if len(out) == 0 {
		return nil, &importError{[]map[string]any{{"row": 2, "field": nil, "message": "CSV 没有数据行"}}}
	}
	return out, nil
}

func parseEnabled(v any) (int, bool) {
	if v == nil || v == "" {
		return 1, true
	}
	if b, ok := v.(bool); ok {
		if b {
			return 1, true
		}
		return 0, true
	}
	if f, ok := v.(float64); ok {
		if f == 1 {
			return 1, true
		}
		if f == 0 {
			return 0, true
		}
		return 0, false
	}
	switch strings.ToLower(strings.TrimSpace(strOf(v))) {
	case "1", "true", "yes", "y", "启用", "是":
		return 1, true
	case "0", "false", "no", "n", "禁用", "否":
		return 0, true
	}
	return 0, false
}

func validateImportRows(numbered []numberedRow) ([]map[string]any, []map[string]any) {
	var errs []map[string]any
	var cleaned []map[string]any
	seen := map[[2]string]int{}
	add := func(line int, field any, msg string) {
		errs = append(errs, map[string]any{"row": line, "field": field, "message": msg})
	}
	for _, nr := range numbered {
		row := map[string]any{}
		for _, k := range csvColumns() {
			v := nr.row[k]
			if s, ok := v.(string); ok {
				v = strings.TrimSpace(s)
			}
			row[k] = v
		}
		if strOf(row["sourceType"]) == "" {
			row["sourceType"] = "mqtt"
		}
		if strOf(row["behavior"]) == "" {
			row["behavior"] = "value"
		}
		for _, f := range requiredFields {
			if strings.TrimSpace(strOf(row[f[0]])) == "" {
				add(nr.line, f[0], f[1]+"不能为空")
			}
		}
		if ws := strOf(row["workshop"]); ws != "" && !workshops[ws] {
			add(nr.line, "workshop", fmt.Sprintf("车间必须是 raw/fermentation/filling/coldstore/utility 之一，收到：%s", ws))
		}
		if b := strOf(row["behavior"]); b != "value" && b != "status" && b != "alarm" {
			add(nr.line, "behavior", fmt.Sprintf("行为必须是 value/status/alarm 之一，收到：%s", b))
		}
		st := strOf(row["sourceType"])
		if st != "mqtt" && st != "iotdb" {
			add(nr.line, "sourceType", fmt.Sprintf("数据源必须是 mqtt 或 iotdb，收到：%s", st))
		} else if st == "mqtt" && strings.TrimSpace(strOf(row["topic"])) == "" {
			add(nr.line, "topic", "MQTT 数据源必须填 topic")
		} else if st == "iotdb" && strings.TrimSpace(strOf(row["iotdbPath"])) == "" {
			add(nr.line, "iotdbPath", "IoTDB 数据源必须填 IoTDB 路径")
		}
		var lo, hi *float64
		for _, p := range []struct {
			key, label string
			out        **float64
		}{{"min", "下限", &lo}, {"max", "上限", &hi}} {
			v := row[p.key]
			if v != nil && v != "" {
				if f, ok := toFloat(v); ok {
					row[p.key] = f
					*p.out = &f
				} else {
					add(nr.line, p.key, fmt.Sprintf("%s必须是数字，收到：%v", p.label, v))
				}
			}
		}
		if lo != nil && hi != nil && !(*lo < *hi) {
			add(nr.line, "min", fmt.Sprintf("量程必须 min<max，收到 min=%v max=%v", *lo, *hi))
		}
		if en, ok := parseEnabled(row["enabled"]); ok {
			row["enabled"] = en
		} else {
			add(nr.line, "enabled", fmt.Sprintf("enabled 必须是 1/0，收到：%v", row["enabled"]))
		}
		key := [2]string{strings.TrimSpace(strOf(row["pointId"])), strings.TrimSpace(strOf(row["modelNode"]))}
		if key[0] != "" && key[1] != "" {
			if prev, dup := seen[key]; dup {
				add(nr.line, "pointId", fmt.Sprintf("复合键 pointId+modelNode 与第 %d 行重复：%s + %s", prev, key[0], key[1]))
			} else {
				seen[key] = nr.line
			}
		}
		cleaned = append(cleaned, row)
	}
	return cleaned, errs
}

func (s *Server) importRows(numbered []numberedRow, actor string) (map[string]any, error) {
	cleaned, errs := validateImportRows(numbered)
	if len(errs) > 0 {
		return nil, &importError{errs}
	}
	created, updated, total := 0, 0, 0
	err := s.withWriteTx(func(tx *sql.Tx) error {
		var sort int
		_ = tx.QueryRow("SELECT COALESCE(MAX(sort),-1)+1 FROM bindings").Scan(&sort)
		sets := make([]string, len(bindingFields))
		for i, f := range bindingFields {
			sets[i] = f[1] + "=?"
		}
		for _, row := range cleaned {
			var existID int64
			var existName sql.NullString
			err := tx.QueryRow("SELECT id, device_name FROM bindings WHERE point_id=? AND model_node=?",
				strings.TrimSpace(strOf(row["pointId"])), strings.TrimSpace(strOf(row["modelNode"]))).Scan(&existID, &existName)
			if err == nil {
				if strOf(row["deviceName"]) == "" {
					row["deviceName"] = existName.String
				}
				if _, err := tx.Exec(fmt.Sprintf("UPDATE bindings SET %s WHERE id=?", strings.Join(sets, ",")),
					append(rowValues(row), existID)...); err != nil {
					return err
				}
				updated++
			} else {
				if _, err := tx.Exec(fmt.Sprintf("INSERT INTO bindings(%s,sort) VALUES(%s,?)", colsCSV(), placeholders(len(bindingFields))),
					append(rowValues(row), sort)...); err != nil {
					return err
				}
				sort++
				created++
			}
		}
		_ = tx.QueryRow("SELECT COUNT(*) FROM bindings").Scan(&total)
		pointIDs := make([]any, len(cleaned))
		for i, r := range cleaned {
			pointIDs[i] = r["pointId"]
		}
		return auditLog(tx, actor, "bindings.import", nil, nil, nil,
			map[string]any{"created": created, "updated": updated, "pointIds": pointIDs},
			fmt.Sprintf("批量导入 %d 行（新增 %d，更新 %d）", len(cleaned), created, updated))
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": created, "updated": updated, "count": len(cleaned), "total": total}, nil
}

var _ = strconv.Itoa
