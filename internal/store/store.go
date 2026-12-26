package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store wraps the panel's embedded SQLite database.
type Store struct {
	db *sql.DB
}

// Open creates the data directory, opens the database and applies the schema.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	dbPath := filepath.Join(dataDir, "vpsdeck.db")
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	dsn := (&url.URL{Scheme: "file", Path: dbPath, RawQuery: q.Encode()}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the database handle.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the underlying handle for maintenance tasks such as VACUUM INTO.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) migrate() error {
	schema := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE COLLATE NOCASE,
			email TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'admin',
			created_at INTEGER NOT NULL,
			last_login_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			token_hash TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			csrf_token TEXT NOT NULL,
			ip TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS activity (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER NOT NULL DEFAULT 0,
			username TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL,
			target TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'success',
			detail TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_activity_created ON activity(created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS domains (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE COLLATE NOCASE,
			registrar TEXT NOT NULL DEFAULT '',
			expires_at TEXT NOT NULL DEFAULT '',
			nameservers TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS dns_records (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			domain_id INTEGER NOT NULL REFERENCES domains(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			type TEXT NOT NULL,
			content TEXT NOT NULL,
			ttl INTEGER NOT NULL DEFAULT 3600,
			priority INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dns_domain ON dns_records(domain_id)`,
		`CREATE TABLE IF NOT EXISTS sites (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL DEFAULT '',
			domain TEXT NOT NULL UNIQUE COLLATE NOCASE,
			aliases TEXT NOT NULL DEFAULT '',
			type TEXT NOT NULL,
			root_path TEXT NOT NULL DEFAULT '',
			upstream TEXT NOT NULL DEFAULT '',
			php_version TEXT NOT NULL DEFAULT '',
			tls_mode TEXT NOT NULL DEFAULT 'auto',
			cert_file TEXT NOT NULL DEFAULT '',
			key_file TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS mail_domains (
			domain TEXT PRIMARY KEY COLLATE NOCASE,
			created_at INTEGER NOT NULL,
			dkim_selector TEXT NOT NULL DEFAULT '',
			dkim_public_key TEXT NOT NULL DEFAULT '',
			dkim_created_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS mailboxes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			email TEXT NOT NULL UNIQUE COLLATE NOCASE,
			domain TEXT NOT NULL,
			local_part TEXT NOT NULL,
			display_name TEXT NOT NULL DEFAULT '',
			quota_mb INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS aliases (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source TEXT NOT NULL COLLATE NOCASE,
			destination TEXT NOT NULL COLLATE NOCASE,
			domain TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			UNIQUE(source, destination)
		)`,
		`CREATE TABLE IF NOT EXISTS backups (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			kind TEXT NOT NULL,
			target TEXT NOT NULL DEFAULT '',
			filename TEXT NOT NULL,
			size INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'ready',
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS app_installs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			app_id TEXT NOT NULL,
			app_name TEXT NOT NULL,
			domain TEXT NOT NULL UNIQUE COLLATE NOCASE,
			site_id INTEGER NOT NULL DEFAULT 0,
			root_path TEXT NOT NULL DEFAULT '',
			db_name TEXT NOT NULL DEFAULT '',
			db_user TEXT NOT NULL DEFAULT '',
			admin_user TEXT NOT NULL DEFAULT '',
			admin_path TEXT NOT NULL DEFAULT '',
			stack_slug TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'installed',
			detail TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS backup_schedule (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			enabled INTEGER NOT NULL DEFAULT 0,
			frequency TEXT NOT NULL DEFAULT 'daily',
			weekday INTEGER NOT NULL DEFAULT 1,
			hour INTEGER NOT NULL DEFAULT 3,
			minute INTEGER NOT NULL DEFAULT 0,
			keep_days INTEGER NOT NULL DEFAULT 7,
			include_panel INTEGER NOT NULL DEFAULT 1,
			include_sites INTEGER NOT NULL DEFAULT 1,
			include_databases INTEGER NOT NULL DEFAULT 1,
			last_run_at INTEGER NOT NULL DEFAULT 0,
			last_finished_at INTEGER NOT NULL DEFAULT 0,
			last_status TEXT NOT NULL DEFAULT '',
			last_detail TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS notification_log (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			event TEXT NOT NULL,
			channel TEXT NOT NULL,
			subject TEXT NOT NULL,
			status TEXT NOT NULL,
			error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS alert_state (
			key TEXT PRIMARY KEY,
			last_sent_at INTEGER NOT NULL DEFAULT 0,
			active INTEGER NOT NULL DEFAULT 0,
			detail TEXT NOT NULL DEFAULT '',
			updated_at INTEGER NOT NULL DEFAULT 0
		)`,
	}
	for _, stmt := range schema {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	// Additive migration for databases created before scheduled backups.
	if err := s.ensureColumn("backups", "auto", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return fmt.Errorf("migrate backups.auto: %w", err)
	}
	for _, col := range [][2]string{
		{"totp_secret", "TEXT NOT NULL DEFAULT ''"},
		{"totp_enabled", "INTEGER NOT NULL DEFAULT 0"},
		{"recovery_codes", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := s.ensureColumn("users", col[0], col[1]); err != nil {
			return fmt.Errorf("migrate users.%s: %w", col[0], err)
		}
	}
	for _, col := range [][2]string{
		{"offsite_at", "INTEGER NOT NULL DEFAULT 0"},
		{"offsite_error", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := s.ensureColumn("backups", col[0], col[1]); err != nil {
			return fmt.Errorf("migrate backups.%s: %w", col[0], err)
		}
	}
	return nil
}

func (s *Store) ensureColumn(table, column, definition string) error {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + definition)
	return err
}

func now() int64 { return time.Now().Unix() }

// ---------- Users ----------

func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(username, email, name, hash string) (User, error) {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO users(username,email,name,password_hash,role,created_at) VALUES(?,?,?,?,?,?)`,
		username, email, name, hash, "admin", ts)
	if err != nil {
		return User{}, err
	}
	id, _ := res.LastInsertId()
	return User{ID: id, Username: username, Email: email, Name: name, Role: "admin", CreatedAt: ts}, nil
}

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var totpEnabled int
	err := row.Scan(&u.ID, &u.Username, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &u.CreatedAt, &u.LastLoginAt, &u.TOTPSecret, &totpEnabled, &u.RecoveryCodes)
	u.TOTPEnabled = totpEnabled != 0
	return u, err
}

func (s *Store) UserByUsername(username string) (User, error) {
	return scanUser(s.db.QueryRow(`SELECT id,username,email,name,password_hash,role,created_at,last_login_at,totp_secret,totp_enabled,recovery_codes FROM users WHERE username = ? COLLATE NOCASE`, username))
}

func (s *Store) UserByID(id int64) (User, error) {
	return scanUser(s.db.QueryRow(`SELECT id,username,email,name,password_hash,role,created_at,last_login_at,totp_secret,totp_enabled,recovery_codes FROM users WHERE id = ?`, id))
}

func (s *Store) TouchLogin(id int64) error {
	_, err := s.db.Exec(`UPDATE users SET last_login_at = ? WHERE id = ?`, now(), id)
	return err
}

func (s *Store) UpdateUserPassword(id int64, hash string) error {
	_, err := s.db.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
	return err
}

func (s *Store) UpdateUserProfile(id int64, name, email string) error {
	_, err := s.db.Exec(`UPDATE users SET name = ?, email = ? WHERE id = ?`, name, email, id)
	return err
}

// ---------- Sessions ----------

func (s *Store) CreateSession(sess Session) error {
	_, err := s.db.Exec(`INSERT INTO sessions(token_hash,user_id,csrf_token,ip,user_agent,created_at,expires_at) VALUES(?,?,?,?,?,?,?)`,
		sess.TokenHash, sess.UserID, sess.CSRFToken, sess.IP, sess.UserAgent, sess.CreatedAt, sess.ExpiresAt)
	return err
}

func (s *Store) SessionByHash(hash string) (Session, error) {
	var sess Session
	var totpEnabled int
	err := s.db.QueryRow(`SELECT s.token_hash,s.user_id,s.csrf_token,s.ip,s.user_agent,s.created_at,s.expires_at,
		u.id,u.username,u.email,u.name,u.password_hash,u.role,u.created_at,u.last_login_at,u.totp_secret,u.totp_enabled,u.recovery_codes
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`, hash).
		Scan(&sess.TokenHash, &sess.UserID, &sess.CSRFToken, &sess.IP, &sess.UserAgent, &sess.CreatedAt, &sess.ExpiresAt,
			&sess.User.ID, &sess.User.Username, &sess.User.Email, &sess.User.Name, &sess.User.PasswordHash, &sess.User.Role, &sess.User.CreatedAt, &sess.User.LastLoginAt,
			&sess.User.TOTPSecret, &totpEnabled, &sess.User.RecoveryCodes)
	sess.User.TOTPEnabled = totpEnabled != 0
	return sess, err
}

func (s *Store) DeleteSession(hash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hash)
	return err
}

func (s *Store) DeleteUserSessions(userID int64, exceptHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, exceptHash)
	return err
}

func (s *Store) DeleteExpiredSessions() error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, now())
	return err
}

// ---------- Settings ----------

func (s *Store) GetSetting(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// ---------- Activity ----------

func (s *Store) AddActivity(a Activity) error {
	if a.CreatedAt == 0 {
		a.CreatedAt = now()
	}
	if a.Status == "" {
		a.Status = "success"
	}
	_, err := s.db.Exec(`INSERT INTO activity(user_id,username,action,target,status,detail,ip,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		a.UserID, a.Username, a.Action, a.Target, a.Status, a.Detail, a.IP, a.CreatedAt)
	return err
}

func (s *Store) ListActivity(limit int, query string) ([]Activity, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT id,user_id,username,action,target,status,detail,ip,created_at FROM activity`
	var args []any
	if query = strings.TrimSpace(query); query != "" {
		like := "%" + query + "%"
		q += ` WHERE action LIKE ? OR target LIKE ? OR username LIKE ? OR detail LIKE ?`
		args = append(args, like, like, like, like)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Activity{}
	for rows.Next() {
		var a Activity
		if err := rows.Scan(&a.ID, &a.UserID, &a.Username, &a.Action, &a.Target, &a.Status, &a.Detail, &a.IP, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
