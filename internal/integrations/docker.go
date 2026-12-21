package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

// Docker wraps the Docker CLI with strict argument validation. Nothing here
// goes through a shell, so container names, images and env values cannot be
// interpreted as commands.
type Docker struct {
	Bin     string
	DataDir string
	DryRun  bool
	Runner  system.Runner
}

// Container is a row in the containers view.
type Container struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Image          string            `json:"image"`
	State          string            `json:"state"`
	Status         string            `json:"status"`
	Ports          string            `json:"ports"`
	CreatedAt      string            `json:"created_at"`
	Mounts         string            `json:"mounts"`
	Networks       string            `json:"networks"`
	ComposeProject string            `json:"compose_project"`
	Labels         map[string]string `json:"labels"`
	CPUPercent     float64           `json:"cpu_percent"`
	MemPercent     float64           `json:"mem_percent"`
	MemUsage       string            `json:"mem_usage"`
	MemBytes       uint64            `json:"mem_bytes"`
	MemLimit       uint64            `json:"mem_limit"`
}

// Image is a local Docker image.
type Image struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Size       string `json:"size"`
	CreatedAt  string `json:"created_at"`
	Digest     string `json:"digest"`
}

// Volume is a Docker volume.
type Volume struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Mountpoint string `json:"mountpoint"`
	Scope      string `json:"scope"`
	CreatedAt  string `json:"created_at"`
}

// Network is a Docker network.
type Network struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Driver    string `json:"driver"`
	Scope     string `json:"scope"`
	IPv6      string `json:"ipv6"`
	Internal  string `json:"internal"`
	CreatedAt string `json:"created_at"`
}

// ComposeStack is a Compose project known to Docker or created by VPSDeck.
type ComposeStack struct {
	Name        string `json:"name"`
	Slug        string `json:"slug,omitempty"`
	Status      string `json:"status"`
	ConfigFiles string `json:"config_files"`
	Managed     bool   `json:"managed"`
}

// DockerOverview aggregates everything the Docker page needs.
type DockerOverview struct {
	Available  bool           `json:"available"`
	Version    string         `json:"version"`
	Error      string         `json:"error,omitempty"`
	Containers []Container    `json:"containers"`
	Images     []Image        `json:"images"`
	Volumes    []Volume       `json:"volumes"`
	Networks   []Network      `json:"networks"`
	Compose    []ComposeStack `json:"compose"`
}

// ContainerDetail is a compact inspect view.
type ContainerDetail struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Image         string            `json:"image"`
	Created       string            `json:"created"`
	State         string            `json:"state"`
	Status        string            `json:"status"`
	StartedAt     string            `json:"started_at"`
	FinishedAt    string            `json:"finished_at"`
	ExitCode      int               `json:"exit_code"`
	RestartPolicy string            `json:"restart_policy"`
	Env           []string          `json:"env"`
	Cmd           []string          `json:"cmd"`
	WorkingDir    string            `json:"working_dir"`
	Ports         map[string]string `json:"ports"`
	Mounts        []string          `json:"mounts"`
	Networks      []string          `json:"networks"`
	Labels        map[string]string `json:"labels"`
}

// EnvVar is a key/value pair passed to a new container.
type EnvVar struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// CreateContainerRequest is the payload accepted by CreateContainer.
type CreateContainerRequest struct {
	Name     string   `json:"name"`
	Image    string   `json:"image"`
	Ports    []string `json:"ports"`
	Env      []EnvVar `json:"env"`
	Volumes  []string `json:"volumes"`
	Restart  string   `json:"restart"`
	Command  []string `json:"command"`
	Network  string   `json:"network"`
	Hostname string   `json:"hostname"`
}

var (
	containerRefRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	imageRe        = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,255}$`)
	portRe         = regexp.MustCompile(`^(?:(?:[0-9.]+):)?(\d{1,5}):(\d{1,5})(?:/(?:tcp|udp))?$`)
	envKeyRe       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	hostnameRe     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]{0,252}$`)
)

func (d *Docker) run(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, []byte, error) {
	cctx, cancel := system.WithTimeout(ctx, timeout)
	defer cancel()
	return d.Runner.Run(cctx, "", nil, name, args...)
}

