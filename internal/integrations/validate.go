package integrations

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

var (
	domainRe     = regexp.MustCompile(`^(?i)[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	labelRe      = regexp.MustCompile(`^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$`)
	emailRe      = regexp.MustCompile(`^[a-zA-Z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$`)
	slugRe       = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,30}$`)
	identRe      = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)
	localPartRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9._+-]{0,63}$`)
	caaRe        = regexp.MustCompile(`^\d+\s+(issue|issuewild|iodef)\s+"[^"]+"$`)
	upstreamRe   = regexp.MustCompile(`^(?:https?://)?(?:\[[0-9a-fA-F:]+\]|[a-zA-Z0-9.-]+)(?::\d{1,5})?(?:/[A-Za-z0-9._~!$&'()*+,;=:@%/-]*)?$`)
	phpVersionRe = regexp.MustCompile(`^\d\.\d$`)
)

// AllowedDNSTypes is the set of record types VPSDeck can render.
var AllowedDNSTypes = map[string]bool{
	"A": true, "AAAA": true, "CNAME": true, "MX": true, "TXT": true, "NS": true, "SRV": true, "CAA": true,
}

// NormalizeDomain lower-cases and validates a public DNS name.
func NormalizeDomain(name string) (string, error) {
	name = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(name, ".")))
	if len(name) < 4 || len(name) > 253 || !domainRe.MatchString(name) {
		return "", fmt.Errorf("enter a valid domain name such as example.com")
	}
	// Require an alphabetic TLD of at least two characters.
	parts := strings.Split(name, ".")
	tld := parts[len(parts)-1]
	if len(tld) < 2 || strings.Trim(tld, "0123456789") == "" {
		return "", fmt.Errorf("the domain needs a valid top-level domain")
	}
	return name, nil
}

// IsValidDomain reports whether name is a syntactically valid domain.
func IsValidDomain(name string) bool {
	_, err := NormalizeDomain(name)
	return err == nil
}

