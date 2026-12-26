package panel

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/system"
)

type sentNotice struct {
	channel string
	subject string
	body    string
}

func TestNotificationsConfigAndTestEndpoints(t *testing.T) {
	srv, c, _ := newFileTestServer(t)
	sent := make(chan sentNotice, 10)
	srv.notifySMTP = func(cfg integrations.SMTPConfig, subject, body string) error {
		sent <- sentNotice{"email", subject, body}
		return nil
	}
	srv.notifyTelegram = func(apiBase, token, chatID, text string, client *http.Client) error {
		sent <- sentNotice{"telegram", text, chatID}
		return nil
	}

	out := c.expect("GET", "/api/notifications", nil, 200)
	cfg := m(out["config"])
	if cfg["enabled"] != false || cfg["disk_threshold"].(float64) != 85 || cfg["memory_threshold"].(float64) != 85 {
		t.Fatalf("unexpected default notification config: %v", cfg)
	}
	if cfg["event_service_down"] != true || cfg["event_disk_high"] != true || cfg["event_memory_high"] != true || cfg["event_backup_failed"] != true || cfg["event_admin_login"] != true {
		t.Errorf("event toggles should default on: %v", cfg)
	}
	if _, leaked := cfg["smtp_password"]; leaked {
		t.Error("GET leaked smtp_password")
	}

	base := func() map[string]any {
		return map[string]any{
			"enabled": true, "email_enabled": true, "smtp_host": "smtp.example.com", "smtp_port": 587, "smtp_security": "starttls",
			"smtp_username": "mailer", "smtp_password": "s3cret-pass", "smtp_from": "vps@example.com", "smtp_to": "admin@example.com, ops@example.com",
			"telegram_enabled": true, "telegram_token": "123:telegram-token", "telegram_chat_id": "-100555",
			"event_service_down": true, "event_disk_high": true, "event_memory_high": true, "event_backup_failed": true, "event_admin_login": true,
			"disk_threshold": 80, "memory_threshold": 85,
		}
	}
	// Validation failures.
	bad := base()
	bad["enabled"] = true
	bad["email_enabled"] = false
	bad["telegram_enabled"] = false
	c.expect("PUT", "/api/notifications", bad, 400)
	bad = base()
	bad["smtp_host"] = ""
	c.expect("PUT", "/api/notifications", bad, 400)
	bad = base()
	bad["telegram_token"] = ""
	bad["telegram_chat_id"] = ""
	// Empty token on update is allowed only if one was saved before; here none exists yet.
	c.expect("PUT", "/api/notifications", bad, 400)
	bad = base()
	bad["disk_threshold"] = 20
	c.expect("PUT", "/api/notifications", bad, 400)

	saved := c.expect("PUT", "/api/notifications", base(), 200)
	scfg := m(saved["config"])
	if scfg["enabled"] != true || scfg["smtp_password_set"] != true || scfg["telegram_token_set"] != true {
		t.Fatalf("saved config view wrong: %v", scfg)
	}
	if _, leaked := scfg["smtp_password"]; leaked {
		t.Error("PUT response leaked smtp_password")
	}
	if _, leaked := scfg["telegram_token"]; leaked {
		t.Error("PUT response leaked telegram_token")
	}
	// Saving with blank secrets preserves the stored ones.
	upd := base()
	upd["smtp_password"] = ""
	upd["telegram_token"] = ""
	upd["disk_threshold"] = 82
	c.expect("PUT", "/api/notifications", upd, 200)
	stored, _ := srv.loadNotificationConfig()
	if stored.SMTPPassword != "s3cret-pass" || stored.TelegramToken != "123:telegram-token" || stored.DiskThreshold != 82 {
		t.Errorf("blank secrets did not preserve existing values: %+v", stored)
	}

	// Test email and Telegram use the injected transports and log deliveries.
	c.expect("POST", "/api/notifications/test", map[string]any{"channel": "email"}, 200)
	got := <-sent
	if got.channel != "email" || got.subject != "VPSDeck test notification" || !strings.Contains(got.body, "Channel: email") {
		t.Errorf("test email wrong: %+v", got)
	}
	c.expect("POST", "/api/notifications/test", map[string]any{"channel": "telegram"}, 200)
	got = <-sent
	if got.channel != "telegram" || !strings.Contains(got.subject, "VPSDeck test notification") || got.body != "-100555" {
		t.Errorf("test telegram wrong: %+v", got)
	}
	// Failure is surfaced and logged.
	srv.notifySMTP = func(integrations.SMTPConfig, string, string) error { return errors.New("connection refused") }
	c.expect("POST", "/api/notifications/test", map[string]any{"channel": "email"}, 502)
	c.expect("POST", "/api/notifications/test", map[string]any{"channel": "bogus"}, 400)
	out = c.expect("GET", "/api/notifications", nil, 200)
	logs := arr(out["logs"])
	if len(logs) != 3 {
		t.Fatalf("expected 3 notification log rows (sent email, sent telegram, failed email), got %d: %v", len(logs), logs)
	}
	statuses := map[string]int{}
	for _, l := range logs {
		statuses[m(l)["status"].(string)]++
	}
	if statuses["sent"] != 2 || statuses["failed"] != 1 {
		t.Errorf("notification log statuses = %v", statuses)
	}
}

