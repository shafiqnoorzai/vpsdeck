package integrations

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppCatalogAndPHPSelection(t *testing.T) {
	apps := AppCatalog()
	if len(apps) < 7 {
		t.Fatalf("expected at least 7 apps, got %d", len(apps))
	}
	seen := map[string]bool{}
	phpApps := 0
	composeApps := 0
	for _, a := range apps {
		if a.ID == "" || a.Name == "" || a.Tagline == "" || a.Category == "" || a.Glyph == "" || a.Accent == "" {
			t.Errorf("catalogue entry incomplete: %+v", a)
		}
		if seen[a.ID] {
			t.Errorf("duplicate app id %q", a.ID)
		}
		seen[a.ID] = true
		if a.AdminPath == "" || a.AdminLabel == "" || a.Runtime == "" {
			t.Errorf("app %s missing admin/runtime metadata", a.ID)
		}
		switch a.Kind {
		case "php":
			phpApps++
			if a.SourceURL == "" || a.PHPVersionMin == "" {
				t.Errorf("php app %s missing source/php version: %+v", a.ID, a)
			}
			if a.ArchiveFormat == "php" {
				if !a.NoAdmin || a.DBPrefix != "" {
					t.Errorf("single-file php app %s metadata incomplete: %+v", a.ID, a)
				}
			} else if (a.ArchiveFormat != "tar.gz" && a.ArchiveFormat != "zip") || a.DBPrefix == "" {
				t.Errorf("php app %s incomplete: %+v", a.ID, a)
			}
		case "compose":
			composeApps++
			if a.Image == "" || a.ContainerPort <= 0 || a.VolumePath == "" {
				t.Errorf("compose app %s incomplete: %+v", a.ID, a)
			}
		default:
			t.Errorf("app %s has unknown kind %q", a.ID, a.Kind)
		}
	}
	for _, id := range []string{"wordpress", "phpbb", "flarum", "uptime-kuma", "vaultwarden", "gitea", "n8n"} {
		if !seen[id] {
			t.Errorf("catalogue missing %s", id)
		}
	}
	if phpApps < 3 || composeApps < 4 {
		t.Errorf("expected >=3 php and >=4 compose apps, got %d/%d", phpApps, composeApps)
	}
	if app, ok := AppByID("wordpress"); !ok || app.Name != "WordPress" {
		t.Errorf("AppByID(wordpress) failed: %+v %v", app, ok)
	}
	if _, ok := AppByID("does-not-exist"); ok {
		t.Error("unknown app id accepted")
	}

	flarum, _ := AppByID("flarum")
	url, err := AppDownloadURL(flarum, "8.4")
	if err != nil || url != "https://github.com/flarum/installation-packages/releases/download/v2.1.0/flarum-v2.1.0-no-public-dir-php8.4.tar.gz" {
		t.Errorf("Flarum download URL = %q, %v", url, err)
	}
	wp, _ := AppByID("wordpress")
	if u, err := AppDownloadURL(wp, ""); err != nil || u != "https://wordpress.org/latest.tar.gz" {
		t.Errorf("WordPress URL = %q, %v", u, err)
	}
	if _, err := AppDownloadURL(flarum, ""); err == nil {
		t.Error("Flarum URL without PHP version should fail")
	}

	if !PHPVersionAtLeast("8.4", "8.3") || !PHPVersionAtLeast("8.3", "8.3") || PHPVersionAtLeast("8.2", "8.3") || !PHPVersionAtLeast("8.10", "8.9") {
		t.Error("PHPVersionAtLeast comparison wrong")
	}
	if got := PickPHPForApp(flarum, []string{"8.1", "8.2", "8.4", "8.3"}); got != "8.4" {
		t.Errorf("PickPHPForApp(flarum) = %q, want 8.4", got)
	}
	if got := PickPHPForApp(flarum, []string{"8.1", "8.2"}); got != "" {
		t.Errorf("PickPHPForApp(flarum, old) = %q, want empty", got)
	}
	if got := PickPHPForApp(wp, []string{"8.1", "8.2"}); got != "8.2" {
		t.Errorf("PickPHPForApp(wordpress) = %q, want 8.2", got)
	}
}

