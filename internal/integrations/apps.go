package integrations

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// App store catalogue limits.
const (
	MaxAppArchiveDownload = 250 << 20 // 250 MiB compressed download cap
	MaxAppArchiveExtract  = 450 << 20 // 450 MiB uncompressed cap
	MaxAppArchiveFiles    = 25000
)

// AppDefinition describes one one-click installable application.
type AppDefinition struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Tagline       string   `json:"tagline"`
	Description   string   `json:"description"`
	Category      string   `json:"category"`
	Kind          string   `json:"kind"` // php or compose
	Version       string   `json:"version"`
	Runtime       string   `json:"runtime"`
	Requirements  string   `json:"requirements,omitempty"`
	AdminPath     string   `json:"admin_path"`
	AdminLabel    string   `json:"admin_label"`
	SetupHint     string   `json:"setup_hint,omitempty"`
	Glyph         string   `json:"glyph"`
	Accent        string   `json:"accent"`
	PHPVersionMin string   `json:"php_min,omitempty"`
	NoAdmin       bool     `json:"no_admin,omitempty"`
	SourceURL     string   `json:"-"`
	ArchiveFormat string   `json:"-"`
	ArchiveStrip  int      `json:"-"`
	DBPrefix      string   `json:"-"`
	ContainerPort int      `json:"-"`
	VolumePath    string   `json:"-"`
	VolumePaths   []string `json:"-"`
	Image         string   `json:"image,omitempty"`
}

