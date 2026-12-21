package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func joined(args []string) string { return strings.Join(args, " ") }

func TestParseDockerSize(t *testing.T) {
	cases := map[string]uint64{
		"8.75MiB":      8*1<<20 + 3*1<<18,
		"1GiB":         1 << 30,
		"512kB":        512000,
		"1.5GB":        1500000000,
		"123B":         123,
		"4096":         4096,
		"N/A":          0,
		"2.5MiB":       2*1<<20 + 512*1<<10,
		"10KiB":        10 << 10,
		"256KiB":       256 << 10,
		"1.2MiB / 3Gi": 0, // malformed single value never panics
	}
	for in, want := range cases {
		got := parseDockerSize(in)
		// allow small float rounding differences for unit inputs
		if in == "8.75MiB" || in == "2.5MiB" || in == "1.5GB" || in == "10KiB" {
			diff := int64(got) - int64(want)
			if diff < 0 {
				diff = -diff
			}
			if diff > 4 {
				t.Errorf("parseDockerSize(%q) = %d, want ~%d", in, got, want)
			}
			continue
		}
		if got != want {
			t.Errorf("parseDockerSize(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestDockerOverviewParsesRealFormat(t *testing.T) {
	fullID := strings.Repeat("a", 64)
	r := &fakeRunner{}
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		j := joined(args)
		switch {
		case strings.HasPrefix(j, "version"):
			return []byte("26.1.5\n"), nil, nil
		case strings.HasPrefix(j, "ps -a"):
			return []byte(`{"ID":"` + fullID + `","Names":"web","Image":"nginx:alpine","State":"running","Status":"Up 2 hours","Ports":"0.0.0.0:8080->80/tcp","Labels":"com.docker.compose.project=shop,com.docker.compose.service=web"}` + "\n" +
				`{"ID":"bbbb","Names":"old","Image":"redis:7","State":"exited","Status":"Exited (0)","Ports":"","Labels":""}` + "\n"), nil, nil
		case strings.HasPrefix(j, "stats"):
			return []byte(`{"ID":"aaaaaaaaaaaa","Container":"aaaaaaaaaaaa","Name":"web","CPUPerc":"1.50%","MemPerc":"2.25%","MemUsage":"10MiB / 1GiB","NetIO":"0B / 0B","BlockIO":"0B / 0B","PIDs":"3"}` + "\n"), nil, nil
		case strings.HasPrefix(j, "images"):
			return []byte(`{"ID":"abc123","Repository":"nginx","Tag":"alpine","Size":"12MB","CreatedAt":"2026-12-01 10:00:00 +0000 UTC","Digest":"<none>"}` + "\n"), nil, nil
		case strings.HasPrefix(j, "volume ls"):
			return []byte(`{"Name":"pgdata","Driver":"local","Mountpoint":"/var/lib/docker/volumes/pgdata/_data","Scope":"local"}` + "\n"), nil, nil
		case strings.HasPrefix(j, "network ls"):
			return []byte(`{"ID":"net1","Name":"bridge","Driver":"bridge","Scope":"local","IPv6":"false","Internal":"false"}` + "\n"), nil, nil
		case strings.HasPrefix(j, "compose ls"):
			return []byte(`[{"Name":"shop","Status":"running(1)","ConfigFiles":"/srv/shop/compose.yaml"}]`), nil, nil
		}
		return nil, nil, nil
	}
	d := &Docker{Bin: "docker", DataDir: t.TempDir(), Runner: r}
	ov := d.Overview(context.Background())
	if !ov.Available || ov.Version != "26.1.5" {
		t.Fatalf("docker availability/version wrong: %+v", ov)
	}
	if len(ov.Containers) != 2 || len(ov.Images) != 1 || len(ov.Volumes) != 1 || len(ov.Networks) != 1 || len(ov.Compose) != 1 {
		t.Fatalf("unexpected overview counts: %+v", ov)
	}
	web := ov.Containers[0]
	if web.Name != "web" || web.ComposeProject != "shop" || web.CPUPercent != 1.5 || web.MemPercent != 2.25 || web.MemBytes != 10<<20 || web.MemLimit != 1<<30 {
		t.Errorf("container stats/labels not merged: %+v", web)
	}
	if ov.Containers[1].State != "exited" || len(ov.Containers[1].Labels) != 0 {
		t.Errorf("exited container parsed wrong: %+v", ov.Containers[1])
	}
}

func TestContainerCountsAndLogs(t *testing.T) {
	r := &fakeRunner{}
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		j := joined(args)
		switch {
		case j == "ps -aq":
			return []byte("a\nb\nc\n\n"), nil, nil
		case j == "ps -q":
			return []byte("a\nb\n"), nil, nil
		case strings.HasPrefix(j, "logs"):
			return []byte("line one\n"), []byte("line two\n"), nil
		}
		return nil, nil, nil
	}
	d := &Docker{Bin: "docker", DataDir: t.TempDir(), Runner: r}
	total, running := d.ContainerCounts(context.Background())
	if total != 3 || running != 2 {
		t.Fatalf("counts = %d,%d; want 3,2", total, running)
	}
	out, err := d.Logs(context.Background(), "web", 5000)
	if err != nil || out != "line one\nline two\n" {
		t.Fatalf("logs = %q, err %v", out, err)
	}
	if c := r.findCall("logs", "web"); c == nil || !strings.Contains(joined(c.args), "--tail 2000") {
		t.Errorf("logs tail should be clamped to 2000, got %+v", c)
	}
	if _, err := d.Logs(context.Background(), "--help", 10); err == nil {
		t.Error("option-like container reference must be rejected")
	}
}

func TestCreateContainerValidationAndArguments(t *testing.T) {
	r := &fakeRunner{}
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		return []byte("containerid123\n"), nil, nil
	}
	d := &Docker{Bin: "docker", DataDir: t.TempDir(), Runner: r}
	req := CreateContainerRequest{
		Name: "web", Image: "nginx:alpine", Restart: "unless-stopped", Hostname: "web-1", Network: "appnet",
		Ports:   []string{"8080:80", "127.0.0.1:8443:443/tcp"},
		Volumes: []string{"site-data:/usr/share/nginx/html:ro"},
		Env:     []EnvVar{{Key: "TZ", Value: "UTC"}, {Key: "GREETING", Value: "hello world; rm -rf /"}},
		Command: []string{"nginx", "-g", "daemon off;"},
	}
	id, err := d.CreateContainer(context.Background(), req)
	if err != nil || id != "containerid123" {
		t.Fatalf("CreateContainer: id=%q err=%v", id, err)
	}
	c := r.findCall("run")
	if c == nil {
		t.Fatal("docker run was not invoked")
	}
	j := joined(c.args)
	for _, want := range []string{"run -d --restart unless-stopped --name web --hostname web-1 -p 8080:80 -p 127.0.0.1:8443:443/tcp -v site-data:/usr/share/nginx/html:ro -e TZ=UTC -e GREETING=hello world; rm -rf / --network appnet nginx:alpine nginx -g daemon off;"} {
		if !strings.Contains(j, want) {
			t.Errorf("docker args missing %q:\n%s", want, j)
		}
	}
	// Every argument is a separate argv element: no shell interpretation of the env value.
	foundEnv := false
	for i, a := range c.args {
		if a == "-e" && i+1 < len(c.args) && c.args[i+1] == "GREETING=hello world; rm -rf /" {
			foundEnv = true
		}
	}
	if !foundEnv {
		t.Errorf("env value was not passed as one argv element: %#v", c.args)
	}

	bad := []CreateContainerRequest{
		{Image: "nginx", Ports: []string{"8080"}},
		{Image: "nginx", Ports: []string{"99999:80"}},
		{Image: "nginx", Env: []EnvVar{{Key: "BAD KEY", Value: "x"}}},
		{Image: "--privileged"},
		{Image: "nginx; rm -rf /"},
		{Image: "nginx", Volumes: []string{"--privileged"}},
		{Image: "nginx", Name: "-bad"},
		{Image: "nginx", Restart: "sometimes"},
		{Image: "nginx", Network: "bad network"},
		{Image: "nginx", Hostname: "bad host"},
	}
	before := len(r.Calls())
	for i, b := range bad {
		if _, err := d.CreateContainer(context.Background(), b); err == nil {
			t.Errorf("bad request %d (%+v) was accepted", i, b)
		}
	}
	if len(r.Calls()) != before {
		t.Errorf("invalid requests must not invoke docker")
	}
}

