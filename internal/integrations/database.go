package integrations

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

// Database manages local MariaDB/MySQL and PostgreSQL servers through their
// official CLI clients. It is intended to run as root on the target VPS, where
// root can authenticate over the local Unix socket.
type Database struct {
	Runner       system.Runner
	MySQLUser    string
	MySQLPass    string
	MySQLHost    string
	MySQLBin     string
	MySQLDumpBin string
	PGOSUser     string
	PGPass       string
	PSQLBin      string
	PGDumpBin    string
}

// DBEngine is the live overview of one database server.
type DBEngine struct {
	Engine    string         `json:"engine"`
	Label     string         `json:"label"`
	Available bool           `json:"available"`
	Version   string         `json:"version"`
	Error     string         `json:"error,omitempty"`
	Databases []DatabaseInfo `json:"databases"`
	Users     []DBUser       `json:"users"`
}

// DatabaseInfo describes one database.
type DatabaseInfo struct {
	Engine    string `json:"engine"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Owner     string `json:"owner,omitempty"`
}

// DBUser describes one login role.
type DBUser struct {
	Engine string `json:"engine"`
	User   string `json:"user"`
	Host   string `json:"host,omitempty"`
}

// QueryResult is the tabular result of a SQL console statement.
type QueryResult struct {
	Columns    []string   `json:"columns"`
	Rows       [][]string `json:"rows"`
	Message    string     `json:"message"`
	DurationMS int64      `json:"duration_ms"`
	Truncated  bool       `json:"truncated"`
}

// NewDatabase constructs the database integration from environment settings.
func NewDatabase(r system.Runner) *Database {
	d := &Database{Runner: r, MySQLUser: "root", PGOSUser: "postgres", PSQLBin: "psql", PGDumpBin: "pg_dump"}
	if v := os.Getenv("VPSDECK_MYSQL_USER"); v != "" {
		d.MySQLUser = v
	}
	d.MySQLPass = os.Getenv("VPSDECK_MYSQL_PASSWORD")
	d.MySQLHost = os.Getenv("VPSDECK_MYSQL_HOST")
	if v := os.Getenv("VPSDECK_PSQL_OS_USER"); v != "" {
		d.PGOSUser = v
	}
	d.PGPass = os.Getenv("VPSDECK_PG_PASSWORD")
	return d
}

func (d *Database) mysqlBinary() string {
	if d.MySQLBin != "" {
		return d.MySQLBin
	}
	for _, name := range []string{"mysql", "mariadb"} {
		if _, err := d.Runner.LookPath(name); err == nil {
			return name
		}
	}
	return ""
}

func (d *Database) mysqlDumpBinary() string {
	if d.MySQLDumpBin != "" {
		return d.MySQLDumpBin
	}
	for _, name := range []string{"mysqldump", "mariadb-dump"} {
		if _, err := d.Runner.LookPath(name); err == nil {
			return name
		}
	}
	return ""
}

func (d *Database) mysqlArgs(extra ...string) ([]string, []string) {
	args := []string{"--default-character-set=utf8mb4"}
	if d.MySQLHost != "" {
		args = append(args, "-h", d.MySQLHost, "--protocol=TCP")
	}
	if d.MySQLUser != "" {
		args = append(args, "-u", d.MySQLUser)
	}
	args = append(args, extra...)
	var env []string
	if d.MySQLPass != "" {
		env = []string{"MYSQL_PWD=" + d.MySQLPass}
	}
	return args, env
}

func (d *Database) mysqlRun(ctx context.Context, timeout time.Duration, extra ...string) ([]byte, []byte, error) {
	bin := d.mysqlBinary()
	if bin == "" {
		return nil, nil, fmt.Errorf("mysql client not found")
	}
	args, env := d.mysqlArgs(extra...)
	cctx, cancel := system.WithTimeout(ctx, timeout)
	defer cancel()
	return d.Runner.Run(cctx, "", env, bin, args...)
}

func (d *Database) mysqlTuples(ctx context.Context, sql string) ([][]string, error) {
	out, stderr, err := d.mysqlRun(ctx, 15*time.Second, "--batch", "--raw", "--skip-column-names", "-e", sql)
	if err != nil {
		return nil, fmt.Errorf("%s", system.CommandError("mysql", stderr, err))
	}
	return parseTSV(string(out), false), nil
}

func (d *Database) mysqlExec(ctx context.Context, sql string) error {
	_, stderr, err := d.mysqlRun(ctx, 25*time.Second, "--batch", "--raw", "-e", sql)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("mysql", stderr, err))
	}
	return nil
}

func (d *Database) mysqlOverview(ctx context.Context) DBEngine {
	e := DBEngine{Engine: "mysql", Label: "MariaDB / MySQL", Databases: []DatabaseInfo{}, Users: []DBUser{}}
	if d.mysqlBinary() == "" {
		e.Error = "mysql client not found. Install it with: apt install mariadb-server mariadb-client"
		return e
	}
	rows, err := d.mysqlTuples(ctx, "SELECT VERSION()")
	if err != nil {
		e.Error = err.Error()
		return e
	}
	if len(rows) == 0 || len(rows[0]) == 0 {
		e.Error = "could not read the database server version"
		return e
	}
	e.Available = true
	e.Version = rows[0][0]
	dbs, err := d.mysqlTuples(ctx, `SELECT s.SCHEMA_NAME, COALESCE((SELECT SUM(t.DATA_LENGTH + t.INDEX_LENGTH) FROM information_schema.TABLES t WHERE t.TABLE_SCHEMA = s.SCHEMA_NAME), 0)
		FROM information_schema.SCHEMATA s
		WHERE s.SCHEMA_NAME NOT IN ('mysql','information_schema','performance_schema','sys')
		ORDER BY s.SCHEMA_NAME`)
	if err != nil {
		e.Error = err.Error()
	}
	for _, r := range dbs {
		if len(r) < 2 {
			continue
		}
		sz, _ := strconv.ParseInt(r[1], 10, 64)
		e.Databases = append(e.Databases, DatabaseInfo{Engine: "mysql", Name: r[0], SizeBytes: sz})
	}
	users, _ := d.mysqlTuples(ctx, `SELECT User, Host FROM mysql.user
		WHERE User NOT IN ('root','debian-sys-maint','mysql.infoschema','mysql.session','mysql.sys')
		AND User NOT LIKE 'mysql.%' ORDER BY User, Host`)
	for _, r := range users {
		if len(r) >= 2 {
			e.Users = append(e.Users, DBUser{Engine: "mysql", User: r[0], Host: r[1]})
		}
	}
	return e
}

func parseTSV(out string, header bool) [][]string {
	out = strings.TrimRight(out, "\r\n")
	if strings.TrimSpace(out) == "" {
		return [][]string{}
	}
	lines := strings.Split(out, "\n")
	rows := make([][]string, 0, len(lines))
	for i, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		cols := strings.Split(line, "\t")
		if len(rows) == 0 && header {
			rows = append(rows, cols)
			continue
		}
		_ = i
		rows = append(rows, cols)
	}
	return rows
}

func (d *Database) psqlArgs(extra ...string) []string {
	args := []string{"-X", "-q", "-v", "ON_ERROR_STOP=1"}
	args = append(args, extra...)
	return args
}

func (d *Database) psqlRun(ctx context.Context, timeout time.Duration, extra []string, sql string) ([]byte, []byte, error) {
	if _, err := d.Runner.LookPath(d.PSQLBin); err != nil {
		return nil, nil, fmt.Errorf("psql client not found")
	}
	args := d.psqlArgs(extra...)
	if sql != "" {
		args = append(args, "-c", sql)
	}
	env := []string{}
	if d.PGPass != "" {
		env = append(env, "PGPASSWORD="+d.PGPass)
	}
	cctx, cancel := system.WithTimeout(ctx, timeout)
	defer cancel()
	osUser := strings.TrimSpace(d.PGOSUser)
	if osUser != "" && osUser != "none" {
		if _, err := d.Runner.LookPath("runuser"); err == nil {
			ruArgs := append([]string{"-u", osUser, "--", d.PSQLBin}, args...)
			return d.Runner.Run(cctx, "", env, "runuser", ruArgs...)
		}
	}
	return d.Runner.Run(cctx, "", env, d.PSQLBin, args...)
}

func (d *Database) pgTuples(ctx context.Context, sql string) ([][]string, error) {
	out, stderr, err := d.psqlRun(ctx, 15*time.Second, []string{"-A", "-t", "-F", "\t"}, sql)
	if err != nil {
		return nil, fmt.Errorf("%s", system.CommandError("psql", stderr, err))
	}
	return parseTSV(string(out), false), nil
}

func (d *Database) pgExec(ctx context.Context, sql string) error {
	_, stderr, err := d.psqlRun(ctx, 25*time.Second, nil, sql)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("psql", stderr, err))
	}
	return nil
}

func (d *Database) pgOverview(ctx context.Context) DBEngine {
	e := DBEngine{Engine: "postgres", Label: "PostgreSQL", Databases: []DatabaseInfo{}, Users: []DBUser{}}
	if _, err := d.Runner.LookPath(d.PSQLBin); err != nil {
		e.Error = "psql client not found. Install it with: apt install postgresql postgresql-client"
		return e
	}
	rows, err := d.pgTuples(ctx, "SHOW server_version")
	if err != nil {
		e.Error = err.Error()
		return e
	}
	if len(rows) > 0 && len(rows[0]) > 0 {
		e.Version = rows[0][0]
	}
	e.Available = true
	dbs, err := d.pgTuples(ctx, `SELECT d.datname, pg_database_size(d.oid), pg_get_userbyid(d.datdba)
		FROM pg_database d WHERE d.datistemplate = false AND d.datname <> 'postgres' ORDER BY d.datname`)
	if err != nil {
		e.Error = err.Error()
	}
	for _, r := range dbs {
		if len(r) < 3 {
			continue
		}
		sz, _ := strconv.ParseInt(r[1], 10, 64)
		e.Databases = append(e.Databases, DatabaseInfo{Engine: "postgres", Name: r[0], SizeBytes: sz, Owner: r[2]})
	}
	users, _ := d.pgTuples(ctx, `SELECT rolname FROM pg_roles WHERE rolcanlogin AND rolname NOT LIKE 'pg\_%' AND rolname <> 'postgres' ORDER BY rolname`)
	for _, r := range users {
		if len(r) > 0 {
			e.Users = append(e.Users, DBUser{Engine: "postgres", User: r[0]})
		}
	}
	return e
}

// Overview returns both database engines.
func (d *Database) Overview(ctx context.Context) []DBEngine {
	return []DBEngine{d.mysqlOverview(ctx), d.pgOverview(ctx)}
}

func quoteMySQLIdent(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }
func quoteMySQLString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `''`)
	return "'" + s + "'"
}
func quotePGIdent(s string) string  { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func quotePGString(s string) string { return "'" + strings.ReplaceAll(s, `'`, `''`) + "'" }

func validatePassword(pw string) error {
	if len(pw) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}
	if len(pw) > 128 {
		return fmt.Errorf("password must be at most 128 characters")
	}
	if strings.ContainsRune(pw, 0) {
		return fmt.Errorf("password contains invalid characters")
	}
	return nil
}

