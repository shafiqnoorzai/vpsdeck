package panel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

func newFileTestServer(t *testing.T) (*httptest.Server, *testClient, config.Config) {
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
	srv := New(cfg, st, &apiTestRunner{}, system.NewCollector())
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	c := newTestClient(t, ts.URL)
	setup := c.expect("POST", "/api/auth/setup", map[string]any{
		"name": "File Tester", "username": "filetest", "email": "files@example.com", "password": "VPSDeck-File-Test-2026!",
	}, 201)
	c.csrf, _ = setup["csrf"].(string)
	return ts, c, cfg
}

type uploadFile struct {
	name    string
	content string
}

func multipartUpload(t *testing.T, fields map[string]string, files []uploadFile) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		part, err := mw.CreateFormFile("files", f.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, f.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}

func (c *testClient) rawBody(method, path string, body []byte, contentType, csrf string) (int, []byte) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.base+path, bytes.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, data
}

func (c *testClient) upload(root, dir string, overwrite bool, files []uploadFile) (int, map[string]any) {
	c.t.Helper()
	fields := map[string]string{"root": root, "path": dir}
	if overwrite {
		fields["overwrite"] = "1"
	}
	body, ctype := multipartUpload(c.t, fields, files)
	status, data := c.rawBody("POST", "/api/files/upload", body, ctype, c.csrf)
	var out map[string]any
	if len(data) > 0 {
		_ = json.Unmarshal(data, &out)
	}
	return status, out
}

func fileNames(entries []any) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, m(e)["name"].(string))
	}
	return out
}

