package integrations

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

// FirewallRule is one user-added UFW rule VPSDeck can display and delete.
type FirewallRule struct {
	Action    string `json:"action"`
	Port      int    `json:"port,omitempty"`
	Proto     string `json:"proto,omitempty"`
	Source    string `json:"source,omitempty"`
	Raw       string `json:"raw"`
	Deletable bool   `json:"deletable"`
}

// FirewallStatus is the UFW overview returned to the Security page.
type FirewallStatus struct {
	Tool            string         `json:"tool"`
	Installed       bool           `json:"installed"`
	Active          bool           `json:"active"`
	DefaultIncoming string         `json:"default_incoming,omitempty"`
	DefaultOutgoing string         `json:"default_outgoing,omitempty"`
	Rules           []FirewallRule `json:"rules"`
	Error           string         `json:"error,omitempty"`
}

// SSHStatus is the effective sshd configuration summary.
type SSHStatus struct {
	Port                   int    `json:"port"`
	PermitRootLogin        string `json:"permit_root_login"`
	PasswordAuthentication string `json:"password_authentication"`
	PubkeyAuthentication   string `json:"pubkey_authentication"`
	KbdInteractive         string `json:"kbd_interactive_authentication"`
	PermitEmptyPasswords   string `json:"permit_empty_passwords"`
	AuthorizedKeys         bool   `json:"authorized_keys_present"`
	Error                  string `json:"error,omitempty"`
}

// Fail2banJail describes one jail.
type Fail2banJail struct {
	Name            string   `json:"name"`
	CurrentlyBanned int      `json:"currently_banned"`
	TotalBanned     int      `json:"total_banned"`
	BannedIPs       []string `json:"banned_ips"`
}

// Fail2banStatus is the fail2ban overview.
type Fail2banStatus struct {
	Installed bool           `json:"installed"`
	Active    bool           `json:"active"`
	Jails     []Fail2banJail `json:"jails"`
	Error     string         `json:"error,omitempty"`
}

// UpdatesStatus summarizes unattended-upgrades and pending package updates.
type UpdatesStatus struct {
	Installed         bool     `json:"installed"`
	Active            bool     `json:"active"`
	RebootRequired    bool     `json:"reboot_required"`
	Upgradable        int      `json:"upgradable"`
	SecurityUpdates   int      `json:"security_updates"`
	LastLogLines      []string `json:"last_log_lines"`
	UpgradeCheckError string   `json:"upgrade_check_error,omitempty"`
}

func lookPathOK(runner system.Runner, bin string) bool {
	if runner == nil {
		return false
	}
	_, err := runner.LookPath(bin)
	return err == nil
}

var (
	ufwSimpleRe = regexp.MustCompile(`^ufw (allow|deny|limit) (\d+)(?:/(tcp|udp))?$`)
	ufwFromRe   = regexp.MustCompile(`^ufw (allow|deny|limit) from (\S+) to any port (\d+) proto (tcp|udp)$`)
)

func parseUFWShowAdded(out string) []FirewallRule {
	rules := []FirewallRule{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "Added user rules (see 'ufw status' for running firewall):" {
			continue
		}
		if m := ufwSimpleRe.FindStringSubmatch(line); m != nil {
			port, _ := strconv.Atoi(m[2])
			proto := m[3]
			if proto == "" {
				proto = "any"
			}
			rules = append(rules, FirewallRule{Action: m[1], Port: port, Proto: proto, Source: "", Raw: line, Deletable: m[1] == "allow" || m[1] == "deny"})
			continue
		}
		if m := ufwFromRe.FindStringSubmatch(line); m != nil {
			port, _ := strconv.Atoi(m[3])
			rules = append(rules, FirewallRule{Action: m[1], Port: port, Proto: m[4], Source: m[2], Raw: line, Deletable: m[1] == "allow" || m[1] == "deny"})
			continue
		}
		rules = append(rules, FirewallRule{Raw: line, Deletable: false})
	}
	return rules
}