func TestDockerActionsAndPullValidateRefs(t *testing.T) {
	r := &fakeRunner{}
	d := &Docker{Bin: "docker", DataDir: t.TempDir(), Runner: r}
	if err := d.ContainerAction(context.Background(), "web", "restart"); err != nil {
		t.Fatal(err)
	}
	if c := r.findCall("restart", "web"); c == nil {
		t.Error("restart not invoked")
	}
	if err := d.ContainerAction(context.Background(), "web", "exec"); err == nil {
		t.Error("unsupported action accepted")
	}
	if err := d.ContainerAction(context.Background(), "web", "start"); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveContainer(context.Background(), "web", true); err != nil {
		t.Fatal(err)
	}
	if c := r.findCall("rm", "-f", "web"); c == nil {
		t.Error("force remove not invoked")
	}
	if _, err := d.PullImage(context.Background(), "nginx:alpine"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.PullImage(context.Background(), "bad image"); err == nil {
		t.Error("image with space accepted")
	}
	if err := d.CreateVolume(context.Background(), "data_1"); err != nil {
		t.Fatal(err)
	}
	if err := d.CreateVolume(context.Background(), "../escape"); err == nil {
		t.Error("bad volume name accepted")
	}
	if err := d.CreateNetwork(context.Background(), "app-net"); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveNetwork(context.Background(), "-bad"); err == nil {
		t.Error("bad network ref accepted")
	}
}

func TestDeployComposeDryRunAndEdits(t *testing.T) {
	r := &fakeRunner{}
	dir := t.TempDir()
	d := &Docker{Bin: "docker", DataDir: dir, DryRun: true, Runner: r}
	yaml := "services:\n  web:\n    image: nginx:alpine\n"
	stack, err := d.DeployCompose(context.Background(), "My-Stack", yaml)
	if err != nil {
		t.Fatalf("DeployCompose: %v", err)
	}
	if stack.Slug != "my-stack" {
		t.Errorf("stack slug should be normalized, got %+v", stack)
	}
	if _, err := d.DeployCompose(context.Background(), "bad name", yaml); err == nil {
		t.Error("stack name with a space should be rejected")
	}
	if !stack.Managed || stack.Slug != "my-stack" || stack.Name != "vpsdeck-my-stack" {
		t.Errorf("unexpected stack: %+v", stack)
	}
	file := filepath.Join(dir, "stacks", "my-stack", "docker-compose.yml")
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("compose file missing: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("compose file permissions = %o, want 600", info.Mode().Perm())
	}
	if c := r.findCall("compose", "-p", "vpsdeck-my-stack", "config", "-q"); c == nil {
		t.Errorf("compose config validation not invoked")
	}
	for _, c := range r.Calls() {
		if strings.Contains(joined(c.args), " up ") {
			t.Errorf("dry-run must not start the stack: %v", c.args)
		}
	}
	got, err := d.ComposeYAML("my-stack")
	if err != nil || !strings.Contains(got, "nginx:alpine") {
		t.Errorf("ComposeYAML = %q, %v", got, err)
	}
	// Invalid YAML is reported by `docker compose config`; the previous file is restored.
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		if strings.Contains(joined(args), "config -q") {
			return nil, []byte("yaml: line 1: did not find expected key"), errors.New("exit status 1")
		}
		return nil, nil, nil
	}
	if _, err := d.DeployCompose(context.Background(), "my-stack", "services: ["); err == nil || !strings.Contains(err.Error(), "did not find expected key") {
		t.Fatalf("expected validation error, got %v", err)
	}
	after, _ := d.ComposeYAML("my-stack")
	if !strings.Contains(after, "nginx:alpine") {
		t.Errorf("previous compose YAML was not restored:\n%s", after)
	}
}

