package panel

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

// appTestRunner succeeds for Docker Compose validation/deploy calls used by
// the app store, while every other command fails like the closed test runner.
type appTestRunner struct{}

func (r *appTestRunner) Run(ctx context.Context, stdin string, env []string, name string, args ...string) ([]byte, []byte, error) {
	if name == "docker" && len(args) >= 1 && args[0] == "compose" {
		return nil, nil, nil
	}
	return nil, []byte("not available in test"), errors.New("exit status 1")
}

func (r *appTestRunner) LookPath(file string) (string, error) {
	return "", errors.New("not found")
}

func newAppTestServer(t *testing.T) (*Server, *testClient, config.Config) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("VPSDECK_DATA_DIR", filepath.Join(tmp, "data"))
	t.Setenv("VPSDECK_WEB_ROOT", filepath.Join(tmp, "www"))
	t.Setenv("VPSDECK_PHP_SOCKET_DIR", filepath.Join(tmp, "php-sock"))
	t.Setenv("VPSDECK_DRY_RUN", "1")
	cfg := config.Load()
	if err := os.MkdirAll(cfg.WebRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.PHPSocketDir, 0o755); err != nil {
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
		"name": "App Tester", "username": "apptest", "email": "apps@example.com", "password": "VPSDeck-App-Test-2026!",
	}, 201)
	c.csrf, _ = setup["csrf"].(string)
	return srv, c, cfg
}