// AppCredential is a one-time secret or connection value shown after install.
type AppCredential struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// AppCatalog returns the curated one-click app list in display order.
func AppCatalog() []AppDefinition {
	return []AppDefinition{
		{
			ID: "wordpress", Name: "WordPress", Glyph: "W", Accent: "#21759b",
			Tagline:     "The world's most popular website and blog platform",
			Description: "Publish posts, pages and media with themes and plugins. VPSDeck downloads WordPress, creates a dedicated database, writes wp-config.php and installs the admin account for you.",
			Category:    "CMS & Blog", Kind: "php", Version: "latest (6.x)", Runtime: "PHP 8.1+ · MariaDB",
			Requirements: "PHP 8.1 or newer · MariaDB", AdminPath: "/wp-admin/", AdminLabel: "WordPress admin",
			PHPVersionMin: "8.1", SourceURL: "https://wordpress.org/latest.tar.gz", ArchiveFormat: "tar.gz", ArchiveStrip: 1, DBPrefix: "wp",
		},
		{
			ID: "phpbb", Name: "phpBB", Glyph: "p", Accent: "#1e88e5",
			Tagline:     "Powerful, feature-rich bulletin board forum",
			Description: "A complete forum with categories, permissions, private messages and extensions. The official phpBB CLI installer creates the board, database tables and administrator account automatically.",
			Category:    "Forums", Kind: "php", Version: "3.3.20", Runtime: "PHP 8.1+ · MariaDB",
			Requirements: "PHP 8.1 or newer · MariaDB", AdminPath: "/adm/index.php", AdminLabel: "phpBB admin",
			PHPVersionMin: "8.1", SourceURL: "https://download.phpbb.com/pub/release/3.3/3.3.20/phpBB-3.3.20.zip", ArchiveFormat: "zip", ArchiveStrip: 1, DBPrefix: "phpbb",
		},
		{
			ID: "flarum", Name: "Flarum", Glyph: "F", Accent: "#e7672e",
			Tagline:     "Modern, fast forum software with a clean interface",
			Description: "A next-generation discussion platform with real-time updates and a polished mobile UI. VPSDeck uses Flarum's official prebuilt package and CLI installer, so no Composer run is needed.",
			Category:    "Forums", Kind: "php", Version: "2.1.0", Runtime: "PHP 8.3+ · MariaDB",
			Requirements: "PHP 8.3 or newer · MariaDB", AdminPath: "/admin", AdminLabel: "Flarum admin",
			PHPVersionMin: "8.3",
			SourceURL:     "https://github.com/flarum/installation-packages/releases/download/v2.1.0/flarum-v2.1.0-no-public-dir-php{php}.tar.gz",
			ArchiveFormat: "tar.gz", ArchiveStrip: 0, DBPrefix: "flarum",
		},
		{
			ID: "smf", Name: "Simple Machines Forum", Glyph: "S", Accent: "#4a7eb5",
			Tagline:     "Classic, full-featured community forum",
			Description: "Simple Machines Forum 2.1.8 with boards, permissions, private messages, themes and packages. VPSDeck uses the official v2.1.8 release source, creates a dedicated MariaDB database, writes Settings.php and completes the installer automatically to create your admin account.",
			Category:    "Forums", Kind: "php", Version: "2.1.8", Runtime: "PHP 8.1+ · MariaDB",
			Requirements: "PHP 8.1 or newer · MariaDB", AdminPath: "/index.php?action=admin", AdminLabel: "SMF admin",
			PHPVersionMin: "8.1", SourceURL: "https://github.com/SimpleMachines/SMF/archive/refs/tags/v2.1.8.tar.gz", ArchiveFormat: "tar.gz", ArchiveStrip: 1, DBPrefix: "smf",
		},
		{
			ID: "adminer", Name: "Adminer", Glyph: "A", Accent: "#d94f3d",
			Tagline:     "Single-file database manager for MySQL, MariaDB and PostgreSQL",
			Description: "Adminer 6.3.4 in one PHP file: browse tables, run SQL, edit rows, import and export dumps. Installed as index.php in a secure PHP site; log in with your database username and password (server localhost).",
			Category:    "Databases", Kind: "php", Version: "6.3.4", Runtime: "PHP 8.1+ · MySQL / MariaDB / PostgreSQL",
			Requirements: "PHP 8.1 or newer", AdminPath: "/", AdminLabel: "Open Adminer",
			SetupHint:     "Log in with your database server credentials: System MySQL or PostgreSQL, Server localhost, plus the database username/password.",
			PHPVersionMin: "8.1", NoAdmin: true,
			SourceURL: "https://github.com/vrana/adminer/releases/download/v6.3.4/adminer-6.3.4.php", ArchiveFormat: "php", ArchiveStrip: 0,
		},
		{
			ID: "roundcube", Name: "Roundcube", Glyph: "R", Accent: "#37beff",
			Tagline:     "Secure, full-featured webmail for your mail server",
			Description: "The latest Roundcube 1.7 security release with an official container image. IMAP and SMTP are preconfigured for mail.<domain> over TLS, with a persistent SQLite database and uploads up to 25 MB. Log in with your full email address and mailbox password.",
			Category:    "Email", Kind: "compose", Version: "1.7.7+", Runtime: "Docker · roundcube/roundcubemail:latest",
			AdminPath: "/", AdminLabel: "Open webmail", SetupHint: "Log in with your full email address (for example hello@example.com) and your mailbox password.",
			Image: "roundcube/roundcubemail:latest", ContainerPort: 80, VolumePath: "/var/roundcube/db",
			VolumePaths: []string{"/var/roundcube/db", "/var/roundcube/config"},
		},
		{
			ID: "uptime-kuma", Name: "Uptime Kuma", Glyph: "U", Accent: "#5cdd8b",
			Tagline:     "Self-hosted monitoring tool with a friendly UI",
			Description: "Monitor HTTP(s), TCP, ping, DNS and Docker containers with status pages and notifications. Deployed as a managed Docker Compose stack.",
			Category:    "Monitoring", Kind: "compose", Version: "1.x", Runtime: "Docker · louislam/uptime-kuma:1",
			AdminPath: "/", AdminLabel: "Open dashboard", SetupHint: "Open the site and create the admin account on first launch.",
			Image: "louislam/uptime-kuma:1", ContainerPort: 3001, VolumePath: "/app/data",
		},
		{
			ID: "vaultwarden", Name: "Vaultwarden", Glyph: "V", Accent: "#3b82f6",
			Tagline:     "Lightweight Bitwarden-compatible password manager",
			Description: "A fast, low-memory password vault compatible with Bitwarden apps and browser extensions. A random admin token is generated for the /admin panel.",
			Category:    "Security", Kind: "compose", Version: "latest", Runtime: "Docker · vaultwarden/server:latest",
			AdminPath: "/admin", AdminLabel: "Admin panel",
			SetupHint: "Create your account at the site root, then use the admin token at /admin to manage signups and settings.",
			Image:     "vaultwarden/server:latest", ContainerPort: 80, VolumePath: "/data",
		},
		{
			ID: "gitea", Name: "Gitea", Glyph: "G", Accent: "#609926",
			Tagline:     "Private Git hosting with issues, pull requests and CI",
			Description: "A lightweight self-hosted Git service. The stack preconfigures SQLite, the domain and the HTTPS root URL; finish the first-run setup in your browser.",
			Category:    "Developer tools", Kind: "compose", Version: "latest", Runtime: "Docker · gitea/gitea:latest",
			AdminPath: "/", AdminLabel: "Open Gitea", SetupHint: "Complete the first-run setup page. SQLite and the public URL are already prefilled.",
			Image: "gitea/gitea:latest", ContainerPort: 3000, VolumePath: "/data",
		},
		{
			ID: "n8n", Name: "n8n", Glyph: "n8n", Accent: "#ea4b71",
			Tagline:     "Workflow automation with hundreds of integrations",
			Description: "Build visual automation workflows that connect APIs, apps and AI models. Deployed with persistent workflow storage and secure HTTPS cookies.",
			Category:    "Automation", Kind: "compose", Version: "latest", Runtime: "Docker · n8nio/n8n:latest",
			AdminPath: "/", AdminLabel: "Open n8n", SetupHint: "Create the owner account on first visit.",
			Image: "n8nio/n8n:latest", ContainerPort: 5678, VolumePath: "/home/node/.n8n",
		},
	}
}

