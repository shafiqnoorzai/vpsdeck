package integrations

import (
	"os"
	"path/filepath"
)

// SupportedPHPVersions are the PHP-FPM versions VPSDeck can wire into Caddy.
// The installed ones are detected from their running sockets at runtime.
var SupportedPHPVersions = []string{"8.1", "8.2", "8.3", "8.4"}

// DefaultPHPVersion is used when no PHP-FPM socket is installed yet (Debian 13
// ships PHP 8.4). Validation still refuses to save a PHP site until a socket
// for the chosen version exists.
const DefaultPHPVersion = "8.4"

// PHPSocketPath returns the FPM socket path for a version under socketDir.
func PHPSocketPath(socketDir, version string) string {
	return filepath.Join(socketDir, "php"+version+"-fpm.sock")
}

// PHPVersionInstalled reports whether a running PHP-FPM socket exists for the
// exact version. A regular file with the same name does not count.
func PHPVersionInstalled(socketDir, version string) bool {
	if !IsValidPHPVersion(version) {
		return false
	}
	fi, err := os.Stat(PHPSocketPath(socketDir, version))
	return err == nil && fi.Mode()&os.ModeSocket != 0
}

// InstalledPHPVersions lists versions with a live FPM socket, in supported order.
func InstalledPHPVersions(socketDir string) []string {
	out := []string{}
	for _, v := range SupportedPHPVersions {
		if PHPVersionInstalled(socketDir, v) {
			out = append(out, v)
		}
	}
	return out
}

// PreferredPHPVersion returns the highest installed version, or the default
// when PHP-FPM is not installed yet.
func PreferredPHPVersion(socketDir string) string {
	installed := InstalledPHPVersions(socketDir)
	if len(installed) > 0 {
		return installed[len(installed)-1]
	}
	return DefaultPHPVersion
}
