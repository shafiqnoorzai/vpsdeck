package integrations

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

// BIND renders zone files and applies them to a local BIND installation.
type BIND struct {
	ZoneDir   string
	ConfDir   string
	CheckZone string
	CheckConf string
	DryRun    bool
	Runner    system.Runner
}

// serialRe matches the first number inside the SOA parentheses (the serial).
var serialRe = regexp.MustCompile(`(?s)\(\s*(\d+)`)

// RenderZone builds a complete BIND primary zone file.
func RenderZone(domain string, records []store.DNSRecord, serial uint32) string {
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	origin := domain + "."
	var b strings.Builder
	fmt.Fprintf(&b, "; Managed by VPSDeck. Manual edits will be overwritten.\n")
	fmt.Fprintf(&b, "$ORIGIN %s\n", origin)
	fmt.Fprintf(&b, "$TTL 3600\n")
	fmt.Fprintf(&b, "@ IN SOA ns1.%s hostmaster.%s (\n", origin, origin)
	fmt.Fprintf(&b, "\t\t%d ; serial\n\t\t7200 ; refresh\n\t\t3600 ; retry\n\t\t1209600 ; expire\n\t\t300 ; minimum\n\t)\n", serial)

	// Nameservers: use explicit NS records at the apex, or the VPSDeck default pair.
	var ns []string
	for _, r := range records {
		if strings.EqualFold(r.Type, "NS") && r.Name == "@" {
			ns = append(ns, strings.TrimSuffix(strings.ToLower(r.Content), ".")+".")
		}
	}
	if len(ns) == 0 {
		ns = []string{"ns1." + origin, "ns2." + origin}
	}
	for _, n := range ns {
		fmt.Fprintf(&b, "@ IN NS %s\n", n)
	}

	order := map[string]int{"NS": 1, "A": 2, "AAAA": 3, "CNAME": 4, "MX": 5, "TXT": 6, "SRV": 7, "CAA": 8}
	recs := append([]store.DNSRecord(nil), records...)
	sort.SliceStable(recs, func(i, j int) bool {
		if order[recs[i].Type] != order[recs[j].Type] {
			return order[recs[i].Type] < order[recs[j].Type]
		}
		if recs[i].Name != recs[j].Name {
			return recs[i].Name < recs[j].Name
		}
		return recs[i].ID < recs[j].ID
	})
	for _, r := range recs {
		if strings.EqualFold(r.Type, "NS") && r.Name == "@" {
			continue // already emitted above
		}
		name := r.Name
		if name == "" {
			name = "@"
		}
		ttl := r.TTL
		if ttl == 0 {
			ttl = 3600
		}
		var rdata string
		switch strings.ToUpper(r.Type) {
		case "A", "AAAA":
			rdata = r.Content
		case "CNAME", "NS":
			rdata = FQDN(r.Content, domain)
		case "MX":
			rdata = fmt.Sprintf("%d %s", r.Priority, FQDN(r.Content, domain))
		case "TXT":
			rdata = QuoteTXT(r.Content)
		case "CAA":
			rdata = r.Content
		case "SRV":
			f := strings.Fields(r.Content)
			if len(f) == 3 {
				rdata = fmt.Sprintf("%d %s %s %s", r.Priority, f[0], f[1], FQDN(f[2], domain))
			}
		default:
			continue
		}
		if rdata == "" {
			continue
		}
		fmt.Fprintf(&b, "%s %d IN %s %s\n", name, ttl, strings.ToUpper(r.Type), rdata)
	}
	return b.String()
}

// ZoneInput is one domain and its records for a zone sync.
type ZoneInput struct {
	Domain  string
	Records []store.DNSRecord
}

