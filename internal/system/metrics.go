package system

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sample is one point in the in-memory metrics history.
type Sample struct {
	TS     int64   `json:"ts"`
	CPU    float64 `json:"cpu"`
	Memory float64 `json:"memory"`
	Disk   float64 `json:"disk"`
	Load1  float64 `json:"load1"`
	NetRx  uint64  `json:"net_rx"` // bytes/sec
	NetTx  uint64  `json:"net_tx"` // bytes/sec
}

type cpuTimes struct {
	idle, total uint64
}

func parseCPUSample(stat string) (cpuTimes, bool) {
	for _, line := range strings.Split(stat, "\n") {
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		f := strings.Fields(line)[1:]
		if len(f) < 4 {
			return cpuTimes{}, false
		}
		var vals []uint64
		for _, x := range f {
			v, _ := strconv.ParseUint(x, 10, 64)
			vals = append(vals, v)
		}
		var total uint64
		for _, v := range vals {
			total += v
		}
		idle := vals[3]
		if len(vals) > 4 {
			idle += vals[4] // iowait counts as idle for utilisation
		}
		return cpuTimes{idle: idle, total: total}, true
	}
	return cpuTimes{}, false
}

func readCPU() (cpuTimes, bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuTimes{}, false
	}
	return parseCPUSample(string(b))
}

func readNetBytes() (rx, tx uint64) {
	b, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		iface := strings.TrimSpace(parts[0])
		if iface == "lo" || strings.HasPrefix(iface, "docker") || strings.HasPrefix(iface, "br-") || strings.HasPrefix(iface, "veth") {
			continue
		}
		f := strings.Fields(parts[1])
		if len(f) >= 9 {
			r, _ := strconv.ParseUint(f[0], 10, 64)
			t, _ := strconv.ParseUint(f[8], 10, 64)
			rx += r
			tx += t
		}
	}
	return rx, tx
}

// Collector samples CPU, memory, disk and network into a bounded in-memory ring.
type Collector struct {
	mu        sync.Mutex
	prevCPU   cpuTimes
	hasCPU    bool
	prevRx    uint64
	prevTx    uint64
	prevNetAt time.Time
	history   []Sample
	max       int
}

// NewCollector returns a collector holding one hour of 5-second samples.
func NewCollector() *Collector {
	return &Collector{max: 720}
}

// Sample reads current metrics and appends them to the history.
func (c *Collector) Sample() Sample {
	c.mu.Lock()
	defer c.mu.Unlock()

	var cpuPct float64
	cur, ok := readCPU()
	if ok && c.hasCPU {
		dt := cur.total - c.prevCPU.total
		di := cur.idle - c.prevCPU.idle
		if dt > 0 {
			cpuPct = 100 * float64(dt-di) / float64(dt)
			if cpuPct < 0 {
				cpuPct = 0
			}
			if cpuPct > 100 {
				cpuPct = 100
			}
		}
	} else if ok {
		// First call: take a short second reading so the gauge is meaningful.
		time.Sleep(100 * time.Millisecond)
		if next, ok2 := readCPU(); ok2 {
			dt := next.total - cur.total
			di := next.idle - cur.idle
			if dt > 0 {
				cpuPct = 100 * float64(dt-di) / float64(dt)
			}
			cur = next
		}
	}
	if ok {
		c.prevCPU, c.hasCPU = cur, true
	}

	nowT := time.Now()
	var rxRate, txRate uint64
	rx, tx := readNetBytes()
	if !c.prevNetAt.IsZero() {
		secs := nowT.Sub(c.prevNetAt).Seconds()
		if secs > 0.2 {
			if rx >= c.prevRx {
				rxRate = uint64(float64(rx-c.prevRx) / secs)
			}
			if tx >= c.prevTx {
				txRate = uint64(float64(tx-c.prevTx) / secs)
			}
		}
	}
	c.prevRx, c.prevTx, c.prevNetAt = rx, tx, nowT

	host := GetHostInfo()
	s := Sample{
		TS:     nowT.Unix(),
		CPU:    round1(cpuPct),
		Memory: host.MemoryUsage,
		Disk:   host.DiskUsage,
		Load1:  host.Load1,
		NetRx:  rxRate,
		NetTx:  txRate,
	}
	c.history = append(c.history, s)
	if len(c.history) > c.max {
		c.history = append([]Sample(nil), c.history[len(c.history)-c.max:]...)
	}
	return s
}

// Latest returns the most recent sample, taking one if history is empty.
func (c *Collector) Latest() Sample {
	c.mu.Lock()
	if n := len(c.history); n > 0 {
		s := c.history[n-1]
		c.mu.Unlock()
		return s
	}
	c.mu.Unlock()
	return c.Sample()
}

// History returns a copy of the sampled history.
func (c *Collector) History() []Sample {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Sample(nil), c.history...)
}

// Run samples every interval until ctx is cancelled.
func (c *Collector) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	c.Sample()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.Sample()
		}
	}
}