func (d *Docker) docker(ctx context.Context, timeout time.Duration, args ...string) ([]byte, []byte, error) {
	return d.run(ctx, timeout, d.Bin, args...)
}

// Check returns the Docker server version when the daemon is reachable.
func (d *Docker) Check(ctx context.Context) (string, error) {
	out, stderr, err := d.docker(ctx, 6*time.Second, "version", "--format", "{{.Server.Version}}")
	if err != nil {
		return "", fmt.Errorf("%s", system.CommandError("docker", stderr, err))
	}
	return strings.TrimSpace(string(out)), nil
}

// ContainerCounts returns the total and running container counts for the dashboard.
func (d *Docker) ContainerCounts(ctx context.Context) (total, running int) {
	if out, _, err := d.docker(ctx, 4*time.Second, "ps", "-aq"); err == nil {
		total = countLines(out)
	}
	if out, _, err := d.docker(ctx, 4*time.Second, "ps", "-q"); err == nil {
		running = countLines(out)
	}
	return total, running
}

func countLines(b []byte) int {
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

// Overview collects containers, images, volumes, networks and compose projects.
func (d *Docker) Overview(ctx context.Context) DockerOverview {
	ov := DockerOverview{
		Containers: []Container{}, Images: []Image{}, Volumes: []Volume{}, Networks: []Network{}, Compose: []ComposeStack{},
	}
	version, err := d.Check(ctx)
	if err != nil {
		ov.Error = err.Error()
		return ov
	}
	ov.Available = true
	ov.Version = version

	if out, _, err := d.docker(ctx, 15*time.Second, "ps", "-a", "--no-trunc", "--format", "{{json .}}"); err == nil {
		stats := d.stats(ctx)
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var raw map[string]string
			if json.Unmarshal([]byte(line), &raw) != nil {
				continue
			}
			c := Container{
				ID: raw["ID"], Name: strings.TrimPrefix(raw["Names"], "/"), Image: raw["Image"], State: strings.ToLower(raw["State"]),
				Status: raw["Status"], Ports: raw["Ports"], CreatedAt: raw["CreatedAt"], Mounts: raw["Mounts"], Networks: raw["Networks"],
				Labels: map[string]string{},
			}
			for _, kv := range strings.Split(raw["Labels"], ",") {
				if k, v, ok := strings.Cut(kv, "="); ok {
					c.Labels[k] = v
				}
			}
			c.ComposeProject = c.Labels["com.docker.compose.project"]
			// docker stats reports short ids, while `docker ps --no-trunc` returns full ids;
			// fall back to the container name which is unique on a Docker host.
			st, ok := stats[c.ID]
			if !ok {
				st, ok = stats[c.Name]
			}
			if ok {
				c.CPUPercent = st.CPUPercent
				c.MemPercent = st.MemPercent
				c.MemUsage = st.MemUsage
				c.MemBytes = st.MemBytes
				c.MemLimit = st.MemLimit
			}
			ov.Containers = append(ov.Containers, c)
		}
	}
	if out, _, err := d.docker(ctx, 15*time.Second, "images", "--format", "{{json .}}"); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var raw map[string]string
			if json.Unmarshal([]byte(line), &raw) != nil {
				continue
			}
			ov.Images = append(ov.Images, Image{
				ID: raw["ID"], Repository: raw["Repository"], Tag: raw["Tag"], Size: raw["Size"], CreatedAt: raw["CreatedAt"], Digest: raw["Digest"],
			})
		}
	}
	if out, _, err := d.docker(ctx, 15*time.Second, "volume", "ls", "--format", "{{json .}}"); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var raw map[string]string
			if json.Unmarshal([]byte(line), &raw) != nil {
				continue
			}
			ov.Volumes = append(ov.Volumes, Volume{
				Name: raw["Name"], Driver: raw["Driver"], Mountpoint: raw["Mountpoint"], Scope: raw["Scope"],
			})
		}
	}
	if out, _, err := d.docker(ctx, 15*time.Second, "network", "ls", "--format", "{{json .}}"); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var raw map[string]string
			if json.Unmarshal([]byte(line), &raw) != nil {
				continue
			}
			ov.Networks = append(ov.Networks, Network{
				ID: raw["ID"], Name: raw["Name"], Driver: raw["Driver"], Scope: raw["Scope"], IPv6: raw["IPv6"], Internal: raw["Internal"], CreatedAt: raw["CreatedAt"],
			})
		}
	}
	ov.Compose = d.listCompose(ctx)
	return ov
}

