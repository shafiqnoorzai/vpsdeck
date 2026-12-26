package panel

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileUploadMkdirsAndChunkedUpload(t *testing.T) {
	_, c, cfg := newFileTestServer(t)

	// Multipart upload with mkdirs=1 creates missing nested folders.
	body, ctype := multipartUpload(t, map[string]string{"root": "base", "path": "deep/nested", "mkdirs": "1"}, []uploadFile{{name: "a.txt", content: "nested upload"}})
	status, rawBody := c.rawBody("POST", "/api/files/upload", body, ctype, c.csrf)
	if status != 201 {
		t.Fatalf("mkdirs upload status %d: %s", status, rawBody)
	}
	read := c.expect("GET", "/api/files/read?root=base&path="+url.QueryEscape("deep/nested/a.txt"), nil, 200)
	if read["content"] != "nested upload" {
		t.Errorf("nested upload content = %v", read["content"])
	}
	// Without mkdirs the same target folder is rejected.
	body, ctype = multipartUpload(t, map[string]string{"root": "base", "path": "no/such/dir"}, []uploadFile{{name: "b.txt", content: "x"}})
	if st, _ := c.rawBody("POST", "/api/files/upload", body, ctype, c.csrf); st != 404 {
		t.Errorf("upload into missing folder without mkdirs = %d, want 404", st)
	}

	// Chunked upload session.
	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz-CHUNKED-UPLOAD-CONTENT")
	init := c.expect("POST", "/api/files/upload/init", map[string]any{
		"root": "base", "path": "chunks", "name": "big.bin", "size": len(payload), "mkdirs": true,
	}, 201)
	id, _ := init["upload_id"].(string)
	if len(id) != 32 || init["received"].(float64) != 0 {
		t.Fatalf("unexpected init response: %v", init)
	}
	part1 := payload[:20]
	st, out := c.rawBody("PUT", "/api/files/upload/chunk?id="+id+"&offset=0", part1, "application/octet-stream", c.csrf)
	if st != 200 || !strings.Contains(string(out), `"received":20`) {
		t.Fatalf("chunk 1 = %d %s", st, out)
	}
	// Wrong offset returns 409 with the current received size.
	st, out = c.rawBody("PUT", "/api/files/upload/chunk?id="+id+"&offset=5", []byte("x"), "application/octet-stream", c.csrf)
	if st != 409 || !strings.Contains(string(out), `"received":20`) {
		t.Errorf("offset mismatch = %d %s", st, out)
	}
	// Completing early is rejected.
	c.expect("POST", "/api/files/upload/complete", map[string]any{"id": id}, 400)
	st, out = c.rawBody("PUT", "/api/files/upload/chunk?id="+id+"&offset=20", payload[20:], "application/octet-stream", c.csrf)
	if st != 200 || !strings.Contains(string(out), `"received":`+itoaTest(len(payload))) {
		t.Fatalf("chunk 2 = %d %s", st, out)
	}
	c.expect("POST", "/api/files/upload/complete", map[string]any{"id": id}, 201)
	_, data := c.rawBody("GET", "/api/files/download?root=base&path="+url.QueryEscape("chunks/big.bin"), nil, "", "")
	if !bytes.Equal(data, payload) {
		t.Errorf("chunked file content mismatch: %q", data)
	}
	// Session files were removed after completion.
	entries, _ := os.ReadDir(filepath.Join(cfg.DataDir, "uploads"))
	if len(entries) != 0 {
		t.Errorf("upload temp files left behind: %v", entries)
	}

	// Conflict and overwrite flows.
	init2 := c.expect("POST", "/api/files/upload/init", map[string]any{"root": "base", "path": "chunks", "name": "big.bin", "size": 3}, 409)
	if conflicts := arr(init2["conflicts"]); len(conflicts) != 1 || conflicts[0] != "big.bin" {
		t.Errorf("chunked conflict response wrong: %v", init2)
	}
	init3 := c.expect("POST", "/api/files/upload/init", map[string]any{"root": "base", "path": "chunks", "name": "big.bin", "size": 3, "overwrite": true}, 201)
	id3 := init3["upload_id"].(string)
	if st, _ := c.rawBody("PUT", "/api/files/upload/chunk?id="+id3+"&offset=0", []byte("NEW"), "application/octet-stream", c.csrf); st != 200 {
		t.Fatalf("overwrite chunk status %d", st)
	}
	c.expect("POST", "/api/files/upload/complete", map[string]any{"id": id3}, 201)
	read = c.expect("GET", "/api/files/read?root=base&path="+url.QueryEscape("chunks/big.bin"), nil, 200)
	if read["content"] != "NEW" {
		t.Errorf("overwritten chunked content = %v", read["content"])
	}

	// Cancel removes the session.
	init4 := c.expect("POST", "/api/files/upload/init", map[string]any{"root": "base", "path": "chunks", "name": "cancelled.bin", "size": 10}, 201)
	id4 := init4["upload_id"].(string)
	if st, _ := c.rawBody("DELETE", "/api/files/upload?id="+id4, nil, "", c.csrf); st != 200 {
		t.Errorf("cancel status %d", st)
	}
	if st, _ := c.rawBody("PUT", "/api/files/upload/chunk?id="+id4+"&offset=0", []byte("x"), "application/octet-stream", c.csrf); st != 404 {
		t.Errorf("chunk after cancel = %d, want 404", st)
	}
	// Invalid IDs and sizes are rejected.
	c.expect("POST", "/api/files/upload/init", map[string]any{"root": "base", "path": "", "name": "x.bin", "size": 0}, 400)
	c.expect("POST", "/api/files/upload/init", map[string]any{"root": "base", "path": "", "name": "../x", "size": 10}, 400)
	if st, _ := c.rawBody("PUT", "/api/files/upload/chunk?id=../../etc&offset=0", []byte("x"), "application/octet-stream", c.csrf); st != 400 {
		t.Errorf("invalid upload id chunk status = %d, want 400", st)
	}
}