// CreateDatabase creates a database and a dedicated login role. For MySQL it
// also grants that role privileges on the new database.
func (d *Database) CreateDatabase(ctx context.Context, engine, name, username, password string, remote bool) error {
	name = strings.ToLower(strings.TrimSpace(name))
	username = strings.ToLower(strings.TrimSpace(username))
	if !IsValidIdentifier(name) {
		return fmt.Errorf("database name must start with a letter and use lowercase letters, digits or underscores (2-32 characters)")
	}
	if !IsValidIdentifier(username) {
		return fmt.Errorf("username must start with a letter and use lowercase letters, digits or underscores (2-32 characters)")
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	switch engine {
	case "mysql":
		if d.mysqlBinary() == "" {
			return fmt.Errorf("mysql client not found on this server")
		}
		host := "localhost"
		if remote {
			host = "%"
		}
		sql := fmt.Sprintf("CREATE DATABASE %s CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci; CREATE USER %s@%s IDENTIFIED BY %s; GRANT ALL PRIVILEGES ON %s.* TO %s@%s; FLUSH PRIVILEGES;",
			quoteMySQLIdent(name), quoteMySQLString(username), quoteMySQLString(host), quoteMySQLString(password),
			quoteMySQLIdent(name), quoteMySQLString(username), quoteMySQLString(host))
		if err := d.mysqlExec(ctx, sql); err != nil {
			return err
		}
		return nil
	case "postgres":
		if _, err := d.Runner.LookPath(d.PSQLBin); err != nil {
			return fmt.Errorf("psql client not found on this server")
		}
		if err := d.pgExec(ctx, fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD %s", quotePGIdent(username), quotePGString(password))); err != nil {
			return err
		}
		if err := d.pgExec(ctx, fmt.Sprintf("CREATE DATABASE %s OWNER %s", quotePGIdent(name), quotePGIdent(username))); err != nil {
			// Best-effort cleanup so a failed database creation does not leave a role behind.
			_ = d.pgExec(ctx, fmt.Sprintf("DROP ROLE %s", quotePGIdent(username)))
			return err
		}
		return nil
	default:
		return fmt.Errorf("unsupported database engine %q", engine)
	}
}

// DropDatabase removes a database and (for MySQL) optionally its local user.
func (d *Database) DropDatabase(ctx context.Context, engine, name, username string, dropUser bool) error {
	if !IsValidIdentifier(name) {
		return fmt.Errorf("invalid database name")
	}
	switch engine {
	case "mysql":
		if err := d.mysqlExec(ctx, fmt.Sprintf("DROP DATABASE %s", quoteMySQLIdent(name))); err != nil {
			return err
		}
		if dropUser && IsValidIdentifier(username) {
			_ = d.mysqlExec(ctx, fmt.Sprintf("DROP USER IF EXISTS %s@'localhost'; DROP USER IF EXISTS %s@'%%'", quoteMySQLString(username), quoteMySQLString(username)))
		}
		return nil
	case "postgres":
		if err := d.pgExec(ctx, fmt.Sprintf("DROP DATABASE %s WITH (FORCE)", quotePGIdent(name))); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "force") || strings.Contains(strings.ToLower(err.Error()), "syntax") {
				return d.pgExec(ctx, fmt.Sprintf("DROP DATABASE %s", quotePGIdent(name)))
			}
			return err
		}
		if dropUser && IsValidIdentifier(username) {
			_ = d.pgExec(ctx, fmt.Sprintf("DROP ROLE %s", quotePGIdent(username)))
		}
		return nil
	default:
		return fmt.Errorf("unsupported database engine %q", engine)
	}
}

