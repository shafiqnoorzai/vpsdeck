package panel

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

func newUpdateTestServer(t *testing.T) (*Server, *testClient) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("VPSDECK_DATA_DIR", filepath.Join(tmp, "data"))
	t.Setenv("VPSDECK_WEB_ROOT", filepath.Join(tmp, "www"))
	t.Setenv("VPSDECK_DRY_RUN", "0")
	cfg := config.Load()
	if err := os.MkdirAll(cfg.WebRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := New(cfg, st, &appTestRunner{}, system.NewCollector())
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	c := newTestClient(t, ts.URL)
	setup := c.expect("POST", "/api/auth/setup", map[string]any{
		"name": "Update Tester", "username": "updtest", "email": "upd@example.com", "password": "VPSDeck-Update-Test-2026!",
	}, 201)
	c.csrf, _ = setup["csrf"].(string)
	return srv, c
}

type releaseOption struct {
	tag     string
	badSum  bool
	nonELF  bool
	noAsset bool
}

func fakeUpdateServer(t *testing.T, opt releaseOption) *httptest.Server {
	t.Helper()
	bin := append([]byte("\x7fELF"), []byte(strings.Repeat("N", 4096))...)
	if opt.nonELF {
		bin = []byte(strings.Repeat("not an elf binary ", 200))
	}
	archive := makeReleaseTarGz(t, bin)
	sum := sha256.Sum256(archive)
	hash := hex.EncodeToString(sum[:])
	if opt.badSum {
		hash = strings.Repeat("a", 64)
	}
	assetName := "vpsdeck-linux-" + runtime.GOARCH + ".tar.gz"
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		assets := []map[string]string{}
		if !opt.noAsset {
			assets = append(assets,
				map[string]string{"name": assetName, "browser_download_url": srv.URL + "/" + assetName},
				map[string]string{"name": "checksums.txt", "browser_download_url": srv.URL + "/checksums.txt"},
			)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": opt.tag, "name": "VPSDeck " + strings.TrimPrefix(opt.tag, "v"), "html_url": "https://example.invalid/release",
			"body": "Test release notes", "published_at": "2026-12-27T00:00:00Z", "assets": assets,
		})
	})
	mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", hash, assetName)
	})
	mux.HandleFunc("/"+assetName, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func makeReleaseTarGz(t *testing.T, binary []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "vpsdeck", Mode: 0o755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUpdateCheckAndApplyFlow(t *testing.T) {
	srv, c := newUpdateTestServer(t)
	rel := fakeUpdateServer(t, releaseOption{tag: "v9.9.9"})
	srv.updateAPIURL = rel.URL + "/release"
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "vpsdeck")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv.updateExe = target
	reexecCh := make(chan string, 1)
	srv.reexec = func(path string) error { reexecCh <- path; return nil }
	srv.updateDelay = 15 * time.Millisecond

	check := c.expect("GET", "/api/update/check", nil, 200)
	if check["update_available"] != true || check["latest"] != "9.9.9" || check["can_update"] != true {
		t.Fatalf("unexpected check response: %v", check)
	}
	if check["current"] != config.Version || check["asset_name"] == "" || check["reason"] != nil && check["reason"] != "" {
		t.Errorf("check metadata wrong: %v", check)
	}
	if check["checked_at"] == nil || check["release_url"] == "" {
		t.Errorf("check missing timestamps/url: %v", check)
	}

	// Apply downloads, verifies and replaces the binary, then schedules re-exec.
	// Use a shorter HTTP client timeout for the test server.
	res := c.expect("POST", "/api/update/apply", map[string]any{}, 200)
	if res["ok"] != true || res["version"] != "9.9.9" || res["restarting"] != true {
		t.Fatalf("unexpected apply response: %v", res)
	}
	select {
	case gotPath := <-reexecCh:
		if gotPath != target {
			t.Errorf("re-exec path = %q, want %q", gotPath, target)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("re-exec callback was never called")
	}
	newBytes, err := os.ReadFile(target)
	if err != nil || len(newBytes) < 4096 || string(newBytes[:4]) != "\x7fELF" {
		t.Errorf("target was not replaced with the release binary (len=%d err=%v)", len(newBytes), err)
	}
	if st, _ := os.Stat(target); st.Mode().Perm() != 0o755 {
		t.Errorf("updated binary mode = %o, want 755", st.Mode().Perm())
	}
	act := c.expect("GET", "/api/activity?q=update.apply", nil, 200)
	if len(arr(act["items"])) == 0 {
		t.Error("update.apply was not recorded in the activity log")
	}
}

func TestUpdateApplyFailures(t *testing.T) {
	srv, c := newUpdateTestServer(t)
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "vpsdeck")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv.updateExe = target
	reexecCalled := false
	srv.reexec = func(string) error { reexecCalled = true; return nil }
	srv.updateDelay = 5 * time.Millisecond

	// Checksum mismatch: apply fails, binary untouched, no re-exec.
	bad := fakeUpdateServer(t, releaseOption{tag: "v9.9.8", badSum: true})
	srv.updateAPIURL = bad.URL + "/release"
	out := c.expect("POST", "/api/update/apply", map[string]any{}, 500)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "checksum mismatch") {
		t.Errorf("checksum failure message wrong: %q", msg)
	}
	if got, _ := os.ReadFile(target); string(got) != "old binary" {
		t.Errorf("target changed after failed update: %q", got)
	}
	if reexecCalled {
		t.Error("re-exec was scheduled after a failed update")
	}

	// Non-ELF release binary is rejected.
	nonelf := fakeUpdateServer(t, releaseOption{tag: "v9.9.7", nonELF: true})
	srv.updateAPIURL = nonelf.URL + "/release"
	out = c.expect("POST", "/api/update/apply", map[string]any{}, 500)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "not a Linux ELF") {
		t.Errorf("non-ELF failure message wrong: %q", msg)
	}

	// Up to date: apply returns 400 and does nothing.
	current := fakeUpdateServer(t, releaseOption{tag: "v0.0.1", noAsset: true})
	srv.updateAPIURL = current.URL + "/release"
	out = c.expect("POST", "/api/update/apply", map[string]any{}, 400)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "already up to date") {
		t.Errorf("up-to-date message wrong: %q", msg)
	}
	check := c.expect("GET", "/api/update/check?force=1", nil, 200)
	if check["update_available"] != false || check["latest"] != "0.0.1" {
		t.Errorf("up-to-date check wrong: %v", check)
	}
	if reexecCalled {
		t.Error("re-exec was scheduled for an already up-to-date panel")
	}
}

func TestUpdateDisabledInDryRun(t *testing.T) {
	_, c, _ := newFileTestServer(t) // this helper sets VPSDECK_DRY_RUN=1
	// Apply is rejected before any network request in dry-run mode.
	out := c.expect("POST", "/api/update/apply", map[string]any{}, 400)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "dry-run") {
		t.Errorf("dry-run apply message wrong: %q", msg)
	}
}
