package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Complete local SQLite snapshots are deliberately private, not portable
// project packages. No caller-supplied path, download or auto deletion exists.
const studioArchiveMaxSnapshot = int64(768 << 20)
const studioArchiveMaxDirectory = int64(4 << 30)
const studioArchiveMaxFiles = 24
const studioArchiveMaxRecords = 1000
const studioArchiveMaxSelection = 38

type studioArchiveRecord struct {
	ArchiveID, FactoryID                                        string
	Versions                                                    []int
	Bytes                                                       int64
	SHA256, CreatedAt, RelativePath, RecoveryPath, ManifestPath string
}
type studioArchiveProtected struct {
	Version int
	Reasons []string
}
type studioArchiveState struct {
	FactoryID                                                    string
	Revision                                                     int
	Head                                                         StudioHead
	ReleaseCount, ReleaseLimit                                   int
	GlobalReleaseBytes, GlobalReleaseLimit, EstimatedBackupBytes int64
	Protected                                                    []studioArchiveProtected
	Eligible                                                     []StudioRelease
	Archives                                                     []studioArchiveRecord
}
type studioArchiveRequest struct {
	ExpectedRevision, ExpectedGeneration int
	Versions                             []int
	PreviewHash                          string
	ConfirmBackup                        bool
}
type studioArchivePreview struct {
	studioArchiveState
	Versions                 []int
	PreviewHash              string
	FreedVersions            int
	FreedBytes               int64
	BackupKind, RecoveryHint string
}
type studioArchiveRow struct {
	Release        StudioRelease
	Document, Hash string
	Bytes          int64
}
type studioArchiveRead struct {
	state                                                                                                     studioArchiveState
	rows                                                                                                      []studioArchiveRow
	draftHash                                                                                                 string
	visitRevision, visitDraftVersion, visitPublishedVersion, visitPublishedGeneration, visitPublishedRevision int
	archiveGlobalCount                                                                                        int
}
type studioArchiveAssetProof struct {
	ID, Kind, SHA256 string
	Bytes            int64
}
type studioArchiveManifest struct {
	Format, StudioVersion                                              string
	Schema                                                             int
	Archive                                                            studioArchiveRecord
	SelectionSHA256                                                    string
	Assets                                                             []studioArchiveAssetProof
	ContainsFullInstanceDatabase, ContainsPrivateDataAndPasswordHashes bool
	RecoveryHint                                                       string
}

const studioArchiveRecoveryHint = "本地完整实例数据库备份（含内部数据、账号密码哈希及资产）：仅恢复管理员可访问，禁止外发；先 SHA256 校验，再使用同版本 studio-maint verify/restore 恢复到独立新数据库，配同版本程序和内置素材。不会把旧备份直接覆盖当前库，也不会自动恢复旧版运行或新访客审批。"

