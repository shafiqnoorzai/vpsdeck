package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

// apiTestRunner is a closed runner: no host command succeeds. That keeps this
// test suite hermetic (dry-run mode skips Caddy/BIND binaries when missing).
type apiTestRunner struct {
	mu    sync.Mutex
	calls []string
}

func (r *apiTestRunner) Run(ctx context.Context, stdin string, env []string, name string, args ...string) ([]byte, []byte, error) {
	r.mu.Lock()
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	r.mu.Unlock()
	return nil, []byte("not available in test"), errors.New("exit status 1")
}

func (r *apiTestRunner) LookPath(file string) (string, error) { return "", errors.New("not found") }

type testClient struct {
	t    *testing.T
	base string
	http *http.Client
	csrf string
}

func newTestClient(t *testing.T, base string) *testClient {
	jar, _ := cookiejar.New(nil)
	return &testClient{t: t, base: base, http: &http.Client{Jar: jar}}
}

func (c *testClient) raw(method, path string, body any, csrf string, headers map[string]string) (int, []byte, http.Header) {
	c.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data, res.Header
}

func (c *testClient) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	status, data, _ := c.raw(method, path, body, c.csrf, nil)
	var out map[string]any
	if len(data) > 0 {
		_ = json.Unmarshal(data, &out)
	}
	return status, out
}

func (c *testClient) expect(method, path string, body any, want int) map[string]any {
	c.t.Helper()
	status, out := c.do(method, path, body)
	if status != want {
		c.t.Fatalf("%s %s = %d, want %d; body=%v", method, path, status, want, out)
	}
	return out
}

func m(v any) map[string]any {
	if mm, ok := v.(map[string]any); ok {
		return mm
	}
	return map[string]any{}
}

func arr(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return nil
}