// AppByID finds a catalogue entry.
func AppByID(id string) (AppDefinition, bool) {
	for _, app := range AppCatalog() {
		if app.ID == id {
			return app, true
		}
	}
	return AppDefinition{}, false
}

// AppDownloadURL resolves the archive URL for a PHP version.
func AppDownloadURL(app AppDefinition, phpVersion string) (string, error) {
	if app.SourceURL == "" {
		return "", fmt.Errorf("app %s has no downloadable archive", app.ID)
	}
	if strings.Contains(app.SourceURL, "{php}") && strings.TrimSpace(phpVersion) == "" {
		return "", fmt.Errorf("app %s needs a PHP version to choose its archive", app.ID)
	}
	url := strings.ReplaceAll(app.SourceURL, "{php}", phpVersion)
	if strings.Contains(url, "{") {
		return "", fmt.Errorf("app %s needs a PHP version to choose its archive", app.ID)
	}
	return url, nil
}

// PHPVersionAtLeast compares "8.4" style versions.
func PHPVersionAtLeast(version, minimum string) bool {
	parse := func(v string) (int, int, bool) {
		parts := strings.SplitN(strings.TrimSpace(v), ".", 3)
		if len(parts) < 2 {
			return 0, 0, false
		}
		major, err1 := strconv.Atoi(parts[0])
		minor, err2 := strconv.Atoi(parts[1])
		return major, minor, err1 == nil && err2 == nil
	}
	maj, min, ok := parse(version)
	rmaj, rmin, rok := parse(minimum)
	if !ok || !rok {
		return false
	}
	return maj > rmaj || (maj == rmaj && min >= rmin)
}

// PickPHPForApp chooses the highest installed PHP version that satisfies the
// app's minimum. It returns "" when none is usable.
func PickPHPForApp(app AppDefinition, installed []string) string {
	best := ""
	for _, v := range installed {
		if app.PHPVersionMin != "" && !PHPVersionAtLeast(v, app.PHPVersionMin) {
			continue
		}
		if best == "" || PHPVersionAtLeast(v, best) {
			best = v
		}
	}
	return best
}

