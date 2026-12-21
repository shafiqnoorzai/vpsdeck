package integrations

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

type runnerCall struct {
	name  string
	args  []string
	stdin string
	env   []string
}

type fakeRunner struct {
	mu     sync.Mutex
	calls  []runnerCall
	lookFn func(string) (string, error)
	runFn  func(ctx context.Context, name string, args []string) (stdout, stderr []byte, err error)
}

func (f *fakeRunner) Run(ctx context.Context, stdin string, env []string, name string, args ...string) ([]byte, []byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, runnerCall{name: name, args: append([]string(nil), args...), stdin: stdin, env: append([]string(nil), env...)})
	f.mu.Unlock()
	if f.runFn != nil {
		return f.runFn(ctx, name, args)
	}
	return nil, nil, nil
}

func (f *fakeRunner) LookPath(file string) (string, error) {
	if f.lookFn != nil {
		return f.lookFn(file)
	}
	return "/usr/bin/" + file, nil
}

func (f *fakeRunner) Calls() []runnerCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]runnerCall(nil), f.calls...)
}

func (f *fakeRunner) findCall(substr ...string) *runnerCall {
	for _, c := range f.Calls() {
		joined := c.name + " " + strings.Join(c.args, " ")
		ok := true
		for _, s := range substr {
			if !strings.Contains(joined, s) {
				ok = false
				break
			}
		}
		if ok {
			cc := c
			return &cc
		}
	}
	return nil
}

func fakeErr(name string, stderr string) error {
	return fmt.Errorf("%s failed: %s", name, stderr)
}
