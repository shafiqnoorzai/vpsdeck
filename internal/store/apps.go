package store

import "database/sql"

const appInstallColumns = `id,app_id,app_name,domain,site_id,root_path,db_name,db_user,admin_user,admin_path,stack_slug,status,detail,created_at,updated_at`

func scanAppInstall(row interface{ Scan(...any) error }) (AppInstall, error) {
	var x AppInstall
	err := row.Scan(&x.ID, &x.AppID, &x.AppName, &x.Domain, &x.SiteID, &x.RootPath, &x.DBName, &x.DBUser,
		&x.AdminUser, &x.AdminPath, &x.StackSlug, &x.Status, &x.Detail, &x.CreatedAt, &x.UpdatedAt)
	return x, err
}

// CreateAppInstall saves a completed or failed app installation record.
func (s *Store) CreateAppInstall(x AppInstall) (AppInstall, error) {
	if x.Status == "" {
		x.Status = "installed"
	}
	ts := now()
	res, err := s.db.Exec(`INSERT INTO app_installs(app_id,app_name,domain,site_id,root_path,db_name,db_user,admin_user,admin_path,stack_slug,status,detail,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		x.AppID, x.AppName, x.Domain, x.SiteID, x.RootPath, x.DBName, x.DBUser, x.AdminUser, x.AdminPath, x.StackSlug, x.Status, x.Detail, ts, ts)
	if err != nil {
		return AppInstall{}, err
	}
	x.ID, _ = res.LastInsertId()
	x.CreatedAt, x.UpdatedAt = ts, ts
	return x, nil
}

// ListAppInstalls returns installations newest first.
func (s *Store) ListAppInstalls() ([]AppInstall, error) {
	rows, err := s.db.Query(`SELECT ` + appInstallColumns + ` FROM app_installs ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AppInstall{}
	for rows.Next() {
		x, err := scanAppInstall(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// AppInstallByID loads one installation record.
func (s *Store) AppInstallByID(id int64) (AppInstall, error) {
	return scanAppInstall(s.db.QueryRow(`SELECT `+appInstallColumns+` FROM app_installs WHERE id = ?`, id))
}

// UpdateAppInstallStatus changes the status/detail of an installation.
func (s *Store) UpdateAppInstallStatus(id int64, status, detail string) error {
	ts := now()
	res, err := s.db.Exec(`UPDATE app_installs SET status=?, detail=?, updated_at=? WHERE id=?`, status, detail, ts, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteAppInstall removes an installation record (it does not touch the app).
func (s *Store) DeleteAppInstall(id int64) error {
	res, err := s.db.Exec(`DELETE FROM app_installs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