var secretAlphabet = []byte("ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789-_!@%+=")

func randomFrom(chars string, n int) (string, error) {
	if n <= 0 {
		return "", errors.New("invalid secret length")
	}
	out := make([]byte, n)
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i := range out {
		out[i] = chars[int(buf[i])%len(chars)]
	}
	return string(out), nil
}

// GenerateAppPassword makes a strong password containing upper, lower, digit
// and symbol characters. Characters that need escaping in PHP/YAML/Compose are
// intentionally avoided.
func GenerateAppPassword(n int) (string, error) {
	if n < 12 {
		n = 16
	}
	classes := []string{"ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "-_!@%+="}
	out := make([]byte, 0, n)
	for _, c := range classes {
		ch, err := randomFrom(c, 1)
		if err != nil {
			return "", err
		}
		out = append(out, ch[0])
	}
	rest, err := randomFrom(string(secretAlphabet), n-len(out))
	if err != nil {
		return "", err
	}
	out = append(out, rest...)
	// Fisher-Yates shuffle with crypto randomness.
	buf := make([]byte, len(out))
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i := len(out) - 1; i > 0; i-- {
		j := int(buf[i]) % (i + 1)
		out[i], out[j] = out[j], out[i]
	}
	return string(out), nil
}

// GenerateAppSecret returns a URL-safe secret for tokens and keys.
func GenerateAppSecret(n int) (string, error) {
	const alpha = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	return randomFrom(alpha, n)
}

func normalizeArchiveName(name string) (string, error) {
	if name == "" || strings.ContainsRune(name, 0) || strings.Contains(name, "\\") {
		return "", fmt.Errorf("%w: invalid archive entry name", ErrInvalidPath)
	}
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("%w: absolute archive entry %q", ErrInvalidPath, name)
	}
	cleaned := path.Clean(name)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("%w: archive entry escapes the destination (%q)", ErrInvalidPath, name)
	}
	return cleaned, nil
}

func archiveRelPath(name string, strip int) (string, bool, error) {
	cleaned, err := normalizeArchiveName(name)
	if err != nil {
		return "", false, err
	}
	if cleaned == "." {
		return "", false, nil
	}
	parts := strings.Split(cleaned, "/")
	if len(parts) <= strip {
		return "", false, nil
	}
	rel := strings.Join(parts[strip:], "/")
	if rel == "" || rel == "." {
		return "", false, nil
	}
	if _, err := normalizeArchiveName(rel); err != nil {
		return "", false, err
	}
	return rel, true, nil
}

func safeArchiveTarget(destDir, rel string) (string, error) {
	target := filepath.Join(destDir, filepath.FromSlash(rel))
	if !withinRoot(destDir, target) || target == destDir {
		return "", fmt.Errorf("%w: archive entry escapes the destination", ErrInvalidPath)
	}
	return target, nil
}

