package system

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type nopRunner struct {
	lastName string
	lastArgs []string
}

func (n *nopRunner) Run(ctx context.Context, stdin string, env []string, name string, args ...string) ([]byte, []byte, error) {
	n.lastName, n.lastArgs = name, args
	return nil, nil, errors.New("not used")
}
func (n *nopRunner) LookPath(file string) (string, error) { return "", errors.New("not found") }

func TestParseCPUSample(t *testing.T) {
	c, ok := parseCPUSample("cpu  100 20 50 850 10 0 0 0 0 0\ncpu0 1 2 3 4\n")
	if !ok {
		t.Fatal("parseCPUSample failed")
	}
	if c.idle != 860 || c.total != 1030 {
		t.Errorf("parseCPUSample = %+v, want idle=860 total=1030", c)
	}
	if _, ok := parseCPUSample("not a cpu line\n"); ok {
		t.Error("invalid stat should not parse")
	}
}

func TestGetHostInfoReadsRealHost(t *testing.T) {
	h := GetHostInfo()
	if h.Hostname == "" || h.OS == "" || h.CPUCores == 0 {
		t.Errorf("basic host info missing: %+v", h)
	}
	if h.MemTotal == 0 || h.DiskTotal == 0 {
		t.Errorf("memory/disk totals missing: %+v", h)
	}
	if h.MemoryUsage < 0 || h.MemoryUsage > 100 || h.DiskUsage < 0 || h.DiskUsage > 100 {
		t.Errorf("usage percentages out of range: %+v", h)
	}
	if h.Uptime == 0 {
		t.Errorf("uptime should be > 0")
	}
}

func TestCollectorHistory(t *testing.T) {
	c := NewCollector()
	c.max = 3
	s1 := c.Sample()
	s2 := c.Sample()
	hist := c.History()
	if len(hist) != 2 {
		t.Fatalf("history length = %d, want 2", len(hist))
	}
	if hist[1].TS < hist[0].TS {
		t.Errorf("timestamps not ordered")
	}
	for _, s := range append(hist, s1, s2) {
		if s.CPU < 0 || s.CPU > 100 || s.Memory < 0 || s.Memory > 100 || s.Disk < 0 || s.Disk > 100 {
			t.Errorf("sample out of range: %+v", s)
		}
	}
	if latest := c.Latest(); latest.TS != hist[1].TS && latest.TS < hist[1].TS {
		t.Errorf("Latest returned an older sample")
	}
	for i := 0; i < 5; i++ {
		c.Sample()
	}
	if len(c.History()) != 3 {
		t.Errorf("history ring should cap at 3, got %d", len(c.History()))
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		c.Run(ctx, 10*time.Millisecond)
		close(done)
	}()
	time.Sleep(35 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Collector.Run did not stop after cancel")
	}
}

func TestServiceControlValidation(t *testing.T) {
	r := &nopRunner{}
	if _, err := ControlService(context.Background(), r, "vpsdeck", "restart"); err == nil {
		t.Error("vpsdeck service must not be controllable from inside the panel")
	}
	if _, err := ControlService(context.Background(), r, "caddy", "explode"); err == nil {
		t.Error("unsupported service action accepted")
	}
	if r.lastName != "" {
		t.Error("invalid service action must not invoke systemctl")
	}
	if _, err := ControlService(context.Background(), r, "caddy", "restart"); err == nil {
		t.Error("runner failure should surface as error")
	}
	if r.lastName != "systemctl" || strings.Join(r.lastArgs, " ") != "restart caddy" {
		t.Errorf("unexpected command: %s %v", r.lastName, r.lastArgs)
	}
}

func TestCommandErrorFormatting(t *testing.T) {
	msg := CommandError("docker run", []byte("  boom  \n"), errors.New("exit status 1"))
	if msg != "docker run failed: boom" {
		t.Errorf("CommandError = %q", msg)
	}
	msg = CommandError("x", nil, errors.New("exit status 2"))
	if msg != "x failed: exit status 2" {
		t.Errorf("CommandError fallback = %q", msg)
	}
	if round1(12.34) != 12.3 || round1(12.36) != 12.4 {
		t.Error("round1 wrong")
	}
}
