package panel

import (
	"net"
	"path/filepath"
	"strings"
	"testing"
)

func TestPHPSiteValidationAndDetection(t *testing.T) {
	_, c, cfg := newFileTestServer(t)

	info := c.expect("GET", "/api/php", nil, 200)
	if len(arr(info["supported"])) != 4 || len(arr(info["installed"])) != 0 || info["default"] != "8.4" {
		t.Fatalf("initial php info wrong: %v", info)
	}
	// Without any PHP-FPM socket, saving a PHP site must fail with actionable text.
	out := c.expect("POST", "/api/sites", map[string]any{"domain": "php-test.example.com", "type": "php", "php_version": "8.4"}, 400)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "PHP-FPM is not installed") || !strings.Contains(msg, "apt install php-fpm") {
		t.Errorf("missing-FPM error not helpful: %q", msg)
	}

	l84, err := net.Listen("unix", filepath.Join(cfg.PHPSocketDir, "php8.4-fpm.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l84.Close()
	info = c.expect("GET", "/api/php", nil, 200)
	installed := arr(info["installed"])
	if len(installed) != 1 || installed[0] != "8.4" || info["default"] != "8.4" {
		t.Fatalf("php info after 8.4 socket: %v", info)
	}

	// A version without a socket is rejected and lists what is installed.
	out = c.expect("POST", "/api/sites", map[string]any{"domain": "php-test.example.com", "type": "php", "php_version": "8.2"}, 400)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "PHP 8.2-FPM is not running") || !strings.Contains(msg, "Installed versions: 8.4") {
		t.Errorf("wrong-version error not helpful: %q", msg)
	}

	// Leaving php_version empty picks the installed version automatically.
	created := c.expect("POST", "/api/sites", map[string]any{"name": "PHP Test", "domain": "php-test.example.com", "type": "php"}, 201)
	if got := m(created["site"])["php_version"]; got != "8.4" {
		t.Errorf("default php_version = %v, want 8.4", got)
	}
	cfgResp := c.expect("GET", "/api/sites/1/config", nil, 200)
	if !strings.Contains(cfgResp["config"].(string), "php_fastcgi unix//run/php/php8.4-fpm.sock") {
		t.Errorf("site config does not use the 8.4 FPM socket:\n%v", cfgResp["config"])
	}
	// Trying to switch to an unavailable version is also rejected.
	c.expect("PUT", "/api/sites/1", map[string]any{"domain": "php-test.example.com", "type": "php", "php_version": "8.1"}, 400)

	l83, err := net.Listen("unix", filepath.Join(cfg.PHPSocketDir, "php8.3-fpm.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l83.Close()
	info = c.expect("GET", "/api/php", nil, 200)
	if installed := arr(info["installed"]); len(installed) != 2 || installed[0] != "8.3" || installed[1] != "8.4" {
		t.Errorf("installed versions = %v, want [8.3 8.4]", installed)
	}
	if info["default"] != "8.4" {
		t.Errorf("default should stay the highest installed version: %v", info["default"])
	}
	upd := c.expect("PUT", "/api/sites/1", map[string]any{"domain": "php-test.example.com", "type": "php", "php_version": "8.3"}, 200)
	if got := m(upd["site"])["php_version"]; got != "8.3" {
		t.Errorf("updated php_version = %v, want 8.3", got)
	}
	cfgResp = c.expect("GET", "/api/sites/1/config", nil, 200)
	if !strings.Contains(cfgResp["config"].(string), "php8.3-fpm.sock") {
		t.Errorf("updated site config does not use the 8.3 socket:\n%v", cfgResp["config"])
	}
}
