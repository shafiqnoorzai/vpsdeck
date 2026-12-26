package panel

import (
	"strings"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
)

func TestStaticAssetsVersionedAndRevalidate(t *testing.T) {
	_, c, _ := newFileTestServer(t)
	ver := config.Version

	// index.html references versioned entry assets.
	status, body, hdr := c.raw("GET", "/", nil, "", nil)
	if status != 200 {
		t.Fatalf("GET / = %d", status)
	}
	html := string(body)
	if !strings.Contains(html, `/app.js?v=`+ver) || !strings.Contains(html, `/app.css?v=`+ver) {
		t.Errorf("index HTML missing versioned assets for %s:\n%s", ver, html)
	}
	if cc := hdr.Get("Cache-Control"); !strings.Contains(cc, "no-cache") || strings.Contains(cc, "max-age=3600") {
		t.Errorf("index Cache-Control = %q", cc)
	}
	if hdr.Get("ETag") == "" {
		t.Error("index has no ETag")
	}

	// app.js imports are rewritten with the release version and are revalidated.
	status, body, hdr = c.raw("GET", "/app.js", nil, "", nil)
	if status != 200 {
		t.Fatalf("GET /app.js = %d", status)
	}
	js := string(body)
	if !strings.Contains(js, `from "./js/runtime.js?v=`+ver+`"`) || !strings.Contains(js, `from "./js/pages/dashboard.js?v=`+ver+`"`) {
		t.Errorf("app.js imports not versioned for %s", ver)
	}
	if cc := hdr.Get("Cache-Control"); !strings.Contains(cc, "no-cache") || strings.Contains(cc, "max-age=3600") {
		t.Errorf("app.js Cache-Control = %q", cc)
	}
	etag := hdr.Get("ETag")
	if etag == "" {
		t.Fatal("app.js has no ETag")
	}
	// Conditional request returns 304 Not Modified.
	status, _, _ = c.raw("GET", "/app.js", nil, "", map[string]string{"If-None-Match": etag})
	if status != 304 {
		t.Errorf("conditional app.js = %d, want 304", status)
	}
	// Page modules import versioned runtime/ui.
	_, pbody, _ := c.raw("GET", "/js/pages/dashboard.js", nil, "", nil)
	pjs := string(pbody)
	if !strings.Contains(pjs, `from "../runtime.js?v=`+ver+`"`) || !strings.Contains(pjs, `from "../ui.js?v=`+ver+`"`) {
		t.Errorf("dashboard.js imports not versioned for %s", ver)
	}
	// CSS is no-cache too (previously public, max-age=3600).
	_, _, chdr := c.raw("GET", "/app.css", nil, "", nil)
	if cc := chdr.Get("Cache-Control"); !strings.Contains(cc, "no-cache") || strings.Contains(cc, "max-age=3600") {
		t.Errorf("app.css Cache-Control = %q", cc)
	}
	if chdr.Get("ETag") == "" {
		t.Error("app.css has no ETag")
	}
}
