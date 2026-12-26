package system

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// Service describes a systemd unit relevant to the panel.
type Service struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Required  bool   `json:"required"`
	Installed bool   `json:"installed"`
	Active    bool   `json:"active"`
	State     string `json:"state"`
	SubState  string `json:"sub_state"`
	Enabled   string `json:"enabled"`
}

var managedServices = []struct {
	unit, label string
	required    bool
}{
	{"docker", "Docker Engine", true},
	{"caddy", "Caddy web server", true},
	{"php8.4-fpm", "PHP-FPM 8.4", true},
	{"named", "BIND DNS server", false},
	{"mariadb", "MariaDB database", false},
	{"postgresql", "PostgreSQL database", false},
	{"fail2ban", "Fail2ban", false},
	{"ssh", "OpenSSH", false},
	{"vpsdeck", "VPSDeck panel", true},
}

// ServiceControlActions are the only systemctl verbs the API accepts.
var ServiceControlActions = map[string]bool{
	"start": true, "stop": true, "restart": true, "reload": true,
}

// controllableServices excludes vpsdeck itself so the panel cannot stop its own host service.
var controllableServices = map[string]bool{
	"docker": true, "caddy": true, "named": true, "mariadb": true, "postgresql": true, "fail2ban": true, "ssh": true,
}

// Services inspects the managed systemd units.
func Services(ctx context.Context, r Runner) []Service {
	out := make([]Service, 0, len(managedServices))
	for _, ms := range managedServices {
		s := Service{Name: ms.unit, Label: ms.label, Required: ms.required}
		cctx, cancel := WithTimeout(ctx, 3*time.Second)
		stdout, _, err := r.Run(cctx, "", nil, "systemctl", "show", "-p", "LoadState,ActiveState,SubState,UnitFileState", "--", ms.unit)
		cancel()
		if err != nil && len(stdout) == 0 {
			s.State = "unknown"
			s.Installed = false
			out = append(out, s)
			continue
		}
		props := map[string]string{}
		for _, line := range strings.Split(string(stdout), "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
				props[k] = v
			}
		}
		s.State = props["ActiveState"]
		s.SubState = props["SubState"]
		s.Enabled = props["UnitFileState"]
		s.Installed = props["LoadState"] != "not-found" && s.State != ""
		s.Active = s.State == "active" || s.State == "activating" || s.State == "reloading"
		if s.State == "" {
			s.State = "unknown"
		}
		out = append(out, s)
	}
	return out
}

// ControlService starts, stops, restarts or reloads a whitelisted unit.
func ControlService(ctx context.Context, r Runner, unit, action string) (string, error) {
	if !controllableServices[unit] {
		return "", fmt.Errorf("service %q cannot be controlled from VPSDeck", unit)
	}
	if !ServiceControlActions[action] {
		return "", fmt.Errorf("unsupported action %q", action)
	}
	// Refuse to start a unit that is not installed; systemctl error is clearer than starting a missing unit.
	cctx, cancel := WithTimeout(ctx, 30*time.Second)
	defer cancel()
	stdout, stderr, err := r.Run(cctx, "", nil, "systemctl", action, unit)
	if err != nil {
		return "", fmt.Errorf("%s", CommandError("systemctl "+action+" "+unit, stderr, err))
	}
	return strings.TrimSpace(string(stdout)), nil
}

// SecurityPosture is a lightweight read-only set of checks shown on the Server page.
type SecurityPosture struct {
	FirewallActive bool   `json:"firewall_active"`
	FirewallDetail string `json:"firewall_detail"`
	Fail2banActive bool   `json:"fail2ban_active"`
	SSHRootLogin   string `json:"ssh_root_login"`
	SSHPassword    string `json:"ssh_password_auth"`
}

// Security gathers firewall, fail2ban and a few sshd settings without changing anything.
func Security(ctx context.Context, r Runner) SecurityPosture {
	var p SecurityPosture
	cctx, cancel := WithTimeout(ctx, 3*time.Second)
	if out, _, err := r.Run(cctx, "", nil, "ufw", "status"); err == nil {
		txt := string(out)
		p.FirewallActive = strings.Contains(txt, "Status: active")
		for _, line := range strings.Split(txt, "\n") {
			if strings.HasPrefix(line, "Status:") {
				p.FirewallDetail = strings.TrimSpace(line)
				break
			}
		}
	} else {
		p.FirewallDetail = "ufw not available"
	}
	cancel()
	cctx, cancel = WithTimeout(ctx, 3*time.Second)
	if _, _, err := r.Run(cctx, "", nil, "fail2ban-client", "ping"); err == nil {
		p.Fail2banActive = true
	}
	cancel()
	p.SSHRootLogin, p.SSHPassword = "not set", "not set"
	if b, err := os.ReadFile("/etc/ssh/sshd_config"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(strings.TrimSpace(line))
			if len(f) < 2 || strings.HasPrefix(f[0], "#") {
				continue
			}
			switch strings.ToLower(f[0]) {
			case "permitrootlogin":
				p.SSHRootLogin = f[1]
			case "passwordauthentication":
				p.SSHPassword = f[1]
			}
		}
	}
	return p
}