// ExtractArchive safely unpacks a .tar.gz or .zip into destDir. It strips
// leading path components, rejects symlinks/special files and path traversal,
// enforces file/size limits, and normalises permissions to 0644/0755.
func ExtractArchive(archivePath, format, destDir string, strip int) error {
	if strip < 0 {
		return fmt.Errorf("invalid archive strip count")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	switch format {
	case "tar.gz", "tgz":
		return extractTarGz(archivePath, destDir, strip)
	case "zip":
		return extractZip(archivePath, destDir, strip)
	default:
		return fmt.Errorf("unsupported archive format %q", format)
	}
}

func extractTarGz(archivePath, destDir string, strip int) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("archive is not a valid gzip file: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	files := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		switch hdr.Typeflag {
		case tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName, tar.TypeGNULongLink:
			continue
		case tar.TypeDir, tar.TypeReg:
		case tar.TypeSymlink, tar.TypeLink:
			return fmt.Errorf("%w: archive contains a symbolic or hard link (%q)", ErrSymlink, hdr.Name)
		default:
			return fmt.Errorf("%w: archive contains an unsupported entry type (%q)", ErrInvalidPath, hdr.Name)
		}
		rel, keep, rerr := archiveRelPath(hdr.Name, strip)
		if rerr != nil {
			return rerr
		}
		if !keep {
			continue
		}
		target, terr := safeArchiveTarget(destDir, rel)
		if terr != nil {
			return terr
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if hdr.Size < 0 || hdr.Size > MaxAppArchiveExtract || total+hdr.Size > MaxAppArchiveExtract {
			return fmt.Errorf("%w: archive expands beyond the %d MB limit", ErrTooLarge, MaxAppArchiveExtract>>20)
		}
		files++
		if files > MaxAppArchiveFiles {
			return fmt.Errorf("%w: archive contains too many files", ErrTooLarge)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if hdr.Mode&0o111 != 0 {
			mode = 0o755
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}
		n, cerr := io.Copy(out, io.LimitReader(tr, hdr.Size))
		closeErr := out.Close()
		if cerr != nil {
			return cerr
		}
		if closeErr != nil {
			return closeErr
		}
		if n != hdr.Size {
			return fmt.Errorf("archive entry %q was truncated", hdr.Name)
		}
		total += n
		if err := os.Chmod(target, mode); err != nil {
			return err
		}
	}
	return nil
}

func extractZip(archivePath, destDir string, strip int) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("archive is not a valid zip file: %w", err)
	}
	defer zr.Close()
	var total int64
	files := 0
	for _, zf := range zr.File {
		mode := zf.Mode()
		if mode&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: archive contains a symbolic link (%q)", ErrSymlink, zf.Name)
		}
		if !mode.IsRegular() && !mode.IsDir() {
			return fmt.Errorf("%w: archive contains an unsupported entry (%q)", ErrInvalidPath, zf.Name)
		}
		rel, keep, rerr := archiveRelPath(zf.Name, strip)
		if rerr != nil {
			return rerr
		}
		if !keep {
			continue
		}
		target, terr := safeArchiveTarget(destDir, rel)
		if terr != nil {
			return terr
		}
		if mode.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		size := int64(zf.UncompressedSize64)
		if size < 0 || size > MaxAppArchiveExtract || total+size > MaxAppArchiveExtract {
			return fmt.Errorf("%w: archive expands beyond the %d MB limit", ErrTooLarge, MaxAppArchiveExtract>>20)
		}
		files++
		if files > MaxAppArchiveFiles {
			return fmt.Errorf("%w: archive contains too many files", ErrTooLarge)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		fmode := os.FileMode(0o644)
		if mode&0o111 != 0 {
			fmode = 0o755
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fmode)
		if err != nil {
			rc.Close()
			return err
		}
		n, cerr := io.Copy(out, io.LimitReader(rc, MaxAppArchiveExtract-total+1))
		rc.Close()
		closeErr := out.Close()
		if cerr != nil {
			return cerr
		}
		if closeErr != nil {
			return closeErr
		}
		if n > MaxAppArchiveExtract-total {
			return fmt.Errorf("%w: archive expands beyond the %d MB limit", ErrTooLarge, MaxAppArchiveExtract>>20)
		}
		total += n
		if err := os.Chmod(target, fmode); err != nil {
			return err
		}
	}
	return nil
}

