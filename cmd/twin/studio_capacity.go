package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"time"
)

const studioCapacityWarnPercent = 80
const studioDiskMinimumFree = 1 << 30
const studioDiskFreeWarnPercent = 10

type studioCapacityMetric struct {
	Key, Label, Unit, Status string
	Used, Limit              int64
}
type studioDiskMetric struct {
	Known                 bool
	FreeBytes, TotalBytes uint64
	Status                string
}
type studioBackupMetric struct {
	State, LastVerifiedUTC, LastStatusUTC string
	VerifiedCount                         int64
	VerifiedBytes                         uint64
	CountTruncated                        bool
	BackupError                           bool
	Disk                                  studioDiskMetric
	ExpectedEverySec                      int64
}
type studioCapacityFactory struct {
	ID, Name string
	Versions int64
}
type studioCapacityReport struct {
	TopFactories            []studioCapacityFactory
	Limits                  []studioCapacityMetric
	DatabaseDisk            studioDiskMetric
	Backup                  studioBackupMetric
	MaxFactoryReleases      int64
	ReachedWarningFactories int64
	ReadActive, ReadLimit   int
	ReadRejected            uint64
}

func studioMetric(key, label, unit string, used, limit int64) studioCapacityMetric {
	status := "normal"
	if used >= limit {
		status = "full"
	} else if used*100 >= limit*studioCapacityWarnPercent {
		status = "warning"
	}
	return studioCapacityMetric{key, label, unit, status, used, limit}
}
func studioDiskStatus(free, total uint64, known bool) studioDiskMetric {
	status := "unknown"
	if known && total > 0 && free <= total {
		status = "normal"
		if free < studioDiskMinimumFree || float64(free)*100/float64(total) < studioDiskFreeWarnPercent {
			status = "warning"
		}
		if free < 64<<20 {
			status = "critical"
		}
	} else {
		known = false
		free = 0
		total = 0
	}
	return studioDiskMetric{known, free, total, status}
}

type studioSupervisorCapacityStatus struct {
	Stage, UpdatedUtc, LastVerifiedUtc string
	BackupError                        bool
	VerifiedCount                      int64
	VerifiedBytes                      uint64
	CountTruncated                     bool
	BackupSpaceKnown                   bool
	BackupFreeBytes, BackupTotalBytes  uint64
	BackupEverySec                     int64
}

func studioBackupStatus(dbPath string, now time.Time) studioBackupMetric {
	b := studioBackupMetric{State: "not_configured", Disk: studioDiskStatus(0, 0, false)}
	if dbPath == "" {
		return b
	}
	p := dbPath + ".supervisor-status.json"
	info, e := os.Lstat(p)
	if os.IsNotExist(e) {
		return b
	}
	b.State = "unknown"
	if e != nil || !info.Mode().IsRegular() || studioStaticReparse(info) || info.Size() > 64<<10 {
		return b
	}
	f, e := os.Open(p)
	if e != nil {
		return b
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, 64<<10+1))
	if e != nil || len(raw) > 64<<10 {
		return b
	}
	var st studioSupervisorCapacityStatus
	if json.Unmarshal(raw, &st) != nil {
		return b
	}
	stamp, e := time.Parse(time.RFC3339Nano, st.UpdatedUtc)
	if e != nil || stamp.After(now.Add(time.Minute)) {
		return b
	}
	b.LastStatusUTC = stamp.UTC().Format(time.RFC3339)
	if st.VerifiedCount >= 0 && st.VerifiedCount <= 2000 {
		b.VerifiedCount = st.VerifiedCount
	}
	b.VerifiedBytes = st.VerifiedBytes
	b.CountTruncated = st.CountTruncated
	b.BackupError = st.BackupError
	if st.BackupEverySec >= 1 && st.BackupEverySec <= 604800 {
		b.ExpectedEverySec = st.BackupEverySec
	}
	b.Disk = studioDiskStatus(st.BackupFreeBytes, st.BackupTotalBytes, st.BackupSpaceKnown)
	if st.LastVerifiedUtc != "" {
		at, e := time.Parse(time.RFC3339Nano, st.LastVerifiedUtc)
		if e == nil && !at.After(now.Add(time.Minute)) {
			b.LastVerifiedUTC = at.UTC().Format(time.RFC3339)
		}
	}
	switch {
	case st.Stage == "stopped" || st.Stage == "failed":
		b.State = "stopped"
	case now.Sub(stamp) > 3*time.Minute:
		b.State = "status_stale"
	case b.BackupError:
		b.State = "failed"
	case b.LastVerifiedUTC == "":
		b.State = "never_verified"
	default:
		at, _ := time.Parse(time.RFC3339, b.LastVerifiedUTC)
		if b.ExpectedEverySec == 0 {
			b.State = "unknown"
		} else if now.Sub(at) > time.Duration(b.ExpectedEverySec)*time.Second+5*time.Minute {
			b.State = "overdue"
		} else {
			b.State = "verified"
		}
	}
	return b
}
func studioCapacity(db *sql.DB, path string, assets, assetBytes, audit int64) studioCapacityReport {
	r := studioCapacityReport{Limits: []studioCapacityMetric{
		studioMetric("assets", "已上传资源数量", "count", assets, 500),
		studioMetric("assetBytes", "已上传资源容量", "bytes", assetBytes, studioMaxTotal),
		studioMetric("audit", "审计保留窗口", "count", audit, studioAuditKeep),
	}, ReadActive: len(studioAssetReadSlots), ReadLimit: studioAssetReadLimit, ReadRejected: studioAssetReadRejected.Load()}
	var releaseBytes int64
	if e := db.QueryRow("SELECT COALESCE(SUM(length(CAST(document AS BLOB))),0) FROM studio_releases").Scan(&releaseBytes); e == nil {
		r.Limits = append(r.Limits, studioMetric("releaseBytes", "发布历史全局容量", "bytes", releaseBytes, studioReleaseBytes))
	}
	if e := db.QueryRow("SELECT coalesce(max(n),0),coalesce(sum(CASE WHEN n>=? THEN 1 ELSE 0 END),0) FROM (SELECT count(*) n FROM studio_releases GROUP BY factory_id)", studioReleaseLimit*studioCapacityWarnPercent/100).Scan(&r.MaxFactoryReleases, &r.ReachedWarningFactories); e == nil {
		r.Limits = append(r.Limits, studioMetric("factoryReleases", "单厂最高历史版本数", "count", r.MaxFactoryReleases, studioReleaseLimit))
	}
	r.TopFactories = []studioCapacityFactory{}
	rows, e := db.Query("SELECT f.id,f.name,count(*) n FROM studio_releases r JOIN studio_factories f ON f.id=r.factory_id GROUP BY f.id,f.name ORDER BY n DESC,f.name LIMIT 5")
	if e == nil {
		for rows.Next() {
			var x studioCapacityFactory
			if rows.Scan(&x.ID, &x.Name, &x.Versions) == nil {
				r.TopFactories = append(r.TopFactories, x)
			}
		}
		_ = rows.Close()
	}
	free, total, known := uint64(0), uint64(0), false
	if path != "" {
		free, total, known = studioDiskBytes(path)
	}
	r.DatabaseDisk = studioDiskStatus(free, total, known)
	r.Backup = studioBackupStatus(path, time.Now().UTC())
	return r
}
