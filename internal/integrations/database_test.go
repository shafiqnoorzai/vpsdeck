package integrations

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestDatabaseOverviewMySQLAndPostgres(t *testing.T) {
	r := &fakeRunner{}
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		j := joined(args)
		if name == "mysql" {
			switch {
			case strings.Contains(j, "SELECT VERSION()"):
				return []byte("10.11.6-MariaDB\n"), nil, nil
			case strings.Contains(j, "information_schema.SCHEMATA"):
				return []byte("app_db\t2048\nshop\t4096\n"), nil, nil
			case strings.Contains(j, "FROM mysql.user"):
				return []byte("app_user\tlocalhost\nro_user\t%\n"), nil, nil
			}
		}
		if name == "psql" {
			switch {
			case strings.Contains(j, "SHOW server_version"):
				return []byte("16.4\n"), nil, nil
			case strings.Contains(j, "FROM pg_database"):
				return []byte("analytics\t1024\tanalytics_ro\napp_db\t4096\tapp_user\n"), nil, nil
			case strings.Contains(j, "FROM pg_roles"):
				return []byte("analytics_ro\napp_user\n"), nil, nil
			}
		}
		return nil, nil, nil
	}
	d := &Database{Runner: r, MySQLUser: "root", MySQLBin: "mysql", PSQLBin: "psql", PGDumpBin: "pg_dump", PGOSUser: "none"}
	ov := d.Overview(context.Background())
	if len(ov) != 2 {
		t.Fatalf("expected 2 engines, got %d", len(ov))
	}
	my, pg := ov[0], ov[1]
	if !my.Available || my.Version != "10.11.6-MariaDB" || len(my.Databases) != 2 || my.Databases[0].Name != "app_db" || my.Databases[0].SizeBytes != 2048 || len(my.Users) != 2 || my.Users[1].Host != "%" {
		t.Errorf("mysql overview wrong: %+v", my)
	}
	if !pg.Available || pg.Version != "16.4" || len(pg.Databases) != 2 || pg.Databases[0].Owner != "analytics_ro" || len(pg.Users) != 2 {
		t.Errorf("postgres overview wrong: %+v", pg)
	}
}

func TestDatabaseOverviewUnavailable(t *testing.T) {
	r := &fakeRunner{lookFn: func(string) (string, error) { return "", errors.New("not found") }}
	d := &Database{Runner: r, MySQLBin: "", PSQLBin: "psql", PGDumpBin: "pg_dump", PGOSUser: "none"}
	ov := d.Overview(context.Background())
	for _, e := range ov {
		if e.Available || e.Error == "" || len(e.Databases) != 0 || len(e.Users) != 0 {
			t.Errorf("unavailable engine should carry an install hint: %+v", e)
		}
	}
	if !strings.Contains(ov[0].Error, "mariadb") || !strings.Contains(ov[1].Error, "postgresql") {
		t.Errorf("install hints missing: %q / %q", ov[0].Error, ov[1].Error)
	}
}

func TestQueryParsesTSVAndCSV(t *testing.T) {
	r := &fakeRunner{}
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		j := joined(args)
		if name == "mysql" && strings.Contains(j, "--database=app_db") {
			if strings.Contains(j, "INSERT") {
				return nil, nil, nil
			}
			return []byte("id\tname\tnote\n1\tAlpha\tfirst\n2\tBeta\tsecond\n"), nil, nil
		}
		if name == "psql" && strings.Contains(j, "--csv") {
			return []byte("id,title,note\n1,Alpha,\"hello, world\"\n2,Beta,\"line \"\"quoted\"\"\"\n"), nil, nil
		}
		return nil, nil, nil
	}
	d := &Database{Runner: r, MySQLBin: "mysql", PSQLBin: "psql", PGDumpBin: "pg_dump", PGOSUser: "none"}
	res, err := d.Query(context.Background(), "mysql", "app_db", "SELECT id, name, note FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Columns) != 3 || len(res.Rows) != 2 || res.Rows[1][1] != "Beta" {
		t.Errorf("mysql query result wrong: %+v", res)
	}
	res, err = d.Query(context.Background(), "postgres", "app_db", "SELECT id, title, note FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 || res.Rows[0][2] != "hello, world" || res.Rows[1][2] != `line "quoted"` {
		t.Errorf("postgres CSV parsing wrong: %+v", res)
	}
	res, err = d.Query(context.Background(), "mysql", "app_db", "INSERT INTO t VALUES (1)")
	if err != nil || res.Message == "" || len(res.Columns) != 0 {
		t.Errorf("non-select should report success message: %+v, %v", res, err)
	}
	for _, bad := range []struct{ engine, db, sql string }{
		{"mysql", "bad-name", "SELECT 1"},
		{"sqlite", "app_db", "SELECT 1"},
		{"mysql", "app_db", "   "},
	} {
		if _, err := d.Query(context.Background(), bad.engine, bad.db, bad.sql); err == nil {
			t.Errorf("bad query input accepted: %+v", bad)
		}
	}
}

