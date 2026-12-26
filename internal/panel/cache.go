package panel

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func parseMemInfoCache(raw []byte) (cached, available uint64) {
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "Cached:":
			cached, _ = strconv.ParseUint(fields[1], 10, 64)
		case "MemAvailable:":
			available, _ = strconv.ParseUint(fields[1], 10, 64)
		}
	}
	return cached * 1024, available * 1024
}

func readMemCache() (cached, available uint64) {
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	return parseMemInfoCache(raw)
}

type cacheClearResult struct {
	OK           bool   `json:"ok"`
	FreedBytes   uint64 `json:"freed_bytes"`
	CachedBefore uint64 `json:"cached_before"`
	CachedAfter  uint64 `json:"cached_after"`
	PHPFPM       bool   `json:"php_fpm_reloaded"`
	Message      string `json:"message"`
}

func (s *Server) handleClearCache(w http.ResponseWriter, r *http.Request) {
	beforeCached, beforeAvail := readMemCache()
	// Always clear VPSDeck's in-memory caches.
	s.updateCacheMu.Lock()
	s.updateCache = nil
	s.updateCacheAt = time.Time{}
	s.updateCacheMu.Unlock()

	if s.cfg.DryRun {
		res := cacheClearResult{
			OK: true, CachedBefore: beforeCached, CachedAfter: beforeCached,
			Message: "Dry-run: would drop Linux page/slab cache, clear panel update cache and reload PHP-FPM to reset OPcache.",
		}
		s.audit(r, "cache.clear", "system cache", "success", "Dry-run: cache clear simulated")
		writeJSON(w, http.StatusOK, res)
		return
	}
	// Flush dirty buffers, then ask the kernel to reclaim page cache, dentries and inodes.
	syscall.Sync()
	if err := os.WriteFile("/proc/sys/vm/drop_caches", []byte("3\n"), 0o200); err != nil {
		s.audit(r, "cache.clear", "system cache", "failed", err.Error())
		s.fail(w, http.StatusInternalServerError, "Could not drop the system cache (VPSDeck needs root to write /proc/sys/vm/drop_caches): "+err.Error())
		return
	}
	phpReloaded := false
	phpNote := ""
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, _, err := s.runner.Run(ctx, "", nil, "systemctl", "reload", "php8.4-fpm"); err != nil {
		phpNote = " (PHP-FPM reload failed: " + err.Error() + ")"
	} else {
		phpReloaded = true
	}
	afterCached, afterAvail := readMemCache()
	var freed uint64
	if afterAvail > beforeAvail {
		freed = afterAvail - beforeAvail
	}
	msg := fmt.Sprintf("Cache cleared: %s of cached memory freed; PHP-FPM OPcache %s%s.",
		formatBytesPanel(freed), map[bool]string{true: "reloaded", false: "not reloaded"}[phpReloaded], phpNote)
	res := cacheClearResult{
		OK: true, FreedBytes: freed, CachedBefore: beforeCached, CachedAfter: afterCached,
		PHPFPM: phpReloaded, Message: msg,
	}
	s.audit(r, "cache.clear", "system cache", "success", msg)
	writeJSON(w, http.StatusOK, res)
}

func formatBytesPanel(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for x := n / unit; x >= unit && exp < 5; x /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
