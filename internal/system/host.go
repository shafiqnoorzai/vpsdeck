package system

import (
	"bufio"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// HostInfo describes the machine VPSDeck is running on.
type HostInfo struct {
	Hostname    string  `json:"hostname"`
	OS          string  `json:"os"`
	OSID        string  `json:"os_id"`
	OSVersion   string  `json:"os_version"`
	Kernel      string  `json:"kernel"`
	Arch        string  `json:"arch"`
	CPUModel    string  `json:"cpu_model"`
	CPUCores    int     `json:"cpu_cores"`
	MemTotal    uint64  `json:"mem_total"`
	MemAvail    uint64  `json:"mem_available"`
	SwapTotal   uint64  `json:"swap_total"`
	SwapFree    uint64  `json:"swap_free"`
	DiskTotal   uint64  `json:"disk_total"`
	DiskUsed    uint64  `json:"disk_used"`
	DiskFree    uint64  `json:"disk_free"`
	Load1       float64 `json:"load1"`
	Load5       float64 `json:"load5"`
	Load15      float64 `json:"load15"`
	Uptime      uint64  `json:"uptime"`
	IPv4        string  `json:"ipv4"`
	IPv6        string  `json:"ipv6"`
	Timezone    string  `json:"timezone"`
	CPUUsage    float64 `json:"cpu_usage"`
	MemoryUsage float64 `json:"memory_usage"`
	DiskUsage   float64 `json:"disk_usage"`
}

// GetHostInfo reads static facts plus current memory/disk usage.
func GetHostInfo() HostInfo {
	host, _ := os.Hostname()
	h := HostInfo{
		Hostname: host,
		Arch:     runtime.GOARCH,
		CPUCores: runtime.NumCPU(),
		OS:       "Linux",
	}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		h.Kernel = strings.TrimSpace(string(b))
	}
	rel := parseKeyValueFile("/etc/os-release")
	h.OS = rel["PRETTY_NAME"]
	if h.OS == "" {
		h.OS = rel["NAME"]
	}
	h.OSID = rel["ID"]
	h.OSVersion = rel["VERSION_ID"]
	h.CPUModel = cpuModel()

	mem := readMemInfo()
	h.MemTotal = mem["MemTotal"]
	h.MemAvail = mem["MemAvailable"]
	if h.MemAvail == 0 {
		h.MemAvail = mem["MemFree"] + mem["Buffers"] + mem["Cached"]
	}
	h.SwapTotal = mem["SwapTotal"]
	h.SwapFree = mem["SwapFree"]
	if h.MemTotal > 0 {
		h.MemoryUsage = round1(100 * float64(h.MemTotal-h.MemAvail) / float64(h.MemTotal))
	}

	if total, free, err := diskUsage("/"); err == nil {
		h.DiskTotal, h.DiskFree = total, free
		h.DiskUsed = total - free
		if total > 0 {
			h.DiskUsage = round1(100 * float64(h.DiskUsed) / float64(total))
		}
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(b))
		if len(f) >= 3 {
			h.Load1, _ = strconv.ParseFloat(f[0], 64)
			h.Load5, _ = strconv.ParseFloat(f[1], 64)
			h.Load15, _ = strconv.ParseFloat(f[2], 64)
		}
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		f := strings.Fields(string(b))
		if len(f) > 0 {
			v, _ := strconv.ParseFloat(f[0], 64)
			h.Uptime = uint64(v)
		}
	}
	h.IPv4, h.IPv6 = primaryIPs()
	h.Timezone = time.Now().Location().String()
	if h.Timezone == "Local" || h.Timezone == "" {
		if b, err := os.ReadFile("/etc/timezone"); err == nil {
			h.Timezone = strings.TrimSpace(string(b))
		}
	}
	if b, err := os.ReadFile("/proc/stat"); err == nil {
		if c, ok := parseCPUSample(string(b)); ok && c.total > 0 {
			h.CPUUsage = 0
			_ = c
		}
	}
	return h
}

func cpuModel() string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "model name") || strings.HasPrefix(line, "Hardware") || strings.HasPrefix(line, "Processor") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				if v := strings.TrimSpace(parts[1]); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

func parseKeyValueFile(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		out[parts[0]] = strings.Trim(strings.TrimSpace(parts[1]), `"'`)
	}
	return out
}

func readMemInfo() map[string]uint64 {
	out := map[string]uint64{}
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		f := strings.Fields(parts[1])
		if len(f) == 0 {
			continue
		}
		v, _ := strconv.ParseUint(f[0], 10, 64)
		out[parts[0]] = v * 1024
	}
	return out
}

func diskUsage(path string) (total, free uint64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	total = st.Blocks * uint64(st.Bsize)
	free = st.Bavail * uint64(st.Bsize)
	return total, free, nil
}

func primaryIPs() (v4, v6 string) {
	// First choice: the address the host would use for outbound traffic.
	if c, err := net.DialTimeout("udp", "1.1.1.1:80", 300*time.Millisecond); err == nil {
		if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
			v4 = a.IP.String()
		}
		c.Close()
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLoopback() || ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			if ip4 := ipn.IP.To4(); ip4 != nil {
				if v4 == "" && ip4.IsGlobalUnicast() {
					v4 = ip4.String()
				}
			} else if v6 == "" && ipn.IP.IsGlobalUnicast() {
				v6 = ipn.IP.String()
			}
		}
	}
	return v4, v6
}

// PrimaryIPv4 exposes the detected server address for DNS defaults.
func PrimaryIPv4() string {
	v4, _ := primaryIPs()
	return v4
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}
