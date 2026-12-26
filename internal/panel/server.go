package panel

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
	"github.com/shafiqnoorzai/vpsdeck/web"
)

const sessionCookie = "vpsdeck_session"

// Server is the HTTP application: it owns routing, sessions and every
// integration used by the handlers.
type Server struct {
	cfg     config.Config
	store   *store.Store
	runner  system.Runner
	metrics *system.Collector
	started time.Time

	caddy  *integrations.Caddy
	bind   *integrations.BIND
	docker *integrations.Docker
	db     *integrations.Database
	mail   *integrations.Mail
	files  *integrations.FileManager

	appHTTP *http.Client
	appMu   sync.Mutex

	uploadMu      sync.Mutex
	fileURLClient *http.Client

	updateMu      sync.Mutex
	updateAPIURL  string
	updateExe     string
	reexec        func(string) error
	updateDelay   time.Duration
	updateCacheMu sync.Mutex
	updateCache   *integrations.UpdateInfo
	updateCacheAt time.Time

	backupRunMu sync.Mutex
	backupBusy  atomic.Bool
	clock       func() time.Time

	twofaMu         sync.Mutex
	twofaChallenges map[string]twoFactorChallenge

	notifyHTTP     *http.Client
	notifySMTP     func(integrations.SMTPConfig, string, string) error
	notifyTelegram func(string, string, string, string, *http.Client) error
	telegramAPIURL string
	notifyUsage    func() system.UsageInfo
	notifyServices func(context.Context) []system.Service

	mux    *http.ServeMux
	static fs.FS

	setupMu sync.Mutex
	limiter *rateLimiter
}

// New constructs a Server and registers all routes.
func New(cfg config.Config, st *store.Store, runner system.Runner, metrics *system.Collector) *Server {
	if runner == nil {
		runner = system.LocalRunner{}
	}
	s := &Server{
		cfg:     cfg,
		store:   st,
		runner:  runner,
		metrics: metrics,
		started: time.Now(),
		static:  web.Static(),
		limiter: newRateLimiter(8, 5*time.Minute),
		appHTTP: &http.Client{Timeout: 8 * time.Minute},

		updateAPIURL: cfg.UpdateAPIURL,
		reexec:       reexecSelf,
		updateDelay:  600 * time.Millisecond,

		notifyHTTP:     &http.Client{Timeout: 20 * time.Second},
		notifySMTP:     integrations.SendSMTP,
		notifyTelegram: integrations.SendTelegram,
		telegramAPIURL: "https://api.telegram.org",
		notifyUsage:    system.SystemUsage,
	}
	s.notifyServices = func(ctx context.Context) []system.Service { return system.Services(ctx, s.runner) }
	s.caddy = &integrations.Caddy{Bin: cfg.CaddyBin, Caddyfile: cfg.Caddyfile, SitesDir: cfg.CaddySitesDir, DataDir: cfg.DataDir, DryRun: cfg.DryRun, Runner: runner}
	s.bind = &integrations.BIND{ZoneDir: cfg.ZoneDir, ConfDir: cfg.DNSConfDir, CheckZone: cfg.NamedCheckZone, CheckConf: cfg.NamedCheckConf, DryRun: cfg.DryRun, Runner: runner}
	s.docker = &integrations.Docker{Bin: cfg.DockerBin, DataDir: cfg.DataDir, DryRun: cfg.DryRun, Runner: runner}
	s.db = integrations.NewDatabase(runner)
	s.mail = &integrations.Mail{Container: cfg.MailContainer, DataDir: cfg.DataDir, DryRun: cfg.DryRun, Runner: runner, Docker: s.docker}
	s.files = &integrations.FileManager{}
	s.mux = http.NewServeMux()
	s.routes()
	return s
}

