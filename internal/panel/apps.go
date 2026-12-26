package panel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

var appAdminUserRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,39}$`)

type appInstallRequest struct {
	AppID         string `json:"app_id"`
	Domain        string `json:"domain"`
	Title         string `json:"title"`
	AdminUser     string `json:"admin_user"`
	AdminEmail    string `json:"admin_email"`
	AdminPassword string `json:"admin_password"`
	PHPVersion    string `json:"php_version"`
}

type appHTTPError struct {
	status int
	msg    string
}

func (e *appHTTPError) Error() string { return e.msg }

func appError(status int, format string, args ...any) error {
	return &appHTTPError{status: status, msg: fmt.Sprintf(format, args...)}
}

func appErrorStatus(err error) (int, string) {
	var ae *appHTTPError
	if errors.As(err, &ae) {
		return ae.status, ae.msg
	}
	return http.StatusInternalServerError, "App installation failed: " + err.Error()
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	installs, err := s.store.ListAppInstalls()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load installed apps.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"apps":     integrations.AppCatalog(),
		"installs": installs,
		"php": map[string]any{
			"supported":  integrations.SupportedPHPVersions,
			"installed":  integrations.InstalledPHPVersions(s.cfg.PHPSocketDir),
			"socket_dir": s.cfg.PHPSocketDir,
			"default":    integrations.PreferredPHPVersion(s.cfg.PHPSocketDir),
		},
	})
}

func cleanAppTitle(title, fallback string) string {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		title = fallback
	}
	runes := []rune(title)
	if len(runes) > 100 {
		title = string(runes[:100])
	}
	return title
}

func (s *Server) appDomainUsed(domain string) (bool, string) {
	sites, err := s.store.ListSites()
	if err == nil {
		for _, site := range sites {
			if strings.EqualFold(site.Domain, domain) {
				return true, "a website (" + site.Domain + ")"
			}
			for _, alias := range integrations.SplitList(site.Aliases) {
				if strings.EqualFold(alias, domain) {
					return true, "an alias of " + site.Domain
				}
			}
		}
	}
	installs, err := s.store.ListAppInstalls()
	if err == nil {
		for _, in := range installs {
			if strings.EqualFold(in.Domain, domain) {
				return true, "the installed " + in.AppName + " app"
			}
		}
	}
	return false, ""
}

func (s *Server) handleInstallApp(w http.ResponseWriter, r *http.Request) {
	var req appInstallRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	app, ok := integrations.AppByID(strings.TrimSpace(req.AppID))
	if !ok {
		s.fail(w, http.StatusBadRequest, "Unknown app. Reload the app store and try again.")
		return
	}
	domain, err := integrations.NormalizeDomain(req.Domain)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Enter a valid domain such as app.example.com.")
		return
	}
	if used, by := s.appDomainUsed(domain); used {
		s.fail(w, http.StatusConflict, domain+" is already used by "+by+". Choose another domain.")
		return
	}
	title := cleanAppTitle(req.Title, app.Name)
	adminUser := strings.ToLower(strings.TrimSpace(req.AdminUser))
	if adminUser == "" {
		adminUser = "admin"
	}
	if !appAdminUserRe.MatchString(adminUser) {
		s.fail(w, http.StatusBadRequest, "Admin username must be 2-40 characters: lowercase letters, digits, dots, dashes or underscores, starting with a letter or digit.")
		return
	}
	adminEmail := strings.TrimSpace(req.AdminEmail)
	if adminEmail == "" {
		adminEmail = "admin@" + domain
	}
	if !integrations.IsValidEmail(adminEmail) {
		s.fail(w, http.StatusBadRequest, "Enter a valid admin email address.")
		return
	}
	adminPass := req.AdminPassword
	if adminPass == "" {
		adminPass, err = integrations.GenerateAppPassword(20)
		if err != nil {
			s.fail(w, http.StatusInternalServerError, "Could not generate a password.")
			return
		}
	} else if len(adminPass) < 8 || len(adminPass) > 128 || strings.ContainsAny(adminPass, "\x00\r\n") {
		s.fail(w, http.StatusBadRequest, "Admin password must be 8-128 characters and cannot contain control characters.")
		return
	}

	phpVersion := ""
	if app.Kind == "php" {
		installed := integrations.InstalledPHPVersions(s.cfg.PHPSocketDir)
		reqVer := strings.TrimSpace(req.PHPVersion)
		if reqVer != "" {
			if !integrations.IsValidPHPVersion(reqVer) {
				s.fail(w, http.StatusBadRequest, "Invalid PHP version.")
				return
			}
			if !integrations.PHPVersionInstalled(s.cfg.PHPSocketDir, reqVer) {
				if len(installed) == 0 {
					s.fail(w, http.StatusBadRequest, fmt.Sprintf("PHP-FPM is not installed or not running (no socket in %s). Install it with: apt install php-fpm php-cli php-mysql php-curl php-mbstring php-xml php-zip", s.cfg.PHPSocketDir))
				} else {
					s.fail(w, http.StatusBadRequest, fmt.Sprintf("PHP %s-FPM is not running. Installed versions: %s.", reqVer, strings.Join(installed, ", ")))
				}
				return
			}
			if app.PHPVersionMin != "" && !integrations.PHPVersionAtLeast(reqVer, app.PHPVersionMin) {
				s.fail(w, http.StatusBadRequest, fmt.Sprintf("%s requires PHP %s or newer.", app.Name, app.PHPVersionMin))
				return
			}
			phpVersion = reqVer
		} else {
			phpVersion = integrations.PickPHPForApp(app, installed)
			if phpVersion == "" {
				if len(installed) == 0 {
					s.fail(w, http.StatusBadRequest, fmt.Sprintf("PHP-FPM is not installed or not running (no socket in %s). Install it with: apt install php-fpm php-cli php-mysql php-curl php-mbstring php-xml php-zip", s.cfg.PHPSocketDir))
				} else {
					s.fail(w, http.StatusBadRequest, fmt.Sprintf("%s requires PHP %s or newer. Installed versions: %s.", app.Name, app.PHPVersionMin, strings.Join(installed, ", ")))
				}
				return
			}
		}
	}

	// Installs are serialized so two requests cannot race Caddy or stack names.
	s.appMu.Lock()
	defer s.appMu.Unlock()
	if used, by := s.appDomainUsed(domain); used {
		s.fail(w, http.StatusConflict, domain+" is already used by "+by+".")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	var (
		rec   store.AppInstall
		creds []integrations.AppCredential
	)
	if app.Kind == "php" {
		rec, creds, err = s.installPHPApp(ctx, app, domain, title, adminUser, adminEmail, adminPass, phpVersion)
	} else {
		rec, creds, err = s.installComposeApp(ctx, app, domain, title, adminEmail)
	}
	if err != nil {
		status, msg := appErrorStatus(err)
		s.audit(r, "app.install", app.ID+" on "+domain, "failed", msg)
		s.fail(w, status, msg)
		return
	}
	s.audit(r, "app.install", domain, "success", fmt.Sprintf("Installed %s %s", app.Name, app.Version))
	adminURL := "https://" + domain + app.AdminPath
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":          true,
		"install":     rec,
		"app":         app,
		"url":         "https://" + domain,
		"admin_url":   adminURL,
		"credentials": creds,
		"message":     fmt.Sprintf("%s installed at https://%s.", app.Name, domain),
	})
}

func (s *Server) removeSiteAndSync(ctx context.Context, siteID int64) {
	_ = s.store.DeleteSite(siteID)
	if sites, err := s.store.ListSites(); err == nil {
		_, _ = s.caddy.Sync(ctx, sites)
	}
}

func dropAppDatabase(ctx context.Context, s *Server, dbName, dbUser string) {
	if dbName != "" {
		_ = s.db.DropDatabase(ctx, "mysql", dbName, dbUser, true)
	}
}

func (s *Server) installPHPApp(ctx context.Context, app integrations.AppDefinition, domain, title, adminUser, adminEmail, adminPass, phpVersion string) (rec store.AppInstall, creds []integrations.AppCredential, err error) {
	// The temp directory is traversable by www-data so PHP CLI installers can
	// read their one-time config files; the files themselves are 0600.
	tmpDir, err := os.MkdirTemp("", "vpsdeck-app-*")
	if err != nil {
		return rec, nil, err
	}
	defer os.RemoveAll(tmpDir)
	if err := os.Chmod(tmpDir, 0o755); err != nil {
		return rec, nil, err
	}

	url, err := integrations.AppDownloadURL(app, phpVersion)
	if err != nil {
		return rec, nil, appError(http.StatusBadRequest, "%s", err.Error())
	}
	archive := filepath.Join(tmpDir, "archive")
	if _, err := integrations.DownloadAppArchive(ctx, s.appHTTP, url, archive, integrations.MaxAppArchiveDownload); err != nil {
		return rec, nil, appError(http.StatusBadGateway, "%s could not be downloaded: %v", app.Name, err)
	}

	root := filepath.Join(s.cfg.WebRoot, domain)
	rootExisted := false
	if entries, rerr := os.ReadDir(root); rerr == nil {
		if len(entries) > 0 {
			return rec, nil, appError(http.StatusConflict, "The document root %s already exists and is not empty. Choose another domain.", root)
		}
		rootExisted = true
	} else if !os.IsNotExist(rerr) {
		return rec, nil, rerr
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return rec, nil, fmt.Errorf("create document root: %w", err)
	}
	committed := false
	siteCreated := false
	var siteID int64
	dbCreated := false
	dbName, dbUser, dbPass := "", "", ""
	defer func() {
		if committed {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if dbCreated {
			dropAppDatabase(cleanupCtx, s, dbName, dbUser)
		}
		if siteCreated {
			s.removeSiteAndSync(cleanupCtx, siteID)
		}
		if rootExisted {
			if entries, rerr := os.ReadDir(root); rerr == nil {
				for _, e := range entries {
					_ = os.RemoveAll(filepath.Join(root, e.Name()))
				}
			}
		} else {
			_ = os.RemoveAll(root)
		}
	}()

	uid, gid, err := wwwDataIDs()
	if err != nil {
		return rec, nil, err
	}
	singleFile := app.ArchiveFormat == "php"
	if singleFile {
		data, rerr := os.ReadFile(archive)
		if rerr != nil {
			return rec, nil, rerr
		}
		head := data
		if len(head) > 64 {
			head = head[:64]
		}
		if !strings.HasPrefix(strings.TrimSpace(string(head)), "<?php") {
			return rec, nil, appError(http.StatusUnprocessableEntity, "The %s download is not a PHP script.", app.Name)
		}
		if err := writeFileOwned(filepath.Join(root, "index.php"), data, 0o644, uid, gid); err != nil {
			return rec, nil, fmt.Errorf("write index.php: %w", err)
		}
	} else {
		if err := integrations.ExtractArchive(archive, app.ArchiveFormat, root, app.ArchiveStrip); err != nil {
			return rec, nil, appError(http.StatusUnprocessableEntity, "Could not unpack the %s archive: %v", app.Name, err)
		}
		if err := chownTree(root, uid, gid); err != nil {
			return rec, nil, fmt.Errorf("set app file ownership: %w", err)
		}
	}

	if !singleFile {
		dbName, dbUser, dbPass, err = newAppDatabaseCredentials(app)
		if err != nil {
			return rec, nil, err
		}
		if err := s.db.CreateDatabase(ctx, "mysql", dbName, dbUser, dbPass, false); err != nil {
			return rec, nil, appError(http.StatusInternalServerError, "Could not create the app database: %v", err)
		}
		dbCreated = true
	}

	// Bring the site up before running installers that need HTTP (SMF's web
	// installer runs against the live HTTPS site). Rollback removes it on failure.
	site, err := s.store.CreateSite(store.Site{
		Name: title, Domain: domain, Type: "php", RootPath: root, PHPVersion: phpVersion,
		TLSMode: "auto", Status: "active",
	})
	if err != nil {
		return rec, nil, fmt.Errorf("save website: %w", err)
	}
	siteCreated = true
	siteID = site.ID
	sites, err := s.store.ListSites()
	if err != nil {
		return rec, nil, err
	}
	if _, err := s.caddy.Sync(ctx, sites); err != nil {
		return rec, nil, appError(http.StatusBadRequest, "%s", err.Error())
	}

	if !singleFile {
		switch app.ID {
		case "wordpress":
			err = s.installWordPress(ctx, root, domain, title, adminUser, adminEmail, adminPass, dbName, dbUser, dbPass, phpVersion, tmpDir, uid, gid)
		case "phpbb":
			err = s.installPhpBB(ctx, root, domain, title, adminUser, adminEmail, adminPass, dbName, dbUser, dbPass, phpVersion, tmpDir, uid, gid)
		case "flarum":
			err = s.installFlarum(ctx, root, domain, title, adminUser, adminEmail, adminPass, dbName, dbUser, dbPass, phpVersion, tmpDir, uid, gid)
		case "smf":
			err = s.installSMF(ctx, root, domain, title, adminUser, adminEmail, adminPass, dbName, dbUser, dbPass, phpVersion, tmpDir, uid, gid)
		default:
			err = fmt.Errorf("no PHP installer for %s", app.ID)
		}
		if err != nil {
			return rec, nil, err
		}
	}

	installAdmin := adminUser
	detail := fmt.Sprintf("PHP %s · database %s", phpVersion, dbName)
	if singleFile {
		installAdmin = ""
		detail = fmt.Sprintf("Single-file PHP app · PHP %s", phpVersion)
	}
	install := store.AppInstall{
		AppID: app.ID, AppName: app.Name, Domain: domain, SiteID: site.ID, RootPath: root,
		DBName: dbName, DBUser: dbUser, AdminUser: installAdmin, AdminPath: app.AdminPath,
		Status: "installed", Detail: detail,
	}
	saved, err := s.store.CreateAppInstall(install)
	if err != nil {
		return rec, nil, fmt.Errorf("save app record: %w", err)
	}
	committed = true
	if singleFile {
		creds = []integrations.AppCredential{{Label: app.AdminLabel + " URL", Value: "https://" + domain + app.AdminPath}}
	} else {
		creds = []integrations.AppCredential{
			{Label: app.AdminLabel + " URL", Value: "https://" + domain + app.AdminPath},
			{Label: "Admin username", Value: adminUser},
			{Label: "Admin password", Value: adminPass},
			{Label: "Database name", Value: dbName},
			{Label: "Database user", Value: dbUser},
			{Label: "Database password", Value: dbPass},
		}
	}
	return saved, creds, nil
}

func (s *Server) installWordPress(ctx context.Context, root, domain, title, adminUser, adminEmail, adminPass, dbName, dbUser, dbPass, phpVersion, tmpDir string, uid, gid int) error {
	salts := [8]string{}
	for i := range salts {
		v, err := integrations.GenerateAppSecret(64)
		if err != nil {
			return err
		}
		salts[i] = v
	}
	config := integrations.WordPressConfig(domain, dbName, dbUser, dbPass, "wp_", salts)
	wpConfig := filepath.Join(root, "wp-config.php")
	if err := writeFileOwned(wpConfig, []byte(config), 0o640, uid, gid); err != nil {
		return fmt.Errorf("write wp-config.php: %w", err)
	}
	cfgPath := filepath.Join(tmpDir, "wp-install.json")
	payload, err := jsonMarshal(map[string]string{
		"root": root, "domain": domain, "title": title, "user": adminUser, "email": adminEmail, "password": adminPass,
	})
	if err != nil {
		return err
	}
	if err := writeFileOwned(cfgPath, payload, 0o600, uid, gid); err != nil {
		return err
	}
	script := filepath.Join(tmpDir, "wp-install.php")
	if err := writeFileOwned(script, []byte(integrations.WordPressInstallScript), 0o600, uid, gid); err != nil {
		return err
	}
	out, err := runPHPAs(ctx, root, phpVersion, uid, gid, script, cfgPath)
	if err != nil {
		return appError(http.StatusUnprocessableEntity, "WordPress installer failed: %s", summarizeCommandError(out, err))
	}
	return nil
}

func (s *Server) installPhpBB(ctx context.Context, root, domain, title, adminUser, adminEmail, adminPass, dbName, dbUser, dbPass, phpVersion, tmpDir string, uid, gid int) error {
	cfg := integrations.PhpBBInstallYAML(domain, title, "Powered by phpBB", adminUser, adminPass, adminEmail, dbName, dbUser, dbPass)
	cfgPath := filepath.Join(tmpDir, "phpbb-install.yml")
	if err := writeFileOwned(cfgPath, []byte(cfg), 0o600, uid, gid); err != nil {
		return err
	}
	out, err := runPHPAs(ctx, root, phpVersion, uid, gid, filepath.Join(root, "install", "phpbbcli.php"), "install", cfgPath, "-n")
	if err != nil {
		return appError(http.StatusUnprocessableEntity, "phpBB installer failed: %s", summarizeCommandError(out, err))
	}
	a, rerr := os.ReadFile(filepath.Join(root, "config.php"))
	if rerr != nil || !strings.Contains(string(a), "PHPBB_INSTALLED") {
		return appError(http.StatusUnprocessableEntity, "phpBB installer did not finish writing config.php.")
	}
	// phpBB asks you to remove the installer after installation.
	if err := os.RemoveAll(filepath.Join(root, "install")); err != nil {
		return fmt.Errorf("remove phpBB installer directory: %w", err)
	}
	return nil
}

func (s *Server) installFlarum(ctx context.Context, root, domain, title, adminUser, adminEmail, adminPass, dbName, dbUser, dbPass, phpVersion, tmpDir string, uid, gid int) error {
	raw, err := integrations.FlarumInstallJSON(domain, title, adminUser, adminPass, adminEmail, dbName, dbUser, dbPass)
	if err != nil {
		return err
	}
	cfgPath := filepath.Join(tmpDir, "flarum-install.json")
	if err := writeFileOwned(cfgPath, raw, 0o600, uid, gid); err != nil {
		return err
	}
	configPath := filepath.Join(root, "config.php")
	// Flarum joins --config with the install base directory, so pass a relative name.
	out, err := runPHPAs(ctx, root, phpVersion, uid, gid, filepath.Join(root, "flarum"), "install", "--file="+cfgPath, "--config=config.php", "-n")
	if err != nil {
		return appError(http.StatusUnprocessableEntity, "Flarum installer failed: %s", summarizeCommandError(out, err))
	}
	if _, err := os.Stat(configPath); err != nil {
		return appError(http.StatusUnprocessableEntity, "Flarum installer did not write config.php.")
	}
	return nil
}

func (s *Server) installComposeApp(ctx context.Context, app integrations.AppDefinition, domain, title, adminEmail string) (rec store.AppInstall, creds []integrations.AppCredential, err error) {
	if !s.cfg.DryRun {
		if _, cerr := s.docker.Check(ctx); cerr != nil {
			return rec, nil, appError(http.StatusServiceUnavailable, "Docker is not reachable: %v", cerr)
		}
	}
	suffix, err := integrations.GenerateAppSecret(4)
	if err != nil {
		return rec, nil, err
	}
	slug := app.ID + "-" + strings.ToLower(suffix)
	if !integrations.IsValidSlug(slug) {
		return rec, nil, fmt.Errorf("generated invalid stack name %q", slug)
	}
	secret, err := integrations.GenerateAppSecret(32)
	if err != nil {
		return rec, nil, err
	}
	yamlText, envFile, appCreds, err := integrations.BuildAppCompose(app, slug, domain, adminEmail, secret)
	if err != nil {
		return rec, nil, err
	}
	hostPort, err := allocateFreePort()
	if err != nil {
		return rec, nil, fmt.Errorf("find a free local port: %w", err)
	}
	yamlText = integrations.FillComposePort(yamlText, hostPort)
	stackDir := filepath.Join(s.cfg.DataDir, "stacks", slug)
	if err := os.MkdirAll(stackDir, 0o700); err != nil {
		return rec, nil, err
	}
	committed := false
	var siteID int64
	siteCreated := false
	defer func() {
		if committed {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if siteCreated {
			s.removeSiteAndSync(cleanupCtx, siteID)
		}
		if !s.cfg.DryRun {
			_ = s.docker.DeleteCompose(cleanupCtx, slug)
		}
		_ = os.RemoveAll(stackDir)
	}()
	if len(envFile) > 0 {
		var env strings.Builder
		keys := sortedKeys(envFile)
		for _, k := range keys {
			fmt.Fprintf(&env, "%s=%s\n", k, envFile[k])
		}
		if err := os.WriteFile(filepath.Join(stackDir, ".env"), []byte(env.String()), 0o600); err != nil {
			return rec, nil, err
		}
	}
	if _, err := s.docker.DeployCompose(ctx, slug, yamlText); err != nil {
		return rec, nil, appError(http.StatusUnprocessableEntity, "Could not deploy the %s stack: %v", app.Name, err)
	}
	// Give the container a moment to start listening; failure here is not fatal.
	if !s.cfg.DryRun {
		waitForLocalPort(fmt.Sprintf("127.0.0.1:%d", hostPort), 20*time.Second)
	}

	site, err := s.store.CreateSite(store.Site{
		Name: title, Domain: domain, Type: "proxy", Upstream: fmt.Sprintf("127.0.0.1:%d", hostPort),
		TLSMode: "auto", Status: "active",
	})
	if err != nil {
		return rec, nil, fmt.Errorf("save website: %w", err)
	}
	siteCreated = true
	siteID = site.ID
	sites, err := s.store.ListSites()
	if err != nil {
		return rec, nil, err
	}
	if _, err := s.caddy.Sync(ctx, sites); err != nil {
		return rec, nil, appError(http.StatusBadRequest, "%s", err.Error())
	}

	install := store.AppInstall{
		AppID: app.ID, AppName: app.Name, Domain: domain, SiteID: site.ID, StackSlug: slug,
		AdminPath: app.AdminPath, Status: "installed",
		Detail: fmt.Sprintf("Compose stack vpsdeck-%s on 127.0.0.1:%d", slug, hostPort),
	}
	saved, err := s.store.CreateAppInstall(install)
	if err != nil {
		return rec, nil, fmt.Errorf("save app record: %w", err)
	}
	committed = true
	creds = append(creds, integrations.AppCredential{Label: app.AdminLabel, Value: "https://" + domain + app.AdminPath})
	creds = append(creds, appCreds...)
	return saved, creds, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func newAppDatabaseCredentials(app integrations.AppDefinition) (dbName, dbUser, dbPass string, err error) {
	suffix, err := integrations.GenerateAppSecret(6)
	if err != nil {
		return "", "", "", err
	}
	prefix := strings.ToLower(app.DBPrefix)
	if prefix == "" {
		prefix = "app"
	}
	dbName = prefix + "_" + strings.ToLower(suffix)
	dbUser = dbName
	dbPass, err = integrations.GenerateAppPassword(24)
	if err != nil {
		return "", "", "", err
	}
	return dbName, dbUser, dbPass, nil
}

func allocateFreePort() (int, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func waitForLocalPort(addr string, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp4", addr, 800*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func wwwDataIDs() (int, int, error) {
	u, err := user.Lookup("www-data")
	if err != nil {
		return 0, 0, fmt.Errorf("the www-data user is required for PHP apps but was not found")
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("could not parse www-data uid/gid")
	}
	return uid, gid, nil
}

func chownTree(root string, uid, gid int) error {
	return filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, uid, gid)
	})
}

func writeFileOwned(path string, data []byte, mode os.FileMode, uid, gid int) error {
	if err := os.WriteFile(path, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(path, mode); err != nil {
		return err
	}
	return os.Chown(path, uid, gid)
}

func phpBinary(version string) string {
	if version != "" {
		cand := "/usr/bin/php" + version
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	if p, err := exec.LookPath("php"); err == nil {
		return p
	}
	return "php"
}

// runPHPAs executes a PHP CLI command in root as www-data. Output is returned
// for error messages.
func runPHPAs(ctx context.Context, root, phpVersion string, uid, gid int, args ...string) ([]byte, error) {
	bin := phpBinary(phpVersion)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "HOME="+root)
	if os.Geteuid() == 0 {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
	}
	var out bytes.Buffer
	cmd.Stdout = &limitedWriter{buf: &out, max: 64 << 10}
	cmd.Stderr = &limitedWriter{buf: &out, max: 64 << 10}
	err := cmd.Run()
	return out.Bytes(), err
}

type limitedWriter struct {
	mu  sync.Mutex
	buf *bytes.Buffer
	max int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buf.Len() < l.max {
		room := l.max - l.buf.Len()
		if len(p) > room {
			l.buf.Write(p[:room])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

func summarizeCommandError(out []byte, err error) string {
	msg := strings.Join(strings.Fields(string(out)), " ")
	if len(msg) > 800 {
		msg = msg[:360] + " … " + msg[len(msg)-420:]
	}
	if msg == "" {
		return err.Error()
	}
	return msg
}

func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}
