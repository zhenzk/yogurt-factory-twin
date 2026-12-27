package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStudioCapacityThresholdsAndBackupStates(t *testing.T) {
	if studioMetric("k", "x", "count", 31, 40).Status != "normal" || studioMetric("k", "x", "count", 32, 40).Status != "warning" || studioMetric("k", "x", "count", 40, 40).Status != "full" {
		t.Fatal("capacity thresholds")
	}
	if studioDiskStatus(5<<30, 100<<30, true).Status != "warning" || studioDiskStatus(63<<20, 100<<30, true).Status != "critical" || studioDiskStatus(0, 0, false).Status != "unknown" {
		t.Fatal("disk thresholds")
	}
	p := filepath.Join(t.TempDir(), "synthetic.db")
	now := time.Now().UTC()
	if b := studioBackupStatus(p, now); b.State != "not_configured" {
		t.Fatal(b)
	}
	s := studioSupervisorCapacityStatus{Stage: "healthy", UpdatedUtc: now.Format(time.RFC3339Nano), LastVerifiedUtc: now.Add(-time.Hour).Format(time.RFC3339Nano), VerifiedCount: 1, VerifiedBytes: 1234, BackupSpaceKnown: true, BackupFreeBytes: 9 << 30, BackupTotalBytes: 20 << 30, BackupEverySec: 86400}
	write := func() {
		b, _ := json.Marshal(s)
		if e := os.WriteFile(p+".supervisor-status.json", b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write()
	if b := studioBackupStatus(p, now); b.State != "verified" || b.VerifiedCount != 1 || b.Disk.Status != "normal" {
		t.Fatal(b)
	}
	s.BackupError = true
	write()
	if b := studioBackupStatus(p, now); b.State != "failed" {
		t.Fatal(b)
	}
	s.BackupError = false
	s.UpdatedUtc = now.Add(-4 * time.Minute).Format(time.RFC3339Nano)
	write()
	if b := studioBackupStatus(p, now); b.State != "status_stale" {
		t.Fatal(b)
	}
	s.UpdatedUtc = now.Format(time.RFC3339Nano)
	s.LastVerifiedUtc = now.Add(-25 * time.Hour).Format(time.RFC3339Nano)
	write()
	if b := studioBackupStatus(p, now); b.State != "overdue" {
		t.Fatal(b)
	}
	s.Stage = "stopped"
	write()
	if b := studioBackupStatus(p, now); b.State != "stopped" {
		t.Fatal(b)
	}
}
func TestStudioBoundedAssetMetadata(t *testing.T) {
	db := schemaTestDB(t)
	if e := studioMigrate(db); e != nil {
		t.Fatal(e)
	}
	schemaExec(t, db, "INSERT INTO studio_assets VALUES (?,?,?,?,?,?,?)", "bad-metadata", "synthetic", "texture", "image/png", []byte{1, 2}, 99, "fixture")
	if a, e := studioReadBoundedAsset(context.Background(), db, "bad-metadata", 0, ""); e != errAssetInvalidMetadata || len(a.Blob) != 0 {
		t.Fatal("mismatched metadata materialized a blob")
	}
	schemaExec(t, db, "INSERT INTO studio_assets VALUES (?,?,?,?,?,?,?)", "wrong-kind", "synthetic", "model", "image/png", []byte{1, 2}, 2, "fixture")
	if a, e := studioReadBoundedAsset(context.Background(), db, "wrong-kind", 0, ""); e != errAssetInvalidMetadata || len(a.Blob) != 0 {
		t.Fatal("mismatched MIME accepted")
	}
}