func (s *Server) routes() {
	m := s.mux
	// Public endpoints.
	m.HandleFunc("GET /api/health", s.handleHealth)
	m.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	m.HandleFunc("POST /api/auth/setup", s.handleSetup)
	m.HandleFunc("POST /api/auth/login", s.handleLogin)
	m.HandleFunc("POST /api/auth/logout", s.handleLogout)
	m.Handle("GET /api/auth/me", s.auth(http.HandlerFunc(s.handleMe)))
	m.Handle("POST /api/auth/password", s.auth(http.HandlerFunc(s.handleChangePassword)))
	m.Handle("POST /api/auth/2fa", http.HandlerFunc(s.handleTwoFactorVerify))
	m.Handle("GET /api/auth/2fa", s.auth(http.HandlerFunc(s.handleGetTwoFactor)))
	m.Handle("POST /api/auth/2fa/setup", s.auth(http.HandlerFunc(s.handleSetupTwoFactor)))
	m.Handle("POST /api/auth/2fa/enable", s.auth(http.HandlerFunc(s.handleEnableTwoFactor)))
	m.Handle("POST /api/auth/2fa/disable", s.auth(http.HandlerFunc(s.handleDisableTwoFactor)))
	m.Handle("PUT /api/auth/profile", s.auth(http.HandlerFunc(s.handleProfile)))

	m.Handle("GET /api/dashboard", s.auth(http.HandlerFunc(s.handleDashboard)))
	m.Handle("GET /api/server", s.auth(http.HandlerFunc(s.handleServerPage)))
	m.Handle("POST /api/server/services/{name}/{action}", s.auth(http.HandlerFunc(s.handleServiceAction)))
	m.Handle("GET /api/settings", s.auth(http.HandlerFunc(s.handleSettings)))
	m.Handle("GET /api/activity", s.auth(http.HandlerFunc(s.handleActivity)))

	m.Handle("GET /api/sites", s.auth(http.HandlerFunc(s.handleListSites)))
	m.Handle("POST /api/sites", s.auth(http.HandlerFunc(s.handleCreateSite)))
	m.Handle("PUT /api/sites/{id}", s.auth(http.HandlerFunc(s.handleUpdateSite)))
	m.Handle("DELETE /api/sites/{id}", s.auth(http.HandlerFunc(s.handleDeleteSite)))
	m.Handle("GET /api/sites/{id}/config", s.auth(http.HandlerFunc(s.handleSiteConfig)))
	m.Handle("POST /api/sites/apply", s.auth(http.HandlerFunc(s.handleApplySites)))
	m.Handle("GET /api/php", s.auth(http.HandlerFunc(s.handlePHPInfo)))

	m.Handle("GET /api/apps", s.auth(http.HandlerFunc(s.handleApps)))
	m.Handle("POST /api/apps/install", s.auth(http.HandlerFunc(s.handleInstallApp)))

	m.Handle("GET /api/update/check", s.auth(http.HandlerFunc(s.handleUpdateCheck)))
	m.Handle("POST /api/update/apply", s.auth(http.HandlerFunc(s.handleUpdateApply)))

	m.Handle("GET /api/domains", s.auth(http.HandlerFunc(s.handleListDomains)))
	m.Handle("POST /api/domains", s.auth(http.HandlerFunc(s.handleCreateDomain)))
	m.Handle("PUT /api/domains/{id}", s.auth(http.HandlerFunc(s.handleUpdateDomain)))
	m.Handle("DELETE /api/domains/{id}", s.auth(http.HandlerFunc(s.handleDeleteDomain)))

	m.Handle("GET /api/dns", s.auth(http.HandlerFunc(s.handleListDNS)))
	m.Handle("POST /api/dns/{domain}/records", s.auth(http.HandlerFunc(s.handleCreateDNSRecord)))
	m.Handle("PUT /api/dns/records/{id}", s.auth(http.HandlerFunc(s.handleUpdateDNSRecord)))
	m.Handle("DELETE /api/dns/records/{id}", s.auth(http.HandlerFunc(s.handleDeleteDNSRecord)))
	m.Handle("POST /api/dns/apply", s.auth(http.HandlerFunc(s.handleApplyDNS)))
	m.Handle("GET /api/dns/lookup", s.auth(http.HandlerFunc(s.handleDNSLookup)))
	m.Handle("GET /api/dns/{domain}/export", s.auth(http.HandlerFunc(s.handleDNSExport)))

	m.Handle("GET /api/docker", s.auth(http.HandlerFunc(s.handleDockerOverview)))
	m.Handle("POST /api/docker/containers", s.auth(http.HandlerFunc(s.handleCreateContainer)))
	m.Handle("DELETE /api/docker/containers/{ref}", s.auth(http.HandlerFunc(s.handleRemoveContainer)))
	m.Handle("GET /api/docker/containers/{ref}", s.auth(http.HandlerFunc(s.handleInspectContainer)))
	m.Handle("GET /api/docker/containers/{ref}/logs", s.auth(http.HandlerFunc(s.handleContainerLogs)))
	m.Handle("POST /api/docker/containers/{ref}/action", s.auth(http.HandlerFunc(s.handleContainerAction)))
	m.Handle("POST /api/docker/images/pull", s.auth(http.HandlerFunc(s.handlePullImage)))
	m.Handle("DELETE /api/docker/images/{ref...}", s.auth(http.HandlerFunc(s.handleRemoveImage)))
	m.Handle("POST /api/docker/volumes", s.auth(http.HandlerFunc(s.handleCreateVolume)))
	m.Handle("DELETE /api/docker/volumes/{name}", s.auth(http.HandlerFunc(s.handleRemoveVolume)))
	m.Handle("POST /api/docker/networks", s.auth(http.HandlerFunc(s.handleCreateNetwork)))
	m.Handle("DELETE /api/docker/networks/{id}", s.auth(http.HandlerFunc(s.handleRemoveNetwork)))
	m.Handle("POST /api/docker/compose", s.auth(http.HandlerFunc(s.handleDeployCompose)))
	m.Handle("GET /api/docker/compose/{slug}", s.auth(http.HandlerFunc(s.handleGetCompose)))
	m.Handle("DELETE /api/docker/compose/{slug}", s.auth(http.HandlerFunc(s.handleDeleteCompose)))
	m.Handle("POST /api/docker/compose/{slug}/action", s.auth(http.HandlerFunc(s.handleComposeAction)))

	m.Handle("GET /api/databases", s.auth(http.HandlerFunc(s.handleDatabasesOverview)))
	m.Handle("POST /api/databases", s.auth(http.HandlerFunc(s.handleCreateDatabase)))
	m.Handle("POST /api/databases/query", s.auth(http.HandlerFunc(s.handleDatabaseQuery)))
	m.Handle("DELETE /api/databases/{engine}/{name}", s.auth(http.HandlerFunc(s.handleDropDatabase)))
	m.Handle("POST /api/databases/{engine}/users/{user}/password", s.auth(http.HandlerFunc(s.handleResetDBPassword)))
	m.Handle("DELETE /api/databases/{engine}/users/{user}", s.auth(http.HandlerFunc(s.handleDropDBUser)))
	m.Handle("POST /api/databases/{engine}/{name}/backup", s.auth(http.HandlerFunc(s.handleBackupDatabase)))

	m.Handle("GET /api/email", s.auth(http.HandlerFunc(s.handleEmailOverview)))
	m.Handle("POST /api/email/deploy", s.auth(http.HandlerFunc(s.handleDeployMail)))
	m.Handle("POST /api/email/domains", s.auth(http.HandlerFunc(s.handleAddMailDomain)))
	m.Handle("DELETE /api/email/domains/{domain}", s.auth(http.HandlerFunc(s.handleDeleteMailDomain)))
	m.Handle("POST /api/email/domains/{domain}/dkim", s.auth(http.HandlerFunc(s.handleGenerateDKIM)))
	m.Handle("POST /api/email/domains/{domain}/dns", s.auth(http.HandlerFunc(s.handleConfigureMailDNS)))
	m.Handle("POST /api/email/mailboxes", s.auth(http.HandlerFunc(s.handleAddMailbox)))
	m.Handle("DELETE /api/email/mailboxes/{id}", s.auth(http.HandlerFunc(s.handleDeleteMailbox)))
	m.Handle("POST /api/email/mailboxes/{id}/password", s.auth(http.HandlerFunc(s.handleMailboxPassword)))
	m.Handle("POST /api/email/aliases", s.auth(http.HandlerFunc(s.handleAddAlias)))
	m.Handle("DELETE /api/email/aliases/{id}", s.auth(http.HandlerFunc(s.handleDeleteAlias)))

	m.Handle("GET /api/backups", s.auth(http.HandlerFunc(s.handleListBackups)))
	m.Handle("POST /api/backups", s.auth(http.HandlerFunc(s.handleCreateBackup)))
	m.Handle("GET /api/backups/{id}/download", s.auth(http.HandlerFunc(s.handleDownloadBackup)))
	m.Handle("DELETE /api/backups/{id}", s.auth(http.HandlerFunc(s.handleDeleteBackup)))

	m.Handle("GET /api/files/roots", s.auth(http.HandlerFunc(s.handleFileRoots)))
	m.Handle("GET /api/files", s.auth(http.HandlerFunc(s.handleFileList)))
	m.Handle("GET /api/files/read", s.auth(http.HandlerFunc(s.handleFileRead)))
	m.Handle("PUT /api/files/write", s.auth(http.HandlerFunc(s.handleFileWrite)))
	m.Handle("POST /api/files/mkdir", s.auth(http.HandlerFunc(s.handleFileMkdir)))
	m.Handle("POST /api/files/rename", s.auth(http.HandlerFunc(s.handleFileRename)))
	m.Handle("DELETE /api/files", s.auth(http.HandlerFunc(s.handleFileDelete)))
	m.Handle("POST /api/files/upload", s.auth(http.HandlerFunc(s.handleFileUpload)))
	m.Handle("POST /api/files/upload/init", s.auth(http.HandlerFunc(s.handleFileUploadInit)))
	m.Handle("PUT /api/files/upload/chunk", s.auth(http.HandlerFunc(s.handleFileUploadChunk)))
	m.Handle("POST /api/files/upload/complete", s.auth(http.HandlerFunc(s.handleFileUploadComplete)))
	m.Handle("DELETE /api/files/upload", s.auth(http.HandlerFunc(s.handleFileUploadAbort)))
	m.Handle("POST /api/files/upload-url", s.auth(http.HandlerFunc(s.handleFileUploadURL)))
	m.Handle("POST /api/files/extract", s.auth(http.HandlerFunc(s.handleFileExtract)))
	m.Handle("GET /api/files/download", s.auth(http.HandlerFunc(s.handleFileDownload)))

	m.Handle("GET /api/backups/schedule", s.auth(http.HandlerFunc(s.handleGetBackupSchedule)))
	m.Handle("PUT /api/backups/schedule", s.auth(http.HandlerFunc(s.handleUpdateBackupSchedule)))
	m.Handle("POST /api/backups/schedule/run", s.auth(http.HandlerFunc(s.handleRunBackupScheduleNow)))
	m.Handle("POST /api/backups/{id}/restore", s.auth(http.HandlerFunc(s.handleRestoreBackup)))
	m.Handle("GET /api/backups/offsite", s.auth(http.HandlerFunc(s.handleGetOffsiteBackups)))
	m.Handle("PUT /api/backups/offsite", s.auth(http.HandlerFunc(s.handleUpdateOffsiteBackups)))
	m.Handle("POST /api/backups/offsite/test", s.auth(http.HandlerFunc(s.handleTestOffsiteBackups)))
	m.Handle("POST /api/backups/offsite/run", s.auth(http.HandlerFunc(s.handleRunOffsiteBackups)))

	m.Handle("GET /api/notifications", s.auth(http.HandlerFunc(s.handleGetNotifications)))
	m.Handle("PUT /api/notifications", s.auth(http.HandlerFunc(s.handleUpdateNotifications)))
	m.Handle("POST /api/notifications/test", s.auth(http.HandlerFunc(s.handleTestNotification)))
	m.Handle("POST /api/cache/clear", s.auth(http.HandlerFunc(s.handleClearCache)))
	m.Handle("GET /api/security", s.auth(http.HandlerFunc(s.handleSecurityStatus)))
	m.Handle("POST /api/security/firewall/allow", s.auth(http.HandlerFunc(s.handleFirewallAllow)))
	m.Handle("DELETE /api/security/firewall/rule", s.auth(http.HandlerFunc(s.handleFirewallDelete)))
	m.Handle("POST /api/security/firewall/enable", s.auth(http.HandlerFunc(s.handleFirewallEnable)))
	m.Handle("POST /api/security/firewall/disable", s.auth(http.HandlerFunc(s.handleFirewallDisable)))
	m.Handle("POST /api/security/fail2ban/unban", s.auth(http.HandlerFunc(s.handleFail2banUnban)))
	m.Handle("PUT /api/security/ssh", s.auth(http.HandlerFunc(s.handleSSHHardening)))

	m.HandleFunc("/", s.handleStatic)
}