func studioArchiveSHA(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func studioArchiveID(s string) bool {
	return len(s) == 32 && strings.ToLower(s) == s && isArchiveHex(s, 16)
}
func isArchiveHex(s string, n int) bool {
	if len(s) != 2*n {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func studioArchivePaths(dbPath, id string) (rel, full, manifest string) {
	rel = filepath.ToSlash(filepath.Join("release-archives", id+".db"))
	full = filepath.Join(filepath.Dir(dbPath), filepath.FromSlash(rel))
	manifest = strings.TrimSuffix(full, ".db") + ".json"
	return
}
func studioArchiveDBPath(db *sql.DB) (string, error) {
	rows, e := db.Query("PRAGMA database_list")
	if e != nil {
		return "", e
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var name, p string
		if e = rows.Scan(&seq, &name, &p); e != nil {
			return "", e
		}
		if name == "main" && p != "" {
			abs, e := filepath.Abs(p)
			if e != nil {
				return "", e
			}
			// Resolve the trusted configured database location before deriving the private sibling.
			return filepath.EvalSymlinks(abs)
		}
	}
	return "", errors.New("归档需要实际本地数据库文件")
}
func studioArchiveReadState(tx *sql.Tx, id, dbPath string) (studioArchiveRead, *studioDraftError) {
	a := studioArchiveRead{state: studioArchiveState{FactoryID: id, ReleaseLimit: studioReleaseLimit, GlobalReleaseLimit: studioReleaseBytes, Protected: []studioArchiveProtected{}, Eligible: []StudioRelease{}, Archives: []studioArchiveRecord{}}, rows: []studioArchiveRow{}}
	var raw string
	if e := tx.QueryRow("SELECT revision,document FROM studio_factories WHERE id=?", id).Scan(&a.state.Revision, &raw); errors.Is(e, sql.ErrNoRows) {
		return a, draftError(404, "工厂不存在")
	} else if e != nil {
		return a, draftError(500, "读取工厂归档状态失败")
	}
	a.draftHash = studioArchiveSHA([]byte(raw))
	h, e := studioReadHead(tx, id)
	if e != nil {
		return a, draftError(500, "读取当前运行状态失败")
	}
	a.state.Head = h
	v, e := visitReadRow(tx, id, h)
	if e != nil {
		return a, draftError(500, "导览草稿或审批状态异常，禁止归档")
	}
	a.visitRevision = v.Config.Revision
	a.visitDraftVersion = v.Config.ReleaseVersion
	a.visitPublishedVersion = v.Published.ReleaseVersion
	a.visitPublishedGeneration = v.Published.ReleaseGeneration
	a.visitPublishedRevision = v.Published.ConfigRevision
	if e = tx.QueryRow("SELECT coalesce(sum(length(CAST(document AS BLOB))),0) FROM studio_releases").Scan(&a.state.GlobalReleaseBytes); e != nil {
		return a, draftError(500, "读取历史容量失败")
	}
	var pages, pageSize int64
	if e = tx.QueryRow("PRAGMA page_count").Scan(&pages); e != nil {
		return a, draftError(500, "读取数据库容量失败")
	}
	if e = tx.QueryRow("PRAGMA page_size").Scan(&pageSize); e != nil || pages < 0 || pageSize < 1 || pages > math.MaxInt64/pageSize {
		return a, draftError(500, "数据库容量异常")
	}
	a.state.EstimatedBackupBytes = pages * pageSize
	rows, e := tx.Query("SELECT version,draft_revision,published_at,note,document FROM studio_releases WHERE factory_id=? ORDER BY version DESC LIMIT 41", id)
	if e != nil {
		return a, draftError(500, "读取发布历史失败")
	}
	for rows.Next() {
		var x studioArchiveRow
		if e = rows.Scan(&x.Release.Version, &x.Release.DraftRevision, &x.Release.PublishedAt, &x.Release.Note, &x.Document); e != nil {
			rows.Close()
			return a, draftError(500, "读取版本失败")
		}
		x.Hash = studioArchiveSHA([]byte(x.Document))
		x.Bytes = int64(len(x.Document))
		a.rows = append(a.rows, x)
	}
	e = rows.Err()
	rows.Close()
	if e != nil || len(a.rows) > studioReleaseLimit {
		return a, draftError(500, "历史容量异常，禁止归档")
	}
	a.state.ReleaseCount = len(a.rows)
	protected := map[int][]string{}
	protect := func(vn int, reason string) {
		if vn > 0 {
			protected[vn] = append(protected[vn], reason)
		}
	}
	protect(h.ActiveVersion, "当前运行版本")
	protect(a.visitPublishedVersion, "保留原访客审批绑定的版本")
	protect(a.visitDraftVersion, "当前访客草稿引用的版本")
	if len(a.rows) > 0 {
		protect(a.rows[0].Release.Version, "最近发布版本")
	}
	if len(a.rows) > 1 {
		protect(a.rows[1].Release.Version, "最近备用回滚版本")
	}
	for _, x := range a.rows {
		if reasons := protected[x.Release.Version]; len(reasons) > 0 {
			a.state.Protected = append(a.state.Protected, studioArchiveProtected{x.Release.Version, reasons})
		} else {
			a.state.Eligible = append(a.state.Eligible, x.Release)
		}
	}
	if e = tx.QueryRow("SELECT count(*) FROM studio_release_archives").Scan(&a.archiveGlobalCount); e != nil {
		return a, draftError(500, "归档记录读取失败")
	}
	records, e := tx.Query("SELECT archive_id,factory_id,versions,bytes,sha256,created_at FROM studio_release_archives WHERE factory_id=? ORDER BY created_at DESC,archive_id DESC LIMIT 1000", id)
	if e != nil {
		return a, draftError(500, "归档记录读取失败")
	}
	for records.Next() {
		var x studioArchiveRecord
		var vs string
		if e = records.Scan(&x.ArchiveID, &x.FactoryID, &vs, &x.Bytes, &x.SHA256, &x.CreatedAt); e != nil || !studioArchiveID(x.ArchiveID) || !isArchiveHex(x.SHA256, 32) || json.Unmarshal([]byte(vs), &x.Versions) != nil || len(x.Versions) == 0 || len(x.Versions) > studioArchiveMaxSelection {
			records.Close()
			return a, draftError(500, "归档记录无效")
		}
		x.RelativePath, x.RecoveryPath, x.ManifestPath = studioArchivePaths(dbPath, x.ArchiveID)
		a.state.Archives = append(a.state.Archives, x)
	}
	e = records.Err()
	records.Close()
	if e != nil {
		return a, draftError(500, "归档记录读取失败")
	}
	return a, nil
}
func studioArchiveSelection(a studioArchiveRead, req studioArchiveRequest) (studioArchivePreview, *studioDraftError) {
	p := studioArchivePreview{studioArchiveState: a.state, BackupKind: "full-instance-sqlite", RecoveryHint: studioArchiveRecoveryHint}
	if req.ExpectedRevision != a.state.Revision || req.ExpectedGeneration != a.state.Head.Generation {
		return p, draftError(409, "草稿或运行代次已改变，请刷新后重新预览")
	}
	if len(req.Versions) < 1 || len(req.Versions) > studioArchiveMaxSelection {
		return p, draftError(400, "请选择 1–38 个可归档历史版本")
	}
	seen := map[int]bool{}
	eligible := map[int]bool{}
	for _, v := range a.state.Eligible {
		eligible[v.Version] = true
	}
	p.Versions = append([]int{}, req.Versions...)
	sort.Ints(p.Versions)
	for _, v := range p.Versions {
		if v < 1 || seen[v] || !eligible[v] {
			return p, draftError(409, "版本重复、不可归档或已经不存在，请重新选择")
		}
		seen[v] = true
	}
	type rowMark struct {
		Version int
		Hash    string
		Release StudioRelease
	}
	marks := []rowMark{}
	for _, x := range a.rows {
		marks = append(marks, rowMark{x.Release.Version, x.Hash, x.Release})
		if seen[x.Release.Version] {
			p.FreedVersions++
			p.FreedBytes += x.Bytes
		}
	}
	// Exclude physical page count/path: VACUUM creates a different physical
	// database, but all relevant selected/current metadata must match exactly.
	shape := struct {
		ID           string
		DraftHash    string
		Revision     int
		Head         StudioHead
		Visit        [5]int
		GlobalBytes  int64
		ArchiveCount int
		Rows         []rowMark
		Versions     []int
		ArchiveIDs   []string
	}{ID: a.state.FactoryID, DraftHash: a.draftHash, Revision: a.state.Revision, Head: a.state.Head, Visit: [5]int{a.visitRevision, a.visitDraftVersion, a.visitPublishedVersion, a.visitPublishedGeneration, a.visitPublishedRevision}, GlobalBytes: a.state.GlobalReleaseBytes, ArchiveCount: a.archiveGlobalCount, Rows: marks, Versions: p.Versions, ArchiveIDs: []string{}}
	for _, x := range a.state.Archives {
		shape.ArchiveIDs = append(shape.ArchiveIDs, x.ArchiveID+":"+x.SHA256)
	}
	b, e := json.Marshal(shape)
	if e != nil {
		return p, draftError(500, "归档预览失败")
	}
	p.PreviewHash = studioArchiveSHA(b)
	return p, nil
}

func studioArchiveDirectory(dbPath string, estimate int64) (string, error) {
	if estimate <= 0 || estimate > studioArchiveMaxSnapshot {
		return "", errors.New("数据库超出归档单份 768 MiB 预算")
	}
	parent := filepath.Dir(dbPath)
	dir := filepath.Join(parent, "release-archives")
	if e := os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
		return "", errors.New("创建归档目录失败")
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || studioStaticReparse(info) {
		return "", errors.New("归档目录无效或指向链接，禁止写入")
	}
	canonical, e := filepath.EvalSymlinks(dir)
	if e != nil || !strings.EqualFold(canonical, dir) {
		return "", errors.New("归档目录不在指定本地位置")
	}
	list, e := os.ReadDir(dir)
	if e != nil || len(list) > studioArchiveMaxFiles-2 {
		return "", errors.New("归档文件达到本地限额；请人工核对并保管备份，不会自动删除")
	}
	var total int64
	for _, x := range list {
		info, e := x.Info()
		if e != nil || !info.Mode().IsRegular() || studioStaticReparse(info) || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("归档目录存在非普通文件，禁止写入")
		}
		if info.Size() > studioArchiveMaxDirectory-total {
			return "", errors.New("归档目录容量上限")
		}
		total += info.Size()
	}
	if total+estimate+(2<<20) > studioArchiveMaxDirectory {
		return "", errors.New("归档目录容量上限 4 GiB；不会自动删除历史备份")
	}
	free, _, known := studioDiskBytes(dbPath)
	if !known || free < uint64(estimate)+(128<<20) {
		return "", errors.New("无法确认本地磁盘余量或余量不足，归档未执行")
	}
	return dir, nil
}
func studioArchiveFileHash(path string) (string, int64, error) {
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || studioStaticReparse(info) || info.Size() <= 0 || info.Size() > studioArchiveMaxSnapshot {
		return "", 0, errors.New("归档文件无效或超限")
	}
	f, e := os.OpenFile(path, os.O_RDWR, 0)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil || !os.SameFile(info, fi) {
		return "", 0, errors.New("归档文件已改变")
	}
	if e = f.Sync(); e != nil {
		return "", 0, e
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, studioArchiveMaxSnapshot+1))
	if e != nil || n != info.Size() {
		return "", 0, errors.New("归档文件读取不完整")
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
func studioArchiveNoOverwrite(path string) error {
	if _, e := os.Lstat(path); e == nil || !os.IsNotExist(e) {
		return errors.New("归档路径已存在，禁止覆盖")
	}
	return nil
}
func studioArchiveWriteManifest(file string, m studioArchiveManifest) error {
	b, e := json.MarshalIndent(m, "", "  ")
	if e != nil || len(b) > 2<<20 {
		return errors.New("归档清单超限")
	}
	f, e := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	return e
}
func (s *Server) studioArchiveAssetProof(q studioRowQuery, rows []studioArchiveRow, versions []int) ([]studioArchiveAssetProof, error) {
	selected := map[int]bool{}
	for _, v := range versions {
		selected[v] = true
	}
	keys := map[string]bool{}
	for _, r := range rows {
		if selected[r.Release.Version] {
			var f StudioFactory
			if json.Unmarshal([]byte(r.Document), &f) != nil {
				return nil, errors.New("历史文档损坏")
			}
			for id := range studioUsedAssets(f) {
				keys[id] = true
			}
			for _, w := range f.Workshops {
				if w.Kind != "equipment" && w.Model == "" {
					keys["builtin:factorybuilding"] = true
				}
			}
		}
	}
	if len(keys) > 3000 {
		return nil, errors.New("归档关联资产数量超限")
	}
	ids := []string{}
	for k := range keys {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	out := []studioArchiveAssetProof{}
	for _, id := range ids {
		var kind string
		var b []byte
		if strings.HasPrefix(id, "builtin:") {
			a, _, raw, e := s.portableBuiltinBytes(id)
			if e != nil {
				return nil, e
			}
			kind, b = a.Kind, raw
		} else {
			var n int
			if e := q.QueryRow("SELECT kind,size,body FROM studio_assets WHERE id=?", id).Scan(&kind, &n, &b); e != nil || n != len(b) || n < 1 || n > studioMaxAsset {
				return nil, errors.New("历史用户资产缺失或无效")
			}
		}
		out = append(out, studioArchiveAssetProof{id, kind, studioArchiveSHA(b), int64(len(b))})
	}
	return out, nil
}
func (s *Server) studioArchiveVerifySnapshot(file, dbPath, id string, req studioArchiveRequest, want studioArchivePreview, proof []studioArchiveAssetProof) error {
	dsn, e := studioFileDSN(file, "mode=ro&_pragma=busy_timeout(5000)")
	if e != nil {
		return e
	}
	db, e := sql.Open("sqlite", dsn)
	if e != nil {
		return e
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var integrity string
	if e = db.QueryRow("PRAGMA integrity_check").Scan(&integrity); e != nil || integrity != "ok" {
		return errors.New("归档SQLite完整性验证失败")
	}
	if e = studioCheckSchemaVersion(db); e != nil {
		return e
	}
	schema, e := studioSchemaReadVersion(db)
	if e != nil || schema != studioSchemaVersion {
		return errors.New("归档Schema验证失败")
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	a, problem := studioArchiveReadState(tx, id, dbPath)
	if problem != nil {
		return problem
	}
	p, problem := studioArchiveSelection(a, req)
	if problem != nil || p.PreviewHash != want.PreviewHash {
		return errors.New("归档副本与已确认选定历史不一致")
	}
	got, e := s.studioArchiveAssetProof(tx, a.rows, req.Versions)
	if e != nil {
		return e
	}
	b, _ := json.Marshal(got)
	expected, _ := json.Marshal(proof)
	if string(b) != string(expected) {
		return errors.New("归档关联资产字节验证失败")
	}
	return nil
}

func (s *Server) studioReleaseArchiveRoute(w http.ResponseWriter, r *http.Request, p string) {
	w.Header().Set("Cache-Control", "no-store")
	if adminToken() == "" || !match(extractToken(r), adminToken()) {
		errJSON(w, 403, "历史归档及完整实例备份仅限持有恢复管理员口令的管理员")
		return
	}
	parts := strings.Split(strings.TrimPrefix(p, "release-archive/"), "/")
	if len(parts) > 2 || len(parts) == 0 || !studioIDPattern.MatchString(parts[0]) {
		errJSON(w, 404, "归档路由不存在")
		return
	}
	id := parts[0]
	dbPath, e := studioArchiveDBPath(s.db)
	if e != nil {
		errJSON(w, 500, "无法定位本地数据库归档目录")
		return
	}
	if len(parts) == 1 && r.Method == http.MethodGet {
		tx, e := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
		if e != nil {
			errJSON(w, 500, "读取归档失败")
			return
		}
		defer tx.Rollback()
		a, problem := studioArchiveReadState(tx, id, dbPath)
		if problem != nil {
			errJSON(w, problem.status, problem.message)
			return
		}
		writeJSON(w, 200, a.state)
		return
	}
	if len(parts) != 2 || r.Method != http.MethodPost || (parts[1] != "preview" && parts[1] != "commit") {
		errJSON(w, 405, "归档操作需要 POST")
		return
	}
	var req studioArchiveRequest
	if e = studioReadJSON(w, r, &req); e != nil {
		errJSON(w, 400, "归档参数无效")
		return
	}
	if parts[1] == "preview" {
		tx, e := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
		if e != nil {
			errJSON(w, 500, "读取归档预览失败")
			return
		}
		defer tx.Rollback()
		a, problem := studioArchiveReadState(tx, id, dbPath)
		if problem != nil {
			errJSON(w, problem.status, problem.message)
			return
		}
		pv, problem := studioArchiveSelection(a, req)
		if problem != nil {
			errJSON(w, problem.status, problem.message)
			return
		}
		writeJSON(w, 200, pv)
		return
	}
	if !req.ConfirmBackup || !isArchiveHex(req.PreviewHash, 32) {
		errJSON(w, 400, "须确认已预览的完整实例本地备份与选定历史")
		return
	}
	s.studioArchiveCommit(w, r, id, dbPath, req)
}

func (s *Server) studioArchiveCommit(w http.ResponseWriter, r *http.Request, id, dbPath string, req studioArchiveRequest) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	read, e := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		errJSON(w, 500, "读取归档失败")
		return
	}
	defer read.Rollback()
	a, problem := studioArchiveReadState(read, id, dbPath)
	if problem != nil {
		errJSON(w, problem.status, problem.message)
		return
	}
	pv, problem := studioArchiveSelection(a, req)
	if problem != nil {
		errJSON(w, problem.status, problem.message)
		return
	}
	if subtle.ConstantTimeCompare([]byte(pv.PreviewHash), []byte(req.PreviewHash)) != 1 {
		errJSON(w, 409, "归档预览已变化，未创建备份或删除历史")
		return
	}
	if a.archiveGlobalCount >= studioArchiveMaxRecords {
		errJSON(w, 409, "归档元数据达到上限，禁止自动删除历史备份")
		return
	}
	proof, e := s.studioArchiveAssetProof(read, a.rows, pv.Versions)
	if e != nil {
		errJSON(w, 422, "历史关联资产无法验证，未归档")
		return
	}
	if e = read.Commit(); e != nil {
		errJSON(w, 500, "归档预览读取失败")
		return
	}
	dir, e := studioArchiveDirectory(dbPath, pv.EstimatedBackupBytes)
	if e != nil {
		errJSON(w, 409, e.Error())
		return
	}
	aid, e := studioID()
	if e != nil {
		errJSON(w, 500, "生成归档标识失败")
		return
	}
	rel, file, mfile := studioArchivePaths(dbPath, aid)
	if filepath.Dir(file) != dir && !strings.EqualFold(filepath.Dir(file), dir) {
		errJSON(w, 500, "归档目录验证失败")
		return
	}
	// Generate a unique partial path. On any failure it is retained and
	// explicitly called unverified; the original history is unchanged.
	partial := filepath.Join(dir, aid+".partial.db")
	for _, p := range []string{partial, file, mfile} {
		if e = studioArchiveNoOverwrite(p); e != nil {
			errJSON(w, 409, e.Error())
			return
		}
	}
	if _, e = s.db.ExecContext(ctx, "VACUUM INTO ?", partial); e != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "完整备份未完成，历史未删除；若存在部分文件，不可作为已验证备份", "UnverifiedPath": partial})
		return
	}
	// File permissions are private on Unix; Windows uses the instance directory
	// ACL, which must be provisioned by the local recovery administrator.
	if e = os.Chmod(partial, 0600); e != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "备份权限设置失败，历史未删除", "UnverifiedPath": partial})
		return
	}
	if e = s.studioArchiveVerifySnapshot(partial, dbPath, id, req, pv, proof); e != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "完整备份验证失败，历史未删除；不可使用未验证备份", "UnverifiedPath": partial})
		return
	}
	digest, n, e := studioArchiveFileHash(partial)
	if e != nil || n > pv.EstimatedBackupBytes+(1<<20) {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "备份SHA或同步失败，历史未删除", "UnverifiedPath": partial})
		return
	}
	// Destination is server-generated and checked absent, no operator input.
	if e = studioArchiveNoOverwrite(file); e != nil || os.Rename(partial, file) != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "备份文件最终确认失败，历史未删除", "UnverifiedPath": partial})
		return
	}
	if d, z, e := studioArchiveFileHash(file); e != nil || d != digest || z != n {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "最终备份文件核验失败，历史未删除", "UnverifiedPath": file})
		return
	}
	ar := studioArchiveRecord{aid, id, pv.Versions, n, digest, time.Now().UTC().Format(time.RFC3339Nano), rel, file, mfile}
	manifest := studioArchiveManifest{Format: "studio-local-release-archive-v1", StudioVersion: StudioVersion, Schema: studioSchemaVersion, Archive: ar, SelectionSHA256: pv.PreviewHash, Assets: proof, ContainsFullInstanceDatabase: true, ContainsPrivateDataAndPasswordHashes: true, RecoveryHint: studioArchiveRecoveryHint}
	if e = studioArchiveWriteManifest(mfile, manifest); e != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "完整备份已核验但清单保存失败，历史未删除", "BackupRetained": ar})
		return
	}
	// On Linux sync directory entries as part of the verified backup boundary.
	// Windows file Sync is used, directory handle sync is unsupported.
	if e = studioArchiveSyncDir(dir); e != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": "归档目录同步失败，历史未删除", "BackupRetained": ar})
		return
	}
	fail := func(status int, msg string) {
		writeJSON(w, status, map[string]any{"ok": false, "error": msg, "BackupRetained": ar})
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		fail(500, "核验备份已保留，归档事务未开始")
		return
	}
	defer tx.Rollback()
	again, problem := studioArchiveReadState(tx, id, dbPath)
	if problem != nil {
		fail(problem.status, "核验备份已保留，历史未删除")
		return
	}
	next, problem := studioArchiveSelection(again, req)
	if problem != nil || next.PreviewHash != pv.PreviewHash {
		fail(409, "核验备份已保留，历史已变化，请刷新；未删除选定历史")
		return
	}
	vb, _ := json.Marshal(ar.Versions)
	if _, e = tx.Exec("INSERT INTO studio_release_archives VALUES(?,?,?,?,?,?,?)", aid, id, string(vb), ar.Versions[len(ar.Versions)-1], ar.SHA256, ar.Bytes, ar.CreatedAt); e != nil {
		fail(500, "核验备份已保留，归档记录未提交")
		return
	}
	for _, v := range ar.Versions {
		res, e := tx.Exec("DELETE FROM studio_releases WHERE factory_id=? AND version=?", id, v)
		if e != nil {
			fail(500, "核验备份已保留，历史删除事务回滚")
			return
		}
		n, e := res.RowsAffected()
		if e != nil || n != 1 {
			fail(409, "核验备份已保留，选定历史删除未提交")
			return
		}
	}
	if e = studioAudit(tx, r, "release-archive", id, a.state.Revision, a.state.Head.Generation); e != nil {
		fail(500, "核验备份已保留，审计失败，事务回滚")
		return
	}
	if e = tx.Commit(); e != nil {
		fail(409, "核验备份已保留，归档事务结果未知，请刷新归档状态而非重复请求")
		return
	}
	// Do not let a read-after-commit failure misreport a successful archive.
	readAfter, e := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if e == nil {
		state, problem := studioArchiveReadState(readAfter, id, dbPath)
		readAfter.Rollback()
		if problem == nil {
			writeJSON(w, 200, map[string]any{"Archive": ar, "State": state.state})
			return
		}
	}
	writeJSON(w, 200, map[string]any{"Archive": ar, "StateRefreshRequired": true})
}
