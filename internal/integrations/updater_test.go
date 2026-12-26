package integrations

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.3.1", "0.4.0", -1},
		{"v1.0.0", "0.9.9", 1},
		{"0.4.0", "v0.4.0", 0},
		{"0.4.0-dev", "0.4.0", -1},
		{"1.2.3", "1.2.3", 0},
		{"1.10.0", "1.9.9", 1},
		{"0.3.1", "0.3.10", -1},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	// Unknown strings compare without panicking.
	if CompareVersions("dev", "dev") != 0 || CompareVersions("abc", "abd") >= 0 {
		t.Error("fallback string comparison unexpected")
	}
}

func makeUpdateFixtures(t *testing.T, binData []byte, badChecksum bool) (*httptest.Server, []byte) {
	t.Helper()
	archive := makeTarGz(t, []tarEntry{{name: "vpsdeck", mode: 0o755, body: string(binData)}})
	sum := sha256.Sum256(archive)
	hash := hex.EncodeToString(sum[:])
	if badChecksum {
		hash = strings.Repeat("0", 64)
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		rel := map[string]any{
			"tag_name": "v0.5.0", "name": "VPSDeck 0.5.0", "html_url": "https://github.com/shafiqnoorzai/vpsdeck/releases/tag/v0.5.0",
			"body": "Release notes here", "published_at": "2026-12-27T00:00:00Z",
			"assets": []map[string]string{
				{"name": "vpsdeck-linux-amd64.tar.gz", "browser_download_url": srv.URL + "/vpsdeck-linux-amd64.tar.gz"},
				{"name": "checksums.txt", "browser_download_url": srv.URL + "/checksums.txt"},
			},
		}
		_ = json.NewEncoder(w).Encode(rel)
	})
	mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(hash + "  vpsdeck-linux-amd64.tar.gz\n"))
	})
	mux.HandleFunc("/vpsdeck-linux-amd64.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	})
	srv = httptest.NewServer(mux)
	return srv, archive
}

func TestCheckForUpdate(t *testing.T) {
	srv, _ := makeUpdateFixtures(t, append([]byte("\x7fELF"), make([]byte, 2048)...), false)
	defer srv.Close()
	info, err := CheckForUpdate(context.Background(), srv.Client(), srv.URL+"/release", "0.3.1", "amd64")
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if !info.UpdateAvailable || info.Latest != "0.5.0" || info.Current != "0.3.1" {
		t.Errorf("unexpected info: %+v", info)
	}
	if info.AssetName != "vpsdeck-linux-amd64.tar.gz" || info.AssetURL != srv.URL+"/vpsdeck-linux-amd64.tar.gz" || info.ChecksumsURL != srv.URL+"/checksums.txt" {
		t.Errorf("asset URLs wrong: %+v", info)
	}
	if info.ReleaseURL == "" || info.Notes != "Release notes here" {
		t.Errorf("release metadata missing: %+v", info)
	}
	// Up to date: no asset required.
	info, err = CheckForUpdate(context.Background(), srv.Client(), srv.URL+"/release", "0.5.0", "amd64")
	if err != nil || info.UpdateAvailable || info.Latest != "0.5.0" {
		t.Errorf("up-to-date check = %+v, %v", info, err)
	}
	// Update available but no arm64 asset in the release.
	if _, err := CheckForUpdate(context.Background(), srv.Client(), srv.URL+"/release", "0.3.1", "arm64"); err == nil || !strings.Contains(err.Error(), "no vpsdeck-linux-arm64.tar.gz asset") {
		t.Errorf("missing arch asset error = %v", err)
	}
	// HTTP failure and invalid tag.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", 500) }))
	defer bad.Close()
	if _, err := CheckForUpdate(context.Background(), bad.Client(), bad.URL+"/release", "0.3.1", "amd64"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("HTTP error not surfaced: %v", err)
	}
	invalid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"nightly","assets":[]}`))
	}))
	defer invalid.Close()
	if _, err := CheckForUpdate(context.Background(), invalid.Client(), invalid.URL+"/release", "0.3.1", "amd64"); err == nil || !strings.Contains(err.Error(), "unexpected release tag") {
		t.Errorf("invalid tag error = %v", err)
	}
}

func TestApplyUpdateVerifiesAndReplaces(t *testing.T) {
	newBin := append([]byte("\x7fELF"), bytes.Repeat([]byte{0x5a}, 4096)...)
	srv, _ := makeUpdateFixtures(t, newBin, false)
	defer srv.Close()
	info, err := CheckForUpdate(context.Background(), srv.Client(), srv.URL+"/release", "0.3.1", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "vpsdeck")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ApplyUpdate(context.Background(), srv.Client(), info, target); err != nil {
		t.Fatalf("ApplyUpdate: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, newBin) {
		t.Error("target binary was not replaced with the release binary")
	}
	if st, _ := os.Stat(target); st.Mode().Perm() != 0o755 {
		t.Errorf("target mode = %o, want 755", st.Mode().Perm())
	}
	entries, _ := os.ReadDir(targetDir)
	if len(entries) != 1 || entries[0].Name() != "vpsdeck" {
		t.Errorf("leftover temp files in target directory: %v", entries)
	}
}

func TestApplyUpdateRejectsBadInputs(t *testing.T) {
	newBin := append([]byte("\x7fELF"), bytes.Repeat([]byte{0x41}, 2048)...)

	// Checksum mismatch leaves the old binary untouched.
	srv, _ := makeUpdateFixtures(t, newBin, true)
	info, err := CheckForUpdate(context.Background(), srv.Client(), srv.URL+"/release", "0.3.1", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	targetDir := t.TempDir()
	target := filepath.Join(targetDir, "vpsdeck")
	if err := os.WriteFile(target, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ApplyUpdate(context.Background(), srv.Client(), info, target); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("checksum mismatch error = %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "old binary" {
		t.Errorf("target changed after checksum mismatch: %q", got)
	}
	srv.Close()

	// Archive whose vpsdeck is not an ELF binary.
	srv2, _ := makeUpdateFixtures(t, []byte("just some text, not an ELF binary but long enough "+strings.Repeat("x", 2048)), false)
	info2, _ := CheckForUpdate(context.Background(), srv2.Client(), srv2.URL+"/release", "0.3.1", "amd64")
	if err := ApplyUpdate(context.Background(), srv2.Client(), info2, target); err == nil || !strings.Contains(err.Error(), "not a Linux ELF") {
		t.Errorf("non-ELF error = %v", err)
	}
	srv2.Close()

	// Missing download info.
	if err := ApplyUpdate(context.Background(), http.DefaultClient, UpdateInfo{}, target); err == nil {
		t.Error("empty update info should fail")
	}
	// Unsupported asset names.
	if err := ApplyUpdate(context.Background(), http.DefaultClient, UpdateInfo{AssetName: "../evil.tar.gz", AssetURL: "x", ChecksumsURL: "y"}, target); err == nil {
		t.Error("path-like asset name should fail")
	}
}