// Handler wraps the router with recovery and response hardening.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v (%s %s)", rec, r.Method, r.URL.Path)
				writeError(w, http.StatusInternalServerError, "Something went wrong while handling the request.")
			}
		}()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		s.mux.ServeHTTP(w, r)
	})
}

// ---------- static files ----------

var staticJSImportRe = regexp.MustCompile(`(from\s+["'])(\.{1,2}/[^"']+\.js)(["'])`)

// versionStaticAsset rewrites index.html asset URLs and ES module imports with
// the current release version. This busts browser/Cloudflare caches on every
// update (important for mobile browsers such as iOS Chrome) without manual
// cache-busting edits in the source tree.
func versionStaticAsset(name string, data []byte, version string) []byte {
	if version == "" {
		version = "dev"
	}
	ext := path.Ext(name)
	switch {
	case ext == ".html":
		s := string(data)
		s = strings.ReplaceAll(s, `"/app.js"`, `"/app.js?v=`+version+`"`)
		s = strings.ReplaceAll(s, `"/app.css"`, `"/app.css?v=`+version+`"`)
		return []byte(s)
	case ext == ".js":
		return staticJSImportRe.ReplaceAll(data, []byte("${1}${2}?v="+version+"${3}"))
	}
	return data
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "API endpoint not found")
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	if strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.static, name)
	if err != nil {
		// Unknown paths without an extension fall back to the SPA shell.
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
		data, err = fs.ReadFile(s.static, "index.html")
		if err != nil {
			http.Error(w, "frontend not embedded", http.StatusInternalServerError)
			return
		}
		name = "index.html"
	}
	data = versionStaticAsset(name, data, config.Version)
	ext := path.Ext(name)
	ctype := mime.TypeByExtension(ext)
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	// Frontend assets always revalidate (with ETag); never cache them stale.
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("Cache-Control", "no-cache, must-revalidate")
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", ctype)
	if inm := r.Header.Get("If-None-Match"); inm != "" && (inm == etag || strings.Contains(inm, etag)) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}

