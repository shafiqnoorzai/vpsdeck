package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Version is set at build time with -ldflags "-X .../internal/config.Version=x.y.z".
var Version = "0.12.0"

// Config holds runtime configuration for VPSDeck. Every value can be overridden
// with an environment variable so the panel stays easy to deploy and test.
type Config struct {
	Addr             string
	DataDir          string
	WebRoot          string
	Caddyfile        string
	CaddySitesDir    string
	CaddyBin         string
	ZoneDir          string
	DNSConfDir       string
	NamedCheckZone   string
	NamedCheckConf   string
	DockerBin        string
	MailContainer    string
	PHPSocketDir     string
	UpdateAPIURL     string
	MySQLUser        string
	MySQLPassword    string
	MySQLHost        string
	PGOSUser         string
	PGPassword       string
	DryRun           bool
	SecureCookies    bool
	AllowExternalDir bool
}

// Load reads configuration from the environment and applies Debian/Ubuntu defaults.
func Load() Config {
	dataDir := env("VPSDECK_DATA_DIR", "/var/lib/vpsdeck")
	dryRun := envBool("VPSDECK_DRY_RUN", false)
	caddyfile := env("VPSDECK_CADDYFILE", "/etc/caddy/Caddyfile")
	caddySites := env("VPSDECK_CADDY_SITES_DIR", "/etc/caddy/vpsdeck")
	zoneDir := env("VPSDECK_DNS_ZONES_DIR", "/var/lib/bind/vpsdeck")
	dnsConfDir := env("VPSDECK_DNS_CONF_DIR", "/etc/bind/vpsdeck")
	if dryRun {
		caddyfile = filepath.Join(dataDir, "generated", "caddy", "Caddyfile")
		caddySites = filepath.Join(dataDir, "generated", "caddy", "sites")
		zoneDir = filepath.Join(dataDir, "generated", "bind", "zones")
		dnsConfDir = filepath.Join(dataDir, "generated", "bind", "conf")
	}
	return Config{
		Addr:             env("VPSDECK_ADDR", ":8080"),
		DataDir:          dataDir,
		WebRoot:          filepath.Clean(env("VPSDECK_WEB_ROOT", "/var/www/vpsdeck")),
		Caddyfile:        caddyfile,
		CaddySitesDir:    caddySites,
		CaddyBin:         env("VPSDECK_CADDY_BIN", "caddy"),
		ZoneDir:          zoneDir,
		DNSConfDir:       dnsConfDir,
		NamedCheckZone:   env("VPSDECK_NAMED_CHECKZONE", "named-checkzone"),
		NamedCheckConf:   env("VPSDECK_NAMED_CHECKCONF", "named-checkconf"),
		DockerBin:        env("VPSDECK_DOCKER_BIN", "docker"),
		MailContainer:    env("VPSDECK_MAIL_CONTAINER", "vpsdeck-mail"),
		PHPSocketDir:     env("VPSDECK_PHP_SOCKET_DIR", "/run/php"),
		UpdateAPIURL:     env("VPSDECK_UPDATE_API_URL", "https://api.github.com/repos/shafiqnoorzai/vpsdeck/releases/latest"),
		MySQLUser:        env("VPSDECK_MYSQL_USER", "root"),
		MySQLPassword:    os.Getenv("VPSDECK_MYSQL_PASSWORD"),
		MySQLHost:        os.Getenv("VPSDECK_MYSQL_HOST"),
		PGOSUser:         env("VPSDECK_PSQL_OS_USER", "postgres"),
		PGPassword:       os.Getenv("VPSDECK_PG_PASSWORD"),
		DryRun:           dryRun,
		SecureCookies:    envBool("VPSDECK_SECURE_COOKIES", false),
		AllowExternalDir: envBool("VPSDECK_ALLOW_EXTERNAL_ROOTS", false),
	}
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}
