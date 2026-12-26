package system

import "testing"

func TestParseActiveAlgorithm(t *testing.T) {
	cases := map[string]string{
		"lz4 lz4hc [zstd] deflate": "zstd",
		"[lz4] lz4hc zstd deflate": "lz4",
		"zstd":                     "zstd",
		"":                         "",
	}
	for raw, want := range cases {
		if got := parseActiveAlgorithm(raw); got != want {
			t.Errorf("parseActiveAlgorithm(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSystemUsageShape(t *testing.T) {
	u := SystemUsage()
	if u.MemoryTotal == 0 || u.CPUCores == 0 || u.DiskTotal == 0 {
		t.Errorf("expected host totals in usage snapshot: %+v", u)
	}
	if u.MemoryPercent < 0 || u.MemoryPercent > 100 || u.SwapPercent < 0 || u.SwapPercent > 100 || u.DiskPercent < 0 || u.DiskPercent > 100 {
		t.Errorf("percentage out of range: %+v", u)
	}
	if u.SwapTotal > 0 && u.Zram && u.ZramAlgorithm == "" {
		t.Errorf("zram detected without an algorithm: %+v", u)
	}
}