// ParseUFWStatus parses `ufw status verbose` plus `ufw show added`.
func ParseUFWStatus(statusOut, addedOut string) FirewallStatus {
	st := FirewallStatus{Tool: "ufw", Installed: true, Rules: parseUFWShowAdded(addedOut)}
	for _, line := range strings.Split(statusOut, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "Status:") {
			fields := strings.Fields(t)
			st.Active = len(fields) >= 2 && strings.EqualFold(fields[1], "active")
		}
		if strings.HasPrefix(t, "Default:") {
			rest := strings.TrimSpace(strings.TrimPrefix(t, "Default:"))
			parts := strings.Split(rest, ",")
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if strings.HasPrefix(p, "deny (incoming)") || strings.HasPrefix(p, "allow (incoming)") || strings.HasPrefix(p, "reject (incoming)") {
					st.DefaultIncoming = strings.Fields(p)[0]
				}
				if strings.HasPrefix(p, "deny (outgoing)") || strings.HasPrefix(p, "allow (outgoing)") || strings.HasPrefix(p, "reject (outgoing)") {
					st.DefaultOutgoing = strings.Fields(p)[0]
				}
			}
		}
	}
	return st
}

// FirewallStatus reads UFW status. Missing UFW is reported, not an error.
func FirewallStatusInfo(ctx context.Context, runner system.Runner) FirewallStatus {
	if !lookPathOK(runner, "ufw") {
		return FirewallStatus{Tool: "ufw", Installed: false, Rules: []FirewallRule{}}
	}
	cctx, cancel := system.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, stderr, err := runner.Run(cctx, "", nil, "ufw", "status", "verbose")
	if err != nil {
		return FirewallStatus{Tool: "ufw", Installed: true, Rules: []FirewallRule{}, Error: system.CommandError("ufw", stderr, err)}
	}
	cctx2, cancel2 := system.WithTimeout(ctx, 15*time.Second)
	defer cancel2()
	added, _, aerr := runner.Run(cctx2, "", nil, "ufw", "show", "added")
	if aerr != nil {
		added = nil
	}
	return ParseUFWStatus(string(out), string(added))
}

func validateFirewallRule(port int, proto, source string) (int, string, string, error) {
	if port < 1 || port > 65535 {
		return 0, "", "", errors.New("port must be between 1 and 65535")
	}
	proto = strings.ToLower(strings.TrimSpace(proto))
	if proto == "" {
		proto = "tcp"
	}
	if proto != "tcp" && proto != "udp" {
		return 0, "", "", errors.New("protocol must be tcp or udp")
	}
	source = strings.TrimSpace(source)
	if source != "" {
		if ip := net.ParseIP(source); ip != nil {
			source = ip.String()
		} else if _, _, err := net.ParseCIDR(source); err != nil {
			return 0, "", "", errors.New("source must be an IP address or CIDR (leave blank for anywhere)")
		}
	}
	return port, proto, source, nil
}

func ufwRuleArgs(action string, port int, proto, source string) []string {
	if source == "" {
		return []string{action, fmt.Sprintf("%d/%s", port, proto)}
	}
	return []string{action, "from", source, "to", "any", "port", strconv.Itoa(port), "proto", proto}
}

// FirewallAllow adds an allow rule.
func FirewallAllow(ctx context.Context, runner system.Runner, port int, proto, source string) error {
	port, proto, source, err := validateFirewallRule(port, proto, source)
	if err != nil {
		return err
	}
	if !lookPathOK(runner, "ufw") {
		return errors.New("ufw is not installed on this server")
	}
	args := append([]string{}, ufwRuleArgs("allow", port, proto, source)...)
	cctx, cancel := system.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, stderr, err := runner.Run(cctx, "", nil, "ufw", args...)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("ufw", stderr, err))
	}
	return nil
}

// FirewallDelete deletes an allow rule.
func FirewallDelete(ctx context.Context, runner system.Runner, port int, proto, source string) error {
	port, proto, source, err := validateFirewallRule(port, proto, source)
	if err != nil {
		return err
	}
	if !lookPathOK(runner, "ufw") {
		return errors.New("ufw is not installed on this server")
	}
	args := append([]string{"--force", "delete"}, ufwRuleArgs("allow", port, proto, source)...)
	cctx, cancel := system.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, stderr, err := runner.Run(cctx, "", nil, "ufw", args...)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("ufw", stderr, err))
	}
	return nil
}

// FirewallSetEnabled turns UFW on or off.
func FirewallSetEnabled(ctx context.Context, runner system.Runner, enabled bool) error {
	if !lookPathOK(runner, "ufw") {
		return errors.New("ufw is not installed on this server")
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	cctx, cancel := system.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	_, stderr, err := runner.Run(cctx, "", nil, "ufw", "--force", action)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("ufw", stderr, err))
	}
	return nil
}

