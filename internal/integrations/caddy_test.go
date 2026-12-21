package integrations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

func newTestCaddy(t *testing.T, dryRun bool, r *fakeRunner) (*Caddy, string) {
	t.Helper()
	dir := t.TempDir()
	return &Caddy{
		Bin:       "caddy",
		Caddyfile: filepath.Join(dir, "Caddyfile"),
		SitesDir:  filepath.Join(dir, "sites"),
		DataDir:   dir,
		DryRun:    dryRun,
		Runner:    r,
	}, dir
}

func TestCaddySyncDryRunAndStaleCleanup(t *testing.T) {
	r := &fakeRunner{lookFn: func(string) (string, error) { return "", errors.New("caddy not installed") }}
	c, dir := newTestCaddy(t, true, r)
	sites := []store.Site{
		{ID: 1, Domain: "one.example.com", Type: "static", RootPath: "/srv/one", TLSMode: "auto", Status: "active"},
		{ID: 2, Domain: "two.example.com", Type: "proxy", Upstream: "127.0.0.1:3000", TLSMode: "auto", Status: "disabled"},
	}
	res, err := c.Sync(context.Background(), sites)
	if err != nil {
		t.Fatalf("Sync dry-run: %v", err)
	}
	if !res.Applied || !res.DryRun || len(res.Files) != 1 || res.Files[0] != "site-1.caddy" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(c.SitesDir, "site-1.caddy")); err != nil {
		t.Fatalf("active site snippet missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(c.SitesDir, "site-2.caddy")); !os.IsNotExist(err) {
		t.Fatalf("disabled site should not have a snippet")
	}
	root, err := os.ReadFile(c.Caddyfile)
	if err != nil {
		t.Fatalf("generated Caddyfile: %v", err)
	}
	if !strings.Contains(string(root), "admin off") || !strings.Contains(string(root), "site-1.caddy") && !strings.Contains(string(root), "*.caddy") {
		t.Errorf("generated Caddyfile missing expected content:\n%s", root)
	}
	// Simulate an orphaned snippet from a deleted site.
	orphan := filepath.Join(c.SitesDir, "site-99.caddy")
	if err := os.WriteFile(orphan, []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sync(context.Background(), sites); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Errorf("orphan snippet was not removed")
	}
	// Disabling every site removes the import from the generated Caddyfile.
	sites[0].Status = "disabled"
	if _, err := c.Sync(context.Background(), sites); err != nil {
		t.Fatal(err)
	}
	root, _ = os.ReadFile(c.Caddyfile)
	if strings.Contains(string(root), "import") {
		t.Errorf("empty site set should not import snippets:\n%s", root)
	}
	if _, err := os.Stat(filepath.Join(c.SitesDir, "site-1.caddy")); !os.IsNotExist(err) {
		t.Errorf("disabled snippet still exists")
	}
	_ = dir
}

func TestCaddyValidationFailureRollsBack(t *testing.T) {
	r := &fakeRunner{
		runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
			if name == "caddy" && len(args) > 0 && args[0] == "validate" {
				return nil, []byte("Error: adapting config using caddyfile: unrecognized directive"), errors.New("exit status 1")
			}
			return nil, nil, nil
		},
	}
	c, _ := newTestCaddy(t, true, r)
	if err := os.MkdirAll(c.SitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := []byte("# previous good config\n")
	if err := os.WriteFile(filepath.Join(c.SitesDir, "site-1.caddy"), old, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := c.Sync(context.Background(), []store.Site{{ID: 1, Domain: "one.example.com", Type: "static", RootPath: "/srv/one", TLSMode: "auto", Status: "active"}})
	if err == nil || !strings.Contains(err.Error(), "Caddy rejected") {
		t.Fatalf("expected validation error, got %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(c.SitesDir, "site-1.caddy"))
	if string(got) != string(old) {
		t.Errorf("snippet was not rolled back after failed validation:\n%s", got)
	}
}

func TestCaddyLiveSyncRequiresImportAndReloads(t *testing.T) {
	r := &fakeRunner{}
	c, _ := newTestCaddy(t, false, r)
	if err := os.WriteFile(c.Caddyfile, []byte(":80 {\n\trespond \"hi\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := c.Sync(context.Background(), []store.Site{{ID: 1, Domain: "one.example.com", Type: "static", RootPath: "/srv/one", TLSMode: "auto", Status: "active"}})
	if err == nil || !strings.Contains(err.Error(), "does not import") {
		t.Fatalf("expected missing import error, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(c.SitesDir, "site-1.caddy")); !os.IsNotExist(statErr) {
		t.Errorf("snippet must not be written when the Caddyfile misses the import")
	}
	// Add the import line and try again.
	if err := os.WriteFile(c.Caddyfile, []byte("import "+c.SitesDir+"/*.caddy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := c.Sync(context.Background(), []store.Site{{ID: 1, Domain: "one.example.com", Type: "static", RootPath: "/srv/one", TLSMode: "auto", Status: "active"}})
	if err != nil {
		t.Fatalf("live sync: %v", err)
	}
	if !res.Applied || res.DryRun {
		t.Errorf("unexpected live result: %+v", res)
	}
	if r.findCall("caddy", "validate", "--config", c.Caddyfile) == nil {
		t.Errorf("caddy validate was not invoked")
	}
	if r.findCall("systemctl", "reload", "caddy") == nil {
		t.Errorf("caddy reload was not invoked")
	}
}

func TestCaddyReloadFailureRollsBack(t *testing.T) {
	r := &fakeRunner{
		runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
			if name == "systemctl" {
				return nil, []byte("Job for caddy.service failed"), errors.New("exit status 1")
			}
			return nil, nil, nil
		},
	}
	c, _ := newTestCaddy(t, false, r)
	if err := os.WriteFile(c.Caddyfile, []byte("import "+c.SitesDir+"/*.caddy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(c.SitesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := []byte("# old\n")
	if err := os.WriteFile(filepath.Join(c.SitesDir, "site-1.caddy"), old, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := c.Sync(context.Background(), []store.Site{{ID: 1, Domain: "one.example.com", Type: "static", RootPath: "/srv/one", TLSMode: "auto", Status: "active"}})
	if err == nil || !strings.Contains(err.Error(), "reload caddy") {
		t.Fatalf("expected reload error, got %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(c.SitesDir, "site-1.caddy"))
	if string(got) != string(old) {
		t.Errorf("snippet was not restored after reload failure")
	}
}
