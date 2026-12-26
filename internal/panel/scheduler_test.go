package panel

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

func TestBackupOccurrenceMath(t *testing.T) {
	utc := time.UTC
	daily := store.BackupSchedule{Frequency: "daily", Hour: 3, Minute: 30}
	// 2026-12-26 is a Saturday.
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, utc)
	if now.Weekday() != time.Saturday {
		t.Fatalf("test assumption broken: %v", now.Weekday())
	}
	if got := mostRecentBackupOccurrence(daily, now); !got.Equal(time.Date(2026, 12, 26, 3, 30, 0, 0, utc)) {
		t.Errorf("daily most recent (after slot) = %v", got)
	}
	if got := nextBackupOccurrence(daily, now); !got.Equal(time.Date(2026, 12, 27, 3, 30, 0, 0, utc)) {
		t.Errorf("daily next (after slot) = %v", got)
	}
	before := time.Date(2026, 12, 26, 2, 0, 0, 0, utc)
	if got := mostRecentBackupOccurrence(daily, before); !got.Equal(time.Date(2026, 12, 25, 3, 30, 0, 0, utc)) {
		t.Errorf("daily most recent (before slot) = %v", got)
	}
	if got := nextBackupOccurrence(daily, before); !got.Equal(time.Date(2026, 12, 26, 3, 30, 0, 0, utc)) {
		t.Errorf("daily next (before slot) = %v", got)
	}
	weekly := store.BackupSchedule{Frequency: "weekly", Weekday: int(time.Monday), Hour: 9, Minute: 0}
	if got := mostRecentBackupOccurrence(weekly, now); !got.Equal(time.Date(2026, 12, 21, 9, 0, 0, 0, utc)) {
		t.Errorf("weekly most recent = %v, want Monday 2026-12-21 09:00", got)
	}
	if got := nextBackupOccurrence(weekly, now); !got.Equal(time.Date(2026, 12, 28, 9, 0, 0, 0, utc)) {
		t.Errorf("weekly next = %v, want Monday 2026-12-28 09:00", got)
	}
	// On the scheduled weekday before the time, next is today; after, next week.
	mondayEarly := time.Date(2026, 12, 21, 8, 0, 0, 0, utc)
	if got := nextBackupOccurrence(weekly, mondayEarly); !got.Equal(time.Date(2026, 12, 21, 9, 0, 0, 0, utc)) {
		t.Errorf("weekly next (same day early) = %v", got)
	}
	if got := mostRecentBackupOccurrence(weekly, mondayEarly); !got.Equal(time.Date(2026, 12, 14, 9, 0, 0, 0, utc)) {
		t.Errorf("weekly most recent (same day early) = %v", got)
	}
	mondayLate := time.Date(2026, 12, 21, 10, 0, 0, 0, utc)
	if got := mostRecentBackupOccurrence(weekly, mondayLate); !got.Equal(time.Date(2026, 12, 21, 9, 0, 0, 0, utc)) {
		t.Errorf("weekly most recent (same day late) = %v", got)
	}
	// Due logic.
	sched := store.BackupSchedule{Enabled: true, Frequency: "daily", Hour: 3, Minute: 0, LastRunAt: time.Date(2026, 12, 25, 4, 0, 0, 0, utc).Unix()}
	if !backupScheduleDue(sched, now) {
		t.Error("schedule should be due when last run was before today's slot")
	}
	sched.LastRunAt = time.Date(2026, 12, 26, 3, 1, 0, 0, utc).Unix()
	if backupScheduleDue(sched, now) {
		t.Error("schedule should not be due after running today's slot")
	}
	sched.Enabled = false
	if backupScheduleDue(sched, now) {
		t.Error("disabled schedule must never be due")
	}
}