// ResetPassword changes a database user's password.
func (d *Database) ResetPassword(ctx context.Context, engine, username, host, password string) error {
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" || len(username) > 64 {
		return fmt.Errorf("invalid username")
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	switch engine {
	case "mysql":
		if host == "" {
			host = "localhost"
		}
		if !regexp.MustCompile(`^[a-zA-Z0-9_.%:-]{1,255}$`).MatchString(host) {
			return fmt.Errorf("invalid user host")
		}
		return d.mysqlExec(ctx, fmt.Sprintf("ALTER USER %s@%s IDENTIFIED BY %s", quoteMySQLString(username), quoteMySQLString(host), quoteMySQLString(password)))
	case "postgres":
		return d.pgExec(ctx, fmt.Sprintf("ALTER ROLE %s WITH PASSWORD %s", quotePGIdent(username), quotePGString(password)))
	default:
		return fmt.Errorf("unsupported database engine %q", engine)
	}
}

// DropUser removes a database user.
func (d *Database) DropUser(ctx context.Context, engine, username, host string) error {
	username = strings.ToLower(strings.TrimSpace(username))
	if !IsValidIdentifier(username) {
		return fmt.Errorf("invalid username")
	}
	switch engine {
	case "mysql":
		if host == "" {
			host = "localhost"
		}
		if !regexp.MustCompile(`^[a-zA-Z0-9_.%:-]{1,255}$`).MatchString(host) {
			return fmt.Errorf("invalid user host")
		}
		return d.mysqlExec(ctx, fmt.Sprintf("DROP USER %s@%s", quoteMySQLString(username), quoteMySQLString(host)))
	case "postgres":
		return d.pgExec(ctx, fmt.Sprintf("DROP ROLE %s", quotePGIdent(username)))
	default:
		return fmt.Errorf("unsupported database engine %q", engine)
	}
}

