package integrations

import (
	"strings"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

func TestNormalizeDomain(t *testing.T) {
	good := []string{"example.com", "sub.example.co.uk", "xn--bcher-kva.example", "a-b.example.io"}
	for _, in := range good {
		got, err := NormalizeDomain(strings.ToUpper(in))
		if err != nil || got != in {
			t.Errorf("NormalizeDomain(%q) = %q, %v; want %q, nil", in, got, err, in)
		}
	}
	bad := []string{"", "localhost", "exa mple.com", "-bad.com", "bad-.com", "example.1", "example..com", "http://example.com", "example.com/path", strings.Repeat("a", 64) + ".com"}
	for _, in := range bad {
		if _, err := NormalizeDomain(in); err == nil {
			t.Errorf("NormalizeDomain(%q) succeeded, want error", in)
		}
	}
}

func TestNormalizeDNSRecord(t *testing.T) {
	tests := []struct {
		name, typ, content string
		ttl, prio          int
		wantName, wantType string
		wantContent        string
		wantTTL, wantPrio  int
		wantErr            bool
	}{
		{"", "a", " 203.0.114.10 ", 0, 99, "@", "A", "203.0.114.10", 3600, 0, false},
		{"WWW", "CNAME", "@.", 600, 0, "www", "CNAME", "@", 600, 0, false},
		{"_dmarc", "txt", "v=DMARC1; p=none", 3600, 0, "_dmarc", "TXT", "v=DMARC1; p=none", 3600, 0, false},
		{"@", "MX", "MAIL.Example.com.", 3600, 10, "@", "MX", "mail.example.com", 3600, 10, false},
		{"*", "A", "198.51.100.7", 300, 0, "*", "A", "198.51.100.7", 300, 0, false},
		{"_sip._tcp", "SRV", "5 5060 SIP.example.com.", 3600, 10, "_sip._tcp", "SRV", "5 5060 sip.example.com", 3600, 10, false},
		{"@", "CAA", `0   issue   "letsencrypt.org"`, 3600, 0, "@", "CAA", `0 issue "letsencrypt.org"`, 3600, 0, false},
		{"@", "A", "2001:db8::1", 3600, 0, "", "", "", 0, 0, true},
		{"@", "AAAA", "203.0.113.5", 3600, 0, "", "", "", 0, 0, true},
		{"@", "MX", "not a host", 3600, 10, "", "", "", 0, 0, true},
		{"@", "MX", "mail.example.com", 3600, 70000, "", "", "", 0, 0, true},
		{"@", "TXT", "line1\nline2", 3600, 0, "", "", "", 0, 0, true},
		{"@", "CAA", "0 issue letsencrypt.org", 3600, 0, "", "", "", 0, 0, true},
		{"bad name", "A", "203.0.113.5", 3600, 0, "", "", "", 0, 0, true},
		{"a.*", "A", "203.0.113.5", 3600, 0, "", "", "", 0, 0, true},
		{"@", "A", "203.0.113.5", 30, 0, "", "", "", 0, 0, true},
		{"@", "A", "203.0.113.5", 999999, 0, "", "", "", 0, 0, true},
		{"@", "SRV", "5 443", 3600, 10, "", "", "", 0, 0, true},
		{"@", "NOPE", "x", 3600, 0, "", "", "", 0, 0, true},
	}
	for _, tc := range tests {
		name, typ, content, ttl, prio, err := NormalizeDNSRecord(tc.name, tc.typ, tc.content, tc.ttl, tc.prio)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeDNSRecord(%q,%q,%q) succeeded, want error", tc.name, tc.typ, tc.content)
			}
			continue
		}
		if err != nil {
			t.Errorf("NormalizeDNSRecord(%q,%q,%q) error: %v", tc.name, tc.typ, tc.content, err)
			continue
		}
		if name != tc.wantName || typ != tc.wantType || content != tc.wantContent || ttl != tc.wantTTL || prio != tc.wantPrio {
			t.Errorf("NormalizeDNSRecord(%q,%q,%q) = (%q,%q,%q,%d,%d), want (%q,%q,%q,%d,%d)", tc.name, tc.typ, tc.content, name, typ, content, ttl, prio, tc.wantName, tc.wantType, tc.wantContent, tc.wantTTL, tc.wantPrio)
		}
	}
}

func TestQuoteTXTAndFQDN(t *testing.T) {
	if got := QuoteTXT(`say "hi"`); got != `"say \"hi\""` {
		t.Errorf("QuoteTXT quotes = %s", got)
	}
	long := strings.Repeat("a", 600)
	q := QuoteTXT(long)
	if strings.Count(q, `" "`) != 2 {
		t.Errorf("expected 3 quoted chunks for 600 bytes, got %s", q[:60])
	}
	if !strings.HasPrefix(q, `"`+strings.Repeat("a", 255)+`" "`) {
		t.Errorf("chunks are not split at 255 bytes")
	}
	if FQDN("@", "example.com") != "example.com." || FQDN("mail", "example.com") != "mail.example.com." || FQDN("x.other.net.", "example.com") != "x.other.net." {
		t.Errorf("FQDN helper returned unexpected values")
	}
}