func TestHostingAuthAndSecurityFlow(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("VPSDECK_DATA_DIR", filepath.Join(tmp, "data"))
	t.Setenv("VPSDECK_WEB_ROOT", filepath.Join(tmp, "www"))
	t.Setenv("VPSDECK_DRY_RUN", "1")
	cfg := config.Load()
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	runner := &apiTestRunner{}
	srv := New(cfg, st, runner, system.NewCollector())
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := newTestClient(t, ts.URL)

	// --- public endpoints and auth gate ---
	status, health, _ := c.raw("GET", "/api/health", nil, "", nil)
	if status != 200 || !strings.Contains(string(health), `"status":"ok"`) {
		t.Fatalf("health = %d %s", status, health)
	}
	if out := c.expect("GET", "/api/auth/status", nil, 200); out["setup_required"] != true || out["authenticated"] != false {
		t.Fatalf("initial auth status wrong: %v", out)
	}
	c.expect("GET", "/api/dashboard", nil, 401)
	c.expect("GET", "/api/sites", nil, 401)

	// --- first-run setup validation ---
	c.expect("POST", "/api/auth/setup", map[string]any{"name": "Shafiq", "username": "shafiq", "email": "shafiq@example.com", "password": "short"}, 400)
	c.expect("POST", "/api/auth/setup", map[string]any{"name": "Shafiq", "username": "x", "email": "shafiq@example.com", "password": "VPSDeck-Admin-2026!"}, 400)
	c.expect("POST", "/api/auth/setup", map[string]any{"name": "Shafiq", "username": "shafiq", "email": "not-an-email", "password": "VPSDeck-Admin-2026!"}, 400)
	setup := c.expect("POST", "/api/auth/setup", map[string]any{"name": "Shafiq Noorzai", "username": "shafiq", "email": "shafiq@example.com", "password": "VPSDeck-Admin-2026!"}, 201)
	c.csrf, _ = setup["csrf"].(string)
	if c.csrf == "" || setup["authenticated"] != true {
		t.Fatalf("setup response missing session: %v", setup)
	}
	// A second setup attempt from a fresh client must be rejected.
	c2 := newTestClient(t, ts.URL)
	c2.expect("POST", "/api/auth/setup", map[string]any{"name": "Mallory", "username": "mallory", "email": "m@example.com", "password": "VPSDeck-Admin-2026!"}, 409)
	if out := c.expect("GET", "/api/auth/status", nil, 200); out["authenticated"] != true || out["setup_required"] != false {
		t.Fatalf("auth status after setup wrong: %v", out)
	}

	// --- CSRF ---
	status, raw, _ := c.raw("POST", "/api/sites", map[string]any{"domain": "example.com", "type": "static"}, "", nil)
	if status != 403 {
		t.Fatalf("missing CSRF must be 403, got %d %s", status, raw)
	}
	status, _, _ = c.raw("POST", "/api/sites", map[string]any{"domain": "example.com", "type": "static"}, "wrong-token", nil)
	if status != 403 {
		t.Fatalf("wrong CSRF must be 403, got %d", status)
	}

	// --- websites ---
	c.expect("POST", "/api/sites", map[string]any{"domain": "example.com", "type": "static", "root_path": "/etc"}, 400)
	created := c.expect("POST", "/api/sites", map[string]any{"name": "Example", "domain": "EXAMPLE.com", "aliases": "www.example.com", "type": "static", "tls_mode": "auto"}, 201)
	site := m(created["site"])
	siteID := int(site["id"].(float64))
	if site["domain"] != "example.com" || site["root_path"] != filepath.Join(cfg.WebRoot, "example.com") {
		t.Fatalf("site not normalized/defaulted: %v", site)
	}
	snippetsDir := filepath.Join(cfg.DataDir, "generated", "caddy", "sites")
	if _, err := os.Stat(filepath.Join(snippetsDir, "site-1.caddy")); err != nil {
		t.Errorf("dry-run Caddy snippet missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfg.WebRoot, "example.com", "index.html")); err != nil {
		t.Errorf("starter page missing: %v", err)
	}
	// Duplicate domain and overlapping alias are rejected.
	c.expect("POST", "/api/sites", map[string]any{"domain": "example.com", "type": "static"}, 409)
	c.expect("POST", "/api/sites", map[string]any{"domain": "other.com", "aliases": "www.example.com", "type": "static"}, 409)

	list := c.expect("GET", "/api/sites", nil, 200)
	if len(arr(list["items"])) != 1 {
		t.Fatalf("sites list = %v", list["items"])
	}
	cfgResp := c.expect("GET", "/api/sites/1/config", nil, 200)
	if !strings.Contains(cfgResp["config"].(string), "example.com, www.example.com {") || !strings.Contains(cfgResp["config"].(string), "file_server") {
		t.Errorf("site config wrong: %v", cfgResp["config"])
	}
	c.expect("PUT", "/api/sites/1", map[string]any{"domain": "example.com", "type": "proxy", "upstream": "bad upstream"}, 400)
	upd := c.expect("PUT", "/api/sites/1", map[string]any{"name": "Example API", "domain": "example.com", "aliases": "www.example.com", "type": "proxy", "upstream": "127.0.0.1:8081"}, 200)
	if m(upd["site"])["type"] != "proxy" {
		t.Fatalf("site update failed: %v", upd)
	}
	snip, _ := os.ReadFile(filepath.Join(snippetsDir, "site-1.caddy"))
	if !strings.Contains(string(snip), "reverse_proxy 127.0.0.1:8081") || strings.Contains(string(snip), "file_server") {
		t.Errorf("snippet not rewritten after update:\n%s", snip)
	}
	// second static site for file backups
	c.expect("POST", "/api/sites", map[string]any{"name": "Static", "domain": "static.example.com", "type": "static"}, 201)
	apply := c.expect("POST", "/api/sites/apply", map[string]any{}, 200)
	if m(apply["apply"])["dry_run"] != true {
		t.Errorf("apply response wrong: %v", apply)
	}
	_ = siteID

	// --- domains & DNS ---
	c.expect("POST", "/api/domains", map[string]any{"name": "bad domain"}, 400)
	dom := c.expect("POST", "/api/domains", map[string]any{"name": "example.com", "registrar": "Namecheap", "expires_at": "2027-03-14", "nameservers": "ns1.example.net, ns2.example.net", "create_default_records": true}, 201)
	if m(dom["domain"])["name"] != "example.com" {
		t.Fatalf("domain create wrong: %v", dom)
	}
	c.expect("POST", "/api/domains", map[string]any{"name": "example.com"}, 409)
	c.expect("POST", "/api/domains", map[string]any{"name": "bad.example.com", "expires_at": "tomorrow"}, 400)
	mx := c.expect("POST", "/api/dns/example.com/records", map[string]any{"name": "@", "type": "MX", "content": "mail.example.com", "ttl": 3600, "priority": 10}, 201)
	mxID := int(m(mx["record"])["id"].(float64))
	c.expect("POST", "/api/dns/example.com/records", map[string]any{"name": "@", "type": "A", "content": "not-an-ip"}, 400)
	dmarc := c.expect("POST", "/api/dns/example.com/records", map[string]any{"name": "_dmarc", "type": "TXT", "content": "v=DMARC1; p=none"}, 201)
	dmarcID := int(m(dmarc["record"])["id"].(float64))
	c.expect("POST", "/api/dns/example.com/records", map[string]any{"name": "@", "type": "MX", "content": "mail.example.com", "ttl": 3600, "priority": 10}, 409)
	updRec := c.expect("PUT", fmt.Sprintf("/api/dns/records/%d", dmarcID), map[string]any{"name": "_dmarc", "type": "TXT", "content": "v=DMARC1; p=quarantine"}, 200)
	if m(updRec["record"])["content"] != "v=DMARC1; p=quarantine" {
		t.Errorf("DNS record update wrong: %v", updRec)
	}
	gone := c.expect("POST", "/api/dns/example.com/records", map[string]any{"name": "gone", "type": "A", "content": "203.0.113.5"}, 201)
	goneID := int(m(gone["record"])["id"].(float64))
	c.expect("DELETE", fmt.Sprintf("/api/dns/records/%d", goneID), nil, 200)
	c.expect("DELETE", "/api/dns/records/999", nil, 404)
	zones := c.expect("GET", "/api/dns", nil, 200)
	zoneRecords := arr(m(arr(zones["zones"])[0])["records"])
	if len(zoneRecords) < 3 {
		t.Errorf("dns zones wrong: %v", zones)
	}
	for _, r := range zoneRecords {
		if m(r)["name"] == "gone" || (m(r)["name"] == "mail.example.com" && m(r)["type"] == "MX") {
			t.Errorf("unexpected DNS record survived: %v", r)
		}
	}
	status, zoneRaw, _ := c.raw("GET", "/api/dns/example.com/export", nil, "", nil)
	if status != 200 {
		t.Fatalf("zone export status %d: %s", status, zoneRaw)
	}
	for _, want := range []string{"$ORIGIN example.com.", "@ 3600 IN MX 10 mail.example.com.", "v=DMARC1; p=quarantine", "@ IN NS ns1.example.com."} {
		if !strings.Contains(string(zoneRaw), want) {
			t.Errorf("exported zone missing %q:\n%s", want, zoneRaw)
		}
	}
	if strings.Contains(string(zoneRaw), "gone 3600 IN A") || strings.Contains(string(zoneRaw), "p=none") {
		t.Errorf("deleted/old records leaked into zone export:\n%s", zoneRaw)
	}
	dnsApply := c.expect("POST", "/api/dns/apply", map[string]any{}, 200)
	if m(dnsApply["apply"])["dry_run"] != true {
		t.Errorf("dns apply response wrong: %v", dnsApply)
	}
	zoneFile := filepath.Join(cfg.DataDir, "generated", "bind", "zones", "db.example.com")
	if _, err := os.Stat(zoneFile); err != nil {
		t.Errorf("generated BIND zone missing: %v", err)
	}
	// Domain in use by a website cannot be deleted or renamed.
	c.expect("DELETE", "/api/domains/1", nil, 409)
	c.expect("PUT", "/api/domains/1", map[string]any{"name": "renamed.com", "registrar": "Namecheap"}, 409)
	updDom := c.expect("PUT", "/api/domains/1", map[string]any{"name": "example.com", "registrar": "Porkbun", "expires_at": "2027-04-01"}, 200)
	if m(updDom["domain"])["registrar"] != "Porkbun" {
		t.Errorf("domain update wrong: %v", updDom)
	}
	_ = mxID

	// --- backups ---
	panelB := c.expect("POST", "/api/backups", map[string]any{"kind": "panel"}, 201)
	pb := m(panelB["backup"])
	pid := int(pb["id"].(float64))
	if !strings.HasPrefix(pb["filename"].(string), "panel-") {
		t.Errorf("panel backup filename wrong: %v", pb)
	}
	status, gz, hdr := c.raw("GET", "/api/backups/1/download", nil, "", nil)
	if status != 200 || len(gz) < 100 || gz[0] != 0x1f || gz[1] != 0x8b {
		t.Fatalf("panel backup download wrong: status=%d len=%d", status, len(gz))
	}
	if !strings.Contains(hdr.Get("Content-Disposition"), ".tar.gz") {
		t.Errorf("download missing attachment header: %v", hdr)
	}
	siteB := c.expect("POST", "/api/backups", map[string]any{"kind": "site", "site_id": 2}, 201)
	if m(siteB["backup"])["kind"] != "site" {
		t.Errorf("site backup wrong: %v", siteB)
	}
	status, sgz, _ := c.raw("GET", "/api/backups/2/download", nil, "", nil)
	if status != 200 || len(sgz) < 50 || sgz[0] != 0x1f || sgz[1] != 0x8b {
		t.Errorf("site backup download wrong: status=%d len=%d", status, len(sgz))
	}
	c.expect("POST", "/api/backups", map[string]any{"kind": "site", "site_id": 1}, 400) // proxy site has no files
	c.expect("POST", "/api/backups", map[string]any{"kind": "nonsense"}, 400)
	c.expect("DELETE", "/api/backups/2", nil, 200)
	c.expect("GET", "/api/backups/2/download", nil, 404)
	_ = pid

	// --- read-only overviews with no host tools ---
	email := c.expect("GET", "/api/email", nil, 200)
	if m(email["container"])["installed"] != false {
		t.Errorf("fake runner should make mail container look undeployed: %v", email["container"])
	}
	c.expect("POST", "/api/email/domains", map[string]any{"domain": "example.com"}, 201)
	c.expect("POST", "/api/email/mailboxes", map[string]any{"domain": "example.com", "local_part": "hello"}, 400) // mail server not deployed
	dbs := c.expect("GET", "/api/databases", nil, 200)
	if len(arr(dbs["engines"])) != 2 {
		t.Errorf("databases overview wrong: %v", dbs)
	}
	c.expect("POST", "/api/databases/query", map[string]any{"engine": "mysql", "database": "bad-name", "sql": "SELECT 1"}, 400)
	c.expect("GET", "/api/server/services/vpsdeck/stop", nil, 404) // only POST is registered for service actions
	server := c.expect("GET", "/api/server", nil, 200)
	if len(arr(server["services"])) == 0 {
		t.Errorf("server page missing services list")
	}
	c.expect("POST", "/api/server/services/vpsdeck/stop", map[string]any{}, 400) // not controllable
	c.expect("POST", "/api/server/services/caddy/explode", map[string]any{}, 400)
	c.expect("POST", "/api/server/services/caddy/restart", map[string]any{}, 400) // runner fails in test

	// --- activity ---
	act := c.expect("GET", "/api/activity?q=site.create", nil, 200)
	if len(arr(act["items"])) == 0 {
		t.Errorf("activity log missing site.create: %v", act)
	}

	// --- profile, password, logout, login ---
	c.expect("PUT", "/api/auth/profile", map[string]any{"name": "", "email": "x@example.com"}, 400)
	prof := c.expect("PUT", "/api/auth/profile", map[string]any{"name": "Shafiq N.", "email": "shafiq@example.org"}, 200)
	if m(prof["user"])["name"] != "Shafiq N." {
		t.Errorf("profile update wrong: %v", prof)
	}
	me := c.expect("GET", "/api/auth/me", nil, 200)
	if m(me["user"])["email"] != "shafiq@example.org" || me["csrf"] != c.csrf {
		t.Errorf("auth/me after profile update wrong: %v", me)
	}
	c.expect("POST", "/api/auth/password", map[string]any{"current_password": "wrong", "new_password": "New-VPSDeck-Pass-2026!"}, 400)
	c.expect("POST", "/api/auth/password", map[string]any{"current_password": "VPSDeck-Admin-2026!", "new_password": "short"}, 400)
	c.expect("POST", "/api/auth/password", map[string]any{"current_password": "VPSDeck-Admin-2026!", "new_password": "New-VPSDeck-Pass-2026!"}, 200)

	loginOld := newTestClient(t, ts.URL)
	loginOld.expect("POST", "/api/auth/login", map[string]any{"username": "shafiq", "password": "VPSDeck-Admin-2026!"}, 401)
	loginNew := newTestClient(t, ts.URL)
	login := loginNew.expect("POST", "/api/auth/login", map[string]any{"username": "SHAFIQ", "password": "New-VPSDeck-Pass-2026!", "remember": true}, 200)
	loginNew.csrf, _ = login["csrf"].(string)
	if loginNew.csrf == "" {
		t.Fatalf("login did not return CSRF token")
	}
	// New session works, old session still works until logout.
	loginNew.expect("GET", "/api/sites", nil, 200)
	c.expect("GET", "/api/sites", nil, 200)
	c.expect("POST", "/api/auth/logout", map[string]any{}, 200)
	c.expect("GET", "/api/sites", nil, 401)
	loginNew.expect("GET", "/api/sites", nil, 200)

	// --- static SPA fallback and unknown API ---
	status, body, _ := c.raw("GET", "/", nil, "", nil)
	if status != 200 || !strings.Contains(string(body), "VPSDeck") || !strings.Contains(string(body), "/app.js") {
		t.Errorf("index fallback wrong: %d", status)
	}
	status, body, _ = c.raw("GET", "/some/client/route", nil, "", nil)
	if status != 200 || !strings.Contains(string(body), "<div id=\"app\">") {
		t.Errorf("SPA fallback wrong: %d", status)
	}
	c.expect("GET", "/api/does-not-exist", nil, 404)
}

func TestRateLimiterAndHelpers(t *testing.T) {
	l := newRateLimiter(2, 60_000_000_000)
	if !l.allow("ip") || !l.allow("ip") || l.allow("ip") {
		t.Error("rate limiter should allow exactly max attempts")
	}
	if !l.allow("other") {
		t.Error("rate limiter should isolate keys")
	}
	l.reset("ip")
	if !l.allow("ip") {
		t.Error("rate limiter reset failed")
	}
	if !tokensEqual("abc", "abc") || tokensEqual("abc", "abd") || tokensEqual("", "") || tokensEqual("a", "ab") {
		t.Error("tokensEqual failed")
	}
	if got := hashToken("abc"); len(got) != 64 || got == "abc" {
		t.Errorf("hashToken = %q", got)
	}
	if got := clientIP(httptest.NewRequest("GET", "/", nil)); got == "" {
		t.Error("clientIP returned empty")
	}
}
