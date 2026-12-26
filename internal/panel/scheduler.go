package panel

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

var ErrBackupBusy = errors.New("a backup is already running")

// BackupRunResult describes one scheduled-backup set run.
type BackupRunResult struct {
	Trigger         string         `json:"trigger"`
	StartedAt       int64          `json:"started_at"`
	FinishedAt      int64          `json:"finished_at"`
	Status          string         `json:"status"`
	Created         int            `json:"created"`
	Failed          int            `json:"failed"`
	Pruned          int            `json:"pruned"`
	OffsiteUploaded int            `json:"offsite_uploaded"`
	OffsiteFailed   int            `json:"offsite_failed"`
	Detail          string         `json:"detail"`
	Errors          []string       `json:"errors"`
	Backups         []store.Backup `json:"backups"`
}

func (s *Server) nowTime() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

func backupOccurrenceOn(day time.Time, hour, minute int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, day.Location())
}

// nextBackupOccurrence returns the first scheduled time strictly after now.
func nextBackupOccurrence(sched store.BackupSchedule, now time.Time) time.Time {
	today := backupOccurrenceOn(now, sched.Hour, sched.Minute)
	if sched.Frequency == "weekly" {
		daysAhead := (sched.Weekday - int(now.Weekday()) + 7) % 7
		cand := today.AddDate(0, 0, daysAhead)
		if cand.After(now) {
			return cand
		}
		return cand.AddDate(0, 0, 7)
	}
	if today.After(now) {
		return today
	}
	return today.AddDate(0, 0, 1)
}

// mostRecentBackupOccurrence returns the latest scheduled time at or before now.
func mostRecentBackupOccurrence(sched store.BackupSchedule, now time.Time) time.Time {
	today := backupOccurrenceOn(now, sched.Hour, sched.Minute)
	if sched.Frequency == "weekly" {
		daysBack := (int(now.Weekday()) - sched.Weekday + 7) % 7
		cand := today.AddDate(0, 0, -daysBack)
		if cand.After(now) {
			cand = cand.AddDate(0, 0, -7)
		}
		return cand
	}
	if today.After(now) {
		return today.AddDate(0, 0, -1)
	}
	return today
}

func backupScheduleDue(sched store.BackupSchedule, now time.Time) bool {
	if !sched.Enabled {
		return false
	}
	return sched.LastRunAt < mostRecentBackupOccurrence(sched, now).Unix()
}

type backupScheduleView struct {
	store.BackupSchedule
	NextRunAt int64  `json:"next_run_at"`
	Due       bool   `json:"due"`
	Running   bool   `json:"running"`
	Timezone  string `json:"timezone"`
	Now       int64  `json:"now"`
}

func (s *Server) backupScheduleView(sched store.BackupSchedule) backupScheduleView {
	now := s.nowTime()
	view := backupScheduleView{
		BackupSchedule: sched,
		Due:            backupScheduleDue(sched, now),
		Running:        s.backupBusy.Load(),
		Timezone:       now.Format("MST"),
		Now:            now.Unix(),
	}
	if sched.Enabled {
		if view.Due {
			view.NextRunAt = now.Unix()
		} else {
			view.NextRunAt = nextBackupOccurrence(sched, now).Unix()
		}
	}
	return view
}

func (s *Server) handleGetBackupSchedule(w http.ResponseWriter, r *http.Request) {
	sched, err := s.store.BackupSchedule()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load the backup schedule.")
		return
	}
	writeJSON(w, http.StatusOK, s.backupScheduleView(sched))
}

func validateBackupSchedule(in store.BackupSchedule) (store.BackupSchedule, error) {
	out := in
	out.Frequency = strings.ToLower(strings.TrimSpace(out.Frequency))
	if out.Frequency == "" {
		out.Frequency = "daily"
	}
	if out.Frequency != "daily" && out.Frequency != "weekly" {
		return out, errors.New("frequency must be daily or weekly")
	}
	if out.Weekday < 0 || out.Weekday > 6 {
		return out, errors.New("weekday must be between 0 (Sunday) and 6 (Saturday)")
	}
	if out.Hour < 0 || out.Hour > 23 || out.Minute < 0 || out.Minute > 59 {
		return out, errors.New("time must be a valid hour (0-23) and minute (0-59)")
	}
	if out.KeepDays == 0 {
		out.KeepDays = 7
	}
	if out.KeepDays < 1 || out.KeepDays > 365 {
		return out, errors.New("retention must be between 1 and 365 days")
	}
	if !out.IncludePanel && !out.IncludeSites && !out.IncludeDatabases {
		return out, errors.New("choose at least one item to back up (panel state, websites or databases)")
	}
	return out, nil
}