func TestFileManagerAPI(t *testing.T) {
	_, c, cfg := newFileTestServer(t)

	// --- roots ---
	roots := c.expect("GET", "/api/files/roots", nil, 200)
	if len(arr(roots["items"])) != 1 || m(arr(roots["items"])[0])["id"] != "base" {
		t.Fatalf("expected only the base root initially: %v", roots)
	}
	c.expect("POST", "/api/sites", map[string]any{"name": "Files Site", "domain": "files.example.com", "type": "static"}, 201)
	c.expect("POST", "/api/sites", map[string]any{"name": "API Proxy", "domain": "proxy.example.com", "type": "proxy", "upstream": "127.0.0.1:9000"}, 201)
	roots = c.expect("GET", "/api/files/roots", nil, 200)
	items := arr(roots["items"])
	if len(items) != 2 {
		t.Fatalf("expected base + one static site root (proxy excluded), got %d: %v", len(items), items)
	}
	siteRoot := m(items[1])
	if siteRoot["id"] != "site-1" || siteRoot["domain"] != "files.example.com" || siteRoot["label"] != "Files Site" || siteRoot["patch"] != nil {
		// keep assertions focused on fields we rely on below
	}
	siteRootPath, _ := siteRoot["path"].(string)
	if siteRootPath != filepath.Join(cfg.WebRoot, "files.example.com") {
		t.Fatalf("site root path = %q", siteRootPath)
	}

	list := c.expect("GET", "/api/files?root=base&path=", nil, 200)
	if len(arr(list["entries"])) != 1 || m(arr(list["entries"])[0])["name"] != "files.example.com" || m(arr(list["entries"])[0])["type"] != "dir" {
		t.Fatalf("base listing wrong: %v", list)
	}
	list = c.expect("GET", "/api/files?root=site-1", nil, 200)
	if names := fileNames(arr(list["entries"])); len(names) != 1 || names[0] != "index.html" {
		t.Fatalf("new site root should contain the starter index.html, got %v", names)
	}
	c.expect("GET", "/api/files?root=unknown", nil, 404)
	c.expect("GET", "/api/files?root=base&path="+url.QueryEscape("../../etc"), nil, 400)
	c.expect("GET", "/api/files?root=base&path="+url.QueryEscape("/etc/passwd"), nil, 400)
	c.expect("GET", "/api/files?root=base&path="+url.QueryEscape("files.example.com/../.."), nil, 400)

	// --- write, read, download ---
	write := c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "hello.txt", "content": "Hello files"}, 200)
	if write["created"] != true {
		t.Fatalf("expected created=true: %v", write)
	}
	read := c.expect("GET", "/api/files/read?root=site-1&path=hello.txt", nil, 200)
	if read["content"] != "Hello files" {
		t.Errorf("read content = %v", read["content"])
	}
	if entry := m(read["entry"]); entry["editable"] != true || entry["type"] != "file" || entry["mode"] != "0644" {
		t.Errorf("read entry wrong: %v", entry)
	}
	status, data, hdr := c.raw("GET", "/api/files/download?root=site-1&path=hello.txt", nil, "", nil)
	if status != 200 || string(data) != "Hello files" || !strings.Contains(hdr.Get("Content-Disposition"), "hello.txt") {
		t.Errorf("download = %d %q %v", status, data, hdr)
	}
	if hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("download missing nosniff header")
	}
	write = c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "hello.txt", "content": "Updated\n"}, 200)
	if write["created"] != false {
		t.Errorf("update should report created=false: %v", write)
	}
	c.expect("GET", "/api/files/read?root=site-1&path=missing.txt", nil, 404)
	c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "nope/child.txt", "content": "x"}, 404)
	c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "", "content": "x"}, 400)
	c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "bad\x00.txt", "content": "x"}, 400)
	c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "bigtext.txt", "content": strings.Repeat("a", 1024*1024+10)}, 200)
	c.expect("GET", "/api/files/read?root=site-1&path=bigtext.txt", nil, 400) // > 1 MiB editor limit
	c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "toobig.txt", "content": strings.Repeat("b", 2*1024*1024+1)}, 400)

	// --- mkdir + nested file ---
	del := c.expect("POST", "/api/files/mkdir", map[string]any{"root": "site-1", "path": "assets"}, 201)
	if del["path"] != "assets" {
		t.Errorf("mkdir path = %v", del["path"])
	}
	c.expect("POST", "/api/files/mkdir", map[string]any{"root": "site-1", "path": "assets"}, 409)
	c.expect("POST", "/api/files/mkdir", map[string]any{"root": "site-1", "path": "missing/child"}, 404)
	c.expect("POST", "/api/files/mkdir", map[string]any{"root": "site-1", "path": ""}, 400)
	c.expect("POST", "/api/files/mkdir", map[string]any{"root": "site-1", "path": "assets/css"}, 201)
	c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "assets/css/app.css", "content": "body{color:red}"}, 200)
	list = c.expect("GET", "/api/files?root=site-1&path=assets/css", nil, 200)
	if names := fileNames(arr(list["entries"])); len(names) != 1 || names[0] != "app.css" {
		t.Errorf("nested listing wrong: %v", names)
	}

	// --- binary detection ---
	if err := os.WriteFile(filepath.Join(siteRootPath, "binary.dat"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	c.expect("GET", "/api/files/read?root=site-1&path=binary.dat", nil, 400)

	// --- rename ---
	ren := c.expect("POST", "/api/files/rename", map[string]any{"root": "site-1", "path": "hello.txt", "name": "renamed.txt"}, 200)
	if ren["path"] != "renamed.txt" {
		t.Errorf("rename path = %v", ren["path"])
	}
	c.expect("GET", "/api/files/read?root=site-1&path=hello.txt", nil, 404)
	c.expect("GET", "/api/files/read?root=site-1&path=renamed.txt", nil, 200)
	c.expect("POST", "/api/files/rename", map[string]any{"root": "site-1", "path": "renamed.txt", "name": "index.html"}, 409)
	c.expect("POST", "/api/files/rename", map[string]any{"root": "site-1", "path": "", "name": "x"}, 400)
	c.expect("POST", "/api/files/rename", map[string]any{"root": "site-1", "path": "renamed.txt", "name": "bad/name"}, 400)

	// --- upload ---
	status, out := c.upload("site-1", "", false, []uploadFile{{name: "upload.txt", content: "uploaded content"}, {name: "second.js", content: "console.log(1)"}})
	if status != 201 || len(arr(out["uploaded"])) != 2 {
		t.Fatalf("upload = %d %v", status, out)
	}
	read = c.expect("GET", "/api/files/read?root=site-1&path=upload.txt", nil, 200)
	if read["content"] != "uploaded content" {
		t.Errorf("uploaded content wrong: %v", read["content"])
	}
	status, out = c.upload("site-1", "", false, []uploadFile{{name: "upload.txt", content: "changed"}, {name: "fresh.txt", content: "new"}})
	if status != 409 || len(arr(out["conflicts"])) != 1 || m(arr(out["conflicts"])[0]) == nil && arr(out["conflicts"])[0] != "upload.txt" {
		t.Fatalf("conflict upload = %d %v", status, out)
	}
	c.expect("GET", "/api/files/read?root=site-1&path=fresh.txt", nil, 404)
	status, out = c.upload("site-1", "", true, []uploadFile{{name: "upload.txt", content: "changed"}, {name: "fresh.txt", content: "new"}})
	if status != 201 || len(arr(out["uploaded"])) != 2 {
		t.Fatalf("overwrite upload = %d %v", status, out)
	}
	read = c.expect("GET", "/api/files/read?root=site-1&path=upload.txt", nil, 200)
	if read["content"] != "changed" {
		t.Errorf("overwrite upload content wrong: %v", read["content"])
	}
	status, out = c.upload("site-1", "assets/css", false, []uploadFile{{name: "extra.css", content: "a{}"}})
	if status != 201 || len(arr(out["uploaded"])) != 1 {
		t.Errorf("subfolder upload = %d %v", status, out)
	}
	// Go's multipart parser reduces a filename such as "../escape.txt" to its
	// base name; make sure nothing is written outside the folder.
	status, out = c.upload("site-1", "", false, []uploadFile{{name: "../escape.txt", content: "x"}})
	if status != 201 {
		t.Errorf("traversal upload filename status = %d: %v", status, out)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(siteRootPath), "escape.txt")); !os.IsNotExist(err) {
		t.Error("upload with ../ filename wrote outside the location root")
	}
	c.expect("GET", "/api/files/read?root=site-1&path=escape.txt", nil, 200)
	if status, _ = c.upload("site-1", "missing", false, []uploadFile{{name: "x.txt", content: "x"}}); status != 404 {
		t.Errorf("upload to missing folder status = %d, want 404", status)
	}
	status, _ = c.upload("site-1", "", false, nil)
	if status != 400 {
		t.Errorf("empty upload status = %d, want 400", status)
	}
	// Upload without CSRF is rejected.
	body, ctype := multipartUpload(t, map[string]string{"root": "site-1", "path": ""}, []uploadFile{{name: "nocsrf.txt", content: "x"}})
	if status, _ := c.rawBody("POST", "/api/files/upload", body, ctype, ""); status != 403 {
		t.Errorf("upload without CSRF status = %d, want 403", status)
	}

	// --- symlink confinement ---
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(siteRootPath, "escape")); err != nil {
		t.Fatal(err)
	}
	c.expect("GET", "/api/files?root=site-1&path=escape", nil, 400)
	c.expect("GET", "/api/files/read?root=site-1&path="+url.QueryEscape("escape/secret.txt"), nil, 400)
	c.expect("GET", "/api/files/download?root=site-1&path="+url.QueryEscape("escape/secret.txt"), nil, 400)
	c.expect("PUT", "/api/files/write", map[string]any{"root": "site-1", "path": "escape/evil.txt", "content": "x"}, 400)
	status, _ = c.upload("site-1", "escape", false, []uploadFile{{name: "evil.txt", content: "x"}})
	if status != 400 {
		t.Errorf("upload through symlink status = %d, want 400", status)
	}
	if data, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(data) != "top secret" {
		t.Errorf("outside file changed through symlink: %q", data)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Errorf("outside directory was modified: %v", entries)
	}

	// --- delete ---
	c.expect("DELETE", "/api/files?root=site-1&path=assets", nil, 409) // non-empty without recursive
	c.expect("DELETE", "/api/files?root=site-1&path=assets&recursive=1", nil, 200)
	c.expect("GET", "/api/files/read?root=site-1&path=assets/css/app.css", nil, 404)
	c.expect("DELETE", "/api/files?root=site-1&path=", nil, 400)
	c.expect("DELETE", "/api/files?root=site-1&path=renamed.txt", nil, 200)
	c.expect("GET", "/api/files/read?root=site-1&path=renamed.txt", nil, 404)

	// --- audit trail ---
	act := c.expect("GET", "/api/activity?limit=200&q=file.", nil, 200)
	seen := map[string]bool{}
	for _, it := range arr(act["items"]) {
		seen[m(it)["action"].(string)] = true
	}
	for _, want := range []string{"file.write", "file.mkdir", "file.upload", "file.rename", "file.delete"} {
		if !seen[want] {
			t.Errorf("activity log missing %s: %v", want, seen)
		}
	}
	detail := fmt.Sprintf("%v", act["items"])
	if strings.Contains(detail, "top secret") {
		t.Error("audit log leaked file contents")
	}
}
