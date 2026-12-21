package integrations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

func newTestBIND(t *testing.T, dryRun bool, r *fakeRunner) *BIND {
	t.Helper()
	dir := t.TempDir()
	return &BIND{
		ZoneDir:   filepath.Join(dir, "zones"),
		ConfDir:   filepath.Join(dir, "conf"),
		CheckZone: "named-checkzone",
		CheckConf: "named-checkconf",
		DryRun:    dryRun,
		Runner:    r,
	}
}

func TestBINDSyncDryRunWritesValidZoneAndIncrementsSerial(t *testing.T) {
	r := &fakeRunner{}
	b := newTestBIND(t, true, r)
	zones := []ZoneInput{
		{Domain: "example.com", Records: []store.DNSRecord{{ID: 1, Name: "@", Type: "A", Content: "203.0.113.10", TTL: 3600}}},
		{Domain: "example.org", Records: []store.DNSRecord{{ID: 2, Name: "www", Type: "CNAME", Content: "@", TTL: 600}}},
	}
	res, err := b.Sync(context.Background(), zones)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if !res.Applied || !res.DryRun || len(res.Files) != 3 {
		t.Fatalf("unexpected result: %+v", res)
	}
	zoneFile := filepath.Join(b.ZoneDir, "db.example.com")
	zone, err := os.ReadFile(zoneFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(zone), "$ORIGIN example.com.") || !strings.Contains(string(zone), "@ 3600 IN A 203.0.113.10") {
		t.Errorf("unexpected zone file:\n%s", zone)
	}
	conf, err := os.ReadFile(filepath.Join(b.ConfDir, "zones.conf"))
	if err != nil {
		t.Fatalf("aggregate zones.conf missing: %v", err)
	}
	for _, want := range []string{`zone "example.com"`, `zone "example.org"`, `type primary;`, filepath.Join(b.ZoneDir, "db.example.org")} {
		if !strings.Contains(string(conf), want) {
			t.Errorf("zones.conf missing %q:\n%s", want, conf)
		}
	}
	if r.findCall("named-checkzone", "example.com") == nil {
		t.Errorf("named-checkzone was not invoked in dry-run with tools available")
	}
	s1 := existingSerial(zoneFile)
	if s1 == 0 {
		t.Fatalf("serial not found")
	}
	// A second apply in the same second still advances the serial.
	if _, err := b.Sync(context.Background(), zones); err != nil {
		t.Fatal(err)
	}
	zone, _ = os.ReadFile(zoneFile)
	if !strings.Contains(string(zone), strconv.FormatUint(uint64(s1)+1, 10)+" ; serial") {
		t.Errorf("serial did not increment from %d:\n%s", s1, zone)
	}
	// Removing a zone cleans its zone file and drops it from the include file.
	if _, err := b.Sync(context.Background(), zones[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.ZoneDir, "db.example.org")); !os.IsNotExist(err) {
		t.Errorf("stale zone file was not removed")
	}
	conf, _ = os.ReadFile(filepath.Join(b.ConfDir, "zones.conf"))
	if strings.Contains(string(conf), "example.org") || !strings.Contains(string(conf), `zone "example.com"`) {
		t.Errorf("zones.conf not regenerated:\n%s", conf)
	}
	if entries, _ := os.ReadDir(b.ConfDir); len(entries) != 1 {
		t.Errorf("conf dir should only contain zones.conf, found %d entries", len(entries))
	}
}

func TestBINDSyncCheckZoneFailureWritesNothing(t *testing.T) {
	r := &fakeRunner{
		runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
			if name == "named-checkzone" {
				return nil, []byte("zone example.com/IN: NS 'ns1.example.com' has no address records (A or AAAA)"), errors.New("exit status 1")
			}
			return nil, nil, nil
		},
	}
	b := newTestBIND(t, true, r)
	_, err := b.Sync(context.Background(), []ZoneInput{{Domain: "example.com", Records: []store.DNSRecord{{ID: 1, Name: "@", Type: "A", Content: "203.0.113.10", TTL: 3600}}}})
	if err == nil || !strings.Contains(err.Error(), "zone example.com") {
		t.Fatalf("expected zone validation error, got %v", err)
	}
	entries, _ := os.ReadDir(b.ZoneDir)
	if len(entries) != 0 {
		t.Errorf("failed validation must not leave live zone files, found %d", len(entries))
	}
	entries, _ = os.ReadDir(b.ConfDir)
	if len(entries) != 0 {
		t.Errorf("failed validation must not leave live conf files, found %d", len(entries))
	}
}

func TestBINDSyncActualRequiresToolsAndReloads(t *testing.T) {
	r := &fakeRunner{lookFn: func(string) (string, error) { return "", errors.New("not found") }}
	b := newTestBIND(t, false, r)
	_, err := b.Sync(context.Background(), []ZoneInput{{Domain: "example.com"}})
	if err == nil || !strings.Contains(err.Error(), "named-checkzone was not found") {
		t.Fatalf("expected missing tool error, got %v", err)
	}
	r2 := &fakeRunner{}
	b2 := newTestBIND(t, false, r2)
	res, err := b2.Sync(context.Background(), []ZoneInput{{Domain: "example.com", Records: []store.DNSRecord{{ID: 1, Name: "@", Type: "A", Content: "203.0.113.10", TTL: 3600}}}})
	if err != nil {
		t.Fatalf("live sync: %v", err)
	}
	if !res.Applied || res.DryRun {
		t.Errorf("unexpected result: %+v", res)
	}
	if r2.findCall("named-checkconf") == nil || r2.findCall("systemctl", "reload", "named") == nil {
		t.Errorf("expected named-checkconf and systemctl reload named calls")
	}
}

func TestBINDReloadFailureRollsBack(t *testing.T) {
	r := &fakeRunner{
		runFn: func(ctx context.Context, name string, args []string) ([]byte, []byte, error) {
			if name == "systemctl" {
				return nil, []byte("reload failed"), errors.New("exit status 1")
			}
			return nil, nil, nil
		},
	}
	b := newTestBIND(t, false, r)
	if err := os.MkdirAll(b.ZoneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := []byte("; old zone\n")
	if err := os.WriteFile(filepath.Join(b.ZoneDir, "db.example.com"), old, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := b.Sync(context.Background(), []ZoneInput{{Domain: "example.com", Records: []store.DNSRecord{{ID: 1, Name: "@", Type: "A", Content: "203.0.113.10", TTL: 3600}}}})
	if err == nil || !strings.Contains(err.Error(), "reload named") {
		t.Fatalf("expected reload failure, got %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(b.ZoneDir, "db.example.com"))
	if string(got) != string(old) {
		t.Errorf("zone was not restored after failed reload:\n%s", got)
	}
}