type containerStat struct {
	CPUPercent float64
	MemPercent float64
	MemUsage   string
	MemBytes   uint64
	MemLimit   uint64
}

func (d *Docker) stats(ctx context.Context) map[string]containerStat {
	out, _, err := d.docker(ctx, 8*time.Second, "stats", "--no-stream", "--format", "{{json .}}")
	if err != nil {
		return nil
	}
	res := map[string]containerStat{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var raw map[string]string
		if json.Unmarshal([]byte(line), &raw) != nil {
			continue
		}
		st := containerStat{}
		st.CPUPercent, _ = strconv.ParseFloat(strings.TrimSuffix(raw["CPUPerc"], "%"), 64)
		st.MemPercent, _ = strconv.ParseFloat(strings.TrimSuffix(raw["MemPerc"], "%"), 64)
		st.MemUsage = raw["MemUsage"]
		parts := strings.Split(raw["MemUsage"], "/")
		if len(parts) == 2 {
			st.MemBytes = parseDockerSize(strings.TrimSpace(parts[0]))
			st.MemLimit = parseDockerSize(strings.TrimSpace(parts[1]))
		}
		res[raw["ID"]] = st
		res[raw["Container"]] = st
		if raw["Name"] != "" {
			res[raw["Name"]] = st
		}
	}
	return res
}

func parseDockerSize(s string) uint64 {
	s = strings.TrimSpace(s)
	units := []struct {
		suffix string
		mult   float64
	}{
		{"GiB", 1 << 30}, {"GB", 1e9}, {"MiB", 1 << 20}, {"MB", 1e6}, {"KiB", 1 << 10}, {"kB", 1e3}, {"B", 1},
	}
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			v, _ := strconv.ParseFloat(strings.TrimSuffix(s, u.suffix), 64)
			return uint64(v * u.mult)
		}
	}
	// Docker also emits plain byte counts in some versions.
	v, _ := strconv.ParseUint(s, 10, 64)
	return v
}

func (d *Docker) listCompose(ctx context.Context) []ComposeStack {
	stacks := []ComposeStack{}
	seen := map[string]bool{}
	out, _, err := d.docker(ctx, 10*time.Second, "compose", "ls", "--all", "--format", "json")
	if err == nil {
		var raw []struct {
			Name        string `json:"Name"`
			Status      string `json:"Status"`
			ConfigFiles string `json:"ConfigFiles"`
		}
		if json.Unmarshal(out, &raw) == nil {
			for _, s := range raw {
				cs := ComposeStack{Name: s.Name, Status: s.Status, ConfigFiles: s.ConfigFiles}
				if slug, ok := strings.CutPrefix(s.Name, "vpsdeck-"); ok && IsValidSlug(slug) {
					if _, err := os.Stat(filepath.Join(d.DataDir, "stacks", slug, "docker-compose.yml")); err == nil {
						cs.Managed = true
						cs.Slug = slug
					}
				}
				seen[s.Name] = true
				stacks = append(stacks, cs)
			}
		}
	}
	// Include VPSDeck-managed stacks that have not been created yet.
	entries, _ := os.ReadDir(filepath.Join(d.DataDir, "stacks"))
	for _, e := range entries {
		if !e.IsDir() || !IsValidSlug(e.Name()) {
			continue
		}
		project := "vpsdeck-" + e.Name()
		if seen[project] {
			continue
		}
		if _, err := os.Stat(filepath.Join(d.DataDir, "stacks", e.Name(), "docker-compose.yml")); err != nil {
			continue
		}
		stacks = append(stacks, ComposeStack{
			Name: project, Slug: e.Name(), Status: "not created", ConfigFiles: filepath.Join(d.DataDir, "stacks", e.Name(), "docker-compose.yml"), Managed: true,
		})
	}
	sort.SliceStable(stacks, func(i, j int) bool {
		if stacks[i].Managed != stacks[j].Managed {
			return stacks[i].Managed
		}
		return stacks[i].Name < stacks[j].Name
	})
	return stacks
}

