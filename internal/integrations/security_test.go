package integrations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUFWParsingAndCommands(t *testing.T) {
	status := ParseUFWStatus("Status: active\nDefault: deny (incoming), allow (outgoing), disabled (routed)\n", "Added user rules (see 'ufw status' for running firewall):\nufw allow 22/tcp\nufw allow from 10.0.0.0/8 to any port 443 proto tcp\nufw deny 25/tcp\n")
	if status.Active != true || status.DefaultIncoming != "deny" || status.DefaultOutgoing != "allow" {
		t.Errorf("status parse wrong: %+v", status)
	}
	if ParseUFWStatus("Status: inactive\n", "").Active {
		t.Error("inactive UFW must not be parsed as active")
	}
	if len(status.Rules) != 3 || !status.Rules[0].Deletable || status.Rules[1].Source != "10.0.0.0/8" || status.Rules[2].Action != "deny" {
		t.Errorf("rules parse wrong: %+v", status.Rules)
	}
	if !HasSSHAllow(status.Rules, 22) || HasSSHAllow(status.Rules, 2222) {
		t.Error("HasSSHAllow wrong")
	}
	fr := &fakeRunner{}
	if err := FirewallAllow(context.Background(), fr, 8080, "tcp", ""); err != nil {
		t.Fatal(err)
	}
	if c := fr.findCall("ufw", "allow", "8080/tcp"); c == nil {
		t.Errorf("ufw allow call missing: %+v", fr.Calls())
	}
	fr2 := &fakeRunner{}
	if err := FirewallAllow(context.Background(), fr2, 8443, "TCP", "192.168.1.10"); err != nil {
		t.Fatal(err)
	}
	if c := fr2.findCall("ufw", "allow", "from", "192.168.1.10", "to", "any", "port", "8443", "proto", "tcp"); c == nil {
		t.Errorf("ufw source allow call missing: %+v", fr2.Calls())
	}
	fr3 := &fakeRunner{}
	if err := FirewallDelete(context.Background(), fr3, 80, "tcp", ""); err != nil {
		t.Fatal(err)
	}
	if c := fr3.findCall("ufw", "--force", "delete", "allow", "80/tcp"); c == nil {
		t.Errorf("ufw delete call missing: %+v", fr3.Calls())
	}
	for _, tc := range []struct {
		port          int
		proto, source string
	}{{0, "tcp", ""}, {70000, "tcp", ""}, {22, "icmp", ""}, {22, "tcp", "not-an-ip"}} {
		if err := FirewallAllow(context.Background(), fr, tc.port, tc.proto, tc.source); err == nil {
			t.Errorf("invalid rule %+v should fail", tc)
		}
	}
	fr4 := &fakeRunner{}
	if err := FirewallSetEnabled(context.Background(), fr4, true); err != nil {
		t.Fatal(err)
	}
	if c := fr4.findCall("ufw", "--force", "enable"); c == nil {
		t.Errorf("ufw enable call missing: %+v", fr4.Calls())
	}
}

func TestSSHStatusAndApply(t *testing.T) {
	fr := &fakeRunner{runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		if name == "sshd" && len(args) == 1 && args[0] == "-T" {
			return []byte("port 2222\npermitrootlogin prohibit-password\npasswordauthentication no\npubkeyauthentication yes\nkbdinteractiveauthentication no\npermitemptypasswords no\n"), nil, nil
		}
		return nil, nil, nil
	}}
	st := SSHStatusInfo(context.Background(), fr)
	if st.Port != 2222 || st.PermitRootLogin != "prohibit-password" || st.PasswordAuthentication != "no" || st.PubkeyAuthentication != "yes" {
		t.Errorf("SSHStatusInfo wrong: %+v", st)
	}
	drop := filepath.Join(t.TempDir(), "99-vpsdeck.conf")
	// Non-weakening change (keep password auth + root login) needs no keys.
	var reloaded bool
	frOK := &fakeRunner{runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		if name == "systemctl" && len(args) >= 2 && args[0] == "reload" && args[1] == "ssh" {
			reloaded = true
		}
		return nil, nil, nil
	}}
	if err := ApplySSHConfig(context.Background(), frOK, drop, true, "yes"); err != nil {
		t.Fatalf("ApplySSHConfig: %v", err)
	}
	if !reloaded {
		t.Error("sshd was not reloaded")
	}
	content, _ := os.ReadFile(drop)
	if !strings.Contains(string(content), "PasswordAuthentication yes") || !strings.Contains(string(content), "PermitRootLogin yes") {
		t.Errorf("drop-in content wrong: %s", content)
	}
	// sshd -t failure rolls back the drop-in.
	frBad := &fakeRunner{runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		if name == "sshd" && len(args) == 1 && args[0] == "-t" {
			return nil, []byte("bad configuration option"), errors.New("exit status 255")
		}
		return nil, nil, nil
	}}
	before, _ := os.ReadFile(drop)
	if err := ApplySSHConfig(context.Background(), frBad, drop, false, "no"); err == nil {
		t.Fatal("expected sshd validation failure")
	}
	after, _ := os.ReadFile(drop)
	if string(before) != string(after) {
		t.Errorf("drop-in not rolled back after sshd -t failure: %s", after)
	}
	if err := ApplySSHConfig(context.Background(), frOK, drop, true, "sometimes"); err == nil {
		t.Error("invalid permitRootLogin should fail")
	}
}