// Sync renders all zones, validates them with named-checkzone and reloads BIND.
// Previous files are restored if validation or reload fails.
func (b *BIND) Sync(ctx context.Context, zones []ZoneInput) (SyncResult, error) {
	res := SyncResult{DryRun: b.DryRun, Files: []string{}}
	if err := os.MkdirAll(b.ZoneDir, 0o755); err != nil {
		return res, fmt.Errorf("create DNS zone dir: %w", err)
	}
	if err := os.MkdirAll(b.ConfDir, 0o755); err != nil {
		return res, fmt.Errorf("create DNS config dir: %w", err)
	}
	hasCheckZone := false
	if _, err := b.Runner.LookPath(b.CheckZone); err == nil {
		hasCheckZone = true
	}
	if !b.DryRun && !hasCheckZone {
		return res, fmt.Errorf("%s was not found. Install BIND 9 (apt install bind9 bind9-utils) before applying zones", b.CheckZone)
	}

	zoneMatch := func(name string) bool { return strings.HasPrefix(name, "db.") }
	confMatch := func(name string) bool { return strings.HasSuffix(name, ".conf") }
	zoneBackup, err := snapshotDir(b.ZoneDir, zoneMatch)
	if err != nil {
		return res, err
	}
	confBackup, err := snapshotDir(b.ConfDir, confMatch)
	if err != nil {
		return res, err
	}
	restore := func() {
		_ = restoreDir(b.ZoneDir, zoneBackup, zoneMatch)
		_ = restoreDir(b.ConfDir, confBackup, confMatch)
	}

	// Stage every zone in a temp dir and validate before touching live files.
	stage, err := os.MkdirTemp("", "vpsdeck-zones-*")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(stage)
	serial := uint32(time.Now().Unix())
	rendered := map[string]string{}
	for _, z := range zones {
		domain := strings.ToLower(z.Domain)
		oldSerial := existingSerial(filepath.Join(b.ZoneDir, "db."+domain))
		s := serial
		if s <= oldSerial {
			s = oldSerial + 1
		}
		rendered[domain] = RenderZone(domain, z.Records, s)
		tmp := filepath.Join(stage, "db."+domain)
		if err := os.WriteFile(tmp, []byte(rendered[domain]), 0o644); err != nil {
			return res, err
		}
		if hasCheckZone {
			cctx, cancel := system.WithTimeout(ctx, 10*time.Second)
			_, stderr, err := b.Runner.Run(cctx, "", nil, b.CheckZone, domain, tmp)
			cancel()
			if err != nil {
				return res, fmt.Errorf("zone %s: %s", domain, system.CommandError(b.CheckZone, stderr, err))
			}
		}
	}

	desiredZones := map[string]bool{}
	domains := make([]string, 0, len(rendered))
	for domain, content := range rendered {
		zname := "db." + domain
		desiredZones[zname] = true
		zoneFile := filepath.Join(b.ZoneDir, zname)
		if err := os.WriteFile(zoneFile, []byte(content), 0o644); err != nil {
			restore()
			return res, err
		}
		domains = append(domains, domain)
		res.Files = append(res.Files, zname)
	}
	// BIND gets one include file with every zone declaration. The installer adds
	// `include "/etc/bind/vpsdeck/zones.conf";` to named.conf.local, so no glob
	// support is needed from BIND.
	sort.Strings(domains)
	var conf strings.Builder
	conf.WriteString("// Managed by VPSDeck. Regenerated whenever DNS zones are applied.\n")
	for _, domain := range domains {
		fmt.Fprintf(&conf, "zone %q {\n\ttype primary;\n\tfile %q;\n};\n", domain, filepath.Join(b.ZoneDir, "db."+domain))
	}
	if err := os.WriteFile(filepath.Join(b.ConfDir, "zones.conf"), []byte(conf.String()), 0o644); err != nil {
		restore()
		return res, err
	}
	res.Files = append(res.Files, "zones.conf")
	desiredConfs := map[string]bool{"zones.conf": true}
	for name := range zoneBackup {
		if !desiredZones[name] {
			_ = os.Remove(filepath.Join(b.ZoneDir, name))
		}
	}
	for name := range confBackup {
		if !desiredConfs[name] {
			_ = os.Remove(filepath.Join(b.ConfDir, name))
		}
	}
	sort.Strings(res.Files)

	if b.DryRun {
		res.Applied = true
		res.Message = "Dry-run: zone files generated; BIND was not reloaded."
		if !hasCheckZone {
			res.Message = "Dry-run: zone files generated; named-checkzone is not installed so syntax validation was skipped."
		}
		return res, nil
	}

	// Validate the host's BIND config (including our included zone declarations) when available.
	if _, err := b.Runner.LookPath(b.CheckConf); err == nil {
		cctx, cancel := system.WithTimeout(ctx, 10*time.Second)
		_, stderr, err := b.Runner.Run(cctx, "", nil, b.CheckConf)
		cancel()
		if err != nil {
			restore()
			return res, fmt.Errorf("%s", system.CommandError(b.CheckConf, stderr, err))
		}
	}
	cctx, cancel := system.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	if _, stderr, err := b.Runner.Run(cctx, "", nil, "systemctl", "reload", "named"); err != nil {
		restore()
		return res, fmt.Errorf("%s", system.CommandError("reload named", stderr, err))
	}
	res.Applied = true
	res.Message = fmt.Sprintf("Applied %d DNS zone(s) and reloaded BIND.", len(rendered))
	return res, nil
}

func existingSerial(path string) uint32 {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	m := serialRe.FindSubmatch(b)
	if len(m) < 2 {
		return 0
	}
	v, _ := strconv.ParseUint(string(m[1]), 10, 64)
	return uint32(v)
}
