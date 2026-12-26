package system

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// UsageInfo is the dashboard's live system usage snapshot.
type UsageInfo struct {
	MemoryTotal     uint64  `json:"memory_total"`
	MemoryUsed      uint64  `json:"memory_used"`
	MemoryAvailable uint64  `json:"memory_available"`
	MemoryPercent   float64 `json:"memory_percent"`
	SwapTotal       uint64  `json:"swap_total"`
	SwapUsed        uint64  `json:"swap_used"`
	SwapFree        uint64  `json:"swap_free"`
	SwapPercent     float64 `json:"swap_percent"`
	Zram            bool    `json:"zram"`
	ZramDevice      string  `json:"zram_device,omitempty"`
	ZramAlgorithm   string  `json:"zram_algorithm,omitempty"`
	ZramSize        uint64  `json:"zram_size,omitempty"`
	DiskTotal       uint64  `json:"disk_total"`
	DiskUsed        uint64  `json:"disk_used"`
	DiskPercent     float64 `json:"disk_percent"`
	CPUCores        int     `json:"cpu_cores"`
	Load1           float64 `json:"load1"`
	Load5           float64 `json:"load5"`
	Load15          float64 `json:"load15"`
	Uptime          uint64  `json:"uptime"`
}

func percent(used, total uint64) float64 {
	if total == 0 {
		return 0
	}
	return round1(100 * float64(used) / float64(total))
}

// parseActiveAlgorithm extracts the active algorithm from a zram
// comp_algorithm string such as "lz4 lz4hc [zstd] deflate".
func parseActiveAlgorithm(raw string) string {
	fields := strings.Fields(raw)
	for _, f := range fields {
		if strings.HasPrefix(f, "[") && strings.HasSuffix(f, "]") {
			return strings.Trim(f, "[]")
		}
	}
	if len(fields) > 0 {
		return fields[0]
	}
	return ""
}

func readZramInfo() (device, algorithm string, size uint64, ok bool) {
	dirs, _ := filepath.Glob("/sys/block/zram*")
	sort.Strings(dirs)
	for _, dir := range dirs {
		raw, err := os.ReadFile(filepath.Join(dir, "comp_algorithm"))
		if err != nil {
			continue
		}
		algo := parseActiveAlgorithm(string(raw))
		device = filepath.Base(dir)
		if b, err := os.ReadFile(filepath.Join(dir, "disksize")); err == nil {
			if n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64); err == nil {
				size = n
			}
		}
		return device, algo, size, true
	}
	return "", "", 0, false
}

// SystemUsage returns current memory, swap/zram, disk and load usage.
func SystemUsage() UsageInfo {
	host := GetHostInfo()
	u := UsageInfo{
		MemoryTotal: host.MemTotal, MemoryAvailable: host.MemAvail,
		SwapTotal: host.SwapTotal, SwapFree: host.SwapFree,
		DiskTotal: host.DiskTotal, DiskUsed: host.DiskUsed,
		CPUCores: host.CPUCores, Load1: host.Load1, Load5: host.Load5, Load15: host.Load15, Uptime: host.Uptime,
	}
	if host.MemTotal >= host.MemAvail {
		u.MemoryUsed = host.MemTotal - host.MemAvail
	}
	u.MemoryPercent = percent(u.MemoryUsed, u.MemoryTotal)
	if host.SwapTotal >= host.SwapFree {
		u.SwapUsed = host.SwapTotal - host.SwapFree
	}
	u.SwapPercent = percent(u.SwapUsed, u.SwapTotal)
	u.DiskPercent = percent(u.DiskUsed, u.DiskTotal)
	if dev, algo, size, ok := readZramInfo(); ok {
		u.Zram = true
		u.ZramDevice = dev
		u.ZramAlgorithm = algo
		u.ZramSize = size
	}
	return u
}
