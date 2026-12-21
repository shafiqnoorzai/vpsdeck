package store

import (
	"database/sql"
	"errors"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestUsersSessionsAndSettings(t *testing.T) {
	st := openTestStore(t)
	if n, err := st.CountUsers(); err != nil || n != 0 {
		t.Fatalf("initial user count = %d, %v", n, err)
	}
	u, err := st.CreateUser("Alice", "alice@example.com", "Alice Example", "hash1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser("alice", "other@example.com", "Dup", "h"); err == nil {
		t.Error("duplicate username (case-insensitive) should fail")
	}
	if n, _ := st.CountUsers(); n != 1 {
		t.Errorf("user count = %d, want 1", n)
	}
	got, err := st.UserByUsername("alice")
	if err != nil || got.ID != u.ID || got.Name != "Alice Example" || got.PasswordHash != "hash1" {
		t.Fatalf("UserByUsername = %+v, %v", got, err)
	}
	if err := st.TouchLogin(u.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUserProfile(u.ID, "Alice B", "ab@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUserPassword(u.ID, "hash2"); err != nil {
		t.Fatal(err)
	}
	got, _ = st.UserByID(u.ID)
	if got.Name != "Alice B" || got.Email != "ab@example.com" || got.PasswordHash != "hash2" || got.LastLoginAt == 0 {
		t.Errorf("user not updated: %+v", got)
	}

	nowT := int64(1000000)
	sess := Session{TokenHash: "tok1", UserID: u.ID, CSRFToken: "csrf1", IP: "127.0.0.1", CreatedAt: nowT, ExpiresAt: nowT + 3600}
	if err := st.CreateSession(sess); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.SessionByHash("tok1")
	if err != nil || loaded.User.Username != "Alice" || loaded.CSRFToken != "csrf1" {
		t.Fatalf("SessionByHash = %+v, %v", loaded, err)
	}
	if err := st.CreateSession(Session{TokenHash: "tok2", UserID: u.ID, CSRFToken: "csrf2", CreatedAt: nowT, ExpiresAt: nowT + 3600}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUserSessions(u.ID, "tok1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SessionByHash("tok2"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("tok2 should be deleted, err=%v", err)
	}
	if _, err := st.SessionByHash("tok1"); err != nil {
		t.Errorf("current session tok1 should survive: %v", err)
	}
	if err := st.CreateSession(Session{TokenHash: "expired", UserID: u.ID, CSRFToken: "c", CreatedAt: 1, ExpiresAt: 2}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteExpiredSessions(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SessionByHash("expired"); err == nil {
		t.Error("expired session was not deleted")
	}
	if err := st.DeleteSession("tok1"); err != nil || st.DeleteSession("missing") != nil {
		t.Errorf("DeleteSession behavior unexpected: %v", err)
	}

	if v, err := st.GetSetting("missing"); err != nil || v != "" {
		t.Errorf("missing setting = %q, %v", v, err)
	}
	if err := st.SetSetting("mail_hostname", "mail.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("mail_hostname", "mail2.example.com"); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.GetSetting("mail_hostname"); v != "mail2.example.com" {
		t.Errorf("setting not upserted: %q", v)
	}
}

func TestActivityAndDomainsCascade(t *testing.T) {
	st := openTestStore(t)
	for i, action := range []string{"site.create", "domain.create", "domain.delete"} {
		if err := st.AddActivity(Activity{Username: "alice", Action: action, Target: "example.com", Status: "success", Detail: "test", IP: "127.0.0.1", CreatedAt: int64(100 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	items, err := st.ListActivity(2, "")
	if err != nil || len(items) != 2 || items[0].Action != "domain.delete" {
		t.Fatalf("ListActivity limit/order wrong: %+v, %v", items, err)
	}
	filtered, _ := st.ListActivity(10, "create")
	if len(filtered) != 2 {
		t.Errorf("activity search expected 2, got %d", len(filtered))
	}
	if err := st.AddActivity(Activity{Action: "x"}); err != nil { // zero timestamp/status filled in
		t.Fatal(err)
	}
	latest, _ := st.ListActivity(1, "")
	if latest[0].Status != "success" || latest[0].CreatedAt == 0 {
		t.Errorf("activity defaults not applied: %+v", latest[0])
	}

	d, err := st.CreateDomain(Domain{Name: "example.com", Registrar: "Namecheap", Nameservers: "ns1.example.com,ns2.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateDomain(Domain{Name: "EXAMPLE.COM"}); err == nil {
		t.Error("duplicate domain should fail case-insensitively")
	}
	r1, err := st.CreateDNSRecord(DNSRecord{DomainID: d.ID, Name: "@", Type: "A", Content: "203.0.113.10", TTL: 3600})
	if err != nil {
		t.Fatal(err)
	}
	r2, _ := st.CreateDNSRecord(DNSRecord{DomainID: d.ID, Name: "www", Type: "CNAME", Content: "@", TTL: 600})
	if exists, _ := st.DNSRecordExists(d.ID, "@", "a", "203.0.113.10"); !exists {
		t.Error("DNSRecordExists should be case-insensitive on type/content")
	}
	r1.Content = "203.0.113.11"
	if err := st.UpdateDNSRecord(r1); err != nil {
		t.Fatal(err)
	}
	recs, _ := st.ListDNSRecords(d.ID)
	if len(recs) != 2 {
		t.Fatalf("expected 2 records, got %d", len(recs))
	}
	full, _ := st.DomainByID(d.ID)
	if full.RecordCount != 2 {
		t.Errorf("DomainByID record count = %d, want 2", full.RecordCount)
	}
	d.Notes = "updated"
	if err := st.UpdateDomain(d); err != nil {
		t.Fatal(err)
	}
	if d2, _ := st.DomainByName("example.com"); d2.Notes != "updated" {
		t.Errorf("domain notes not updated")
	}
	if err := st.DeleteDomain(d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DNSRecordByID(r1.ID); !IsNotFound(err) {
		t.Errorf("DNS records should cascade on domain delete, err=%v", err)
	}
	if _, err := st.DNSRecordByID(r2.ID); !IsNotFound(err) {
		t.Errorf("DNS record %d should be gone", r2.ID)
	}
	if err := st.DeleteDomain(d.ID); !IsNotFound(err) {
		t.Errorf("deleting missing domain should return not found, got %v", err)
	}
}

func TestSitesMailAndBackups(t *testing.T) {
	st := openTestStore(t)
	site, err := st.CreateSite(Site{Name: "Example", Domain: "example.com", Aliases: "www.example.com", Type: "static", RootPath: "/var/www/vpsdeck/example.com", TLSMode: "auto", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateSite(Site{Name: "Dup", Domain: "example.com", Type: "static"}); err == nil {
		t.Error("duplicate site domain should fail")
	}
	site.Status = "disabled"
	if err := st.UpdateSite(site); err != nil {
		t.Fatal(err)
	}
	got, _ := st.SiteByID(site.ID)
	if got.Status != "disabled" || got.Aliases != "www.example.com" {
		t.Errorf("site not updated: %+v", got)
	}
	all, _ := st.ListSites()
	if len(all) != 1 {
		t.Errorf("site list length = %d", len(all))
	}
	if err := st.DeleteSite(site.ID); err != nil || !IsNotFound(st.DeleteSite(site.ID)) {
		t.Errorf("DeleteSite missing handling wrong: %v", err)
	}

	if err := st.CreateMailDomain("example.com"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateMailDomain("example.com"); err == nil {
		t.Error("duplicate mail domain should fail")
	}
	mb, err := st.CreateMailbox(Mailbox{Email: "hello@example.com", Domain: "example.com", LocalPart: "hello", DisplayName: "Hello", QuotaMB: 1024})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMailbox(Mailbox{Email: "HELLO@example.com", Domain: "example.com", LocalPart: "HELLO"}); err == nil {
		t.Error("duplicate mailbox should fail case-insensitively")
	}
	if _, err := st.CreateMailAlias(MailAlias{Source: "sales@example.com", Destination: "hello@example.com", Domain: "example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMailAlias(MailAlias{Source: "sales@example.com", Destination: "hello@example.com", Domain: "example.com"}); err == nil {
		t.Error("duplicate alias should fail")
	}
	if err := st.SetMailDKIM("example.com", "mail", "v=DKIM1; k=rsa; p=ABC"); err != nil {
		t.Fatal(err)
	}
	md, err := st.MailDomainByName("EXAMPLE.COM")
	if err != nil || md.MailboxCount != 1 || md.AliasCount != 1 || md.DKIMSelector != "mail" || md.DKIMPublicKey == "" {
		t.Fatalf("MailDomainByName wrong: %+v, %v", md, err)
	}
	if err := st.DeleteMailbox(mb.ID); err != nil || !IsNotFound(st.DeleteMailbox(mb.ID)) {
		t.Errorf("DeleteMailbox wrong: %v", err)
	}
	al, _ := st.ListMailAliases()
	if len(al) != 1 {
		t.Fatalf("alias list wrong")
	}
	if err := st.DeleteMailAlias(al[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMailDomain("example.com"); err != nil || !IsNotFound(st.DeleteMailDomain("example.com")) {
		t.Errorf("DeleteMailDomain wrong: %v", err)
	}

	b, err := st.CreateBackup(Backup{Kind: "panel", Target: "panel state", Filename: "panel.tar.gz", Size: 10, Status: "ready"})
	if err != nil {
		t.Fatal(err)
	}
	b.Size = 99
	if err := st.UpdateBackup(b); err != nil {
		t.Fatal(err)
	}
	list, _ := st.ListBackups()
	if len(list) != 1 || list[0].Size != 99 || list[0].CreatedAt == 0 {
		t.Errorf("backup list wrong: %+v", list)
	}
	if err := st.DeleteBackup(b.ID); err != nil || !IsNotFound(st.DeleteBackup(b.ID)) {
		t.Errorf("DeleteBackup wrong: %v", err)
	}
}