// ---------- response helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, status int, msg string) {
	writeError(w, status, msg)
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body is required")
	}
	ct := r.Header.Get("Content-Type")
	if ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
		return errors.New("Content-Type must be application/json")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body is required")
		}
		return fmt.Errorf("invalid JSON: %v", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func (s *Server) jsonOK(w http.ResponseWriter, v any) { writeJSON(w, http.StatusOK, v) }

func (s *Server) jsonCreated(w http.ResponseWriter, v any) {
	writeJSON(w, http.StatusCreated, v)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if ip := strings.TrimSpace(strings.Split(xff, ",")[0]); ip != "" {
			return ip
		}
	}
	if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); xr != "" {
		return xr
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func (s *Server) isHTTPS(r *http.Request) bool {
	return s.cfg.SecureCookies || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func tokensEqual(a, b string) bool {
	if len(a) == 0 || len(b) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (s *Server) audit(r *http.Request, action, target, status, detail string) {
	sess := sessionFrom(r)
	a := store.Activity{Action: action, Target: target, Status: status, Detail: detail, IP: clientIP(r)}
	if sess != nil {
		a.UserID = sess.User.ID
		a.Username = sess.User.Username
	}
	if err := s.store.AddActivity(a); err != nil {
		log.Printf("audit log: %v", err)
	}
}

// ---------- rate limiter ----------

type rateLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	max    int
	window time.Duration
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{hits: map[string][]time.Time{}, max: max, window: window}
}

func (l *rateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := time.Now().Add(-l.window)
	old := l.hits[key]
	kept := old[:0]
	for _, t := range old {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, time.Now())
	return true
}

func (l *rateLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
}

// context keys for authenticated requests
type ctxKey int

const sessionKey ctxKey = 1

func sessionFrom(r *http.Request) *store.Session {
	sess, _ := r.Context().Value(sessionKey).(*store.Session)
	return sess
}

func withSession(ctx context.Context, sess *store.Session) context.Context {
	return context.WithValue(ctx, sessionKey, sess)
}
