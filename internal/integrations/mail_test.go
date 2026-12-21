package integrations

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMailDeployDryRunWritesStackAndSelfSignedCert(t *testing.T) {
	dir := t.TempDir()
	r := &fakeRunner{}
	m := &Mail{Container: "vpsdeck-mail", DataDir: dir, DryRun: true, Runner: r}
	if err := m.Deploy(context.Background(), "MAIL.Example.com", "postmaster@example.com"); err != nil {
		t.Fatalf("Deploy: %v", err)
	}
	compose, err := os.ReadFile(m.ComposePath())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"container_name: vpsdeck-mail", "hostname: mail.example.com", `"465:465"`, `"993:993"`, "./certs/:/etc/ssl/mail/:ro", "dms-healthcheck"} {
		if !strings.Contains(string(compose), want) {
			t.Errorf("compose file missing %q:\n%s", want, compose)
		}
	}
	env, _ := os.ReadFile(m.EnvPath())
	for _, want := range []string{"SSL_TYPE=manual", "SSL_CERT_PATH=/etc/ssl/mail/fullchain.pem", "ENABLE_RSPAMD=1", "SPOOF_PROTECTION=1", "POSTMASTER_ADDRESS=postmaster@example.com"} {
		if !strings.Contains(string(env), want) {
			t.Errorf("env file missing %q:\n%s", want, env)
		}
	}
	certPEM, err := os.ReadFile(filepath.Join(m.CertsDir(), "fullchain.pem"))
	if err != nil {
		t.Fatalf("self-signed cert missing: %v", err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("cert is not PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(cert.DNSNames) != 1 || cert.DNSNames[0] != "mail.example.com" {
		t.Errorf("certificate SAN wrong: %v", cert.DNSNames)
	}
	if info, _ := os.Stat(filepath.Join(m.CertsDir(), "privkey.pem")); info.Mode().Perm() != 0o600 {
		t.Errorf("private key permissions = %o, want 600", info.Mode().Perm())
	}
	for _, c := range r.Calls() {
		if strings.Contains(joined(c.args), " up ") {
			t.Errorf("dry-run must not start the mail stack: %v", c.args)
		}
	}
	if r.findCall("docker", "compose", "-p", "vpsdeck-mail", "config", "-q") == nil {
		t.Error("compose config validation was not invoked")
	}
	if err := m.Deploy(context.Background(), "not a host", ""); err == nil {
		t.Error("invalid hostname accepted")
	}
	if err := m.Deploy(context.Background(), "mail.example.com", "not-an-email"); err == nil {
		t.Error("invalid postmaster email accepted")
	}
}

func TestMailGenerateDKIMAndAccountCommands(t *testing.T) {
	r := &fakeRunner{}
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		j := joined(args)
		switch {
		case strings.HasPrefix(j, "inspect") && strings.Contains(j, "vpsdeck-mail"):
			return []byte("running\n"), nil, nil
		case strings.HasPrefix(j, "exec") && strings.Contains(j, "public.dns.txt"):
			return []byte("v=DKIM1; k=rsa; p=ABCDEF\n"), nil, nil
		case strings.HasPrefix(j, "exec"):
			return []byte(""), nil, nil
		}
		return nil, nil, nil
	}
	m := &Mail{Container: "vpsdeck-mail", DataDir: t.TempDir(), DryRun: false, Runner: r}
	key, err := m.GenerateDKIM(context.Background(), "example.com")
	if err != nil || key != "v=DKIM1; k=rsa; p=ABCDEF" {
		t.Fatalf("GenerateDKIM = %q, %v", key, err)
	}
	if r.findCall("exec", "vpsdeck-mail", "setup", "config", "dkim", "--force", "domain", "example.com", "selector", "mail") == nil {
		t.Error("setup config dkim command not invoked with expected arguments")
	}
	if err := m.AddMailbox(context.Background(), "hello@example.com", "password123", 2048); err != nil {
		t.Fatalf("AddMailbox: %v", err)
	}
	if r.findCall("exec", "vpsdeck-mail", "setup", "email", "add", "hello@example.com", "password123") == nil {
		t.Error("setup email add not invoked")
	}
	if r.findCall("exec", "vpsdeck-mail", "setup", "quota", "set", "hello@example.com", "2048M") == nil {
		t.Error("setup quota set not invoked")
	}
	if err := m.DeleteMailbox(context.Background(), "hello@example.com"); err != nil {
		t.Fatal(err)
	}
	if r.findCall("setup", "email", "del", "-y", "hello@example.com") == nil {
		t.Error("setup email del -y not invoked")
	}
	if err := m.UpdateMailboxPassword(context.Background(), "hello@example.com", "newpassword"); err != nil {
		t.Fatal(err)
	}
	if r.findCall("setup", "email", "update", "hello@example.com", "newpassword") == nil {
		t.Error("setup email update not invoked")
	}
	if err := m.AddAlias(context.Background(), "sales@example.com", "hello@example.com"); err != nil {
		t.Fatal(err)
	}
	if r.findCall("setup", "alias", "add", "sales@example.com", "hello@example.com") == nil {
		t.Error("setup alias add not invoked")
	}
	if err := m.DeleteAlias(context.Background(), "sales@example.com", "hello@example.com"); err != nil {
		t.Fatal(err)
	}
	if r.findCall("setup", "alias", "del", "sales@example.com", "hello@example.com") == nil {
		t.Error("setup alias del not invoked")
	}
	if _, err := m.GenerateDKIM(context.Background(), "bad domain"); err == nil {
		t.Error("invalid DKIM domain accepted")
	}
}

func TestMailOperationsRequireRunningContainer(t *testing.T) {
	// inspect fails -> not deployed
	r := &fakeRunner{runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		return nil, []byte("Error: No such object: vpsdeck-mail"), errors.New("exit status 1")
	}}
	m := &Mail{Container: "vpsdeck-mail", DataDir: t.TempDir(), Runner: r}
	st := m.Status(context.Background())
	if st.Installed || st.Running {
		t.Fatalf("expected not deployed, got %+v", st)
	}
	if err := m.AddMailbox(context.Background(), "a@example.com", "password123", 0); err == nil || !strings.Contains(err.Error(), "not deployed") {
		t.Fatalf("expected not deployed error, got %v", err)
	}
	// inspect reports exited -> installed but not running
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		return []byte("exited\n"), nil, nil
	}
	st = m.Status(context.Background())
	if !st.Installed || st.Running || st.State != "exited" {
		t.Fatalf("unexpected exited status: %+v", st)
	}
	if err := m.AddMailbox(context.Background(), "a@example.com", "password123", 0); err == nil || !strings.Contains(err.Error(), "exited") {
		t.Fatalf("expected stopped-container error, got %v", err)
	}
}

func TestMailAddMailboxQuotaFailureRollsBack(t *testing.T) {
	r := &fakeRunner{}
	r.runFn = func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
		j := joined(args)
		switch {
		case strings.HasPrefix(j, "inspect"):
			return []byte("running\n"), nil, nil
		case strings.Contains(j, "quota set"):
			return nil, []byte("quota backend failed"), errors.New("exit status 1")
		default:
			return nil, nil, nil
		}
	}
	m := &Mail{Container: "vpsdeck-mail", DataDir: t.TempDir(), Runner: r}
	err := m.AddMailbox(context.Background(), "a@example.com", "password123", 512)
	if err == nil || !strings.Contains(err.Error(), "quota could not be applied") {
		t.Fatalf("expected quota error, got %v", err)
	}
	if r.findCall("setup", "email", "del", "-y", "a@example.com") == nil {
		t.Error("failed quota application should roll back the mailbox")
	}
}