func itoaTest(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestFileUploadURLAndSSRFGuards(t *testing.T) {
	srv, c, cfg := newFileTestServer(t)

	// Private/loopback/other-scheme URLs are rejected before any network access.
	for _, u := range []string{
		"http://127.0.0.1:8080/secret", "http://localhost/file", "http://[::1]/file",
		"http://10.0.0.5/file", "http://169.254.169.254/latest/meta-data/", "http://192.168.1.20/a",
		"file:///etc/passwd", "gopher://example.com/x", "https://user:pass@example.com/file", "",
	} {
		out := c.expect("POST", "/api/files/upload-url", map[string]any{"root": "base", "path": "", "url": u}, 400)
		if msg, _ := out["error"].(string); msg == "" {
			t.Errorf("rejected URL %q gave no error message", u)
		}
	}

	// Inject a fake remote transport so a public-looking URL returns test data.
	remoteBody := "remote file contents from fake internet"
	srv.fileURLClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/missing" {
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("nope")), Header: http.Header{}, Request: req}, nil
		}
		hdr := http.Header{}
		if req.URL.Path == "/named" {
			hdr.Set("Content-Disposition", `attachment; filename="from-header.txt"`)
		}
		return &http.Response{
			StatusCode: 200, Body: io.NopCloser(strings.NewReader(remoteBody)), Header: hdr,
			ContentLength: int64(len(remoteBody)), Request: req,
		}, nil
	})}
	// Uploading into a folder that does not exist yet returns 404.
	c.expect("POST", "/api/files/upload-url", map[string]any{
		"root": "base", "path": "remote", "url": "https://files.example.test/archive/file.txt",
	}, 404)
	// Create the folder with mkdirs via multipart first.
	body, ctype := multipartUpload(t, map[string]string{"root": "base", "path": "remote", "mkdirs": "1"}, []uploadFile{{name: "keep.txt", content: "keep"}})
	if st, _ := c.rawBody("POST", "/api/files/upload", body, ctype, c.csrf); st != 201 {
		t.Fatalf("mkdir upload failed: %d", st)
	}
	out := c.expect("POST", "/api/files/upload-url", map[string]any{
		"root": "base", "path": "remote", "url": "https://files.example.test/downloads/sample.txt",
	}, 201)
	if out["name"] != "sample.txt" {
		t.Errorf("URL filename = %v, want sample.txt", out["name"])
	}
	read := c.expect("GET", "/api/files/read?root=base&path="+url.QueryEscape("remote/sample.txt"), nil, 200)
	if read["content"] != remoteBody {
		t.Errorf("URL upload content = %v", read["content"])
	}
	// Content-Disposition filename wins over URL path.
	out = c.expect("POST", "/api/files/upload-url", map[string]any{
		"root": "base", "path": "remote", "url": "https://files.example.test/named",
	}, 201)
	if out["name"] != "from-header.txt" {
		t.Errorf("Content-Disposition filename = %v", out["name"])
	}
	// Explicit filename override and conflict / overwrite flow.
	c.expect("POST", "/api/files/upload-url", map[string]any{
		"root": "base", "path": "remote", "url": "https://files.example.test/downloads/sample.txt",
	}, 409)
	c.expect("POST", "/api/files/upload-url", map[string]any{
		"root": "base", "path": "remote", "url": "https://files.example.test/downloads/sample.txt", "filename": "renamed.txt", "overwrite": true,
	}, 201)
	read = c.expect("GET", "/api/files/read?root=base&path="+url.QueryEscape("remote/renamed.txt"), nil, 200)
	if read["content"] != remoteBody {
		t.Errorf("renamed URL upload content = %v", read["content"])
	}
	c.expect("POST", "/api/files/upload-url", map[string]any{
		"root": "base", "path": "remote", "url": "https://files.example.test/downloads/sample.txt", "overwrite": true,
	}, 201)
	read = c.expect("GET", "/api/files/read?root=base&path="+url.QueryEscape("remote/sample.txt"), nil, 200)
	if read["content"] != remoteBody {
		t.Errorf("overwritten URL upload content = %v", read["content"])
	}
	// Remote HTTP error maps to 502.
	c.expect("POST", "/api/files/upload-url", map[string]any{
		"root": "base", "path": "remote", "url": "https://files.example.test/missing",
	}, 502)
	// Temp URL staging files are cleaned up.
	entries, _ := os.ReadDir(filepath.Join(cfg.DataDir, "uploads"))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".urlpart") {
			t.Errorf("leftover URL temp file: %s", e.Name())
		}
	}
	act := c.expect("GET", "/api/activity?limit=100&q=file.upload", nil, 200)
	if len(arr(act["items"])) == 0 {
		t.Error("URL uploads were not audited")
	}
}

