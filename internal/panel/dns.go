package panel

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

type domainInput struct {
	Name                 string `json:"name"`
	Registrar            string `json:"registrar"`
	ExpiresAt            string `json:"expires_at"`
	Nameservers          string `json:"nameservers"`
	Notes                string `json:"notes"`
	CreateDefaultRecords bool   `json:"create_default_records"`
}

func validateDomainInput(in domainInput) (store.Domain, error) {
	var d store.Domain
	name, err := integrations.NormalizeDomain(in.Name)
	if err != nil {
		return d, err
	}
	d.Name = name
	d.Registrar = strings.TrimSpace(in.Registrar)
	if len(d.Registrar) > 120 {
		return d, fmt.Errorf("registrar must be 120 characters or fewer")
	}
	d.ExpiresAt = strings.TrimSpace(in.ExpiresAt)
	if d.ExpiresAt != "" {
		if _, err := time.Parse("2006-01-02", d.ExpiresAt); err != nil {
			return d, fmt.Errorf("expiry date must use YYYY-MM-DD")
		}
	}
	nss := integrations.SplitList(in.Nameservers)
	for _, ns := range nss {
		if !integrations.IsValidHostname(ns) {
			return d, fmt.Errorf("nameserver %q is not a valid hostname", ns)
		}
	}
	d.Nameservers = strings.Join(nss, ",")
	d.Notes = strings.TrimSpace(in.Notes)
	if len(d.Notes) > 2000 {
		return d, fmt.Errorf("notes must be 2000 characters or fewer")
	}
	return d, nil
}

func (s *Server) handleListDomains(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListDomains()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load domains.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "server_ip": system.PrimaryIPv4()})
}

func (s *Server) handleCreateDomain(w http.ResponseWriter, r *http.Request) {
	var in domainInput
	if err := decodeJSON(r, &in); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	d, err := validateDomainInput(in)
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.store.CreateDomain(d)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.fail(w, http.StatusConflict, d.Name+" is already in your domains.")
			return
		}
		s.fail(w, http.StatusInternalServerError, "Could not save the domain.")
		return
	}
	createdRecords := 0
	if in.CreateDefaultRecords {
		if ip := system.PrimaryIPv4(); ip != "" {
			if _, err := s.store.CreateDNSRecord(store.DNSRecord{DomainID: created.ID, Name: "@", Type: "A", Content: ip, TTL: 3600}); err == nil {
				createdRecords++
			}
		}
		if _, err := s.store.CreateDNSRecord(store.DNSRecord{DomainID: created.ID, Name: "www", Type: "CNAME", Content: "@", TTL: 3600}); err == nil {
			createdRecords++
		}
	}
	s.audit(r, "domain.create", created.Name, "success", fmt.Sprintf("Domain added with %d default DNS record(s)", createdRecords))
	writeJSON(w, http.StatusCreated, map[string]any{"domain": created, "default_records": createdRecords, "message": "Domain added. Review its DNS records, then apply the zone when you are ready."})
}

func (s *Server) domainUsedBySite(domain string) (string, error) {
	sites, err := s.store.ListSites()
	if err != nil {
		return "", err
	}
	for _, site := range sites {
		if site.Domain == domain {
			return "website " + site.Domain, nil
		}
		for _, a := range integrations.SplitList(site.Aliases) {
			if a == domain {
				return "website alias on " + site.Domain, nil
			}
		}
	}
	return "", nil
}

func (s *Server) handleUpdateDomain(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid domain id.")
		return
	}
	old, err := s.store.DomainByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Domain not found.")
		return
	}
	var in domainInput
	if err := decodeJSON(r, &in); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	d, err := validateDomainInput(in)
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if d.Name != old.Name {
		if used, _ := s.domainUsedBySite(old.Name); used != "" {
			s.fail(w, http.StatusConflict, fmt.Sprintf("%s is still used by a %s. Update that website before renaming the domain.", old.Name, used))
			return
		}
		if md, _ := s.store.MailDomainByName(old.Name); md.Domain != "" {
			s.fail(w, http.StatusConflict, old.Name+" is configured as a mail domain. Remove it from Email before renaming.")
			return
		}
	}
	d.ID = id
	if err := s.store.UpdateDomain(d); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			s.fail(w, http.StatusConflict, d.Name+" is already in your domains.")
			return
		}
		s.fail(w, http.StatusInternalServerError, "Could not save the domain.")
		return
	}
	s.audit(r, "domain.update", d.Name, "success", "Domain details updated")
	updated, _ := s.store.DomainByID(id)
	writeJSON(w, http.StatusOK, map[string]any{"domain": updated, "message": "Domain updated. Apply the DNS zone to publish a name change."})
}

