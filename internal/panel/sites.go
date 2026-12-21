package panel

import (
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

type siteInput struct {
	Name       string `json:"name"`
	Domain     string `json:"domain"`
	Aliases    string `json:"aliases"`
	Type       string `json:"type"`
	RootPath   string `json:"root_path"`
	Upstream   string `json:"upstream"`
	PHPVersion string `json:"php_version"`
	TLSMode    string `json:"tls_mode"`
	CertFile   string `json:"cert_file"`
	KeyFile    string `json:"key_file"`
	Status     string `json:"status"`
}

func (s *Server) handleListSites(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListSites()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load websites.")
		return
	}
	_, caddyErr := s.runner.LookPath(s.cfg.CaddyBin)
	writeJSON(w, http.StatusOK, map[string]any{
		"items":           items,
		"web_root":        s.cfg.WebRoot,
		"dry_run":         s.cfg.DryRun,
		"caddy_available": caddyErr == nil,
		"caddyfile":       s.cfg.Caddyfile,
		"sites_dir":       s.cfg.CaddySitesDir,
	})
}

func (s *Server) validateSiteInput(in siteInput, existingID int64) (store.Site, error) {
	var out store.Site
	out.ID = existingID
	domain, err := integrations.NormalizeDomain(in.Domain)
	if err != nil {
		return out, err
	}
	out.Domain = domain
	aliases := integrations.SplitList(in.Aliases)
	cleanAliases := make([]string, 0, len(aliases))
	seen := map[string]bool{domain: true}
	for _, a := range aliases {
		nd, err := integrations.NormalizeDomain(a)
		if err != nil {
			return out, fmt.Errorf("alias %q is not a valid domain", a)
		}
		if seen[nd] {
			return out, fmt.Errorf("domain %q is listed more than once", nd)
		}
		seen[nd] = true
		cleanAliases = append(cleanAliases, nd)
	}
	out.Aliases = strings.Join(cleanAliases, ",")

	out.Name = strings.TrimSpace(in.Name)
	if out.Name == "" {
		out.Name = domain
	}
	if len(out.Name) > 80 {
		return out, fmt.Errorf("site name must be 80 characters or fewer")
	}

	out.Type = strings.ToLower(strings.TrimSpace(in.Type))
	if out.Type == "" {
		out.Type = "static"
	}
	if out.Type != "static" && out.Type != "php" && out.Type != "proxy" {
		return out, fmt.Errorf("site type must be static, php or proxy")
	}

	out.TLSMode = strings.ToLower(strings.TrimSpace(in.TLSMode))
	if out.TLSMode == "" {
		out.TLSMode = "auto"
	}
	switch out.TLSMode {
	case "auto", "internal", "off":
		out.CertFile, out.KeyFile = "", ""
	case "custom":
		out.CertFile = strings.TrimSpace(in.CertFile)
		out.KeyFile = strings.TrimSpace(in.KeyFile)
		if !filepath.IsAbs(out.CertFile) || !filepath.IsAbs(out.KeyFile) {
			return out, fmt.Errorf("custom TLS needs absolute certificate and key paths")
		}
		if st, err := os.Stat(out.CertFile); err != nil || st.IsDir() {
			return out, fmt.Errorf("certificate file %s is not readable", out.CertFile)
		}
		if st, err := os.Stat(out.KeyFile); err != nil || st.IsDir() {
			return out, fmt.Errorf("private key file %s is not readable", out.KeyFile)
		}
	default:
		return out, fmt.Errorf("TLS mode must be auto, internal, custom or off")
	}

	out.Status = strings.ToLower(strings.TrimSpace(in.Status))
	if out.Status == "" {
		out.Status = "active"
	}
	if out.Status != "active" && out.Status != "disabled" {
		return out, fmt.Errorf("status must be active or disabled")
	}

	switch out.Type {
	case "static", "php":
		root := strings.TrimSpace(in.RootPath)
		if root == "" {
			root = filepath.Join(s.cfg.WebRoot, out.Domain)
		}
		if !filepath.IsAbs(root) {
			return out, fmt.Errorf("site root must be an absolute path")
		}
		root = filepath.Clean(root)
		if root == "/" || root == "." {
			return out, fmt.Errorf("site root cannot be the filesystem root")
		}
		if !s.cfg.AllowExternalDir {
			if !pathWithin(root, s.cfg.WebRoot) {
				return out, fmt.Errorf("site root must be inside %s (or enable VPSDECK_ALLOW_EXTERNAL_ROOTS)", s.cfg.WebRoot)
			}
		}
		out.RootPath = root
		out.Upstream = ""
		if out.Type == "php" {
			ver := strings.TrimSpace(in.PHPVersion)
			if ver == "" {
				ver = integrations.PreferredPHPVersion(s.cfg.PHPSocketDir)
			}
			if !integrations.IsValidPHPVersion(ver) {
				return out, fmt.Errorf("PHP version must look like 8.4")
			}
			if !integrations.PHPVersionInstalled(s.cfg.PHPSocketDir, ver) {
				installed := integrations.InstalledPHPVersions(s.cfg.PHPSocketDir)
				if len(installed) == 0 {
					return out, fmt.Errorf("PHP-FPM is not installed or not running (no socket in %s). Install it with: apt install php-fpm php-cli php-mysql php-curl php-mbstring php-xml php-zip", s.cfg.PHPSocketDir)
				}
				return out, fmt.Errorf("PHP %s-FPM is not running (missing %s). Installed versions: %s", ver, integrations.PHPSocketPath(s.cfg.PHPSocketDir, ver), strings.Join(installed, ", "))
			}
			out.PHPVersion = ver
		} else {
			out.PHPVersion = ""
		}
	case "proxy":
		up := strings.TrimSpace(in.Upstream)
		if up == "" {
			return out, fmt.Errorf("enter the upstream address, for example 127.0.0.1:3000")
		}
		if !integrations.IsValidUpstream(up) {
			return out, fmt.Errorf("upstream must be a host and port such as 127.0.0.1:3000")
		}
		out.Upstream = up
		out.RootPath = ""
		out.PHPVersion = ""
	}

	// Reject overlapping domains/aliases across sites: Caddy would refuse duplicate addresses.
	all, err := s.store.ListSites()
	if err != nil {
		return out, err
	}
	for _, other := range all {
		if other.ID == existingID {
			continue
		}
		otherNames := append([]string{other.Domain}, integrations.SplitList(other.Aliases)...)
		for _, n := range otherNames {
			if seen[n] {
				return out, fmt.Errorf("%s is already used by the website %s", n, other.Domain)
			}
		}
	}
	return out, nil
}