func TestBackupScheduleAPIAndScheduler(t *testing.T) {
	srv, c, _ := newFileTestServer(t)
	fixed := time.Date(2026, 12, 26, 4, 0, 0, 0, time.UTC)
	srv.clock = func() time.Time { return fixed }

	// Defaults.
	out := c.expect("GET", "/api/backups/schedule", nil, 200)
	if out["enabled"] != false || out["frequency"] != "daily" || out["hour"].(float64) != 3 || out["keep_days"].(float64) != 7 || out["include_panel"] != true || out["next_run_at"].(float64) != 0 {
		t.Fatalf("unexpected default schedule view: %v", out)
	}
	if out["timezone"] == "" || out["running"] != false {
		t.Errorf("schedule view metadata wrong: %v", out)
	}

	// Validation.
	base := func() map[string]any {
		return map[string]any{"enabled": true, "frequency": "daily", "weekday": 1, "hour": 3, "minute": 30, "keep_days": 7, "include_panel": true, "include_sites": false, "include_databases": false}
	}
	bad := []func(map[string]any){
		func(m map[string]any) { m["frequency"] = "hourly" },
		func(m map[string]any) { m["hour"] = 24 },
		func(m map[string]any) { m["minute"] = 60 },
		func(m map[string]any) { m["weekday"] = 7 },
		func(m map[string]any) { m["keep_days"] = 400 },
		func(m map[string]any) {
			m["include_panel"], m["include_sites"], m["include_databases"] = false, false, false
		},
	}
	for i, mutate := range bad {
		m := base()
		mutate(m)
		c.expect("PUT", "/api/backups/schedule", m, 400)
		_ = i
	}
	// Save a valid enabled daily schedule.
	saved := c.expect("PUT", "/api/backups/schedule", base(), 200)
	if saved["enabled"] != true || saved["frequency"] != "daily" || saved["keep_days"].(float64) != 7 || saved["last_run_at"].(float64) != float64(fixed.Unix()) {
		t.Fatalf("saved schedule wrong: %v", saved)
	}
	if saved["next_run_at"].(float64) != float64(time.Date(2026, 12, 27, 3, 30, 0, 0, time.UTC).Unix()) {
		t.Errorf("next_run_at = %v, want 2026-12-27 03:30 UTC (%d)", saved["next_run_at"], time.Date(2026, 12, 27, 3, 30, 0, 0, time.UTC).Unix())
	}
	// Manual run now: creates a panel backup marked auto, updates last run state.
	sched, _ := srv.store.BackupSchedule()
	sched.LastRunAt = fixed.Add(-24 * time.Hour).Unix()
	_ = srv.store.SaveBackupSchedule(sched)
	res := c.expect("POST", "/api/backups/schedule/run", map[string]any{}, 200)
	if res["status"] != "success" || res["created"].(float64) < 1 || len(arr(res["backups"])) < 1 {
		t.Fatalf("manual scheduled run result wrong: %v", res)
	}
	createdBackup := m(arr(res["backups"])[0])
	if createdBackup["auto"] != true || createdBackup["kind"] != "panel" {
		t.Errorf("backup should be auto panel backup: %v", createdBackup)
	}
	after := c.expect("GET", "/api/backups/schedule", nil, 200)
	if after["last_status"] != "success" || after["last_run_at"].(float64) != float64(fixed.Unix()) {
		t.Errorf("schedule state after run wrong: %v", after)
	}
	// Scheduler tick at the same fixed time: not due (manual run just happened).
	before := len(arr(c.expect("GET", "/api/backups", nil, 200)["items"]))
	srv.runBackupSchedulerTick(context.Background())
	afterList := arr(c.expect("GET", "/api/backups", nil, 200)["items"])
	if len(afterList) != before {
		t.Errorf("scheduler ran again although the schedule was not due")
	}

	// Move the clock to the next scheduled slot: the scheduler tick creates a backup.
	nextSlot := time.Date(2026, 12, 27, 3, 30, 0, 0, time.UTC)
	srv.clock = func() time.Time { return nextSlot }
	srv.runBackupSchedulerTick(context.Background())
	list := arr(c.expect("GET", "/api/backups", nil, 200)["items"])
	if len(list) != before+1 {
		t.Fatalf("scheduler should have created one backup; before=%d after=%d", before, len(list))
	}
	if m(list[0])["auto"] != true {
		t.Errorf("scheduled backup not marked auto: %v", list[0])
	}
	// A second tick at the same instant must not duplicate the run.
	srv.runBackupSchedulerTick(context.Background())
	if len(arr(c.expect("GET", "/api/backups", nil, 200)["items"])) != before+1 {
		t.Error("scheduler duplicated a run for the same slot")
	}
}

func TestScheduledBackupRetentionPrunesOnlyAuto(t *testing.T) {
	srv, c, cfg := newFileTestServer(t)
	fixed := time.Date(2026, 12, 26, 4, 0, 0, 0, time.UTC)
	srv.clock = func() time.Time { return fixed }
	bdir := filepath.Join(cfg.DataDir, "backups")
	if err := os.MkdirAll(bdir, 0o700); err != nil {
		t.Fatal(err)
	}
	oldAutoFile := filepath.Join(bdir, "auto-old.tar.gz")
	oldManualFile := filepath.Join(bdir, "manual-old.tar.gz")
	for _, f := range []string{oldAutoFile, oldManualFile} {
		if err := os.WriteFile(f, []byte("old backup"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := fixed.AddDate(0, 0, -10).Unix()
	oldAuto, err := srv.store.CreateBackup(store.Backup{Kind: "panel", Target: "auto-old", Filename: "auto-old.tar.gz", Size: 10, Status: "ready", Auto: true, CreatedAt: old})
	if err != nil {
		t.Fatal(err)
	}
	oldManual, err := srv.store.CreateBackup(store.Backup{Kind: "panel", Target: "manual-old", Filename: "manual-old.tar.gz", Size: 10, Status: "ready", Auto: false, CreatedAt: old})
	if err != nil {
		t.Fatal(err)
	}
	// Keep 7 days; panel only.
	in := map[string]any{"enabled": true, "frequency": "daily", "weekday": 1, "hour": 3, "minute": 30, "keep_days": 7, "include_panel": true, "include_sites": false, "include_databases": false}
	c.expect("PUT", "/api/backups/schedule", in, 200)
	res := c.expect("POST", "/api/backups/schedule/run", map[string]any{}, 200)
	if res["pruned"].(float64) != 1 {
		t.Errorf("expected 1 pruned backup, got %v", res["pruned"])
	}
	if _, err := os.Stat(oldAutoFile); !os.IsNotExist(err) {
		t.Error("old automatic backup file was not pruned")
	}
	if _, err := srv.store.BackupByID(oldAuto.ID); err == nil {
		t.Error("old automatic backup record was not pruned")
	}
	if _, err := os.Stat(oldManualFile); err != nil {
		t.Errorf("manual backup file was wrongly pruned: %v", err)
	}
	if _, err := srv.store.BackupByID(oldManual.ID); err != nil {
		t.Errorf("manual backup record was wrongly pruned: %v", err)
	}
	// Audit log contains the scheduled run.
	act := c.expect("GET", "/api/activity?q=backup.schedule", nil, 200)
	if len(arr(act["items"])) < 2 {
		t.Errorf("expected backup.schedule audit entries (update + run), got %v", act["items"])
	}
}
