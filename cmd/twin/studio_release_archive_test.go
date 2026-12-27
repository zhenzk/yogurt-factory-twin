package main

import (
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestStudioReleaseArchiveCapacityRecovery(t *testing.T) {
	s := onboardingFixture(t)
	admin, viewer := "onboard-admin", "onboard-view"
	const modelID = "archive-custom-agv"
	glb, e := os.ReadFile(filepath.Join(s.root, "assets", "glb", "agv.glb"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.db.Exec("INSERT INTO studio_assets VALUES(?,?,?,?,?,?,?)", modelID, "synthetic AGV", "model", "model/gltf-binary", glb, len(glb), "date"); e != nil {
		t.Fatal(e)
	}
	var created studioOnboardingResponse
	onboardCall(t, s, "POST", "/api/studio/onboarding", admin, studioOnboardingRequest{Mode: "sample", Name: "虚构归档验收", CellSize: 10, RequestID: strings.Repeat("a", 32)}, 201, &created)
	f := created.Factory
	f.Workshops[2].Devices[0].Model = modelID
	fid := f.ID
	onboardCall(t, s, "PUT", "/api/studio/factories/"+fid, admin, f, 200, &f)
	rel, run, visit, config, archive := "/api/studio/releases/"+fid, "/api/studio/runtime/"+fid, "/api/studio/visit/"+fid, "/api/studio/visit-config/"+fid, "/api/studio/release-archive/"+fid
	var head StudioHead
	for i := 0; i < studioReleaseLimit; i++ {
		onboardCall(t, s, "POST", rel, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: i}, 200, &head)
		if head.ActiveVersion != i+1 {
			t.Fatal("version sequence", head)
		}
	}
	onboardCall(t, s, "POST", rel, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: 40}, 409, nil)
	// Make an earlier historical release active and explicitly approve guest
	// against it; newest 2 remain protected as fallback.
	onboardCall(t, s, "POST", rel, admin, StudioReleaseRequest{Action: "rollback", ExpectedGeneration: 40, Version: 17}, 200, &head)
	var cfg studioVisitAdminResponse
	onboardCall(t, s, "GET", config, admin, nil, 200, &cfg)
	c := cfg.Config
	c.ReleaseVersion = head.ActiveVersion
	c.ReleaseGeneration = head.Generation
	onboardCall(t, s, "PUT", config, admin, c, 200, &cfg)
	c = cfg.Config
	onboardCall(t, s, "POST", config+"/publish", admin, map[string]any{"Revision": c.Revision, "ReleaseVersion": c.ReleaseVersion, "ReleaseGeneration": c.ReleaseGeneration, "ApproveAssets": true}, 200, &cfg)
	oldRun := onboardCall(t, s, "GET", run, viewer, nil, 200, nil).Body.String()
	oldVisit := onboardCall(t, s, "GET", visit, "", nil, 200, nil).Body.String()
	var st studioArchiveState
	onboardCall(t, s, "GET", archive, viewer, nil, 403, nil)
	onboardCall(t, s, "GET", archive, admin, nil, 200, &st)
	if st.ReleaseCount != 40 || len(st.Eligible) != 37 || len(st.Protected) != 3 {
		t.Fatal(st)
	}
	req := studioArchiveRequest{ExpectedRevision: f.Revision, ExpectedGeneration: head.Generation}
	for _, v := range []int{17, 39, 40} {
		req.Versions = []int{v}
		onboardCall(t, s, "POST", archive+"/preview", admin, req, 409, nil)
	}
	req.Versions = []int{1}
	var pv studioArchivePreview
	onboardCall(t, s, "POST", archive+"/preview", admin, req, 200, &pv)
	if pv.FreedVersions != 1 || pv.FreedBytes <= 0 || pv.PreviewHash == "" {
		t.Fatal(pv)
	}
	req.PreviewHash = pv.PreviewHash
	onboardCall(t, s, "POST", archive+"/commit", admin, req, 400, nil)
	req.ConfirmBackup = true
	bad := req
	bad.PreviewHash = strings.Repeat("0", 64)
	onboardCall(t, s, "POST", archive+"/commit", admin, bad, 409, nil)
	dbPath, e := studioArchiveDBPath(s.db)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(filepath.Dir(dbPath), "release-archives")); !os.IsNotExist(e) {
		t.Fatal("preview/rejected confirmation created archive")
	}
	// Inject a late archive metadata failure after the verified backup has
	// already been written. Original history and guest snapshot must survive.
	if _, e = s.db.Exec("CREATE TRIGGER fail_archive_insert BEFORE INSERT ON studio_release_archives BEGIN SELECT RAISE(ABORT,'fixture failure'); END"); e != nil {
		t.Fatal(e)
	}
	var failed struct{ BackupRetained studioArchiveRecord }
	onboardCall(t, s, "POST", archive+"/commit", admin, req, 500, &failed)
	if failed.BackupRetained.ArchiveID == "" || onboardCount(t, s, "SELECT count(*) FROM studio_releases WHERE factory_id=?", fid) != 40 || onboardCount(t, s, "SELECT count(*) FROM studio_release_archives") != 0 {
		t.Fatal("archive failure modified history or lost backup")
	}
	if d, _, e := studioArchiveFileHash(failed.BackupRetained.RecoveryPath); e != nil || d != failed.BackupRetained.SHA256 {
		t.Fatal("retained backup unverified", d, e)
	}
	if onboardCall(t, s, "GET", run, viewer, nil, 200, nil).Body.String() != oldRun || onboardCall(t, s, "GET", visit, "", nil, 200, nil).Body.String() != oldVisit {
		t.Fatal("failure changed publication")
	}
	if _, e = s.db.Exec("DROP TRIGGER fail_archive_insert"); e != nil {
		t.Fatal(e)
	}
	// Inject a delete failure after successful archive record insert. It too
	// must roll back metadata, selection deletion and audit atomically.
	if _, e = s.db.Exec("CREATE TRIGGER fail_archive_delete BEFORE DELETE ON studio_releases BEGIN SELECT RAISE(ABORT,'fixture failure'); END"); e != nil {
		t.Fatal(e)
	}
	onboardCall(t, s, "POST", archive+"/commit", admin, req, 500, nil)
	if onboardCount(t, s, "SELECT count(*) FROM studio_release_archives") != 0 || onboardCount(t, s, "SELECT count(*) FROM studio_releases") != 40 || onboardCount(t, s, "SELECT count(*) FROM studio_audit WHERE action='release-archive'") != 0 {
		t.Fatal("delete failure partial commit")
	}
	if _, e = s.db.Exec("DROP TRIGGER fail_archive_delete"); e != nil {
		t.Fatal(e)
	}
	var result struct {
		Archive studioArchiveRecord
		State   studioArchiveState
	}
	onboardCall(t, s, "POST", archive+"/commit", admin, req, 200, &result)
	if result.State.ReleaseCount != 39 || result.Archive.ArchiveID == "" || len(result.Archive.Versions) != 1 || result.Archive.Versions[0] != 1 || onboardCount(t, s, "SELECT count(*) FROM studio_audit WHERE action='release-archive'") != 1 {
		t.Fatal("archive state invalid", result)
	}
	if onboardCall(t, s, "GET", run, viewer, nil, 200, nil).Body.String() != oldRun || onboardCall(t, s, "GET", visit, "", nil, 200, nil).Body.String() != oldVisit {
		t.Fatal("archive changed active/approval")
	}
	d, n, e := studioArchiveFileHash(result.Archive.RecoveryPath)
	if e != nil || d != result.Archive.SHA256 || n != result.Archive.Bytes {
		t.Fatal("archive SHA failed", d, n, e)
	}
	b, e := os.ReadFile(result.Archive.ManifestPath)
	if e != nil {
		t.Fatal(e)
	}
	var m studioArchiveManifest
	if e = json.Unmarshal(b, &m); e != nil || !m.ContainsFullInstanceDatabase || !m.ContainsPrivateDataAndPasswordHashes || m.Archive.SHA256 != d {
		t.Fatal("manifest incomplete", m, e)
	}
	dsn, e := studioFileDSN(result.Archive.RecoveryPath, "mode=ro")
	if e != nil {
		t.Fatal(e)
	}
	recovered, e := sql.Open("sqlite", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer recovered.Close()
	var nversion int
	var blob []byte
	if e = recovered.QueryRow("SELECT count(*) FROM studio_releases WHERE factory_id=?", fid).Scan(&nversion); e != nil || nversion != 40 {
		t.Fatal("backup history not recoverable", nversion, e)
	}
	if e = recovered.QueryRow("SELECT body FROM studio_assets WHERE id=?", modelID).Scan(&blob); e != nil || studioArchiveSHA(blob) != studioArchiveSHA(glb) {
		t.Fatal("backup user asset not recoverable", e)
	}
	// Already archived release is not an accessible active rollback target.
	onboardCall(t, s, "POST", rel, admin, StudioReleaseRequest{Action: "rollback", ExpectedGeneration: head.Generation, Version: 1, ConfirmVisitInvalidation: true}, 404, nil)
	onboardCall(t, s, "POST", archive+"/commit", admin, req, 409, nil)
	onboardCall(t, s, "POST", rel, admin, StudioReleaseRequest{Action: "publish", ExpectedRevision: f.Revision, ExpectedGeneration: head.Generation, ConfirmVisitInvalidation: true}, 200, &head)
	if head.ActiveVersion != 41 || onboardCount(t, s, "SELECT count(*) FROM studio_releases WHERE factory_id=?", fid) != 40 {
		t.Fatal("40→archive→41 did not release capacity", head)
	}
}

func TestStudioReleaseArchiveRejectLinkedDirectory(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(base, "release-archives")
	var e error
	if runtime.GOOS == "windows" {
		b, err := exec.Command("cmd", "/c", "mklink", "/J", dir, outside).CombinedOutput()
		if err != nil {
			t.Fatalf("Windows junction fixture unavailable: %v %s", err, b)
		}
	} else {
		e = os.Symlink(outside, dir)
	}
	if e != nil {
		t.Fatal(e)
	}
	if _, e = studioArchiveDirectory(filepath.Join(base, "fixture.db"), 1<<20); e == nil {
		t.Fatal("linked archive directory was accepted")
	}
	entries, e := os.ReadDir(outside)
	if e != nil || len(entries) != 0 {
		t.Fatal("outside fixture modified", e)
	}
}

func TestStudioReleaseArchiveMonotonicHighwater(t *testing.T) {
	s := onboardingFixture(t)
	var f StudioFactory
	onboardCall(t, s, "POST", "/api/studio/factories", "onboard-admin", StudioFactory{Name: "fixture high water", CellSize: 10, GroundColor: "#123456", Workshops: []StudioTile{}}, 201, &f)
	rel := "/api/studio/releases/" + f.ID
	var h StudioHead
	onboardCall(t, s, "POST", rel, "onboard-admin", StudioReleaseRequest{Action: "publish", ExpectedRevision: 1, ExpectedGeneration: 0}, 200, &h)
	// Synthetic previously archived version above live head verifies recovery
	// numbering cannot reuse such historical numbers even with older live rows.
	if _, e := s.db.Exec("INSERT INTO studio_release_archives VALUES(?,?,?,?,?,?,?)", strings.Repeat("a", 32), f.ID, "[9]", 9, strings.Repeat("b", 64), 100, "fixture"); e != nil {
		t.Fatal(e)
	}
	onboardCall(t, s, "POST", rel, "onboard-admin", StudioReleaseRequest{Action: "publish", ExpectedRevision: 1, ExpectedGeneration: 1}, 200, &h)
	if h.ActiveVersion != 10 {
		t.Fatal("reused archive number", h)
	}
}