func TestInspectParsesContainerDetails(t *testing.T) {
	raw := []map[string]any{
		{
			"Id": "abc", "Name": "/demo", "Created": "2026-12-01T10:00:00Z",
			"State":      map[string]any{"Status": "running", "Running": true, "ExitCode": 0, "StartedAt": "2026-12-01T10:00:01Z"},
			"Config":     map[string]any{"Image": "nginx:alpine", "Env": []string{"A=1", "SECRET=x"}, "Cmd": []string{"nginx"}, "Labels": map[string]string{"k": "v"}},
			"HostConfig": map[string]any{"RestartPolicy": map[string]any{"Name": "unless-stopped"}},
			"Mounts":     []map[string]any{{"Type": "volume", "Name": "data", "Source": "/var/lib/docker/volumes/data/_data", "Destination": "/data", "RW": true}},
			"NetworkSettings": map[string]any{
				"Ports":    map[string]any{"80/tcp": []map[string]any{{"HostIp": "0.0.0.0", "HostPort": "8080"}}},
				"Networks": map[string]any{"bridge": map[string]any{"IPAddress": "172.17.0.2"}},
			},
		},
	}
	out, _ := json.Marshal(raw)
	r := &fakeRunner{runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) { return out, nil, nil }}
	d := &Docker{Bin: "docker", DataDir: t.TempDir(), Runner: r}
	det, err := d.Inspect(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if det.Name != "demo" || det.Image != "nginx:alpine" || det.Ports["80/tcp"] != "0.0.0.0:8080" || len(det.Mounts) != 1 || det.Networks[0] != "bridge (172.17.0.2)" {
		t.Errorf("unexpected detail: %+v", det)
	}
	if len(det.Env) != 2 || det.RestartPolicy != "unless-stopped" || det.Labels["k"] != "v" {
		t.Errorf("env/labels/restart not decoded: %+v", det)
	}
}