func TestFileExtractEndpoint(t *testing.T) {
	_, c, cfg := newFileTestServer(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("index.html")
	_, _ = w.Write([]byte("<h1>extracted</h1>"))
	w2, _ := zw.Create("assets/app.css")
	_, _ = w2.Write([]byte("body{}"))
	_ = zw.Close()
	root := cfg.WebRoot
	if err := os.WriteFile(filepath.Join(root, "bundle.zip"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := c.expect("POST", "/api/files/extract", map[string]any{"root": "base", "path": "bundle.zip"}, 201)
	if out["target"] != "bundle" {
		t.Errorf("extract target = %v", out["target"])
	}
	read := c.expect("GET", "/api/files/read?root=base&path=bundle/index.html", nil, 200)
	if read["content"] != "<h1>extracted</h1>" {
		t.Errorf("extracted content = %v", read["content"])
	}
	read = c.expect("GET", "/api/files/read?root=base&path="+url.QueryEscape("bundle/assets/app.css"), nil, 200)
	if read["content"] != "body{}" {
		t.Errorf("extracted nested content = %v", read["content"])
	}
	// Extracting again conflicts; unsupported/unsafe paths are rejected.
	c.expect("POST", "/api/files/extract", map[string]any{"root": "base", "path": "bundle.zip"}, 409)
	c.expect("POST", "/api/files/extract", map[string]any{"root": "base", "path": "notes.txt"}, 400)
	c.expect("POST", "/api/files/extract", map[string]any{"root": "base", "path": "../bundle.zip"}, 400)
	c.expect("POST", "/api/files/extract", map[string]any{"root": "base", "path": "missing.zip"}, 404)
	act := c.expect("GET", "/api/activity?limit=100&q=file.extract", nil, 200)
	if len(arr(act["items"])) == 0 {
		t.Error("archive extraction was not audited")
	}
}
