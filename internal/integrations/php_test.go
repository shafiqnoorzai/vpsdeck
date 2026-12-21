package integrations

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestPHPVersionDetection(t *testing.T) {
	dir := t.TempDir()
	if installed := InstalledPHPVersions(dir); len(installed) != 0 {
		t.Fatalf("empty dir should report no PHP versions, got %v", installed)
	}
	if got := PreferredPHPVersion(dir); got != DefaultPHPVersion {
		t.Errorf("PreferredPHPVersion with none installed = %q, want %q", got, DefaultPHPVersion)
	}
	if PHPVersionInstalled(dir, "8.4") || PHPVersionInstalled(dir, "bad version") {
		t.Error("unexpected installed result for empty/invalid version")
	}

	// A regular file with the socket name must not count as a running FPM pool.
	if err := os.WriteFile(filepath.Join(dir, "php8.2-fpm.sock"), []byte("not a socket"), 0o644); err != nil {
		t.Fatal(err)
	}
	if PHPVersionInstalled(dir, "8.2") {
		t.Error("regular file must not be treated as a PHP-FPM socket")
	}
	_ = os.Remove(filepath.Join(dir, "php8.2-fpm.sock"))

	l84, err := net.Listen("unix", filepath.Join(dir, "php8.4-fpm.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l84.Close()
	l83, err := net.Listen("unix", filepath.Join(dir, "php8.3-fpm.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l83.Close()

	if !PHPVersionInstalled(dir, "8.4") || PHPVersionInstalled(dir, "8.2") {
		t.Error("socket detection returned unexpected result")
	}
	installed := InstalledPHPVersions(dir)
	if len(installed) != 2 || installed[0] != "8.3" || installed[1] != "8.4" {
		t.Errorf("InstalledPHPVersions = %v, want [8.3 8.4]", installed)
	}
	if got := PreferredPHPVersion(dir); got != "8.4" {
		t.Errorf("PreferredPHPVersion = %q, want 8.4", got)
	}
	if got := PHPSocketPath(dir, "8.4"); got != filepath.Join(dir, "php8.4-fpm.sock") {
		t.Errorf("PHPSocketPath = %q", got)
	}
}