func TestCreateDatabaseSQLAndInjectionSafety(t *testing.T) {
	r := &fakeRunner{}
	d := &Database{Runner: r, MySQLBin: "mysql", PSQLBin: "psql", PGDumpBin: "pg_dump", PGOSUser: "none"}
	if err := d.CreateDatabase(context.Background(), "mysql", "app_db", "app_user", "p'ass\\word!", false); err != nil {
		t.Fatalf("mysql create: %v", err)
	}
	c := r.findCall("mysql", "CREATE DATABASE")
	if c == nil {
		t.Fatal("mysql create SQL not executed")
	}
	// The SQL is passed as one argv element after -e.
	var sql string
	for i, a := range c.args {
		if a == "-e" && i+1 < len(c.args) {
			sql = c.args[i+1]
		}
	}
	for _, want := range []string{
		"CREATE DATABASE `app_db` CHARACTER SET utf8mb4",
		"CREATE USER 'app_user'@'localhost' IDENTIFIED BY 'p''ass\\\\word!'",
		"GRANT ALL PRIVILEGES ON `app_db`.* TO 'app_user'@'localhost'",
		"FLUSH PRIVILEGES",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("mysql create SQL missing %q:\n%s", want, sql)
		}
	}
	// Remote access uses host %.
	r2 := &fakeRunner{}
	d2 := &Database{Runner: r2, MySQLBin: "mysql", PSQLBin: "psql", PGOSUser: "none"}
	if err := d2.CreateDatabase(context.Background(), "mysql", "app_db", "app_user", "longenough", true); err != nil {
		t.Fatal(err)
	}
	if c := r2.findCall("mysql", "CREATE USER 'app_user'@'%'"); c == nil {
		t.Error("remote MySQL user should be created with host %")
	}
	// Identifier validation rejects injection attempts before any command runs.
	for _, bad := range []struct{ db, user string }{
		{"app; DROP DATABASE mysql", "app_user"},
		{"app_db", "user'--"},
		{"app-db", "app_user"},
		{"1app_db", "app_user"},
		{"a", "app_user"},
	} {
		before := len(r.Calls())
		if err := d.CreateDatabase(context.Background(), "mysql", bad.db, bad.user, "longenough", false); err == nil {
			t.Errorf("bad identifiers accepted: %+v", bad)
		}
		if len(r.Calls()) != before {
			t.Errorf("invalid identifiers must not invoke mysql")
		}
	}
	if err := d.CreateDatabase(context.Background(), "mysql", "app_db", "app_user", "short", false); err == nil {
		t.Error("short password accepted")
	}
}

func TestPostgresCreateRollsBackRoleOnFailure(t *testing.T) {
	r := &fakeRunner{}
	calls := 0
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		if name != "psql" {
			return nil, nil, nil
		}
		calls++
		j := joined(args)
		if strings.Contains(j, "CREATE DATABASE") {
			return nil, []byte("ERROR: database already exists"), errors.New("exit status 3")
		}
		return nil, nil, nil
	}
	d := &Database{Runner: r, MySQLBin: "mysql", PSQLBin: "psql", PGDumpBin: "pg_dump", PGOSUser: "none"}
	err := d.CreateDatabase(context.Background(), "postgres", "app_db", "app_user", "p'ass!longpassword", false)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected createdb error, got %v", err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 psql calls (create role, create db, drop role cleanup), got %d", calls)
	}
	if r.findCall("CREATE ROLE \"app_user\" LOGIN PASSWORD 'p''ass!longpassword'") == nil {
		t.Error("CREATE ROLE SQL not issued correctly")
	}
	if r.findCall("CREATE DATABASE \"app_db\" OWNER \"app_user\"") == nil {
		t.Error("CREATE DATABASE SQL not issued correctly")
	}
	if r.findCall("DROP ROLE \"app_user\"") == nil {
		t.Error("failed database creation did not clean up the role")
	}
}

func TestPasswordResetDropAndDump(t *testing.T) {
	r := &fakeRunner{}
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		if name == "mysqldump" || name == "pg_dump" {
			return []byte("-- dump\nCREATE TABLE t (id int);\n"), nil, nil
		}
		return nil, nil, nil
	}
	d := &Database{Runner: r, MySQLBin: "mysql", PSQLBin: "psql", PGDumpBin: "pg_dump", PGOSUser: "none"}
	if err := d.ResetPassword(context.Background(), "mysql", "app_user", "localhost", "newpassword1"); err != nil {
		t.Fatal(err)
	}
	if r.findCall("ALTER USER 'app_user'@'localhost' IDENTIFIED BY 'newpassword1'") == nil {
		t.Error("mysql password reset SQL missing")
	}
	if err := d.ResetPassword(context.Background(), "mysql", "app_user", "bad host", "newpassword1"); err == nil {
		t.Error("bad MySQL host accepted")
	}
	if err := d.ResetPassword(context.Background(), "postgres", "app_user", "", "newpassword1"); err != nil {
		t.Fatal(err)
	}
	if r.findCall(`ALTER ROLE "app_user" WITH PASSWORD 'newpassword1'`) == nil {
		t.Error("postgres password reset SQL missing")
	}
	if err := d.DropUser(context.Background(), "postgres", "app_user", ""); err != nil {
		t.Fatal(err)
	}
	if r.findCall(`DROP ROLE "app_user"`) == nil {
		t.Error("postgres drop role missing")
	}
	if err := d.DropDatabase(context.Background(), "postgres", "app_db", "app_user", true); err != nil {
		t.Fatal(err)
	}
	if r.findCall(`DROP DATABASE "app_db" WITH (FORCE)`) == nil {
		t.Error("postgres drop database missing")
	}
	path := t.TempDir() + "/dump.sql"
	size, err := d.DumpDatabase(context.Background(), "mysql", "app_db", path)
	if err != nil || size == 0 {
		t.Fatalf("dump: size=%d err=%v", size, err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("dump mode = %o, want 600", info.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "CREATE TABLE t") {
		t.Errorf("dump content wrong: %s", data)
	}
	if _, err := d.DumpDatabase(context.Background(), "mysql", "bad-name", path); err == nil {
		t.Error("invalid database name accepted for dump")
	}
}
