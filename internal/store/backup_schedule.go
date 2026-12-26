package store

// DefaultBackupSchedule returns the schedule used when none has been saved.
func DefaultBackupSchedule() BackupSchedule {
	return BackupSchedule{
		Enabled: false, Frequency: "daily", Weekday: 1, Hour: 3, Minute: 0, KeepDays: 7,
		IncludePanel: true, IncludeSites: true, IncludeDatabases: true,
	}
}

// BackupSchedule loads the single automatic-backup schedule row.
func (s *Store) BackupSchedule() (BackupSchedule, error) {
	x := DefaultBackupSchedule()
	var enabled, panel, sites, dbs int
	err := s.db.QueryRow(`SELECT enabled,frequency,weekday,hour,minute,keep_days,include_panel,include_sites,include_databases,last_run_at,last_finished_at,last_status,last_detail,updated_at
		FROM backup_schedule WHERE id = 1`).
		Scan(&enabled, &x.Frequency, &x.Weekday, &x.Hour, &x.Minute, &x.KeepDays, &panel, &sites, &dbs,
			&x.LastRunAt, &x.LastFinishedAt, &x.LastStatus, &x.LastDetail, &x.UpdatedAt)
	if err != nil {
		if err.Error() == "sql: no rows in result set" {
			return x, nil
		}
		return x, err
	}
	x.Enabled = enabled != 0
	x.IncludePanel = panel != 0
	x.IncludeSites = sites != 0
	x.IncludeDatabases = dbs != 0
	return x, nil
}

// SaveBackupSchedule upserts the schedule row.
func (s *Store) SaveBackupSchedule(x BackupSchedule) error {
	if x.UpdatedAt == 0 {
		x.UpdatedAt = now()
	}
	bit := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	_, err := s.db.Exec(`INSERT INTO backup_schedule
		(id,enabled,frequency,weekday,hour,minute,keep_days,include_panel,include_sites,include_databases,last_run_at,last_finished_at,last_status,last_detail,updated_at)
		VALUES(1,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			enabled=excluded.enabled, frequency=excluded.frequency, weekday=excluded.weekday,
			hour=excluded.hour, minute=excluded.minute, keep_days=excluded.keep_days,
			include_panel=excluded.include_panel, include_sites=excluded.include_sites, include_databases=excluded.include_databases,
			last_run_at=excluded.last_run_at, last_finished_at=excluded.last_finished_at,
			last_status=excluded.last_status, last_detail=excluded.last_detail, updated_at=excluded.updated_at`,
		bit(x.Enabled), x.Frequency, x.Weekday, x.Hour, x.Minute, x.KeepDays,
		bit(x.IncludePanel), bit(x.IncludeSites), bit(x.IncludeDatabases),
		x.LastRunAt, x.LastFinishedAt, x.LastStatus, x.LastDetail, x.UpdatedAt)
	return err
}

// UpdateBackupScheduleRunState records the last run timestamps and result.
func (s *Store) UpdateBackupScheduleRunState(lastRunAt, lastFinishedAt int64, status, detail string) error {
	_, err := s.db.Exec(`UPDATE backup_schedule SET last_run_at=?, last_finished_at=?, last_status=?, last_detail=?, updated_at=? WHERE id=1`,
		lastRunAt, lastFinishedAt, status, detail, now())
	return err
}

// ListAutoBackupsBefore returns automatic backups created before cutoff.
func (s *Store) ListAutoBackupsBefore(cutoff int64) ([]Backup, error) {
	rows, err := s.db.Query(`SELECT id,kind,target,filename,size,status,auto,offsite_at,offsite_error,created_at FROM backups WHERE auto = 1 AND created_at < ? ORDER BY id ASC`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Backup{}
	for rows.Next() {
		var b Backup
		var auto int
		if err := rows.Scan(&b.ID, &b.Kind, &b.Target, &b.Filename, &b.Size, &b.Status, &auto, &b.OffsiteAt, &b.OffsiteError, &b.CreatedAt); err != nil {
			return nil, err
		}
		b.Auto = auto != 0
		out = append(out, b)
	}
	return out, rows.Err()
}
