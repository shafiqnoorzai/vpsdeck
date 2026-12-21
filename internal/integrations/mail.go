package integrations

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

// Mail integrates with a Docker Mailserver (DMS) container deployed from
// VPSDeck. DMS owns SMTP/IMAP/mailbox storage; VPSDeck provisions accounts via
// the official `setup` CLI and mirrors metadata in SQLite for display.
type Mail struct {
	Container string
	DataDir   string
	DryRun    bool
	Runner    system.Runner
	Docker    *Docker
}

// MailContainerStatus is the live state of the DMS container.
type MailContainerStatus struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	State     string `json:"state"`
}

// ComposePath is the compose file location for the managed mail stack.
func (m *Mail) ComposePath() string { return filepath.Join(m.DataDir, "mail", "compose.yaml") }

// EnvPath is the env file location for the managed mail stack.
func (m *Mail) EnvPath() string { return filepath.Join(m.DataDir, "mail", "mailserver.env") }

// CertsDir holds the TLS material mounted into the mail container.
func (m *Mail) CertsDir() string { return filepath.Join(m.DataDir, "mail", "certs") }

// Status checks whether the DMS container exists and is running.
func (m *Mail) Status(ctx context.Context) MailContainerStatus {
	st := MailContainerStatus{Name: m.Container}
	args := []string{"inspect", "--format", "{{.State.Status}}", m.Container}
	cctx, cancel := system.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	out, _, err := m.Runner.Run(cctx, "", nil, "docker", args...)
	if err != nil {
		st.State = "not deployed"
		return st
	}
	st.Installed = true
	st.State = strings.TrimSpace(string(out))
	st.Running = st.State == "running"
	return st
}

// composeYAML builds the stack file for the configured container and hostname.
func (m *Mail) composeYAML(hostname string) string {
	return fmt.Sprintf(`# Managed by VPSDeck. Compose file for the Docker Mailserver stack.
name: vpsdeck-mail
services:
  mailserver:
    image: ghcr.io/docker-mailserver/docker-mailserver:latest
    container_name: %s
    hostname: %s
    env_file:
      - mailserver.env
    ports:
      - "25:25"
      - "143:143"
      - "465:465"
      - "587:587"
      - "993:993"
    volumes:
      - ./docker-data/dms/mail-data/:/var/mail/
      - ./docker-data/dms/mail-state/:/var/mail-state/
      - ./docker-data/dms/mail-logs/:/var/log/mail/
      - ./docker-data/dms/config/:/tmp/docker-mailserver/
      - ./certs/:/etc/ssl/mail/:ro
      - /etc/localtime:/etc/localtime:ro
    restart: always
    stop_grace_period: 1m
    healthcheck:
      test: dms-healthcheck
      start_period: 30s
`, m.Container, hostname)
}

func (m *Mail) envFile(adminEmail string) string {
	lines := []string{
		"# Managed by VPSDeck. Docker Mailserver environment.",
		"TZ=UTC",
		"SSL_TYPE=manual",
		"SSL_CERT_PATH=/etc/ssl/mail/fullchain.pem",
		"SSL_KEY_PATH=/etc/ssl/mail/privkey.pem",
		"SPOOF_PROTECTION=1",
		"ENABLE_RSPAMD=1",
		"ENABLE_OPENDKIM=0",
		"ENABLE_OPENDMARC=0",
		"ENABLE_POLICYD_SPF=0",
		"ENABLE_CLAMAV=0",
		"ENABLE_FAIL2BAN=0",
		"ENABLE_QUOTAS=1",
		"ENABLE_IMAP=1",
		"ENABLE_POP3=0",
		"ENABLE_MANAGESIEVE=0",
	}
	if adminEmail != "" {
		lines = append(lines, "POSTMASTER_ADDRESS="+adminEmail)
	}
	return strings.Join(lines, "\n") + "\n"
}

// Deploy writes the Compose stack, prepares TLS material and starts the
// Docker Mailserver container.
func (m *Mail) Deploy(ctx context.Context, hostname, adminEmail string) error {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	if _, err := NormalizeDomain(hostname); err != nil {
		return fmt.Errorf("mail hostname must be a fully qualified domain such as mail.example.com")
	}
	if adminEmail != "" && !IsValidEmail(adminEmail) {
		return fmt.Errorf("postmaster email is not valid")
	}
	base := filepath.Join(m.DataDir, "mail")
	for _, dir := range []string{
		base,
		filepath.Join(base, "docker-data", "dms", "config"),
		filepath.Join(base, "docker-data", "dms", "mail-data"),
		filepath.Join(base, "docker-data", "dms", "mail-state"),
		filepath.Join(base, "docker-data", "dms", "mail-logs"),
		m.CertsDir(),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("prepare mail directory: %w", err)
		}
	}
	if err := m.ensureCerts(hostname); err != nil {
		return err
	}
	if err := os.WriteFile(m.ComposePath(), []byte(m.composeYAML(hostname)), 0o600); err != nil {
		return fmt.Errorf("write compose file: %w", err)
	}
	if err := os.WriteFile(m.EnvPath(), []byte(m.envFile(adminEmail)), 0o600); err != nil {
		return fmt.Errorf("write mail environment: %w", err)
	}
	if _, err := m.Runner.LookPath("docker"); err != nil {
		return fmt.Errorf("docker is not installed or not on PATH")
	}
	baseArgs := []string{"compose", "-p", "vpsdeck-mail", "-f", m.ComposePath()}
	cctx, cancel := system.WithTimeout(ctx, 30*time.Second)
	_, stderr, err := m.Runner.Run(cctx, "", nil, "docker", append(baseArgs, "config", "-q")...)
	cancel()
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker compose config", stderr, err))
	}
	if m.DryRun {
		return nil
	}
	cctx, cancel = system.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	_, stderr, err = m.Runner.Run(cctx, "", nil, "docker", append(baseArgs, "up", "-d", "--remove-orphans")...)
	if err != nil {
		return fmt.Errorf("%s", system.CommandError("docker compose up (pulling the mail image can take a few minutes)", stderr, err))
	}
	return nil
}