// ContainerAction runs a lifecycle verb against a container.
func (d *Docker) ContainerAction(ctx context.Context, ref, action string) error {
	if !containerRefRe.MatchString(ref) {
		return fmt.Errorf("invalid container reference")
	}
	allowed := map[string]bool{"start": true, "stop": true, "restart": true, "kill": true, "pause": true, "unpause": true}
	if !allowed[action] {
		return fmt.Errorf("unsupported container action %q", action)
	}
	args := []string{action}
	if action == "stop" {
		args = append(args, "-t", "10")
	}
	args = append(args, ref)
	_, stderr, err := d.docker(ctx, 35*time.Second, args...)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker "+action, stderr, err))
	}
	return nil
}

// RemoveContainer removes a container, optionally forcing a running one.
func (d *Docker) RemoveContainer(ctx context.Context, ref string, force bool) error {
	if !containerRefRe.MatchString(ref) {
		return fmt.Errorf("invalid container reference")
	}
	args := []string{"rm"}
	if force {
		args = append(args, "-f")
	}
	args = append(args, ref)
	_, stderr, err := d.docker(ctx, 35*time.Second, args...)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker rm", stderr, err))
	}
	return nil
}

// CreateContainer validates options and starts a detached container.
func (d *Docker) CreateContainer(ctx context.Context, req CreateContainerRequest) (string, error) {
	req.Name = strings.TrimSpace(req.Name)
	req.Image = strings.TrimSpace(req.Image)
	if !imageRe.MatchString(req.Image) {
		return "", fmt.Errorf("enter a valid image reference such as nginx:alpine")
	}
	if req.Name != "" && !containerRefRe.MatchString(req.Name) {
		return "", fmt.Errorf("container names may use letters, digits, dot, dash and underscore")
	}
	restart := strings.TrimSpace(req.Restart)
	if restart == "" {
		restart = "unless-stopped"
	}
	if !regexp.MustCompile(`^(no|always|unless-stopped|on-failure(:\d{1,3})?)$`).MatchString(restart) {
		return "", fmt.Errorf("invalid restart policy")
	}
	args := []string{"run", "-d", "--restart", restart}
	if req.Name != "" {
		args = append(args, "--name", req.Name)
	}
	if req.Hostname != "" {
		if !hostnameRe.MatchString(req.Hostname) {
			return "", fmt.Errorf("invalid hostname")
		}
		args = append(args, "--hostname", req.Hostname)
	}
	for _, p := range req.Ports {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		m := portRe.FindStringSubmatch(p)
		if m == nil {
			return "", fmt.Errorf("invalid port mapping %q (use host:container, for example 8080:80)", p)
		}
		hp, _ := strconv.Atoi(m[1])
		cp, _ := strconv.Atoi(m[2])
		if hp < 1 || hp > 65535 || cp < 1 || cp > 65535 {
			return "", fmt.Errorf("port numbers must be between 1 and 65535")
		}
		args = append(args, "-p", p)
	}
	for _, v := range req.Volumes {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if strings.HasPrefix(v, "-") || strings.ContainsAny(v, " \t\n\r\x00") {
			return "", fmt.Errorf("invalid volume mapping %q (use name:/path or /host/path:/path)", v)
		}
		args = append(args, "-v", v)
	}
	for _, e := range req.Env {
		if e.Key == "" && e.Value == "" {
			continue
		}
		if !envKeyRe.MatchString(e.Key) {
			return "", fmt.Errorf("invalid environment variable name %q", e.Key)
		}
		if strings.ContainsRune(e.Value, 0) {
			return "", fmt.Errorf("environment variable %s contains a NUL byte", e.Key)
		}
		args = append(args, "-e", e.Key+"="+e.Value)
	}
	if req.Network != "" {
		if !containerRefRe.MatchString(req.Network) {
			return "", fmt.Errorf("invalid network name")
		}
		args = append(args, "--network", req.Network)
	}
	args = append(args, req.Image)
	for _, c := range req.Command {
		if strings.ContainsRune(c, 0) {
			return "", fmt.Errorf("invalid command")
		}
		args = append(args, c)
	}
	out, stderr, err := d.docker(ctx, 5*time.Minute, args...)
	if err != nil {
		return "", fmt.Errorf("%s", system.CommandError("docker run", stderr, err))
	}
	return strings.TrimSpace(string(out)), nil
}