func openPHPSocket(t *testing.T, dir, version string) net.Listener {
	t.Helper()
	l, err := net.Listen("unix", filepath.Join(dir, "php"+version+"-fpm.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func TestAppsCatalogAndValidation(t *testing.T) {
	_, c, cfg := newAppTestServer(t)

	out := c.expect("GET", "/api/apps", nil, 200)
	apps := arr(out["apps"])
	if len(apps) < 7 {
		t.Fatalf("expected catalogue apps, got %d", len(apps))
	}
	if installs := arr(out["installs"]); len(installs) != 0 {
		t.Errorf("expected no installs initially: %v", installs)
	}
	php := m(out["php"])
	if len(arr(php["supported"])) != 4 || len(arr(php["installed"])) != 0 {
		t.Errorf("php info wrong: %v", php)
	}

	base := map[string]any{"app_id": "wordpress", "domain": "wp.example.com"}
	// Unknown app / invalid domain.
	bad := map[string]any{"app_id": "nope", "domain": "wp.example.com"}
	c.expect("POST", "/api/apps/install", bad, 400)
	for _, d := range []string{"", "not a domain", "localhost", "../etc", "example"} {
		body := map[string]any{"app_id": "wordpress", "domain": d}
		c.expect("POST", "/api/apps/install", body, 400)
	}
	// No PHP-FPM installed.
	msg := c.expect("POST", "/api/apps/install", base, 400)
	if e, _ := msg["error"].(string); !strings.Contains(e, "PHP-FPM is not installed") {
		t.Errorf("missing FPM error not helpful: %q", e)
	}
	// Only PHP 8.2 installed: WordPress is accepted up to the download step, Flarum needs 8.3+.
	openPHPSocket(t, cfg.PHPSocketDir, "8.2")
	out = c.expect("POST", "/api/apps/install", map[string]any{"app_id": "flarum", "domain": "forum.example.com"}, 400)
	if e, _ := out["error"].(string); !strings.Contains(e, "requires PHP 8.3") {
		t.Errorf("Flarum min PHP error wrong: %q", e)
	}
	openPHPSocket(t, cfg.PHPSocketDir, "8.4")
	// Explicit uninstalled/wrong version.
	out = c.expect("POST", "/api/apps/install", map[string]any{"app_id": "wordpress", "domain": "wp.example.com", "php_version": "8.3"}, 400)
	if e, _ := out["error"].(string); !strings.Contains(e, "PHP 8.3-FPM is not running") {
		t.Errorf("uninstalled PHP error wrong: %q", e)
	}
	// Field validation occurs before network work.
	c.expect("POST", "/api/apps/install", map[string]any{"app_id": "wordpress", "domain": "wp.example.com", "php_version": "8.4", "admin_user": "A"}, 400)
	c.expect("POST", "/api/apps/install", map[string]any{"app_id": "wordpress", "domain": "wp.example.com", "php_version": "8.4", "admin_user": "Bad User"}, 400)
	c.expect("POST", "/api/apps/install", map[string]any{"app_id": "wordpress", "domain": "wp.example.com", "php_version": "8.4", "admin_email": "not-an-email"}, 400)
	c.expect("POST", "/api/apps/install", map[string]any{"app_id": "wordpress", "domain": "wp.example.com", "php_version": "8.4", "admin_password": "short"}, 400)
	// Existing website domain / alias conflict.
	c.expect("POST", "/api/sites", map[string]any{"domain": "taken.example.com", "type": "static"}, 201)
	c.expect("POST", "/api/apps/install", map[string]any{"app_id": "wordpress", "domain": "taken.example.com", "php_version": "8.4"}, 409)
	c.expect("POST", "/api/apps/install", map[string]any{"app_id": "uptime-kuma", "domain": "taken.example.com"}, 409)
}

func TestAppInstallComposeDeploy(t *testing.T) {
	_, c, cfg := newAppTestServer(t)

	resp := c.expect("POST", "/api/apps/install", map[string]any{
		"app_id": "uptime-kuma", "domain": "status.example.com", "title": "Status Page",
	}, 201)
	inst := m(resp["install"])
	slug, _ := inst["stack_slug"].(string)
	if inst["app_id"] != "uptime-kuma" || !strings.HasPrefix(slug, "uptime-kuma-") || inst["status"] != "installed" {
		t.Fatalf("unexpected install response: %v", resp)
	}
	if resp["url"] != "https://status.example.com" || resp["admin_url"] != "https://status.example.com/" {
		t.Errorf("urls wrong: %v %v", resp["url"], resp["admin_url"])
	}
	creds := arr(resp["credentials"])
	if len(creds) != 1 || m(creds[0])["label"] != "Open dashboard" || m(creds[0])["value"] != "https://status.example.com/" {
		t.Errorf("uptime kuma credentials wrong: %v", creds)
	}
	composePath := filepath.Join(cfg.DataDir, "stacks", slug, "docker-compose.yml")
	yaml, err := os.ReadFile(composePath)
	if err != nil {
		t.Fatalf("compose file missing: %v", err)
	}
	for _, want := range []string{"image: \"louislam/uptime-kuma:1\"", "127.0.0.1:", ":3001\"", "data:/app/data"} {
		if !strings.Contains(string(yaml), want) {
			t.Errorf("compose YAML missing %q:\n%s", want, yaml)
		}
	}
	if strings.Contains(string(yaml), "__HOST_PORT__") {
		t.Error("host port placeholder was not replaced")
	}
	// A proxy site pointing at the stack's local port was created and Caddy's
	// dry-run snippet was generated.
	list := c.expect("GET", "/api/sites", nil, 200)
	sites := arr(list["items"])
	if len(sites) != 1 {
		t.Fatalf("expected one site, got %d", len(sites))
	}
	site := m(sites[0])
	if site["domain"] != "status.example.com" || site["type"] != "proxy" || site["name"] != "Status Page" || !strings.HasPrefix(site["upstream"].(string), "127.0.0.1:") {
		t.Errorf("proxy site wrong: %v", site)
	}
	snippet, err := os.ReadFile(filepath.Join(cfg.DataDir, "generated", "caddy", "sites", "site-1.caddy"))
	if err != nil || !strings.Contains(string(snippet), "reverse_proxy "+site["upstream"].(string)) {
		t.Errorf("Caddy proxy snippet missing/wrong: %v\n%s", err, snippet)
	}
	// Installing on the same domain again is a conflict (site + app record).
	c.expect("POST", "/api/apps/install", map[string]any{"app_id": "n8n", "domain": "status.example.com"}, 409)

	// Vaultwarden creates a secret admin token in .env and never puts it in the compose file.
	resp = c.expect("POST", "/api/apps/install", map[string]any{"app_id": "vaultwarden", "domain": "vault.example.com"}, 201)
	inst = m(resp["install"])
	slug2, _ := inst["stack_slug"].(string)
	creds = arr(resp["credentials"])
	var token string
	for _, cr := range creds {
		if strings.Contains(m(cr)["label"].(string), "Admin token") {
			token, _ = m(cr)["value"].(string)
		}
	}
	if len(token) < 20 {
		t.Fatalf("vaultwarden admin token missing: %v", creds)
	}
	compose2, _ := os.ReadFile(filepath.Join(cfg.DataDir, "stacks", slug2, "docker-compose.yml"))
	env2, err := os.ReadFile(filepath.Join(cfg.DataDir, "stacks", slug2, ".env"))
	if err != nil {
		t.Fatalf("vaultwarden .env missing: %v", err)
	}
	if strings.Contains(string(compose2), token) {
		t.Error("vaultwarden compose file leaked the admin token")
	}
	if !strings.Contains(string(compose2), "ADMIN_TOKEN: \"${VAULTWARDEN_ADMIN_TOKEN}\"") || !strings.Contains(string(env2), "VAULTWARDEN_ADMIN_TOKEN="+token) {
		t.Errorf("vaultwarden secret env wiring wrong:\ncompose=%s\nenv=%s", compose2, env2)
	}
	if info, _ := os.Stat(filepath.Join(cfg.DataDir, "stacks", slug2, ".env")); info.Mode().Perm() != 0o600 {
		t.Errorf(".env mode = %o, want 600", info.Mode().Perm())
	}

	// Both installs are listed by GET /api/apps and recorded in the audit log.
	out := c.expect("GET", "/api/apps", nil, 200)
	if installs := arr(out["installs"]); len(installs) != 2 {
		t.Errorf("expected 2 installs, got %v", installs)
	}
	act := c.expect("GET", "/api/activity?q=app.install", nil, 200)
	if items := arr(act["items"]); len(items) != 2 {
		t.Errorf("expected 2 app install audit entries, got %v", items)
	}
}

func TestAppComposeGiteaAndN8nEnv(t *testing.T) {
	_, c, cfg := newAppTestServer(t)
	for _, tc := range []struct{ app, domain, wantKey, wantVal string }{
		{"gitea", "git.example.com", "GITEA__server__ROOT_URL", "\"https://git.example.com/\""},
		{"n8n", "flow.example.com", "WEBHOOK_URL", "\"https://flow.example.com/\""},
	} {
		resp := c.expect("POST", "/api/apps/install", map[string]any{"app_id": tc.app, "domain": tc.domain}, 201)
		slug := m(resp["install"])["stack_slug"].(string)
		yaml, err := os.ReadFile(filepath.Join(cfg.DataDir, "stacks", slug, "docker-compose.yml"))
		if err != nil {
			t.Fatalf("%s compose missing: %v", tc.app, err)
		}
		if !strings.Contains(string(yaml), tc.wantKey+": "+tc.wantVal) {
			t.Errorf("%s compose missing %s: %s:\n%s", tc.app, tc.wantKey, tc.wantVal, yaml)
		}
	}
}

// Verify the PHP install path cleans up when the archive download fails.
func TestPHPAppInstallDownloadFailureCleansUp(t *testing.T) {
	srv, c, cfg := newAppTestServer(t)
	openPHPSocket(t, cfg.PHPSocketDir, "8.4")
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", 502) }))
	defer bad.Close()
	// Redirect all downloads to the failing test server.
	srv.appHTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		req2 := req.Clone(req.Context())
		req2.URL.Scheme = "http"
		req2.URL.Host = strings.TrimPrefix(bad.URL, "http://")
		return http.DefaultTransport.RoundTrip(req2)
	})}
	c.expect("POST", "/api/apps/install", map[string]any{"app_id": "wordpress", "domain": "wp-fail.example.com", "php_version": "8.4"}, 502)
	out := c.expect("GET", "/api/apps", nil, 200)
	if installs := arr(out["installs"]); len(installs) != 0 {
		t.Errorf("failed install should not be recorded: %v", installs)
	}
	if _, err := os.Stat(filepath.Join(cfg.WebRoot, "wp-fail.example.com")); !os.IsNotExist(err) {
		t.Errorf("failed install left a document root behind")
	}
	// No site or app record was created.
	list := c.expect("GET", "/api/sites", nil, 200)
	if items := arr(list["items"]); len(items) != 0 {
		t.Errorf("failed install left a site: %v", items)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