func (s *Server) handleDeleteDomain(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid domain id.")
		return
	}
	d, err := s.store.DomainByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Domain not found.")
		return
	}
	if used, _ := s.domainUsedBySite(d.Name); used != "" {
		s.fail(w, http.StatusConflict, fmt.Sprintf("%s is in use by %s. Remove or rename the website first.", d.Name, used))
		return
	}
	if md, _ := s.store.MailDomainByName(d.Name); md.Domain != "" {
		s.fail(w, http.StatusConflict, d.Name+" is configured as a mail domain. Remove it from Email first.")
		return
	}
	if err := s.store.DeleteDomain(id); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not delete the domain.")
		return
	}
	s.audit(r, "domain.delete", d.Name, "success", fmt.Sprintf("Domain and %d DNS record(s) removed", d.RecordCount))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": d.Name + " and its DNS records were removed. Apply DNS to update BIND."})
}

// ---------- DNS ----------

type dnsRecordInput struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Content  string `json:"content"`
	TTL      int    `json:"ttl"`
	Priority int    `json:"priority"`
}

type zoneView struct {
	Domain  store.Domain      `json:"domain"`
	Records []store.DNSRecord `json:"records"`
}

func (s *Server) handleListDNS(w http.ResponseWriter, r *http.Request) {
	domains, err := s.store.ListDomains()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load DNS zones.")
		return
	}
	zones := make([]zoneView, 0, len(domains))
	for _, d := range domains {
		recs, err := s.store.ListDNSRecords(d.ID)
		if err != nil {
			s.fail(w, http.StatusInternalServerError, "Could not load DNS records.")
			return
		}
		zones = append(zones, zoneView{Domain: d, Records: recs})
	}
	_, checkErr := s.runner.LookPath(s.cfg.NamedCheckZone)
	writeJSON(w, http.StatusOK, map[string]any{
		"zones":         zones,
		"dns_available": checkErr == nil,
		"dry_run":       s.cfg.DryRun,
		"zones_dir":     s.cfg.ZoneDir,
		"conf_dir":      s.cfg.DNSConfDir,
	})
}

func normalizeDNSInput(in dnsRecordInput) (name, typ, content string, ttl, priority int, err error) {
	return integrations.NormalizeDNSRecord(in.Name, in.Type, in.Content, in.TTL, in.Priority)
}

func (s *Server) handleCreateDNSRecord(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.DomainByName(r.PathValue("domain"))
	if err != nil {
		s.fail(w, http.StatusNotFound, "Domain not found. Add it under Domains first.")
		return
	}
	var in dnsRecordInput
	if err := decodeJSON(r, &in); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	name, typ, content, ttl, priority, err := normalizeDNSInput(in)
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if exists, _ := s.store.DNSRecordExists(d.ID, name, typ, content); exists {
		s.fail(w, http.StatusConflict, "That record already exists in the zone.")
		return
	}
	rec, err := s.store.CreateDNSRecord(store.DNSRecord{DomainID: d.ID, Name: name, Type: typ, Content: content, TTL: ttl, Priority: priority})
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not save the DNS record.")
		return
	}
	s.audit(r, "dns.create", d.Name, "success", fmt.Sprintf("%s %s → %s", rec.Name, rec.Type, truncate(rec.Content, 80)))
	writeJSON(w, http.StatusCreated, map[string]any{"record": rec, "message": "DNS record saved. Apply the zone to publish it."})
}

func (s *Server) handleUpdateDNSRecord(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid record id.")
		return
	}
	old, err := s.store.DNSRecordByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "DNS record not found.")
		return
	}
	var in dnsRecordInput
	if err := decodeJSON(r, &in); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	name, typ, content, ttl, priority, err := normalizeDNSInput(in)
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if exists, _ := s.store.DNSRecordExists(old.DomainID, name, typ, content); exists {
		// Allow saving a record unchanged.
		if !(name == old.Name && typ == old.Type && strings.EqualFold(content, old.Content)) {
			s.fail(w, http.StatusConflict, "Another record with the same value already exists in the zone.")
			return
		}
	}
	old.Name, old.Type, old.Content, old.TTL, old.Priority = name, typ, content, ttl, priority
	if err := s.store.UpdateDNSRecord(old); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not save the DNS record.")
		return
	}
	s.audit(r, "dns.update", old.Domain, "success", fmt.Sprintf("%s %s → %s", old.Name, old.Type, truncate(old.Content, 80)))
	writeJSON(w, http.StatusOK, map[string]any{"record": old, "message": "DNS record updated. Apply the zone to publish the change."})
}

func (s *Server) handleDeleteDNSRecord(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid record id.")
		return
	}
	rec, err := s.store.DNSRecordByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "DNS record not found.")
		return
	}
	if err := s.store.DeleteDNSRecord(id); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not delete the DNS record.")
		return
	}
	s.audit(r, "dns.delete", rec.Domain, "success", fmt.Sprintf("%s %s removed", rec.Name, rec.Type))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "DNS record removed. Apply the zone to publish the change."})
}

