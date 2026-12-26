package panel

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
)

func TestOffsiteBackupUploadAPI(t *testing.T) {
	_, c, cfg := newFileTestServer(t)
	var paths []string
	var bodies [][]byte
	dav := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "MKCOL" {
			w.WriteHeader(http.StatusCreated)
			return
		}
		if r.Method == http.MethodPut {
			data, _ := io.ReadAll(r.Body)
			paths = append(paths, r.URL.Path)
			bodies = append(bodies, data)
			w.WriteHeader(http.StatusCreated)
			return
		}
		http.Error(w, "bad", 400)
	}))
	defer dav.Close()
	// Default state.
	st := c.expect("GET", "/api/backups/offsite", nil, 200)
	if st["configured"] != false || st["type"] != "" {
		t.Errorf("default offsite state wrong: %v", st)
	}
	c.expect("POST", "/api/backups/offsite/run", map[string]any{}, 400)
	c.expect("POST", "/api/backups/offsite/test", map[string]any{}, 400)
	// Invalid config rejected.
	c.expect("PUT", "/api/backups/offsite", map[string]any{"type": "webdav", "url": "ftp://bad"}, 400)
	// Save WebDAV config; secrets are accepted but never returned.
	saved := c.expect("PUT", "/api/backups/offsite", map[string]any{
		"type": "webdav", "url": dav.URL + "/dav", "user": "alice", "password": "s3cr3t", "prefix": "vpsdeck", "encrypt": true, "passphrase": "vault-key",
	}, 200)
	if saved["configured"] != true || saved["type"] != "webdav" || saved["has_password"] != true || saved["has_passphrase"] != true || saved["encrypt"] != true {
		t.Errorf("saved offsite view wrong: %v", saved)
	}
	if _, leaked := saved["password"]; leaked {
		t.Error("offsite API leaked password")
	}
	if _, leaked := saved["passphrase"]; leaked {
		t.Error("offsite API leaked passphrase")
	}
	// Test upload.
	testRes := c.expect("POST", "/api/backups/offsite/test", map[string]any{}, 200)
	if testRes["ok"] != true || !strings.Contains(testRes["key"].(string), "vpsdeck-test-") {
		t.Errorf("test upload response wrong: %v", testRes)
	}
	// Create a manual panel backup, then upload pending backups off-site.
	created := c.expect("POST", "/api/backups", map[string]any{"kind": "panel"}, 201)
	_ = created
	run := c.expect("POST", "/api/backups/offsite/run", map[string]any{}, 200)
	if run["uploaded"].(float64) != 1 || run["failed"].(float64) != 0 {
		t.Fatalf("offsite run result wrong: %v", run)
	}
	var encBody []byte
	encFound := false
	for i, p := range paths {
		if strings.HasSuffix(p, ".tar.gz.enc") {
			encFound = true
			encBody = bodies[i]
		}
	}
	if !encFound {
		t.Fatalf("encrypted backup upload not found in %v", paths)
	}
	plain, err := integrations.DecryptBackup(encBody, "vault-key")
	if err != nil || len(plain) == 0 {
		t.Errorf("uploaded encrypted backup cannot be decrypted: %v", err)
	}
	// Backup is marked as uploaded; a second run has nothing pending.
	list := c.expect("GET", "/api/backups", nil, 200)
	items := arr(list["items"])
	if len(items) != 1 || m(items[0])["offsite_at"].(float64) == 0 {
		t.Errorf("backup not marked off-site: %v", items)
	}
	run2 := c.expect("POST", "/api/backups/offsite/run", map[string]any{}, 200)
	if run2["uploaded"].(float64) != 0 || run2["failed"].(float64) != 0 {
		t.Errorf("second offsite run should have nothing pending: %v", run2)
	}
	// Audit recorded.
	act := c.expect("GET", "/api/activity?q=backup.offsite", nil, 200)
	if len(arr(act["items"])) < 2 {
		t.Errorf("expected offsite audit entries, got %v", act["items"])
	}
	// Disabling keeps secrets but stops uploads.
	disabled := c.expect("PUT", "/api/backups/offsite", map[string]any{"type": "none"}, 200)
	if disabled["configured"] != false || disabled["type"] != "" {
		t.Errorf("disable offsite wrong: %v", disabled)
	}
	// Verify the backup directory still contains the local archive (not encrypted in place).
	entries, _ := os.ReadDir(filepath.Join(cfg.DataDir, "backups"))
	found := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "panel-") && strings.HasSuffix(e.Name(), ".tar.gz") {
			found = true
			if b, _ := os.ReadFile(filepath.Join(cfg.DataDir, "backups", e.Name())); bytes.HasPrefix(b, []byte("VPSDECK-ENC1")) {
				t.Error("local backup was encrypted in place")
			}
		}
	}
	if !found {
		t.Error("local panel backup archive missing")
	}
}
