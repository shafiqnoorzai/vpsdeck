package integrations

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestoreDatabaseBuildsCommands(t *testing.T) {
	fr := &fakeRunner{}
	db := &Database{Runner: fr, MySQLBin: "mysql", PSQLBin: "psql"}
	path := filepath.Join(t.TempDir(), "dump.sql")
	dump := "CREATE TABLE t (id int);\nINSERT INTO t VALUES (1);\n"
	if err := os.WriteFile(path, []byte(dump), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.RestoreDatabase(context.Background(), "mysql", "appdb", path); err != nil {
		t.Fatalf("mysql restore: %v", err)
	}
	call := fr.findCall("mysql", "--database=appdb")
	if call == nil {
		t.Fatalf("mysql restore command not found: %+v", fr.Calls())
	}
	if call.stdin != dump {
		t.Errorf("mysql stdin = %q, want dump", call.stdin)
	}
	if err := db.RestoreDatabase(context.Background(), "postgres", "appdb", path); err != nil {
		t.Fatalf("postgres restore: %v", err)
	}
	pg := fr.findCall("psql", "-d", "appdb")
	if pg == nil {
		t.Fatalf("psql restore command not found: %+v", fr.Calls())
	}
	if !strings.Contains(pg.stdin, "DROP SCHEMA IF EXISTS public CASCADE") || !strings.Contains(pg.stdin, dump) {
		t.Errorf("psql stdin missing schema reset or dump: %q", pg.stdin)
	}
	if err := db.RestoreDatabase(context.Background(), "mysql", "bad name", path); err == nil {
		t.Error("invalid database name should fail")
	}
	if err := db.RestoreDatabase(context.Background(), "sqlite", "appdb", path); err == nil {
		t.Error("unsupported engine should fail")
	}
	if err := db.RestoreDatabase(context.Background(), "mysql", "appdb", filepath.Join(t.TempDir(), "missing.sql")); err == nil {
		t.Error("missing dump file should fail")
	}
}