// ensureCerts copies Let's Encrypt certificates when present, or generates a
// self-signed pair so SMTP/IMAP TLS works out of the box.
func (m *Mail) ensureCerts(hostname string) error {
	certFile := filepath.Join(m.CertsDir(), "fullchain.pem")
	keyFile := filepath.Join(m.CertsDir(), "privkey.pem")
	if _, err := os.Stat(certFile); err == nil {
		if _, err2 := os.Stat(keyFile); err2 == nil {
			return nil
		}
	}
	leCert := filepath.Join("/etc/letsencrypt/live", hostname, "fullchain.pem")
	leKey := filepath.Join("/etc/letsencrypt/live", hostname, "privkey.pem")
	if cert, err := os.ReadFile(leCert); err == nil {
		if key, err2 := os.ReadFile(leKey); err2 == nil {
			if err := os.WriteFile(certFile, cert, 0o644); err != nil {
				return err
			}
			return os.WriteFile(keyFile, key, 0o600)
		}
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	now := time.Now()
	tpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: hostname, Organization: []string{"VPSDeck Mail"}},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{hostname},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tpl, &tpl, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)})
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return err
	}
	return os.WriteFile(keyFile, keyPEM, 0o600)
}

func (m *Mail) exec(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	st := m.Status(ctx)
	if !st.Installed {
		return "", fmt.Errorf("mail server container %q is not deployed yet", m.Container)
	}
	if !st.Running {
		return "", fmt.Errorf("mail server container %q is %s; start it before managing accounts", m.Container, st.State)
	}
	cctx, cancel := system.WithTimeout(ctx, timeout)
	defer cancel()
	full := append([]string{"exec", m.Container}, args...)
	out, stderr, err := m.Runner.Run(cctx, "", nil, "docker", full...)
	if err != nil {
		return "", fmt.Errorf("%s", system.CommandError("docker mailserver setup", stderr, err))
	}
	return strings.TrimSpace(string(out)), nil
}

// AddMailbox provisions an account and applies its quota.
func (m *Mail) AddMailbox(ctx context.Context, email, password string, quotaMB int) error {
	if quotaMB < 0 || quotaMB > 10*1024*1024 {
		return fmt.Errorf("quota is out of range")
	}
	if _, err := m.exec(ctx, 30*time.Second, "setup", "email", "add", email, password); err != nil {
		return err
	}
	if quotaMB > 0 {
		if _, err := m.exec(ctx, 20*time.Second, "setup", "quota", "set", email, strconv.Itoa(quotaMB)+"M"); err != nil {
			_, _ = m.exec(context.Background(), 20*time.Second, "setup", "email", "del", "-y", email)
			return fmt.Errorf("mailbox created but quota could not be applied: %w", err)
		}
	}
	return nil
}

// DeleteMailbox deletes an account and its stored mail.
func (m *Mail) DeleteMailbox(ctx context.Context, email string) error {
	_, err := m.exec(ctx, 30*time.Second, "setup", "email", "del", "-y", email)
	return err
}

// UpdateMailboxPassword changes an account password.
func (m *Mail) UpdateMailboxPassword(ctx context.Context, email, password string) error {
	_, err := m.exec(ctx, 30*time.Second, "setup", "email", "update", email, password)
	return err
}

// AddAlias creates an alias or forwarding address.
func (m *Mail) AddAlias(ctx context.Context, source, destination string) error {
	_, err := m.exec(ctx, 30*time.Second, "setup", "alias", "add", source, destination)
	return err
}

// DeleteAlias removes an alias.
func (m *Mail) DeleteAlias(ctx context.Context, source, destination string) error {
	_, err := m.exec(ctx, 30*time.Second, "setup", "alias", "del", source, destination)
	return err
}

// GenerateDKIM creates (or rotates) the Rspamd DKIM key for a domain and
// returns the TXT record value for mail._domainkey.<domain>.
func (m *Mail) GenerateDKIM(ctx context.Context, domain string) (string, error) {
	if _, err := NormalizeDomain(domain); err != nil {
		return "", err
	}
	selector := "mail"
	if _, err := m.exec(ctx, 60*time.Second, "setup", "config", "dkim", "--force", "domain", domain, "selector", selector); err != nil {
		return "", err
	}
	path := fmt.Sprintf("/tmp/docker-mailserver/rspamd/dkim/%s-%s.public.dns.txt", domain, selector)
	out, err := m.exec(ctx, 15*time.Second, "cat", path)
	if err != nil {
		return "", fmt.Errorf("DKIM key generated but the public record could not be read: %w", err)
	}
	// DMS writes one line containing the TXT value with its inner spacing intact.
	key := strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "").Replace(out))
	if !strings.HasPrefix(key, "v=DKIM1") {
		return "", fmt.Errorf("unexpected DKIM public record returned by the mail server")
	}
	return key, nil
}