func pathWithin(path, base string) bool {
	base = filepath.Clean(base)
	rel, err := filepath.Rel(base, filepath.Clean(path))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func starterHTML(name, domain string) string {
	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>%s</title>
  <style>
    body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: #0b1e2b; color: #eef4f0; font-family: Georgia, serif; }
    main { max-width: 36rem; padding: 3rem; text-align: center; }
    p { color: #9ab0b8; font-family: system-ui, sans-serif; line-height: 1.6; }
    code { color: #ff8a65; }
  </style>
</head>
<body>
  <main>
    <h1>%s</h1>
    <p>This site is live on <code>%s</code> and served by VPSDeck. Replace this file in the site root to publish your own page.</p>
  </main>
</body>
</html>
`, html.EscapeString(name), html.EscapeString(name), html.EscapeString(domain))
}

// ensureSiteRoot creates the document root when needed. A fresh directory gets
// a small starter page so the new site responds immediately.
func ensureSiteRoot(site store.Site, seed bool) error {
	if site.Type == "proxy" || site.RootPath == "" {
		return nil
	}
	_, statErr := os.Stat(site.RootPath)
	created := os.IsNotExist(statErr)
	if err := os.MkdirAll(site.RootPath, 0o755); err != nil {
		return fmt.Errorf("create site root: %w", err)
	}
	if seed && created {
		index := filepath.Join(site.RootPath, "index.html")
		if _, err := os.Stat(index); os.IsNotExist(err) {
			if err := os.WriteFile(index, []byte(starterHTML(site.Name, site.Domain)), 0o644); err != nil {
				return fmt.Errorf("write starter page: %w", err)
			}
		}
	}
	return nil
}

func (s *Server) handleCreateSite(w http.ResponseWriter, r *http.Request) {
	var in siteInput
	if err := decodeJSON(r, &in); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	site, err := s.validateSiteInput(in, 0)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "is already used by the website") {
			status = http.StatusConflict
		}
		s.fail(w, status, err.Error())
		return
	}
	if err := ensureSiteRoot(site, true); err != nil {
		s.fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	created, err := s.store.CreateSite(site)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.fail(w, http.StatusConflict, "A website already uses "+site.Domain+".")
			return
		}
		s.fail(w, http.StatusInternalServerError, "Could not save the website.")
		return
	}
	sites, _ := s.store.ListSites()
	result, err := s.caddy.Sync(r.Context(), sites)
	if err != nil {
		_ = s.store.DeleteSite(created.ID)
		s.audit(r, "site.create", site.Domain, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "site.create", site.Domain, "success", fmt.Sprintf("Created %s site", site.Type))
	writeJSON(w, http.StatusCreated, map[string]any{"site": created, "apply": result, "message": "Website created. " + result.Message})
}

func (s *Server) handleUpdateSite(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid website id.")
		return
	}
	old, err := s.store.SiteByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Website not found.")
		return
	}
	var in siteInput
	if err := decodeJSON(r, &in); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.validateSiteInput(in, id)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "is already used by the website") {
			status = http.StatusConflict
		}
		s.fail(w, status, err.Error())
		return
	}
	updated.CreatedAt = old.CreatedAt
	if err := ensureSiteRoot(updated, false); err != nil {
		s.fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.store.UpdateSite(updated); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.fail(w, http.StatusConflict, "A website already uses "+updated.Domain+".")
			return
		}
		s.fail(w, http.StatusInternalServerError, "Could not save the website.")
		return
	}
	sites, _ := s.store.ListSites()
	result, err := s.caddy.Sync(r.Context(), sites)
	if err != nil {
		_ = s.store.UpdateSite(old)
		restored, _ := s.store.ListSites()
		_, _ = s.caddy.Sync(r.Context(), restored)
		s.audit(r, "site.update", old.Domain, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "site.update", updated.Domain, "success", "Website settings updated")
	writeJSON(w, http.StatusOK, map[string]any{"site": updated, "apply": result, "message": "Website saved. " + result.Message})
}

func (s *Server) handleDeleteSite(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid website id.")
		return
	}
	site, err := s.store.SiteByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Website not found.")
		return
	}
	all, _ := s.store.ListSites()
	remaining := make([]store.Site, 0, len(all))
	for _, x := range all {
		if x.ID != id {
			remaining = append(remaining, x)
		}
	}
	result, err := s.caddy.Sync(r.Context(), remaining)
	if err != nil {
		s.audit(r, "site.delete", site.Domain, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.DeleteSite(id); err != nil {
		_, _ = s.caddy.Sync(r.Context(), all)
		s.fail(w, http.StatusInternalServerError, "Could not delete the website.")
		return
	}
	s.audit(r, "site.delete", site.Domain, "success", "Website removed; files kept at "+site.RootPath)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "apply": result, "message": "Website removed. Its files were left on disk."})
}

func (s *Server) handleSiteConfig(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid website id.")
		return
	}
	site, err := s.store.SiteByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Website not found.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config": s.caddy.RenderSite(site),
		"file":   filepath.Join(s.cfg.CaddySitesDir, fmt.Sprintf("site-%d.caddy", site.ID)),
	})
}

func (s *Server) handleApplySites(w http.ResponseWriter, r *http.Request) {
	sites, err := s.store.ListSites()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load websites.")
		return
	}
	result, err := s.caddy.Sync(r.Context(), sites)
	if err != nil {
		s.audit(r, "site.apply", "caddy", "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "site.apply", "caddy", "success", result.Message)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "apply": result, "message": result.Message})
}
