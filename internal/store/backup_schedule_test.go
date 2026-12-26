package store

import (
	"testing"
	"time"
)

func TestBackupScheduleStore(t *testing.T) {
	st := openTestStore(t)
	def, err := st.BackupSchedule()
	if err != nil {
		t.Fatal(err)
	}
	if def.Enabled || def.Frequency != "daily" || def.Hour != 3 || def.Minute != 0 || def.KeepDays != 7 || !def.IncludePanel || !def.IncludeSites || !def.IncludeDatabases {
		t.Fatalf("unexpected default schedule: %+v", def)
	}
	now := time.Now().Unix()
	x := BackupSchedule{
		Enabled: true, Frequency: "weekly", Weekday: 5, Hour: 22, Minute: 15, KeepDays: 14,
		IncludePanel: true, IncludeSites: false, IncludeDatabases: true,
		LastRunAt: now - 100, LastFinishedAt: now - 90, LastStatus: "success", LastDetail: "ok",
	}
	if err := st.SaveBackupSchedule(x); err != nil {
		t.Fatal(err)
	}
	got, err := st.BackupSchedule()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.Frequency != "weekly" || got.Weekday != 5 || got.Hour != 22 || got.Minute != 15 || got.KeepDays != 14 || got.IncludeSites || !got.IncludeDatabases || got.LastRunAt != now-100 || got.LastStatus != "success" || got.UpdatedAt == 0 {
		t.Errorf("saved schedule mismatch: %+v", got)
	}
	if err := st.UpdateBackupScheduleRunState(now, now+5, "partial", "one failed"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.BackupSchedule()
	if got.LastRunAt != now || got.LastFinishedAt != now+5 || got.LastStatus != "partial" || got.LastDetail != "one failed" {
		t.Errorf("run state not updated: %+v", got)
	}
	// Saving again updates the single row rather than duplicating it.
	x.Enabled = false
	x.Frequency = "daily"
	if err := st.SaveBackupSchedule(x); err != nil {
		t.Fatal(err)
	}
	got, _ = st.BackupSchedule()
	if got.Enabled || got.Frequency != "daily" || got.Hour != 22 {
		t.Errorf("upsert mismatch: %+v", got)
	}
}

func TestBackupAutoFlagAndPruneQuery(t *testing.T) {
	st := openTestStore(t)
	now := time.Now().Unix()
	manual, err := st.CreateBackup(Backup{Kind: "panel", Target: "manual", Filename: "manual.tar.gz", Size: 1, Status: "ready", CreatedAt: now - 1000})
	if err != nil || manual.Auto {
		t.Fatalf("manual backup: %+v %v", manual, err)
	}
	oldAuto, err := st.CreateBackup(Backup{Kind: "panel", Target: "old auto", Filename: "old-auto.tar.gz", Size: 2, Status: "ready", Auto: true, CreatedAt: now - 5000})
	if err != nil || !oldAuto.Auto {
		t.Fatalf("auto backup: %+v %v", oldAuto, err)
	}
	recentAuto, _ := st.CreateBackup(Backup{Kind: "site", Target: "auto2", Filename: "auto2.tar.gz", Size: 3, Status: "ready", Auto: true, CreatedAt: now - 100})
	list, _ := st.ListBackups()
	if len(list) != 3 {
		t.Fatalf("expected 3 backups, got %d", len(list))
	}
	byID := map[int64]Backup{}
	for _, b := range list {
		byID[b.ID] = b
	}
	if byID[manual.ID].Auto || !byID[oldAuto.ID].Auto || !byID[recentAuto.ID].Auto {
		t.Errorf("auto flags wrong: %+v", list)
	}
	old, err := st.ListAutoBackupsBefore(now - 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(old) != 1 || old[0].ID != oldAuto.ID {
		t.Errorf("ListAutoBackupsBefore = %+v, want only old auto backup", old)
	}
	got, err := st.BackupByID(oldAuto.ID)
	if err != nil || !got.Auto {
		t.Errorf("BackupByID auto = %+v, %v", got, err)
	}
}