// HasSSHAllow reports whether the rule list allows the given SSH port from anywhere.
func HasSSHAllow(rules []FirewallRule, sshPort int) bool {
	for _, r := range rules {
		if r.Port == sshPort && (r.Proto == "tcp" || r.Proto == "any") && r.Source == "" && (r.Action == "allow" || r.Action == "limit") {
			return true
		}
	}
	return false
}

func parseSSHDT(out string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 {
			m[strings.ToLower(fields[0])] = strings.Join(fields[1:], " ")
		}
	}
	return m
}

func authorizedKeysPresent() bool {
	for _, p := range []string{"/root/.ssh/authorized_keys"} {
		if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
			return true
		}
	}
	return false
}

// SSHStatusInfo reads the effective sshd configuration (`sshd -T`).
func SSHStatusInfo(ctx context.Context, runner system.Runner) SSHStatus {
	st := SSHStatus{AuthorizedKeys: authorizedKeysPresent()}
	if !lookPathOK(runner, "sshd") {
		st.Error = "sshd was not found"
		return st
	}
	cctx, cancel := system.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, stderr, err := runner.Run(cctx, "", nil, "sshd", "-T")
	if err != nil {
		st.Error = system.CommandError("sshd", stderr, err)
		return st
	}
	m := parseSSHDT(string(out))
	st.Port, _ = strconv.Atoi(m["port"])
	if st.Port == 0 {
		st.Port = 22
	}
	st.PermitRootLogin = m["permitrootlogin"]
	st.PasswordAuthentication = m["passwordauthentication"]
	st.PubkeyAuthentication = m["pubkeyauthentication"]
	st.KbdInteractive = m["kbdinteractiveauthentication"]
	st.PermitEmptyPasswords = m["permitemptypasswords"]
	return st
}

// ApplySSHConfig writes a VPSDeck drop-in, validates with sshd -t, reloads ssh
// and rolls back on any failure. It refuses access-reducing changes unless root
// has a non-empty authorized_keys file.
func ApplySSHConfig(ctx context.Context, runner system.Runner, dropPath string, passwordAuth bool, permitRoot string) error {
	permitRoot = strings.ToLower(strings.TrimSpace(permitRoot))
	if permitRoot != "yes" && permitRoot != "prohibit-password" && permitRoot != "no" {
		return errors.New("permit root login must be yes, prohibit-password or no")
	}
	if (!passwordAuth || permitRoot != "yes") && !authorizedKeysPresent() {
		return errors.New("no SSH authorized_keys found for root; refusing to disable password/root login because it could lock you out. Add an SSH key first.")
	}
	if dropPath == "" {
		dropPath = "/etc/ssh/sshd_config.d/99-vpsdeck.conf"
	}
	if err := os.MkdirAll(filepath.Dir(dropPath), 0o755); err != nil {
		return err
	}
	old, oldErr := os.ReadFile(dropPath)
	pw := "yes"
	if !passwordAuth {
		pw = "no"
	}
	content := "# Managed by VPSDeck Security Center\n" +
		"PasswordAuthentication " + pw + "\n" +
		"PermitRootLogin " + permitRoot + "\n" +
		"PubkeyAuthentication yes\n"
	restore := func() {
		if oldErr == nil {
			_ = os.WriteFile(dropPath, old, 0o644)
		} else {
			_ = os.Remove(dropPath)
		}
	}
	if err := os.WriteFile(dropPath, []byte(content), 0o644); err != nil {
		return err
	}
	cctx, cancel := system.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if out, stderr, err := runner.Run(cctx, "", nil, "sshd", "-t"); err != nil {
		restore()
		msg := system.CommandError("sshd -t", stderr, err)
		if len(out) > 0 {
			msg += ": " + strings.TrimSpace(string(out))
		}
		return fmt.Errorf("sshd rejected the new configuration: %s", msg)
	}
	cctx2, cancel2 := system.WithTimeout(ctx, 30*time.Second)
	defer cancel2()
	if _, stderr, err := runner.Run(cctx2, "", nil, "systemctl", "reload", "ssh"); err != nil {
		restore()
		return fmt.Errorf("could not reload sshd: %s", system.CommandError("systemctl reload ssh", stderr, err))
	}
	return nil
}

