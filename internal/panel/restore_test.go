package panel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

func TestRestoreSiteBackupAPI(t *testing.T) {
	srv, c, cfg := newFileTestServer(t)
	root := filepath.Join(cfg.WebRoot, "restore.example.com")
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index.php", "<?php echo 'original'; ?>\n")
	write("assets/app.css", "body{color:blue}\n")
	site, err := srv.store.CreateSite(store.Site{
		Name: "Restore Site", Domain: "restore.example.com", Type: "static", RootPath: root, TLSMode: "auto", Status: "active",
	})
	if err != nil {
		t.Fatal(err)
	}
	backup, err := srv.createSiteBackup(site, false)
	if err != nil {
		t.Fatal(err)
	}
	// Change the site after the backup: edited file, extra file, missing file.
	write("index.php", "<?php echo 'changed'; ?>\n")
	write("extra.txt", "should disappear after restore\n")
	if err := os.Remove(filepath.Join(root, "assets", "app.css")); err != nil {
		t.Fatal(err)
	}
	// Restore requires explicit confirmation.
	c.expect("POST", "/api/backups/"+itoaTest(int(backup.ID))+"/restore", map[string]any{}, 400)
	c.expect("POST", "/api/backups/99999/restore", map[string]any{"confirm": true}, 404)
	res := c.expect("POST", "/api/backups/"+itoaTest(int(backup.ID))+"/restore", map[string]any{"confirm": true}, 200)
	if res["ok"] != true || res["kind"] != "site" || res["target"] != "restore.example.com" {
		t.Fatalf("unexpected restore response: %v", res)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "index.php")); string(got) != "<?php echo 'original'; ?>\n" {
		t.Errorf("index.php not restored: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "assets", "app.css")); string(got) != "body{color:blue}\n" {
		t.Errorf("deleted file not restored: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "extra.txt")); !os.IsNotExist(err) {
		t.Error("extra file should have been removed by restore")
	}
	safety := m(res["safety_backup"])
	if safety["auto"] != true || safety["kind"] != "site" {
		t.Errorf("safety backup metadata wrong: %v", safety)
	}
	if _, err := os.Stat(filepath.Join(srv.backupsDir(), safety["filename"].(string))); err != nil {
		t.Errorf("safety backup file missing: %v", err)
	}
	// No restore temp/old directories left beside the site root.
	entries, _ := os.ReadDir(cfg.WebRoot)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".vpsdeck-restore-") || strings.Contains(e.Name(), ".vpsdeck-old-") {
			t.Errorf("leftover restore directory: %s", e.Name())
		}
	}
	// Audit entry recorded.
	act := c.expect("GET", "/api/activity?q=backup.restore", nil, 200)
	if len(arr(act["items"])) == 0 {
		t.Error("backup.restore not audited")
	}
}