// Query runs one SQL statement in the selected database for the SQL console.
func (d *Database) Query(ctx context.Context, engine, database, sql string) (QueryResult, error) {
	sql = strings.TrimSpace(sql)
	if sql == "" {
		return QueryResult{}, fmt.Errorf("enter a SQL statement")
	}
	if len(sql) > 100_000 {
		return QueryResult{}, fmt.Errorf("SQL statement is too large")
	}
	if strings.ContainsRune(sql, 0) {
		return QueryResult{}, fmt.Errorf("SQL contains invalid bytes")
	}
	if !IsValidIdentifier(database) {
		return QueryResult{}, fmt.Errorf("invalid database name")
	}
	start := time.Now()
	res := QueryResult{Columns: []string{}, Rows: [][]string{}}
	switch engine {
	case "mysql":
		out, stderr, err := d.mysqlRun(ctx, 20*time.Second, "--batch", "--raw", "--database="+database, "-e", sql)
		res.DurationMS = time.Since(start).Milliseconds()
		if err != nil {
			return res, fmt.Errorf("%s", system.CommandError("mysql", stderr, err))
		}
		rows := parseTSV(string(out), true)
		if len(rows) == 0 {
			res.Message = "Statement executed successfully."
			return res, nil
		}
		res.Columns = rows[0]
		if len(rows) > 1 {
			res.Rows = rows[1:]
		}
		if len(res.Rows) > 1000 {
			res.Rows = res.Rows[:1000]
			res.Truncated = true
		}
		res.Message = fmt.Sprintf("%d row(s) returned.", len(res.Rows))
		return res, nil
	case "postgres":
		out, stderr, err := d.psqlRun(ctx, 20*time.Second, []string{"--csv", "-d", database}, sql)
		res.DurationMS = time.Since(start).Milliseconds()
		if err != nil {
			return res, fmt.Errorf("%s", system.CommandError("psql", stderr, err))
		}
		text := strings.TrimSpace(string(out))
		if text == "" {
			res.Message = "Statement executed successfully."
			return res, nil
		}
		r := csv.NewReader(strings.NewReader(text))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		records, err := r.ReadAll()
		if err != nil {
			// Non-tabular statements may print a command tag; return it as a message.
			res.Message = text
			return res, nil
		}
		if len(records) == 0 {
			res.Message = "Statement executed successfully."
			return res, nil
		}
		res.Columns = records[0]
		if len(records) > 1 {
			res.Rows = records[1:]
		}
		if len(res.Rows) > 1000 {
			res.Rows = res.Rows[:1000]
			res.Truncated = true
		}
		res.Message = fmt.Sprintf("%d row(s) returned.", len(res.Rows))
		return res, nil
	default:
		return res, fmt.Errorf("unsupported database engine %q", engine)
	}
}