func TestRenderZone(t *testing.T) {
	records := []store.DNSRecord{
		{ID: 1, Name: "@", Type: "A", Content: "203.0.113.10", TTL: 3600},
		{ID: 2, Name: "www", Type: "CNAME", Content: "@", TTL: 600},
		{ID: 3, Name: "@", Type: "MX", Content: "mail.example.com", TTL: 3600, Priority: 10},
		{ID: 4, Name: "@", Type: "TXT", Content: "v=spf1 mx ~all", TTL: 3600},
		{ID: 5, Name: "mail._domainkey", Type: "TXT", Content: "v=DKIM1; k=rsa; p=" + strings.Repeat("A", 300), TTL: 3600},
		{ID: 6, Name: "_sip._tcp", Type: "SRV", Content: "5 5060 sip.example.com", TTL: 3600, Priority: 10},
		{ID: 7, Name: "@", Type: "CAA", Content: `0 issue "letsencrypt.org"`, TTL: 3600},
		{ID: 8, Name: "*", Type: "A", Content: "203.0.113.11", TTL: 3600},
	}
	zone := RenderZone("Example.COM.", records, 2026122101)
	wants := []string{
		"$ORIGIN example.com.",
		"@ IN SOA ns1.example.com. hostmaster.example.com.",
		"2026122101 ; serial",
		"@ IN NS ns1.example.com.",
		"@ IN NS ns2.example.com.",
		"@ 3600 IN A 203.0.113.10",
		"www 600 IN CNAME example.com.",
		"@ 3600 IN MX 10 mail.example.com.",
		`@ 3600 IN TXT "v=spf1 mx ~all"`,
		`mail._domainkey 3600 IN TXT "v=DKIM1; k=rsa; p=`,
		`" "AAAA`,
		"_sip._tcp 3600 IN SRV 10 5 5060 sip.example.com.",
		`@ 3600 IN CAA 0 issue "letsencrypt.org"`,
		"* 3600 IN A 203.0.113.11",
	}
	for _, w := range wants {
		if !strings.Contains(zone, w) {
			t.Errorf("zone missing %q\n%s", w, zone)
		}
	}
	// Explicit apex NS records replace the default pair.
	zone2 := RenderZone("example.com", []store.DNSRecord{
		{ID: 1, Name: "@", Type: "NS", Content: "ns9.example.net", TTL: 3600},
		{ID: 2, Name: "@", Type: "NS", Content: "ns10.example.net", TTL: 3600},
	}, 42)
	if !strings.Contains(zone2, "@ IN NS ns9.example.net.") || !strings.Contains(zone2, "@ IN NS ns10.example.net.") {
		t.Errorf("explicit NS records missing:\n%s", zone2)
	}
	if strings.Contains(zone2, "@ IN NS ns1.example.com.") || strings.Contains(zone2, "@ IN NS ns2.example.com.") {
		t.Errorf("default NS should be replaced by explicit apex NS records:\n%s", zone2)
	}
}

func TestCaddyRenderSite(t *testing.T) {
	c := &Caddy{}
	static := store.Site{ID: 3, Domain: "example.com", Aliases: "www.example.com,example.org", Type: "static", RootPath: "/var/www/vpsdeck/example.com", TLSMode: "auto", Status: "active"}
	out := c.RenderSite(static)
	for _, want := range []string{
		"# Managed by VPSDeck (site 3).",
		"example.com, www.example.com, example.org {",
		`root * "/var/www/vpsdeck/example.com"`,
		"encode zstd gzip",
		"file_server",
		`X-Content-Type-Options "nosniff"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("static site block missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\ttls ") || strings.Contains(out, "reverse_proxy") {
		t.Errorf("unexpected directives in automatic-TLS static site:\n%s", out)
	}

	php := store.Site{ID: 4, Domain: "app.example.com", Type: "php", RootPath: "/var/www/vpsdeck/app", PHPVersion: "8.3", TLSMode: "internal"}
	out = c.RenderSite(php)
	if !strings.Contains(out, "tls internal") || !strings.Contains(out, "php_fastcgi unix//run/php/php8.3-fpm.sock") || !strings.Contains(out, "file_server") {
		t.Errorf("unexpected PHP site block:\n%s", out)
	}

	proxy := store.Site{ID: 5, Domain: "api.example.com", Type: "proxy", Upstream: "127.0.0.1:3000", TLSMode: "off"}
	out = c.RenderSite(proxy)
	if !strings.Contains(out, "http://api.example.com {") || !strings.Contains(out, "reverse_proxy 127.0.0.1:3000") || strings.Contains(out, "file_server") || strings.Contains(out, "root *") {
		t.Errorf("unexpected proxy site block:\n%s", out)
	}

	custom := store.Site{ID: 6, Domain: "secure.example.com", Type: "static", RootPath: "/srv/secure", TLSMode: "custom", CertFile: "/etc/ssl/cert.pem", KeyFile: "/etc/ssl/key.pem", Status: "active"}
	out = c.RenderSite(custom)
	if !strings.Contains(out, `tls "/etc/ssl/cert.pem" "/etc/ssl/key.pem"`) {
		t.Errorf("custom TLS directive missing:\n%s", out)
	}
}

func TestValidationHelpers(t *testing.T) {
	if !IsValidHostname("mail.example.com") || !IsValidHostname("@") || IsValidHostname("-bad.example.com") || IsValidHostname("bad host") {
		t.Error("IsValidHostname returned unexpected result")
	}
	if !IsValidEmail("user@example.com") || IsValidEmail("not-an-email") || IsValidEmail("a@b") {
		t.Error("IsValidEmail returned unexpected result")
	}
	if !IsValidIdentifier("app_db") || IsValidIdentifier("App-DB") || IsValidIdentifier("1app") || IsValidIdentifier("a") {
		t.Error("IsValidIdentifier returned unexpected result")
	}
	if !IsValidUpstream("127.0.0.1:3000") || !IsValidUpstream("http://localhost:8080/api") || IsValidUpstream("127.0.0.1:99999") || IsValidUpstream("bad upstream") {
		t.Error("IsValidUpstream returned unexpected result")
	}
	if !IsValidLocalPart("hello+tag") || IsValidLocalPart("bad part") || !IsValidPHPVersion("8.2") || IsValidPHPVersion("8") {
		t.Error("local part / PHP version validation failed")
	}
}