func (s *Server) syncDNS(ctx context.Context) (integrations.SyncResult, error) {
	domains, err := s.store.ListDomains()
	if err != nil {
		return integrations.SyncResult{}, err
	}
	zones := make([]integrations.ZoneInput, 0, len(domains))
	for _, d := range domains {
		recs, err := s.store.ListDNSRecords(d.ID)
		if err != nil {
			return integrations.SyncResult{}, err
		}
		zones = append(zones, integrations.ZoneInput{Domain: d.Name, Records: recs})
	}
	return s.bind.Sync(ctx, zones)
}

func (s *Server) handleApplyDNS(w http.ResponseWriter, r *http.Request) {
	result, err := s.syncDNS(r.Context())
	if err != nil {
		s.audit(r, "dns.apply", "bind", "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "dns.apply", "bind", "success", result.Message)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "apply": result, "message": result.Message})
}

func (s *Server) handleDNSExport(w http.ResponseWriter, r *http.Request) {
	d, err := s.store.DomainByName(r.PathValue("domain"))
	if err != nil {
		s.fail(w, http.StatusNotFound, "Domain not found.")
		return
	}
	recs, err := s.store.ListDNSRecords(d.ID)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not build the zone.")
		return
	}
	zone := integrations.RenderZone(d.Name, recs, uint32(time.Now().Unix()))
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "db."+d.Name))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(zone))
}

func (s *Server) handleDNSLookup(w http.ResponseWriter, r *http.Request) {
	name := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("name")))
	typ := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))
	if typ == "" {
		typ = "A"
	}
	if name == "" || len(name) > 253 || strings.ContainsAny(name, " \t\r\n/") {
		s.fail(w, http.StatusBadRequest, "Enter a hostname to look up.")
		return
	}
	allowed := map[string]bool{"A": true, "AAAA": true, "CNAME": true, "MX": true, "TXT": true, "NS": true, "SRV": true, "CAA": true}
	if !allowed[typ] {
		s.fail(w, http.StatusBadRequest, "Unsupported lookup type.")
		return
	}
	start := time.Now()
	ctx, cancel := contextWithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	resolver := net.DefaultResolver
	answers := []string{}
	switch typ {
	case "A":
		ips, err := resolver.LookupIP(ctx, "ip4", name)
		if err != nil {
			s.fail(w, http.StatusBadGateway, "Lookup failed: "+err.Error())
			return
		}
		for _, ip := range ips {
			answers = append(answers, ip.String())
		}
	case "AAAA":
		ips, err := resolver.LookupIP(ctx, "ip6", name)
		if err != nil {
			s.fail(w, http.StatusBadGateway, "Lookup failed: "+err.Error())
			return
		}
		for _, ip := range ips {
			answers = append(answers, ip.String())
		}
	case "CNAME":
		cname, err := resolver.LookupCNAME(ctx, name)
		if err != nil {
			s.fail(w, http.StatusBadGateway, "Lookup failed: "+err.Error())
			return
		}
		answers = append(answers, cname)
	case "MX":
		mxs, err := resolver.LookupMX(ctx, name)
		if err != nil {
			s.fail(w, http.StatusBadGateway, "Lookup failed: "+err.Error())
			return
		}
		for _, mx := range mxs {
			answers = append(answers, fmt.Sprintf("%d %s", mx.Pref, mx.Host))
		}
	case "TXT":
		txts, err := resolver.LookupTXT(ctx, name)
		if err != nil {
			s.fail(w, http.StatusBadGateway, "Lookup failed: "+err.Error())
			return
		}
		answers = append(answers, txts...)
	case "NS":
		nss, err := resolver.LookupNS(ctx, name)
		if err != nil {
			s.fail(w, http.StatusBadGateway, "Lookup failed: "+err.Error())
			return
		}
		for _, ns := range nss {
			answers = append(answers, ns.Host)
		}
	case "SRV":
		_, srvs, err := resolver.LookupSRV(ctx, "", "", name)
		if err != nil {
			s.fail(w, http.StatusBadGateway, "Lookup failed: "+err.Error())
			return
		}
		for _, srv := range srvs {
			answers = append(answers, fmt.Sprintf("%d %d %d %s", srv.Priority, srv.Weight, srv.Port, srv.Target))
		}
	case "CAA":
		if _, err := s.runner.LookPath("dig"); err != nil {
			s.fail(w, http.StatusBadRequest, "CAA lookups need the dig utility on the server.")
			return
		}
		cctx, cancel2 := system.WithTimeout(r.Context(), 6*time.Second)
		out, stderr, err := s.runner.Run(cctx, "", nil, "dig", "+short", name, "CAA")
		cancel2()
		if err != nil {
			s.fail(w, http.StatusBadGateway, system.CommandError("dig", stderr, err))
			return
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				answers = append(answers, line)
			}
		}
	}
	sort.Strings(answers)
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "type": typ, "answers": answers, "duration_ms": time.Since(start).Milliseconds()})
}
