package panel

import "testing"

func TestSecurityAPIReadAndDryRunGuards(t *testing.T) {
	_, c, _ := newFileTestServer(t)
	st := c.expect("GET", "/api/security", nil, 200)
	for _, key := range []string{"firewall", "ssh", "fail2ban", "updates", "dry_run"} {
		if _, ok := st[key]; !ok {
			t.Errorf("security status missing %q: %v", key, st)
		}
	}
	if st["dry_run"] != true {
		t.Errorf("expected dry_run true in test server: %v", st)
	}
	// Mutating security endpoints refuse in dry-run mode.
	c.expect("POST", "/api/security/firewall/allow", map[string]any{"port": 80, "proto": "tcp"}, 400)
	c.expect("POST", "/api/security/firewall/enable", map[string]any{}, 400)
	c.expect("POST", "/api/security/firewall/disable", map[string]any{}, 400)
	c.expect("DELETE", "/api/security/firewall/rule", map[string]any{"port": 80, "proto": "tcp"}, 400)
	c.expect("POST", "/api/security/fail2ban/unban", map[string]any{"jail": "sshd", "ip": "1.2.3.4"}, 400)
	c.expect("PUT", "/api/security/ssh", map[string]any{"password_authentication": true, "permit_root_login": "yes"}, 400)
}
