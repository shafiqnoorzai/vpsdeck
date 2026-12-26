package panel

import "testing"

func TestParseMemInfoCache(t *testing.T) {
	sample := []byte("MemTotal:        4012280 kB\nCached:          1048576 kB\nMemAvailable:    2097152 kB\n")
	cached, avail := parseMemInfoCache(sample)
	if cached != 1048576*1024 || avail != 2097152*1024 {
		t.Errorf("parseMemInfoCache = %d, %d", cached, avail)
	}
}

func TestClearCacheEndpointDryRun(t *testing.T) {
	_, c, _ := newFileTestServer(t)
	res := c.expect("POST", "/api/cache/clear", map[string]any{}, 200)
	if res["ok"] != true {
		t.Fatalf("clear cache response wrong: %v", res)
	}
	if msg, _ := res["message"].(string); msg == "" {
		t.Error("clear cache returned no message")
	}
	act := c.expect("GET", "/api/activity?q=cache.clear", nil, 200)
	if len(arr(act["items"])) == 0 {
		t.Error("cache.clear was not audited")
	}
	// Requires authentication.
	anon := newTestClient(t, c.base)
	anon.expect("POST", "/api/cache/clear", map[string]any{}, 401)
}
