package panel

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

type dashboardCounts struct {
	Sites             int `json:"sites"`
	Domains           int `json:"domains"`
	DNSRecords        int `json:"dns_records"`
	ContainersTotal   int `json:"containers_total"`
	ContainersRunning int `json:"containers_running"`
	Backups           int `json:"backups"`
	Mailboxes         int `json:"mailboxes"`
}

type integrationStatus struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Detail    string `json:"detail"`
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sample := s.metrics.Sample()
	host := system.GetHostInfo()
	host.CPUUsage = sample.CPU
	host.MemoryUsage = sample.Memory
	host.DiskUsage = sample.Disk

	sites, _ := s.store.ListSites()
	domains, _ := s.store.ListDomains()
	backups, _ := s.store.ListBackups()
	mailboxes, _ := s.store.ListMailboxes()
	activity, _ := s.store.ListActivity(7, "")
	if activity == nil {
		activity = []store.Activity{}
	}
	counts := dashboardCounts{Sites: len(sites), Domains: len(domains), Backups: len(backups), Mailboxes: len(mailboxes)}
	for _, d := range domains {
		counts.DNSRecords += d.RecordCount
	}
	counts.ContainersTotal, counts.ContainersRunning = s.docker.ContainerCounts(ctx)

	writeJSON(w, http.StatusOK, map[string]any{
		"host":            host,
		"metrics":         sample,
		"usage":           system.SystemUsage(),
		"history":         s.metrics.History(),
		"services":        system.Services(ctx, s.runner),
		"counts":          counts,
		"recent_activity": activity,
		"integrations":    s.integrationStatuses(ctx),
		"server_time":     time.Now().Unix(),
		"version":         version(),
	})
}

func (s *Server) integrationStatuses(ctx context.Context) []integrationStatus {
	out := []integrationStatus{}
	// Caddy
	if p, err := s.runner.LookPath(s.cfg.CaddyBin); err == nil {
		detail := p
		if b, _, err := s.runner.Run(ctx, "", nil, s.cfg.CaddyBin, "version"); err == nil {
			if line := strings.Split(strings.TrimSpace(string(b)), "\n"); len(line) > 0 && line[0] != "" {
				detail = line[0]
			}
		}
		out = append(out, integrationStatus{Key: "caddy", Label: "Caddy", Available: true, Detail: detail})
	} else {
		out = append(out, integrationStatus{Key: "caddy", Label: "Caddy", Detail: "not installed"})
	}
	// Docker
	if v, err := s.docker.Check(ctx); err == nil {
		out = append(out, integrationStatus{Key: "docker", Label: "Docker", Available: true, Detail: "Engine " + v})
	} else {
		out = append(out, integrationStatus{Key: "docker", Label: "Docker", Detail: "daemon unavailable"})
	}
	// BIND
	if _, err := s.runner.LookPath(s.cfg.NamedCheckZone); err == nil {
		out = append(out, integrationStatus{Key: "bind", Label: "BIND DNS", Available: true, Detail: "named-checkzone available"})
	} else {
		out = append(out, integrationStatus{Key: "bind", Label: "BIND DNS", Detail: "not installed"})
	}
	// MariaDB / MySQL
	mysqlBin := ""
	for _, b := range []string{"mysql", "mariadb"} {
		if p, err := s.runner.LookPath(b); err == nil {
			mysqlBin = p
			break
		}
	}
	if mysqlBin != "" {
		out = append(out, integrationStatus{Key: "mysql", Label: "MariaDB / MySQL", Available: true, Detail: "client available"})
	} else {
		out = append(out, integrationStatus{Key: "mysql", Label: "MariaDB / MySQL", Detail: "not installed"})
	}
	// PostgreSQL
	if p, err := s.runner.LookPath("psql"); err == nil {
		out = append(out, integrationStatus{Key: "postgres", Label: "PostgreSQL", Available: true, Detail: p})
	} else {
		out = append(out, integrationStatus{Key: "postgres", Label: "PostgreSQL", Detail: "not installed"})
	}
	// Mail
	st := s.mail.Status(ctx)
	detail := "not deployed"
	avail := false
	if st.Installed {
		detail = "container " + st.State
		avail = st.Running
	}
	out = append(out, integrationStatus{Key: "mail", Label: "Mail server", Available: avail, Detail: detail})
	return out
}

func (s *Server) handleServerPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	host := system.GetHostInfo()
	host.CPUUsage = s.metrics.Latest().CPU
	writeJSON(w, http.StatusOK, map[string]any{
		"host":         host,
		"services":     system.Services(ctx, s.runner),
		"security":     system.Security(ctx, s.runner),
		"integrations": s.integrationStatuses(ctx),
		"version":      version(),
		"go_version":   runtime.Version(),
		"started_at":   s.started.Unix(),
		"dry_run":      s.cfg.DryRun,
	})
}

func (s *Server) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	action := r.PathValue("action")
	if _, err := system.ControlService(r.Context(), s.runner, name, action); err != nil {
		s.audit(r, "service."+action, name, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "service."+action, name, "success", "Service "+action+" requested")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"message":  fmt.Sprintf("%s %s requested.", name, action),
		"services": system.Services(r.Context(), s.runner),
	})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version":             version(),
		"addr":                s.cfg.Addr,
		"data_dir":            s.cfg.DataDir,
		"web_root":            s.cfg.WebRoot,
		"caddyfile":           s.cfg.Caddyfile,
		"caddy_sites_dir":     s.cfg.CaddySitesDir,
		"dns_zones_dir":       s.cfg.ZoneDir,
		"dns_conf_dir":        s.cfg.DNSConfDir,
		"mail_container":      s.cfg.MailContainer,
		"dry_run":             s.cfg.DryRun,
		"allow_external_dirs": s.cfg.AllowExternalDir,
	})
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	items, err := s.store.ListActivity(limit, r.URL.Query().Get("q"))
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load the activity log.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// contextWithTimeout is a tiny convenience used by handlers that fan out work.
func contextWithTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}