func parseBannedList(out string) Fail2banJail {
	j := Fail2banJail{BannedIPs: []string{}}
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(strings.TrimLeft(line, " \t|`-"), ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])
		switch key {
		case "currently banned":
			j.CurrentlyBanned, _ = strconv.Atoi(val)
		case "total banned":
			j.TotalBanned, _ = strconv.Atoi(val)
		case "banned ip list":
			if val != "" {
				j.BannedIPs = strings.Fields(val)
			}
		}
	}
	return j
}

// Fail2banStatusInfo reads fail2ban status and each jail.
func Fail2banStatusInfo(ctx context.Context, runner system.Runner) Fail2banStatus {
	st := Fail2banStatus{Jails: []Fail2banJail{}}
	if !lookPathOK(runner, "fail2ban-client") {
		return st
	}
	st.Installed = true
	cctx, cancel := system.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, stderr, err := runner.Run(cctx, "", nil, "fail2ban-client", "status")
	if err != nil {
		st.Error = system.CommandError("fail2ban-client", stderr, err)
		return st
	}
	st.Active = true
	var jails []string
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(strings.TrimLeft(line, " \t|`-"), ":", 2)
		if len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[0]), "Jail list") {
			for _, j := range strings.Split(parts[1], ",") {
				if j = strings.TrimSpace(j); j != "" {
					jails = append(jails, j)
				}
			}
		}
	}
	for _, jail := range jails {
		cctx, cancel := system.WithTimeout(ctx, 10*time.Second)
		jout, _, jerr := runner.Run(cctx, "", nil, "fail2ban-client", "status", jail)
		cancel()
		if jerr != nil {
			continue
		}
		info := parseBannedList(string(jout))
		info.Name = jail
		st.Jails = append(st.Jails, info)
	}
	return st
}

var securityJailRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Fail2banUnban unbans an IP in a jail.
func Fail2banUnban(ctx context.Context, runner system.Runner, jail, ip string) error {
	if !securityJailRe.MatchString(jail) {
		return errors.New("invalid jail name")
	}
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return errors.New("invalid IP address")
	}
	if !lookPathOK(runner, "fail2ban-client") {
		return errors.New("fail2ban is not installed on this server")
	}
	cctx, cancel := system.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, stderr, err := runner.Run(cctx, "", nil, "fail2ban-client", "set", jail, "unbanip", parsed.String())
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("fail2ban-client", stderr, err))
	}
	return nil
}

// UpdatesStatusInfo reads unattended-upgrades and pending update counts.
func UpdatesStatusInfo(ctx context.Context, runner system.Runner) UpdatesStatus {
	st := UpdatesStatus{LastLogLines: []string{}}
	st.Installed = lookPathOK(runner, "unattended-upgrade")
	if st.Installed {
		cctx, cancel := system.WithTimeout(ctx, 10*time.Second)
		out, _, err := runner.Run(cctx, "", nil, "systemctl", "is-active", "unattended-upgrades")
		cancel()
		st.Active = err == nil && strings.TrimSpace(string(out)) == "active"
	}
	if _, err := os.Stat("/var/run/reboot-required"); err == nil {
		st.RebootRequired = true
	}
	if data, err := os.ReadFile("/var/log/unattended-upgrades/unattended-upgrades.log"); err == nil {
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		if len(lines) > 6 {
			lines = lines[len(lines)-6:]
		}
		for _, line := range lines {
			if strings.TrimSpace(line) != "" {
				st.LastLogLines = append(st.LastLogLines, strings.TrimSpace(line))
			}
		}
	}
	if lookPathOK(runner, "apt-get") {
		cctx, cancel := system.WithTimeout(ctx, 30*time.Second)
		out, stderr, err := runner.Run(cctx, "", nil, "apt-get", "-s", "-o", "Dpkg::Use-Pty=0", "upgrade")
		cancel()
		if err != nil {
			st.UpgradeCheckError = system.CommandError("apt-get -s upgrade", stderr, err)
		} else {
			for _, line := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(line, "Inst ") {
					st.Upgradable++
					if strings.Contains(strings.ToLower(line), "security") {
						st.SecurityUpdates++
					}
				}
			}
		}
	}
	return st
}

// CommandExists returns the resolved path of a binary (used by diagnostics).
func CommandExists(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}