func backupScheduleSummary(sched store.BackupSchedule) string {
	timePart := fmt.Sprintf("%02d:%02d", sched.Hour, sched.Minute)
	if sched.Frequency == "weekly" {
		days := []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
		return fmt.Sprintf("Weekly on %s at %s", days[sched.Weekday], timePart)
	}
	return fmt.Sprintf("Daily at %s", timePart)
}

func (s *Server) handleUpdateBackupSchedule(w http.ResponseWriter, r *http.Request) {
	var in store.BackupSchedule
	if err := decodeJSON(r, &in); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	clean, err := validateBackupSchedule(in)
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, err := s.store.BackupSchedule()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load the backup schedule.")
		return
	}
	now := s.nowTime()
	timingChanged := existing.Frequency != clean.Frequency || existing.Weekday != clean.Weekday || existing.Hour != clean.Hour || existing.Minute != clean.Minute
	clean.LastRunAt = existing.LastRunAt
	clean.LastFinishedAt = existing.LastFinishedAt
	clean.LastStatus = existing.LastStatus
	clean.LastDetail = existing.LastDetail
	if clean.Enabled && (!existing.Enabled || timingChanged) {
		// Start counting from now so the next run is the next scheduled slot,
		// not an immediate catch-up for today's already-passed slot.
		clean.LastRunAt = now.Unix()
	}
	clean.UpdatedAt = now.Unix()
	if err := s.store.SaveBackupSchedule(clean); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not save the backup schedule.")
		return
	}
	state := "disabled"
	if clean.Enabled {
		state = "enabled: " + backupScheduleSummary(clean) + fmt.Sprintf(", keep %d days", clean.KeepDays)
	}
	s.audit(r, "backup.schedule", "automatic backups", "success", state)
	saved, _ := s.store.BackupSchedule()
	writeJSON(w, http.StatusOK, s.backupScheduleView(saved))
}