// IsValidHostname validates an unqualified or FQDN host target used in DNS records.
func IsValidHostname(host string) bool {
	host = strings.TrimSuffix(strings.TrimSpace(host), ".")
	if host == "" || len(host) > 253 {
		return false
	}
	if host == "@" {
		return true
	}
	labels := strings.Split(host, ".")
	for _, l := range labels {
		if len(l) == 0 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for _, r := range l {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

// IsValidEmail checks a basic email syntax.
func IsValidEmail(s string) bool {
	return len(s) <= 254 && emailRe.MatchString(s)
}

// IsValidIdentifier checks database/user identifiers.
func IsValidIdentifier(s string) bool { return identRe.MatchString(s) }

// IsValidSlug checks compose project names.
func IsValidSlug(s string) bool { return slugRe.MatchString(s) }

// IsValidLocalPart checks mailbox local parts.
func IsValidLocalPart(s string) bool { return localPartRe.MatchString(s) }

// IsValidPHPVersion checks values like 8.2.
func IsValidPHPVersion(s string) bool { return phpVersionRe.MatchString(s) }

// IsValidUpstream validates a reverse-proxy target such as 127.0.0.1:3000.
func IsValidUpstream(s string) bool {
	if !upstreamRe.MatchString(s) {
		return false
	}
	// If a port is present, it must be in range.
	hostport := s
	if i := strings.Index(hostport, "://"); i >= 0 {
		hostport = hostport[i+3:]
	}
	if i := strings.Index(hostport, "/"); i >= 0 {
		hostport = hostport[:i]
	}
	if _, port, err := net.SplitHostPort(hostport); err == nil {
		n, _ := strconv.Atoi(port)
		return n >= 1 && n <= 65535
	}
	return !strings.Contains(hostport, ":") || strings.HasPrefix(hostport, "[")
}

// NormalizeDNSRecord validates and canonicalises a DNS record's fields.
func NormalizeDNSRecord(name, typ, content string, ttl, priority int) (string, string, string, int, int, error) {
	typ = strings.ToUpper(strings.TrimSpace(typ))
	if !AllowedDNSTypes[typ] {
		return "", "", "", 0, 0, fmt.Errorf("unsupported record type %q", typ)
	}
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.TrimSuffix(name, ".")
	if name == "" {
		name = "@"
	}
	if !validateRecordName(name) {
		return "", "", "", 0, 0, fmt.Errorf("invalid record name %q (use @, *, or a relative name like www)", name)
	}
	if ttl == 0 {
		ttl = 3600
	}
	if ttl < 60 || ttl > 86400 {
		return "", "", "", 0, 0, fmt.Errorf("TTL must be between 60 and 86400 seconds")
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "", "", "", 0, 0, fmt.Errorf("record content is required")
	}
	switch typ {
	case "A":
		ip := net.ParseIP(content)
		if ip == nil || ip.To4() == nil {
			return "", "", "", 0, 0, fmt.Errorf("A records need an IPv4 address such as 203.0.114.10")
		}
		content = ip.To4().String()
		priority = 0
	case "AAAA":
		ip := net.ParseIP(content)
		if ip == nil || ip.To4() != nil {
			return "", "", "", 0, 0, fmt.Errorf("AAAA records need an IPv6 address")
		}
		content = ip.String()
		priority = 0
	case "CNAME", "NS":
		content = strings.TrimSuffix(strings.ToLower(content), ".")
		if content != "@" && !IsValidHostname(content) {
			return "", "", "", 0, 0, fmt.Errorf("%s records need a valid hostname", typ)
		}
		priority = 0
	case "MX":
		content = strings.TrimSuffix(strings.ToLower(content), ".")
		if !IsValidHostname(content) {
			return "", "", "", 0, 0, fmt.Errorf("MX records need a valid mail host such as mail.example.com")
		}
		if priority < 0 || priority > 65535 {
			return "", "", "", 0, 0, fmt.Errorf("MX priority must be between 0 and 65535")
		}
	case "TXT":
		if strings.ContainsAny(content, "\r\n") {
			return "", "", "", 0, 0, fmt.Errorf("TXT content must be a single line")
		}
		if len(content) > 4096 {
			return "", "", "", 0, 0, fmt.Errorf("TXT content is too long")
		}
		priority = 0
	case "CAA":
		content = strings.Join(strings.Fields(content), " ")
		if !caaRe.MatchString(content) {
			return "", "", "", 0, 0, fmt.Errorf(`CAA content must look like: 0 issue "letsencrypt.org"`)
		}
		priority = 0
	case "SRV":
		f := strings.Fields(content)
		if len(f) != 3 {
			return "", "", "", 0, 0, fmt.Errorf("SRV content must be: weight port target")
		}
		w, e1 := strconv.Atoi(f[0])
		p, e2 := strconv.Atoi(f[1])
		target := strings.TrimSuffix(strings.ToLower(f[2]), ".")
		if e1 != nil || e2 != nil || w < 0 || w > 65535 || p < 0 || p > 65535 || !IsValidHostname(target) {
			return "", "", "", 0, 0, fmt.Errorf("SRV content must be: weight port target (for example 5 443 web.example.com)")
		}
		if priority < 0 || priority > 65535 {
			return "", "", "", 0, 0, fmt.Errorf("SRV priority must be between 0 and 65535")
		}
		content = fmt.Sprintf("%d %d %s", w, p, target)
	}
	return name, typ, content, ttl, priority, nil
}

func validateRecordName(name string) bool {
	if name == "@" || name == "*" {
		return true
	}
	if len(name) > 253 {
		return false
	}
	labels := strings.Split(name, ".")
	for _, l := range labels {
		if l == "*" && len(labels) > 1 {
			// Wildcards are only allowed as the left-most label.
			if labels[0] != "*" {
				return false
			}
			continue
		}
		if !labelRe.MatchString(l) {
			return false
		}
	}
	return true
}

// FQDN turns a relative record target into a fully qualified name under origin.
func FQDN(target, origin string) string {
	target = strings.TrimSpace(target)
	origin = strings.TrimSuffix(origin, ".") + "."
	if target == "" || target == "@" {
		return origin
	}
	if strings.HasSuffix(target, ".") {
		return target
	}
	return target + "." + origin
}

// QuoteTXT formats a TXT value as one or more quoted character-strings (255 byte chunks).
func QuoteTXT(s string) string {
	var parts []string
	b := []byte(s)
	for len(b) > 0 {
		n := len(b)
		if n > 255 {
			n = 255
		}
		chunk := string(b[:n])
		chunk = strings.ReplaceAll(chunk, `\`, `\\`)
		chunk = strings.ReplaceAll(chunk, `"`, `\"`)
		parts = append(parts, `"`+chunk+`"`)
		b = b[n:]
	}
	if len(parts) == 0 {
		return `""`
	}
	return strings.Join(parts, " ")
}