// DownloadAppArchive fetches url into dest with a size cap.
func DownloadAppArchive(ctx context.Context, client *http.Client, url, dest string, maxBytes int64) (int64, error) {
	if maxBytes <= 0 {
		maxBytes = MaxAppArchiveDownload
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	// Some official download servers (phpBB) reject browser-like user agents
	// from datacenter IPs but allow standard CLI agents.
	req.Header.Set("User-Agent", "curl/8.14.1")
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("download failed: %s returned HTTP %d", url, resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return 0, fmt.Errorf("%w: archive is larger than %d MB", ErrTooLarge, maxBytes>>20)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	n, cerr := io.Copy(out, io.LimitReader(resp.Body, maxBytes+1))
	closeErr := out.Close()
	if cerr != nil {
		return 0, fmt.Errorf("download failed: %w", cerr)
	}
	if closeErr != nil {
		return 0, closeErr
	}
	if n > maxBytes {
		_ = os.Remove(dest)
		return 0, fmt.Errorf("%w: archive is larger than %d MB", ErrTooLarge, maxBytes>>20)
	}
	return n, nil
}

func phpQuote(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "'", "\\'")
	return "'" + s + "'"
}

// WordPressConfig renders wp-config.php for a freshly extracted WordPress.
func WordPressConfig(domain, dbName, dbUser, dbPass, tablePrefix string, salts [8]string) string {
	var b strings.Builder
	b.WriteString("<?php\n")
	b.WriteString("// Generated by VPSDeck app installer.\n")
	fmt.Fprintf(&b, "define( 'DB_NAME', %s );\n", phpQuote(dbName))
	fmt.Fprintf(&b, "define( 'DB_USER', %s );\n", phpQuote(dbUser))
	fmt.Fprintf(&b, "define( 'DB_PASSWORD', %s );\n", phpQuote(dbPass))
	b.WriteString("define( 'DB_HOST', 'localhost' );\n")
	b.WriteString("define( 'DB_CHARSET', 'utf8mb4' );\n")
	b.WriteString("define( 'DB_COLLATE', '' );\n\n")
	names := []string{"AUTH_KEY", "SECURE_AUTH_KEY", "LOGGED_IN_KEY", "NONCE_KEY", "AUTH_SALT", "SECURE_AUTH_SALT", "LOGGED_IN_SALT", "NONCE_SALT"}
	for i, n := range names {
		fmt.Fprintf(&b, "define( '%s', %s );\n", n, phpQuote(salts[i]))
	}
	fmt.Fprintf(&b, "\n$table_prefix = %s;\n\n", phpQuote(tablePrefix))
	b.WriteString("define( 'WP_DEBUG', false );\n")
	fmt.Fprintf(&b, "define( 'WP_HOME', %s );\n", phpQuote("https://"+domain))
	fmt.Fprintf(&b, "define( 'WP_SITEURL', %s );\n", phpQuote("https://"+domain))
	b.WriteString("define( 'FS_METHOD', 'direct' );\n\n")
	b.WriteString("if ( ! defined( 'ABSPATH' ) ) {\n\tdefine( 'ABSPATH', __DIR__ . '/' );\n}\n")
	b.WriteString("require_once ABSPATH . 'wp-settings.php';\n")
	return b.String()
}

// WordPressInstallScript is executed inside the site as www-data. It reads a
// JSON file with title/root/user/email/password and runs wp_install().
const WordPressInstallScript = `<?php
$cfg = json_decode(file_get_contents($argv[1]), true);
if (!is_array($cfg)) { fwrite(STDERR, "invalid install config\n"); exit(2); }
$_SERVER['HTTP_HOST'] = $cfg['domain'];
$_SERVER['SERVER_NAME'] = $cfg['domain'];
$_SERVER['SERVER_PORT'] = '443';
$_SERVER['HTTPS'] = 'on';
$_SERVER['REQUEST_URI'] = '/';
$_SERVER['SERVER_PROTOCOL'] = 'HTTP/1.1';
$_SERVER['REQUEST_METHOD'] = 'GET';
$_SERVER['REMOTE_ADDR'] = '127.0.0.1';
define('WP_INSTALLING', true);
require $cfg['root'] . '/wp-load.php';
require_once ABSPATH . 'wp-admin/includes/upgrade.php';
if (is_blog_installed()) { fwrite(STDERR, "WordPress is already installed\n"); exit(2); }
$result = wp_install($cfg['title'], $cfg['user'], $cfg['email'], true, '', $cfg['password']);
if (is_wp_error($result)) { fwrite(STDERR, $result->get_error_message() . "\n"); exit(1); }
echo "WordPress installed\n";
`

func yamlQuote(s string) string { return strconv.Quote(s) }

// PhpBBInstallYAML renders the config file consumed by install/phpbbcli.php.
func PhpBBInstallYAML(domain, boardName, boardDescription, adminUser, adminPass, adminEmail, dbName, dbUser, dbPass string) string {
	var b strings.Builder
	b.WriteString("installer:\n")
	b.WriteString("    admin:\n")
	fmt.Fprintf(&b, "        name: %s\n", yamlQuote(adminUser))
	fmt.Fprintf(&b, "        password: %s\n", yamlQuote(adminPass))
	fmt.Fprintf(&b, "        email: %s\n", yamlQuote(adminEmail))
	b.WriteString("    board:\n")
	b.WriteString("        lang: \"en\"\n")
	fmt.Fprintf(&b, "        name: %s\n", yamlQuote(boardName))
	fmt.Fprintf(&b, "        description: %s\n", yamlQuote(boardDescription))
	b.WriteString("    database:\n")
	b.WriteString("        dbms: \"mysqli\"\n")
	b.WriteString("        dbhost: \"localhost\"\n")
	b.WriteString("        dbport: 3306\n")
	fmt.Fprintf(&b, "        dbuser: %s\n", yamlQuote(dbUser))
	fmt.Fprintf(&b, "        dbpasswd: %s\n", yamlQuote(dbPass))
	fmt.Fprintf(&b, "        dbname: %s\n", yamlQuote(dbName))
	b.WriteString("        table_prefix: \"phpbb_\"\n")
	b.WriteString("    email:\n")
	b.WriteString("        enabled: false\n")
	b.WriteString("        smtp_delivery: false\n")
	b.WriteString("        smtp_host: null\n")
	b.WriteString("        smtp_port: null\n")
	b.WriteString("        smtp_auth: null\n")
	b.WriteString("        smtp_user: null\n")
	b.WriteString("        smtp_pass: null\n")
	b.WriteString("    server:\n")
	b.WriteString("        cookie_secure: true\n")
	b.WriteString("        server_protocol: \"https://\"\n")
	b.WriteString("        force_server_vars: true\n")
	fmt.Fprintf(&b, "        server_name: %s\n", yamlQuote(domain))
	b.WriteString("        server_port: 443\n")
	b.WriteString("        script_path: \"/\"\n")
	b.WriteString("    extensions: []\n")
	return b.String()
}

// FlarumInstallJSON builds the configuration consumed by `php flarum install`.
func FlarumInstallJSON(domain, forumTitle, adminUser, adminPass, adminEmail, dbName, dbUser, dbPass string) ([]byte, error) {
	payload := map[string]any{
		"debug":   false,
		"baseUrl": "https://" + domain,
		"databaseConfiguration": map[string]any{
			"driver": "mariadb", "host": "localhost", "port": 3306,
			"database": dbName, "username": dbUser, "password": dbPass, "prefix": "",
		},
		"adminUser": map[string]any{"username": adminUser, "password": adminPass, "email": adminEmail},
		"settings":  map[string]any{"forum_title": forumTitle},
	}
	return json.MarshalIndent(payload, "", "  ")
}

// BuildAppCompose creates the Compose YAML, secret .env values and one-time
// credentials for a container-based app. secret is a generated random token.
func BuildAppCompose(app AppDefinition, slug, domain, adminEmail, secret string) (yamlText string, envFile map[string]string, creds []AppCredential, err error) {
	if app.Kind != "compose" || app.Image == "" || app.ContainerPort <= 0 || (app.VolumePath == "" && len(app.VolumePaths) == 0) {
		return "", nil, nil, fmt.Errorf("app %s is not a compose app", app.ID)
	}
	volumePaths := app.VolumePaths
	if len(volumePaths) == 0 {
		volumePaths = []string{app.VolumePath}
	}
	env := map[string]string{}
	envFile = map[string]string{}
	switch app.ID {
	case "uptime-kuma":
		env["TZ"] = "UTC"
	case "vaultwarden":
		env["DOMAIN"] = "https://" + domain
		env["SIGNUPS_ALLOWED"] = "true"
		env["ADMIN_TOKEN"] = "${VAULTWARDEN_ADMIN_TOKEN}"
		envFile["VAULTWARDEN_ADMIN_TOKEN"] = secret
		creds = append(creds, AppCredential{Label: "Admin token (for /admin)", Value: secret})
	case "gitea":
		env["USER_UID"] = "1000"
		env["USER_GID"] = "1000"
		env["GITEA__database__DB_TYPE"] = "sqlite3"
		env["GITEA__server__DOMAIN"] = domain
		env["GITEA__server__ROOT_URL"] = "https://" + domain + "/"
		env["GITEA__server__SSH_DOMAIN"] = domain
		env["GITEA__service__DISABLE_REGISTRATION"] = "true"
		if adminEmail != "" {
			env["GITEA__server__EMAIL"] = adminEmail
		}
	case "n8n":
		env["N8N_HOST"] = domain
		env["N8N_PORT"] = "5678"
		env["N8N_PROTOCOL"] = "https"
		env["WEBHOOK_URL"] = "https://" + domain + "/"
		env["N8N_SECURE_COOKIE"] = "true"
		env["GENERIC_TIMEZONE"] = "UTC"
		env["TZ"] = "UTC"
	case "roundcube":
		// Derive the mail hostname from the webmail domain:
		// webmail.forum.af -> mail.forum.af, forum.af -> mail.forum.af.
		baseDomain := domain
		if strings.Count(domain, ".") >= 2 {
			if i := strings.Index(domain, "."); i > 0 {
				baseDomain = domain[i+1:]
			}
		}
		mailHost := "mail." + baseDomain
		env["ROUNDCUBEMAIL_DEFAULT_HOST"] = "ssl://" + mailHost
		env["ROUNDCUBEMAIL_DEFAULT_PORT"] = "993"
		env["ROUNDCUBEMAIL_SMTP_SERVER"] = "tls://" + mailHost
		env["ROUNDCUBEMAIL_SMTP_PORT"] = "587"
		env["ROUNDCUBEMAIL_DB_TYPE"] = "sqlite"
		env["ROUNDCUBEMAIL_SKIN"] = "elastic"
		env["ROUNDCUBEMAIL_PLUGINS"] = "archive,zipdownload"
		env["ROUNDCUBEMAIL_UPLOAD_MAX_FILESIZE"] = "25M"
	default:
		return "", nil, nil, fmt.Errorf("no compose template for app %s", app.ID)
	}
	var b strings.Builder
	b.WriteString("services:\n")
	b.WriteString("  app:\n")
	fmt.Fprintf(&b, "    image: %s\n", yamlQuote(app.Image))
	b.WriteString("    restart: \"unless-stopped\"\n")
	b.WriteString("    ports:\n")
	fmt.Fprintf(&b, "      - \"127.0.0.1:__HOST_PORT__:%d\"\n", app.ContainerPort)
	if len(env) > 0 {
		b.WriteString("    environment:\n")
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "      %s: %s\n", k, yamlQuote(env[k]))
		}
	}
	b.WriteString("    volumes:\n")
	volumeNames := make([]string, len(volumePaths))
	for i, p := range volumePaths {
		name := "data"
		if i > 0 {
			name = "data" + strconv.Itoa(i+1)
		}
		volumeNames[i] = name
		fmt.Fprintf(&b, "      - %s\n", yamlQuote(name+":"+p))
	}
	b.WriteString("volumes:\n")
	for _, name := range volumeNames {
		fmt.Fprintf(&b, "  %s:\n", name)
	}
	return b.String(), envFile, creds, nil
}

// FillComposePort replaces the reserved host port placeholder.
func FillComposePort(yamlText string, hostPort int) string {
	return strings.ReplaceAll(yamlText, "__HOST_PORT__", strconv.Itoa(hostPort))
}