func TestFail2banAndUpdatesParsing(t *testing.T) {
	fr := &fakeRunner{runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		if name == "fail2ban-client" && len(args) == 1 && args[0] == "status" {
			return []byte("Status\n|- Number of jail:\t2\n`- Jail list:\tsshd, postfix\n"), nil, nil
		}
		if name == "fail2ban-client" && len(args) == 2 && args[0] == "status" && args[1] == "sshd" {
			return []byte("Status for the jail: sshd\n|- Filter\n|  |- Currently failed:\t3\n`- Actions\n   |- Currently banned:\t2\n   |- Total banned:\t7\n   `- Banned IP list:\t203.0.113.5 198.51.100.9\n"), nil, nil
		}
		if name == "fail2ban-client" && len(args) == 2 && args[0] == "status" && args[1] == "postfix" {
			return []byte("Status for the jail: postfix\n`- Actions\n   |- Currently banned:\t0\n   |- Total banned:\t0\n   `- Banned IP list:\t\n"), nil, nil
		}
		if name == "systemctl" && len(args) >= 2 && args[0] == "is-active" {
			return []byte("active\n"), nil, nil
		}
		if name == "apt-get" {
			return []byte("Inst libc6 [2.39] (2.40 Debian:13.1/stable, Debian-Security:13/stable [amd64])\nInst curl [8.0] (8.1 Debian-Security:13/stable [amd64])\nConf libc6\n"), nil, nil
		}
		return nil, nil, nil
	}}
	f2b := Fail2banStatusInfo(context.Background(), fr)
	if !f2b.Installed || !f2b.Active || len(f2b.Jails) != 2 {
		t.Fatalf("fail2ban status wrong: %+v", f2b)
	}
	if f2b.Jails[0].Name != "sshd" || f2b.Jails[0].CurrentlyBanned != 2 || f2b.Jails[0].TotalBanned != 7 || len(f2b.Jails[0].BannedIPs) != 2 || f2b.Jails[0].BannedIPs[0] != "203.0.113.5" {
		t.Errorf("jail parse wrong: %+v", f2b.Jails[0])
	}
	fr2 := &fakeRunner{}
	if err := Fail2banUnban(context.Background(), fr2, "sshd", "203.0.113.5"); err != nil {
		t.Fatal(err)
	}
	if c := fr2.findCall("fail2ban-client", "set", "sshd", "unbanip", "203.0.113.5"); c == nil {
		t.Errorf("unban call missing: %+v", fr2.Calls())
	}
	if err := Fail2banUnban(context.Background(), fr2, "sshd;rm", "1.2.3.4"); err == nil {
		t.Error("invalid jail should fail")
	}
	if err := Fail2banUnban(context.Background(), fr2, "sshd", "not-an-ip"); err == nil {
		t.Error("invalid IP should fail")
	}
	upd := UpdatesStatusInfo(context.Background(), fr)
	if !upd.Installed || !upd.Active || upd.Upgradable != 2 || upd.SecurityUpdates != 2 {
		t.Errorf("updates status wrong: %+v", upd)
	}
	updMissing := UpdatesStatusInfo(context.Background(), &fakeRunner{lookFn: func(string) (string, error) { return "", errors.New("missing") }})
	if updMissing.Installed {
		t.Errorf("missing unattended-upgrade should not be installed: %+v", updMissing)
	}
}