func TestGenerateAppPasswords(t *testing.T) {
	for _, n := range []int{0, 12, 16, 24} {
		pw, err := GenerateAppPassword(n)
		if err != nil {
			t.Fatal(err)
		}
		want := n
		if want < 12 {
			want = 16
		}
		if len(pw) != want {
			t.Errorf("password length = %d, want %d", len(pw), want)
		}
		if !strings.ContainsAny(pw, "ABCDEFGHJKLMNPQRSTUVWXYZ") || !strings.ContainsAny(pw, "abcdefghijkmnopqrstuvwxyz") ||
			!strings.ContainsAny(pw, "23456789") || !strings.ContainsAny(pw, "-_!@%+=") {
			t.Errorf("password %q does not contain all character classes", pw)
		}
		if strings.ContainsAny(pw, "'\"\\$`\x00") {
			t.Errorf("password contains unsafe characters: %q", pw)
		}
	}
	a, _ := GenerateAppSecret(32)
	b, _ := GenerateAppSecret(32)
	if len(a) != 32 || len(b) != 32 || a == b {
		t.Errorf("GenerateAppSecret not random/length: %q %q", a, b)
	}
}

func makeTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: int64(e.mode), Size: int64(len(e.body))}
		if e.typ != 0 {
			hdr.Typeflag = e.typ
		} else {
			hdr.Typeflag = tar.TypeReg
		}
		if e.link != "" {
			hdr.Linkname = e.link
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.typ == 0 || e.typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type tarEntry struct {
	name string
	mode int64
	body string
	typ  byte
	link string
}

func TestExtractTarGz(t *testing.T) {
	data := makeTarGz(t, []tarEntry{
		{name: "app/", mode: 0o755, typ: tar.TypeDir},
		{name: "app/index.php", mode: 0o644, body: "<?php echo 'hi';"},
		{name: "app/bin/run.sh", mode: 0o755, body: "#!/bin/sh\necho hi\n"},
		{name: "app/sub/", mode: 0o755, typ: tar.TypeDir},
		{name: "app/sub/data.txt", mode: 0o600, body: "nested"},
	})
	archive := filepath.Join(t.TempDir(), "app.tar.gz")
	if err := os.WriteFile(archive, data, 0o600); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := ExtractArchive(archive, "tar.gz", dest, 1); err != nil {
		t.Fatalf("extract: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "index.php"))
	if err != nil || string(got) != "<?php echo 'hi';" {
		t.Errorf("index.php = %q, %v", got, err)
	}
	if info, _ := os.Stat(filepath.Join(dest, "bin/run.sh")); info == nil || info.Mode().Perm() != 0o755 {
		t.Errorf("executable mode not preserved: %v", info)
	}
	if info, _ := os.Stat(filepath.Join(dest, "sub/data.txt")); info == nil || info.Mode().Perm() != 0o644 {
		t.Errorf("regular file mode should be normalised to 0644: %v", info)
	}

	badCases := map[string][]tarEntry{
		"traversal": {{name: "app/../../evil.txt", body: "x"}},
		"absolute":  {{name: "/etc/evil.txt", body: "x"}},
		"symlink":   {{name: "app/link", mode: 0o777, typ: tar.TypeSymlink, link: "/etc/passwd"}},
		"hardlink":  {{name: "app/hard", mode: 0o644, typ: tar.TypeLink, link: "app/file"}},
	}
	for name, entries := range badCases {
		t.Run(name, func(t *testing.T) {
			a := filepath.Join(t.TempDir(), "bad.tar.gz")
			if err := os.WriteFile(a, makeTarGz(t, entries), 0o600); err != nil {
				t.Fatal(err)
			}
			d := t.TempDir()
			err := ExtractArchive(a, "tar.gz", d, 1)
			if err == nil {
				t.Fatalf("expected error for %s archive", name)
			}
			if name == "symlink" && !errors.Is(err, ErrSymlink) {
				t.Errorf("symlink error = %v, want ErrSymlink", err)
			}
			if _, statErr := os.Stat(filepath.Join(d, "..", "evil.txt")); !os.IsNotExist(statErr) {
				t.Errorf("archive entry escaped destination in %s case", name)
			}
		})
	}
}

func makeZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		hdr.SetMode(e.mode)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type zipEntry struct {
	name string
	mode os.FileMode
	body string
}

func TestExtractZip(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "app.zip")
	data := makeZip(t, []zipEntry{
		{name: "phpBB3/", mode: os.ModeDir | 0o755},
		{name: "phpBB3/index.php", mode: 0o644, body: "<?php phpbb;"},
		{name: "phpBB3/install/", mode: os.ModeDir | 0o755},
		{name: "phpBB3/install/installer.php", mode: 0o755, body: "<?php installer;"},
	})
	if err := os.WriteFile(archive, data, 0o600); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := ExtractArchive(archive, "zip", dest, 1); err != nil {
		t.Fatalf("extract zip: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "index.php")); err != nil || string(b) != "<?php phpbb;" {
		t.Errorf("extracted index.php = %q, %v", b, err)
	}
	// The top-level directory itself was stripped; files from deeper paths remain.
	if _, err := os.Stat(filepath.Join(dest, "install/installer.php")); err != nil {
		t.Errorf("nested zip entry missing: %v", err)
	}

	for name, entries := range map[string][]zipEntry{
		"traversal": {{name: "../../evil.php", mode: 0o644, body: "x"}},
		"symlink":   {{name: "phpBB3/link", mode: os.ModeSymlink | 0o777, body: "/etc/passwd"}},
	} {
		t.Run(name, func(t *testing.T) {
			a := filepath.Join(t.TempDir(), "bad.zip")
			if err := os.WriteFile(a, makeZip(t, entries), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := ExtractArchive(a, "zip", t.TempDir(), 1); err == nil {
				t.Fatalf("expected error for %s zip", name)
			} else if name == "symlink" && !errors.Is(err, ErrSymlink) {
				t.Errorf("symlink zip error = %v, want ErrSymlink", err)
			}
		})
	}
}

func TestDownloadAppArchive(t *testing.T) {
	payload := []byte(strings.Repeat("vpsdeck", 100))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write(payload)
		case "/notfound":
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	client := srv.Client()
	dest := filepath.Join(t.TempDir(), "archive.tgz")
	n, err := DownloadAppArchive(context.Background(), client, srv.URL+"/ok", dest, 10000)
	if err != nil || n != int64(len(payload)) {
		t.Fatalf("download = %d, %v", n, err)
	}
	if b, _ := os.ReadFile(dest); !bytes.Equal(b, payload) {
		t.Error("downloaded bytes differ")
	}
	if _, err := DownloadAppArchive(context.Background(), client, srv.URL+"/notfound", dest, 10000); err == nil {
		t.Error("404 download did not return an error")
	}
	if _, err := DownloadAppArchive(context.Background(), client, srv.URL+"/ok", dest, 10); !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversize download error = %v, want ErrTooLarge", err)
	}
	if _, err := DownloadAppArchive(context.Background(), client, "http://127.0.0.1:1/nope", dest, 10); err == nil {
		t.Error("connection failure did not return an error")
	}
}

func TestAppConfigTemplates(t *testing.T) {
	salts := [8]string{"a1", "b2", "c3", "d4", "e5", "f6", "g7", "h8"}
	wp := WordPressConfig("blog.example.com", "wp_abc123", "wp_abc123", "pa'ss\\word", "wp_", salts)
	for _, want := range []string{
		"define( 'DB_NAME', 'wp_abc123' );",
		`define( 'DB_PASSWORD', 'pa\'ss\\word' );`,
		"define( 'DB_HOST', 'localhost' );",
		"define( 'AUTH_KEY', 'a1' );", "define( 'NONCE_SALT', 'h8' );",
		"$table_prefix = 'wp_';",
		"define( 'WP_HOME', 'https://blog.example.com' );",
		"define( 'WP_SITEURL', 'https://blog.example.com' );",
		"require_once ABSPATH . 'wp-settings.php';",
	} {
		if !strings.Contains(wp, want) {
			t.Errorf("wp-config missing %q:\n%s", want, wp)
		}
	}

	yaml := PhpBBInstallYAML("forum.example.com", "My Board", "A board", "admin", "Str0ng!Pass", "admin@forum.example.com", "phpbb_abc123", "phpbb_abc123", "dbpass")
	for _, want := range []string{
		"installer:", "name: \"admin\"", "password: \"Str0ng!Pass\"", "email: \"admin@forum.example.com\"",
		"name: \"My Board\"", "dbms: \"mysqli\"", "dbhost: \"localhost\"", "dbuser: \"phpbb_abc123\"",
		"dbname: \"phpbb_abc123\"", "table_prefix: \"phpbb_\"", "cookie_secure: true", "server_protocol: \"https://\"",
		"force_server_vars: true", "server_name: \"forum.example.com\"", "server_port: 443", "script_path: \"/\"",
	} {
		if !strings.Contains(yaml, want) {
			t.Errorf("phpBB yaml missing %q:\n%s", want, yaml)
		}
	}

	raw, err := FlarumInstallJSON("discuss.example.com", "Discuss", "admin", "Str0ng!Pass", "admin@discuss.example.com", "flarum_abc123", "flarum_abc123", "dbpass")
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("Flarum config is not valid JSON: %v", err)
	}
	if decoded["baseUrl"] != "https://discuss.example.com" {
		t.Errorf("baseUrl = %v", decoded["baseUrl"])
	}
	db := decoded["databaseConfiguration"].(map[string]any)
	if db["driver"] != "mariadb" || db["host"] != "localhost" || db["database"] != "flarum_abc123" || db["port"].(float64) != 3306 {
		t.Errorf("Flarum db config = %+v", db)
	}
	admin := decoded["adminUser"].(map[string]any)
	if admin["username"] != "admin" || admin["password"] != "Str0ng!Pass" || admin["email"] != "admin@discuss.example.com" {
		t.Errorf("Flarum admin config = %+v", admin)
	}
	if st := decoded["settings"].(map[string]any); st["forum_title"] != "Discuss" {
		t.Errorf("Flarum settings = %+v", st)
	}
}

func TestBuildAppCompose(t *testing.T) {
	for _, id := range []string{"uptime-kuma", "vaultwarden", "gitea", "n8n"} {
		app, ok := AppByID(id)
		if !ok {
			t.Fatalf("missing app %s", id)
		}
		yaml, envFile, creds, err := BuildAppCompose(app, id+"-abcd", "app.example.com", "admin@app.example.com", "secret-token")
		if err != nil {
			t.Fatalf("BuildAppCompose(%s): %v", id, err)
		}
		for _, want := range []string{"services:\n  app:\n", "image: " + strconvQuote(app.Image), "restart: \"unless-stopped\"", "127.0.0.1:__HOST_PORT__:" + itoa(app.ContainerPort), "volumes:\n  data:\n", `"data:` + app.VolumePath + `"`} {
			if !strings.Contains(yaml, want) {
				t.Errorf("%s compose YAML missing %q:\n%s", id, want, yaml)
			}
		}
		if out := FillComposePort(yaml, 18123); !strings.Contains(out, "127.0.0.1:18123:") || strings.Contains(out, "__HOST_PORT__") {
			t.Errorf("%s port placeholder not filled:\n%s", id, out)
		}
		if id == "vaultwarden" {
			if envFile["VAULTWARDEN_ADMIN_TOKEN"] != "secret-token" || len(creds) != 1 || creds[0].Value != "secret-token" {
				t.Errorf("vaultwarden secrets/creds wrong: %v %v", envFile, creds)
			}
			if !strings.Contains(yaml, `ADMIN_TOKEN: "${VAULTWARDEN_ADMIN_TOKEN}"`) || !strings.Contains(yaml, `DOMAIN: "https://app.example.com"`) {
				t.Errorf("vaultwarden env missing:\n%s", yaml)
			}
		} else if len(envFile) != 0 || len(creds) != 0 {
			t.Errorf("%s should not create secret env/credentials: %v %v", id, envFile, creds)
		}
		if strings.Contains(yaml, "secret-token") {
			t.Errorf("%s compose YAML leaked secret token in plain text", id)
		}
		switch id {
		case "gitea":
			if !strings.Contains(yaml, `GITEA__server__ROOT_URL: "https://app.example.com/"`) || !strings.Contains(yaml, `GITEA__database__DB_TYPE: "sqlite3"`) {
				t.Errorf("gitea env wrong:\n%s", yaml)
			}
		case "n8n":
			if !strings.Contains(yaml, `N8N_HOST: "app.example.com"`) || !strings.Contains(yaml, `WEBHOOK_URL: "https://app.example.com/"`) || !strings.Contains(yaml, `N8N_PROTOCOL: "https"`) {
				t.Errorf("n8n env wrong:\n%s", yaml)
			}
		}
	}
	if _, _, _, err := BuildAppCompose(AppDefinition{ID: "custom", Kind: "compose", Image: "nginx", ContainerPort: 80, VolumePath: "/data"}, "x", "a.com", "", ""); err == nil {
		t.Error("unknown compose app template should error")
	}
}

func strconvQuote(s string) string { return `"` + s + `"` }
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

var _ = io.EOF