func (s *Server) handleRunBackupScheduleNow(w http.ResponseWriter, r *http.Request) {
	sched, err := s.store.BackupSchedule()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load the backup schedule.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	res, err := s.runBackupSet(ctx, sched, "manual", r)
	if err != nil {
		if errors.Is(err, ErrBackupBusy) {
			s.fail(w, http.StatusConflict, "A scheduled backup is already running. Try again when it finishes.")
			return
		}
		s.fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func isSystemDatabase(engine, name string) bool {
	lower := strings.ToLower(name)
	switch engine {
	case "mysql", "mariadb":
		switch lower {
		case "information_schema", "performance_schema", "mysql", "sys":
			return true
		}
	case "postgres", "postgresql":
		switch lower {
		case "postgres", "template0", "template1":
			return true
		}
	}
	return false
}

// runBackupSet executes one scheduled/manual set of backups, prunes old
// automatic backups and records the result on the schedule row and activity log.
func (s *Server) runBackupSet(ctx context.Context, sched store.BackupSchedule, trigger string, r *http.Request) (BackupRunResult, error) {
	if !s.backupRunMu.TryLock() {
		return BackupRunResult{}, ErrBackupBusy
	}
	defer s.backupRunMu.Unlock()
	s.backupBusy.Store(true)
	defer s.backupBusy.Store(false)

	start := s.nowTime()
	res := BackupRunResult{Trigger: trigger, StartedAt: start.Unix(), Errors: []string{}, Backups: []store.Backup{}}
	// Persist that a run is in progress before doing the work.
	sched.LastRunAt = start.Unix()
	sched.LastStatus = "running"
	sched.LastDetail = "Started (" + trigger + ")"
	sched.UpdatedAt = start.Unix()
	if err := s.store.SaveBackupSchedule(sched); err != nil {
		return res, fmt.Errorf("save backup schedule: %w", err)
	}
	record := func(b store.Backup, err error, label string) {
		if err != nil {
			res.Failed++
			res.Errors = append(res.Errors, label+": "+err.Error())
			return
		}
		res.Created++
		res.Backups = append(res.Backups, b)
	}

	if sched.IncludePanel {
		b, err := s.createPanelBackup(true)
		record(b, err, "panel")
	}
	if sched.IncludeSites {
		sites, err := s.store.ListSites()
		if err != nil {
			record(store.Backup{}, err, "websites")
		} else {
			for _, site := range sites {
				if site.Type == "proxy" || strings.TrimSpace(site.RootPath) == "" {
					continue
				}
				b, err := s.createSiteBackup(site, true)
				record(b, err, "site "+site.Domain)
			}
		}
	}
	if sched.IncludeDatabases {
		for _, engine := range s.db.Overview(ctx) {
			if !engine.Available {
				continue
			}
			for _, db := range engine.Databases {
				if isSystemDatabase(engine.Engine, db.Name) {
					continue
				}
				b, err := s.createDatabaseBackup(ctx, engine.Engine, db.Name, true)
				record(b, err, "database "+engine.Engine+"/"+db.Name)
			}
		}
	}
	// Retention: delete automatic backups older than keep_days. Manual backups
	// are never touched.
	if sched.KeepDays > 0 {
		cutoff := start.AddDate(0, 0, -sched.KeepDays).Unix()
		old, err := s.store.ListAutoBackupsBefore(cutoff)
		if err != nil {
			res.Errors = append(res.Errors, "prune: "+err.Error())
		} else {
			for _, b := range old {
				_ = os.Remove(filepath.Join(s.cfg.DataDir, "backups", b.Filename))
				if derr := s.store.DeleteBackup(b.ID); derr == nil {
					res.Pruned++
				} else {
					res.Errors = append(res.Errors, "prune "+b.Filename+": "+derr.Error())
				}
			}
		}
	}

	// Off-site upload of the backups created in this run (when configured).
	if cfg, _ := s.remoteBackupConfig(); cfg.Type != "" && len(res.Backups) > 0 {
		uploaded, failed, uerrs := s.uploadOffsiteBatch(ctx, r, res.Backups)
		res.OffsiteUploaded, res.OffsiteFailed = uploaded, failed
		res.Errors = append(res.Errors, uerrs...)
	}

	finish := s.nowTime()
	status := "success"
	if res.Failed > 0 && res.Created == 0 {
		status = "failed"
	} else if res.Failed > 0 || res.OffsiteFailed > 0 {
		status = "partial"
	}
	detail := fmt.Sprintf("Created %d backup%s (%s)", res.Created, map[bool]string{true: "", false: "s"}[res.Created == 1], trigger)
	if res.Failed > 0 {
		detail += fmt.Sprintf(", %d failed", res.Failed)
	}
	if res.OffsiteUploaded > 0 || res.OffsiteFailed > 0 {
		detail += fmt.Sprintf(", off-site %d uploaded", res.OffsiteUploaded)
		if res.OffsiteFailed > 0 {
			detail += fmt.Sprintf(" (%d failed)", res.OffsiteFailed)
		}
	}
	if res.Pruned > 0 {
		detail += fmt.Sprintf(", pruned %d old", res.Pruned)
	}
	res.Status, res.Detail, res.FinishedAt = status, detail, finish.Unix()
	_ = s.store.UpdateBackupScheduleRunState(start.Unix(), finish.Unix(), status, detail)
	if r != nil {
		s.audit(r, "backup.schedule", "automatic backup ("+trigger+")", status, detail)
	} else {
		if err := s.store.AddActivity(store.Activity{Action: "backup.schedule", Target: "automatic backup (" + trigger + ")", Status: status, Detail: detail, IP: "scheduler"}); err != nil {
			log.Printf("audit log: %v", err)
		}
	}
	if res.Failed > 0 {
		s.notifyBackupFailure(trigger, res)
	}
	return res, nil
}

// StartBackupScheduler runs the background scheduler loop until ctx is cancelled.
func (s *Server) StartBackupScheduler(ctx context.Context) {
	go func() {
		s.runBackupSchedulerTick(ctx)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runBackupSchedulerTick(ctx)
			}
		}
	}()
}

func (s *Server) runBackupSchedulerTick(parent context.Context) {
	sched, err := s.store.BackupSchedule()
	if err != nil || !sched.Enabled {
		return
	}
	if !backupScheduleDue(sched, s.nowTime()) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	if _, err := s.runBackupSet(ctx, sched, "scheduled", nil); err != nil && !errors.Is(err, ErrBackupBusy) {
		log.Printf("scheduled backup: %v", err)
	}
}