// RestoreDatabase imports a SQL dump into an existing database. MySQL/MariaDB
// dumps include DROP TABLE IF EXISTS; PostgreSQL restores reset the public
// schema first so a plain pg_dump can be replayed.
func (d *Database) RestoreDatabase(ctx context.Context, engine, database, path string) error {
	if !IsValidIdentifier(database) {
		return fmt.Errorf("invalid database name")
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("backup file is not a regular file")
	}
	if info.Size() > 2<<30 {
		return fmt.Errorf("backup file is too large to restore from the panel")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	cctx, cancel := system.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	switch engine {
	case "mysql":
		bin := d.mysqlBinary()
		if bin == "" {
			return fmt.Errorf("mysql client not found")
		}
		args, env := d.mysqlArgs("--database=" + database)
		out, stderr, err := d.Runner.Run(cctx, string(data), env, bin, args...)
		if err != nil {
			_ = out
			return fmt.Errorf("%s", system.CommandError(bin, stderr, err))
		}
	case "postgres":
		if _, err := d.Runner.LookPath(d.PSQLBin); err != nil {
			return fmt.Errorf("psql client not found")
		}
		args := d.psqlArgs("-d", database)
		env := []string{}
		if d.PGPass != "" {
			env = append(env, "PGPASSWORD="+d.PGPass)
		}
		script := "DROP SCHEMA IF EXISTS public CASCADE;\nCREATE SCHEMA public;\n" + string(data)
		osUser := strings.TrimSpace(d.PGOSUser)
		if osUser != "" && osUser != "none" {
			if _, err := d.Runner.LookPath("runuser"); err == nil {
				ruArgs := append([]string{"-u", osUser, "--", d.PSQLBin}, args...)
				_, stderr, err := d.Runner.Run(cctx, script, env, "runuser", ruArgs...)
				if err != nil {
					return fmt.Errorf("%s", system.CommandError("psql", stderr, err))
				}
				return nil
			}
		}
		_, stderr, err := d.Runner.Run(cctx, script, env, d.PSQLBin, args...)
		if err != nil {
			return fmt.Errorf("%s", system.CommandError(d.PSQLBin, stderr, err))
		}
	default:
		return fmt.Errorf("unsupported database engine %q", engine)
	}
	return nil
}

// DumpDatabase writes a consistent SQL dump to path and returns its size.
func (d *Database) DumpDatabase(ctx context.Context, engine, database, path string) (int64, error) {
	if !IsValidIdentifier(database) {
		return 0, fmt.Errorf("invalid database name")
	}
	var out []byte
	var stderr []byte
	var err error
	switch engine {
	case "mysql":
		bin := d.mysqlDumpBinary()
		if bin == "" {
			return 0, fmt.Errorf("mysqldump was not found. Install mariadb-client or mysql-client")
		}
		args, env := d.mysqlArgs("--single-transaction", "--quick", "--routines", "--triggers", "--events", database)
		cctx, cancel := system.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		out, stderr, err = d.Runner.Run(cctx, "", env, bin, args...)
		if err != nil {
			return 0, fmt.Errorf("%s", system.CommandError(bin, stderr, err))
		}
	case "postgres":
		if _, err := d.Runner.LookPath(d.PGDumpBin); err != nil {
			return 0, fmt.Errorf("pg_dump was not found. Install postgresql-client")
		}
		args := []string{"--no-owner", "--no-privileges", database}
		cctx, cancel := system.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		osUser := strings.TrimSpace(d.PGOSUser)
		if osUser != "" && osUser != "none" {
			if _, err := d.Runner.LookPath("runuser"); err == nil {
				out, stderr, err = d.Runner.Run(cctx, "", nil, "runuser", append([]string{"-u", osUser, "--", d.PGDumpBin}, args...)...)
			} else {
				out, stderr, err = d.Runner.Run(cctx, "", nil, d.PGDumpBin, args...)
			}
		} else {
			env := []string{}
			if d.PGPass != "" {
				env = []string{"PGPASSWORD=" + d.PGPass}
			}
			out, stderr, err = d.Runner.Run(cctx, "", env, d.PGDumpBin, args...)
		}
		if err != nil {
			return 0, fmt.Errorf("%s", system.CommandError(d.PGDumpBin, stderr, err))
		}
	default:
		return 0, fmt.Errorf("unsupported database engine %q", engine)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		return 0, err
	}
	return int64(len(out)), nil
}

// BackupFilename returns a safe timestamped dump filename.
func BackupFilename(prefix string) string {
	return fmt.Sprintf("%s-%s.sql", prefix, time.Now().UTC().Format("20060102-150405"))
}