// Inspect returns a compact view of a container.
func (d *Docker) Inspect(ctx context.Context, ref string) (ContainerDetail, error) {
	if !containerRefRe.MatchString(ref) {
		return ContainerDetail{}, fmt.Errorf("invalid container reference")
	}
	out, stderr, err := d.docker(ctx, 15*time.Second, "inspect", ref)
	if err != nil {
		return ContainerDetail{}, fmt.Errorf("%s", system.CommandError("docker inspect", stderr, err))
	}
	var raw []struct {
		ID      string `json:"Id"`
		Name    string `json:"Name"`
		Created string `json:"Created"`
		State   struct {
			Status     string `json:"Status"`
			Running    bool   `json:"Running"`
			ExitCode   int    `json:"ExitCode"`
			StartedAt  string `json:"StartedAt"`
			FinishedAt string `json:"FinishedAt"`
		} `json:"State"`
		Config struct {
			Image      string            `json:"Image"`
			Env        []string          `json:"Env"`
			Cmd        []string          `json:"Cmd"`
			WorkingDir string            `json:"WorkingDir"`
			Labels     map[string]string `json:"Labels"`
		} `json:"Config"`
		HostConfig struct {
			RestartPolicy struct {
				Name string `json:"Name"`
			} `json:"RestartPolicy"`
		} `json:"HostConfig"`
		Mounts []struct {
			Type        string `json:"Type"`
			Name        string `json:"Name"`
			Source      string `json:"Source"`
			Destination string `json:"Destination"`
			RW          bool   `json:"RW"`
		} `json:"Mounts"`
		NetworkSettings struct {
			Networks map[string]struct {
				IPAddress string `json:"IPAddress"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	if err := json.Unmarshal(out, &raw); err != nil || len(raw) == 0 {
		return ContainerDetail{}, fmt.Errorf("could not parse docker inspect output")
	}
	c := raw[0]
	det := ContainerDetail{
		ID: c.ID, Name: strings.TrimPrefix(c.Name, "/"), Image: c.Config.Image, Created: c.Created,
		State: c.State.Status, Status: c.State.Status, StartedAt: c.State.StartedAt, FinishedAt: c.State.FinishedAt, ExitCode: c.State.ExitCode,
		RestartPolicy: c.HostConfig.RestartPolicy.Name, Env: c.Config.Env, Cmd: c.Config.Cmd, WorkingDir: c.Config.WorkingDir,
		Labels: c.Config.Labels, Ports: map[string]string{}, Mounts: []string{}, Networks: []string{},
	}
	if det.Env == nil {
		det.Env = []string{}
	}
	if det.Cmd == nil {
		det.Cmd = []string{}
	}
	if det.Labels == nil {
		det.Labels = map[string]string{}
	}
	for _, m := range raw[0].Mounts {
		src := m.Source
		if m.Name != "" {
			src = m.Name
		}
		mode := "rw"
		if !m.RW {
			mode = "ro"
		}
		det.Mounts = append(det.Mounts, fmt.Sprintf("%s → %s (%s)", src, m.Destination, mode))
	}
	// Decode ports separately because their map keys contain slashes and need explicit JSON tags.
	var portWire []struct {
		NetworkSettings struct {
			Ports map[string][]struct {
				HostIP   string `json:"HostIp"`
				HostPort string `json:"HostPort"`
			} `json:"Ports"`
			Networks map[string]struct {
				IPAddress string `json:"IPAddress"`
			} `json:"Networks"`
		} `json:"NetworkSettings"`
	}
	portMap := det.Ports
	if json.Unmarshal(out, &portWire) == nil && len(portWire) > 0 {
		for containerPort, binds := range portWire[0].NetworkSettings.Ports {
			for _, b := range binds {
				portMap[containerPort] = b.HostIP + ":" + b.HostPort
			}
		}
		for name, n := range portWire[0].NetworkSettings.Networks {
			if n.IPAddress != "" {
				det.Networks = append(det.Networks, name+" ("+n.IPAddress+")")
			} else {
				det.Networks = append(det.Networks, name)
			}
		}
	}
	det.Ports = portMap
	sort.Strings(det.Networks)
	return det, nil
}

// Logs returns the last tail lines of a container's stdout and stderr.
func (d *Docker) Logs(ctx context.Context, ref string, tail int) (string, error) {
	if !containerRefRe.MatchString(ref) {
		return "", fmt.Errorf("invalid container reference")
	}
	if tail <= 0 {
		tail = 200
	}
	if tail > 2000 {
		tail = 2000
	}
	out, stderr, err := d.docker(ctx, 15*time.Second, "logs", "--tail", strconv.Itoa(tail), "--timestamps", ref)
	if err != nil {
		return "", fmt.Errorf("%s", system.CommandError("docker logs", stderr, err))
	}
	text := string(out)
	if len(stderr) > 0 {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += string(stderr)
	}
	if len(text) > 300_000 {
		text = text[len(text)-300_000:]
	}
	return text, nil
}

// PullImage pulls an image from its registry.
func (d *Docker) PullImage(ctx context.Context, image string) (string, error) {
	image = strings.TrimSpace(image)
	if !imageRe.MatchString(image) {
		return "", fmt.Errorf("enter a valid image reference such as nginx:alpine")
	}
	out, stderr, err := d.docker(ctx, 8*time.Minute, "pull", image)
	if err != nil {
		return "", fmt.Errorf("%s", system.CommandError("docker pull", stderr, err))
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	return strings.Join(lines, "\n"), nil
}

// RemoveImage deletes a local image.
func (d *Docker) RemoveImage(ctx context.Context, ref string) error {
	if !imageRe.MatchString(ref) {
		return fmt.Errorf("invalid image reference")
	}
	_, stderr, err := d.docker(ctx, 90*time.Second, "rmi", ref)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker rmi", stderr, err))
	}
	return nil
}

// CreateVolume creates a named volume.
func (d *Docker) CreateVolume(ctx context.Context, name string) error {
	if !containerRefRe.MatchString(name) {
		return fmt.Errorf("volume names may use letters, digits, dot, dash and underscore")
	}
	_, stderr, err := d.docker(ctx, 20*time.Second, "volume", "create", name)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker volume create", stderr, err))
	}
	return nil
}

// RemoveVolume deletes an unused named volume.
func (d *Docker) RemoveVolume(ctx context.Context, name string) error {
	if !containerRefRe.MatchString(name) {
		return fmt.Errorf("invalid volume name")
	}
	_, stderr, err := d.docker(ctx, 25*time.Second, "volume", "rm", name)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker volume rm", stderr, err))
	}
	return nil
}

// CreateNetwork creates a bridge network.
func (d *Docker) CreateNetwork(ctx context.Context, name string) error {
	if !containerRefRe.MatchString(name) {
		return fmt.Errorf("network names may use letters, digits, dot, dash and underscore")
	}
	_, stderr, err := d.docker(ctx, 20*time.Second, "network", "create", name)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker network create", stderr, err))
	}
	return nil
}

// RemoveNetwork deletes a network by id or name.
func (d *Docker) RemoveNetwork(ctx context.Context, id string) error {
	if !containerRefRe.MatchString(id) {
		return fmt.Errorf("invalid network reference")
	}
	_, stderr, err := d.docker(ctx, 25*time.Second, "network", "rm", id)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker network rm", stderr, err))
	}
	return nil
}

// ComposeDir returns the folder holding a managed stack.
func (d *Docker) ComposeDir(slug string) string {
	return filepath.Join(d.DataDir, "stacks", slug, "docker-compose.yml")
}

// DeployCompose validates a Compose file and brings the stack up.
func (d *Docker) DeployCompose(ctx context.Context, slug, yamlText string) (ComposeStack, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if !IsValidSlug(slug) {
		return ComposeStack{}, fmt.Errorf("stack name must be 2-31 lowercase letters, digits, dash or underscore")
	}
	yamlText = strings.TrimSpace(yamlText)
	if yamlText == "" {
		return ComposeStack{}, fmt.Errorf("compose YAML is required")
	}
	if len(yamlText) > 256*1024 {
		return ComposeStack{}, fmt.Errorf("compose file is too large (256 KB maximum)")
	}
	if strings.ContainsRune(yamlText, 0) {
		return ComposeStack{}, fmt.Errorf("compose file contains invalid bytes")
	}
	file := d.ComposeDir(slug)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return ComposeStack{}, err
	}
	old, oldErr := os.ReadFile(file)
	if err := os.WriteFile(file, []byte(yamlText+"\n"), 0o600); err != nil {
		return ComposeStack{}, err
	}
	rollback := func() {
		if oldErr == nil {
			_ = os.WriteFile(file, old, 0o600)
		} else {
			_ = os.Remove(file)
			_ = os.Remove(filepath.Dir(file))
		}
	}
	project := "vpsdeck-" + slug
	if _, stderr, err := d.docker(ctx, 30*time.Second, "compose", "-p", project, "-f", file, "config", "-q"); err != nil {
		rollback()
		return ComposeStack{}, fmt.Errorf("%s", system.CommandError("docker compose config", stderr, err))
	}
	if d.DryRun {
		stack := ComposeStack{Name: project, Slug: slug, Status: "dry-run (not started)", ConfigFiles: file, Managed: true}
		return stack, nil
	}
	if _, stderr, err := d.docker(ctx, 8*time.Minute, "compose", "-p", project, "-f", file, "up", "-d", "--remove-orphans"); err != nil {
		rollback()
		return ComposeStack{}, fmt.Errorf("%s", system.CommandError("docker compose up", stderr, err))
	}
	return ComposeStack{Name: project, Slug: slug, Status: "running", ConfigFiles: file, Managed: true}, nil
}

// ComposeYAML returns the saved compose file for a managed stack.
func (d *Docker) ComposeYAML(slug string) (string, error) {
	if !IsValidSlug(slug) {
		return "", fmt.Errorf("invalid stack name")
	}
	b, err := os.ReadFile(d.ComposeDir(slug))
	if err != nil {
		return "", fmt.Errorf("stack file not found")
	}
	return string(b), nil
}

// ComposeAction runs up, down or restart on a managed stack.
func (d *Docker) ComposeAction(ctx context.Context, slug, action string) error {
	if !IsValidSlug(slug) {
		return fmt.Errorf("invalid stack name")
	}
	file := d.ComposeDir(slug)
	if _, err := os.Stat(file); err != nil {
		return fmt.Errorf("stack not found")
	}
	project := "vpsdeck-" + slug
	base := []string{"compose", "-p", project, "-f", file}
	var args []string
	timeout := 2 * time.Minute
	switch action {
	case "up":
		args = append(base, "up", "-d", "--remove-orphans")
		timeout = 8 * time.Minute
	case "down":
		args = append(base, "down", "--remove-orphans")
	case "restart":
		args = append(base, "restart")
	default:
		return fmt.Errorf("unsupported compose action %q", action)
	}
	if d.DryRun && action == "up" {
		return nil
	}
	_, stderr, err := d.docker(ctx, timeout, args...)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker compose "+action, stderr, err))
	}
	return nil
}

// DeleteCompose brings a stack down (when Docker works) and removes managed files.
func (d *Docker) DeleteCompose(ctx context.Context, slug string) error {
	if !IsValidSlug(slug) {
		return fmt.Errorf("invalid stack name")
	}
	file := d.ComposeDir(slug)
	if _, err := os.Stat(file); err != nil {
		return fmt.Errorf("stack not found")
	}
	if !d.DryRun {
		project := "vpsdeck-" + slug
		_, stderr, err := d.docker(ctx, 2*time.Minute, "compose", "-p", project, "-f", file, "down", "--remove-orphans")
		if err != nil {
			return fmt.Errorf("%s", system.CommandError("docker compose down", stderr, err))
		}
	}
	return os.RemoveAll(filepath.Dir(file))
}