func TestMonitorAlertsCooldownRecoveryAndEvents(t *testing.T) {
	srv, c, _ := newFileTestServer(t)
	sent := make(chan sentNotice, 20)
	srv.notifySMTP = func(cfg integrations.SMTPConfig, subject, body string) error {
		sent <- sentNotice{"email", subject, body}
		return nil
	}
	// Enable alerts via API (email only).
	cfg := map[string]any{
		"enabled": true, "email_enabled": true, "smtp_host": "smtp.example.com", "smtp_port": 587, "smtp_security": "starttls",
		"smtp_from": "vps@example.com", "smtp_to": "admin@example.com",
		"event_service_down": true, "event_disk_high": true, "event_memory_high": true, "event_backup_failed": true, "event_admin_login": true,
		"disk_threshold": 70, "memory_threshold": 70,
	}
	c.expect("PUT", "/api/notifications", cfg, 200)
	fixed := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	srv.clock = func() time.Time { return fixed }
	usage := system.UsageInfo{DiskPercent: 92.5, MemoryPercent: 88.0}
	srv.notifyUsage = func() system.UsageInfo { return usage }
	services := []system.Service{
		{Name: "caddy", Label: "Caddy web server", Installed: true, Active: false, State: "failed"},
		{Name: "docker", Label: "Docker Engine", Installed: true, Active: true, State: "active"},
	}
	srv.notifyServices = func(context.Context) []system.Service { return services }

	srv.runAlertMonitorTick(context.Background())
	subjects := []string{}
	for i := 0; i < 3; i++ {
		select {
		case n := <-sent:
			subjects = append(subjects, n.subject)
		case <-time.After(3 * time.Second):
			t.Fatalf("expected 3 alerts, got %v", subjects)
		}
	}
	joined := strings.Join(subjects, " | ")
	for _, want := range []string{"Disk usage high: 92.5%", "Memory usage high: 88.0%", "Service down: Caddy web server"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing alert %q in %s", want, joined)
		}
	}
	// Immediate second tick: all alerts deduplicated.
	srv.runAlertMonitorTick(context.Background())
	select {
	case n := <-sent:
		t.Fatalf("unexpected duplicate alert: %+v", n)
	case <-time.After(150 * time.Millisecond):
	}
	// Recovery: resource usage drops, service comes back.
	usage = system.UsageInfo{DiskPercent: 50, MemoryPercent: 40}
	services = []system.Service{{Name: "caddy", Label: "Caddy web server", Installed: true, Active: true, State: "active"}, {Name: "docker", Label: "Docker Engine", Installed: true, Active: true, State: "active"}}
	srv.runAlertMonitorTick(context.Background())
	recovered := []string{}
	for i := 0; i < 3; i++ {
		select {
		case n := <-sent:
			recovered = append(recovered, n.subject)
		case <-time.After(3 * time.Second):
			t.Fatalf("expected 3 recovery alerts, got %v", recovered)
		}
	}
	rj := strings.Join(recovered, " | ")
	for _, want := range []string{"Disk usage high recovered", "Memory usage high recovered", "Service recovered: Caddy web server"} {
		if !strings.Contains(rj, want) {
			t.Errorf("missing recovery %q in %s", want, rj)
		}
	}
	// No more recovery spam on the next tick.
	srv.runAlertMonitorTick(context.Background())
	select {
	case n := <-sent:
		t.Fatalf("unexpected extra alert: %+v", n)
	case <-time.After(150 * time.Millisecond):
	}

	// Backup failure notification (async).
	srv.notifyBackupFailure("scheduled", BackupRunResult{Trigger: "scheduled", Failed: 1, Created: 2, Errors: []string{"site alpha: disk full"}})
	select {
	case n := <-sent:
		if !strings.Contains(n.subject, "Backup failures: 1 failed") || !strings.Contains(n.body, "site alpha: disk full") {
			t.Errorf("backup failure alert wrong: %+v", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no backup failure notification")
	}

	// New admin login notification (async, triggered by login handler).
	fresh := newTestClient(t, c.base)
	fresh.expect("POST", "/api/auth/login", map[string]any{"username": "filetest", "password": "VPSDeck-File-Test-2026!"}, 200)
	select {
	case n := <-sent:
		if !strings.Contains(n.subject, "New admin login: filetest") || !strings.Contains(n.body, "Method: password") {
			t.Errorf("admin login alert wrong: %+v", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no admin login notification")
	}
}
