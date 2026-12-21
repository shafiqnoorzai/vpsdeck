package system

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Runner is the single seam through which VPSDeck executes host commands.
// Keeping it behind an interface makes the integrations testable without
// touching the real machine.
type Runner interface {
	Run(ctx context.Context, stdin string, env []string, name string, args ...string) (stdout, stderr []byte, err error)
	LookPath(file string) (string, error)
}

// LocalRunner executes commands directly on the host without a shell.
type LocalRunner struct{}

func (LocalRunner) Run(ctx context.Context, stdin string, env []string, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return out.Bytes(), errBuf.Bytes(), err
}

func (LocalRunner) LookPath(file string) (string, error) { return exec.LookPath(file) }

// WithTimeout derives a context with a bounded execution window.
func WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	if d <= 0 {
		d = 30 * time.Second
	}
	return context.WithTimeout(parent, d)
}

// CommandError formats a failed command into an operator-friendly message.
func CommandError(name string, stderr []byte, err error) string {
	msg := strings.TrimSpace(string(stderr))
	if msg == "" {
		msg = err.Error()
	}
	if len(msg) > 1200 {
		msg = msg[:1200] + "…"
	}
	return fmt.Sprintf("%s failed: %s", name, msg)
}
