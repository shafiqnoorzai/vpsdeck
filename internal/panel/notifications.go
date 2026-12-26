package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

const (
	notificationSettingKey = "notifications"
	alertCooldown          = 6 * time.Hour
	serviceAlertCooldown   = 30 * time.Minute
	recoveryHysteresis     = 5.0
)

// NotificationConfig is persisted as JSON in the settings table. Secret fields
// are included in storage but omitted from API responses.
type NotificationConfig struct {
	Enabled          bool    `json:"enabled"`
	EmailEnabled     bool    `json:"email_enabled"`
	SMTPHost         string  `json:"smtp_host"`
	SMTPPort         int     `json:"smtp_port"`
	SMTPSecurity     string  `json:"smtp_security"`
	SMTPUsername     string  `json:"smtp_username"`
	SMTPPassword     string  `json:"smtp_password,omitempty"`
	SMTPFrom         string  `json:"smtp_from"`
	SMTPTo           string  `json:"smtp_to"`
	TelegramEnabled  bool    `json:"telegram_enabled"`
	TelegramToken    string  `json:"telegram_token,omitempty"`
	TelegramChatID   string  `json:"telegram_chat_id"`
	EventServiceDown bool    `json:"event_service_down"`
	EventDiskHigh    bool    `json:"event_disk_high"`
	EventMemoryHigh  bool    `json:"event_memory_high"`
	EventBackupFail  bool    `json:"event_backup_failed"`
	EventAdminLogin  bool    `json:"event_admin_login"`
	DiskThreshold    float64 `json:"disk_threshold"`
	MemoryThreshold  float64 `json:"memory_threshold"`
}

func defaultNotificationConfig() NotificationConfig {
	return NotificationConfig{
		Enabled: false, SMTPPort: 587, SMTPSecurity: "starttls",
		EventServiceDown: true, EventDiskHigh: true, EventMemoryHigh: true, EventBackupFail: true, EventAdminLogin: true,
		DiskThreshold: 85, MemoryThreshold: 85,
	}
}

func (s *Server) loadNotificationConfig() (NotificationConfig, error) {
	cfg := defaultNotificationConfig()
	raw, err := s.store.GetSetting(notificationSettingKey)
	if err != nil {
		return cfg, err
	}
	if strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return defaultNotificationConfig(), err
	}
	if cfg.DiskThreshold == 0 {
		cfg.DiskThreshold = 85
	}
	if cfg.MemoryThreshold == 0 {
		cfg.MemoryThreshold = 85
	}
	return cfg, nil
}

func (s *Server) saveNotificationConfig(cfg NotificationConfig) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.store.SetSetting(notificationSettingKey, string(raw))
}

func sanitizedNotificationConfig(cfg NotificationConfig) NotificationConfig {
	out := cfg
	out.SMTPPassword = ""
	out.TelegramToken = ""
	return out
}

func parseRecipients(list string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == ' ' }) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func validateNotificationConfig(cfg NotificationConfig) error {
	if cfg.SMTPPort < 0 || cfg.SMTPPort > 65535 {
		return fmt.Errorf("SMTP port must be between 1 and 65535")
	}
	sec := strings.ToLower(strings.TrimSpace(cfg.SMTPSecurity))
	if sec == "" {
		sec = "starttls"
	}
	if sec != "starttls" && sec != "tls" && sec != "none" {
		return fmt.Errorf("SMTP security must be starttls, tls or none")
	}
	if cfg.DiskThreshold < 50 || cfg.DiskThreshold > 99 {
		return fmt.Errorf("disk alert threshold must be between 50 and 99")
	}
	if cfg.MemoryThreshold < 50 || cfg.MemoryThreshold > 99 {
		return fmt.Errorf("memory alert threshold must be between 50 and 99")
	}
	if cfg.Enabled && !cfg.EmailEnabled && !cfg.TelegramEnabled {
		return fmt.Errorf("enable email or Telegram before turning alerts on")
	}
	if cfg.EmailEnabled {
		if strings.TrimSpace(cfg.SMTPHost) == "" || cfg.SMTPPort <= 0 {
			return fmt.Errorf("SMTP host and port are required for email alerts")
		}
		if strings.TrimSpace(cfg.SMTPFrom) == "" || len(parseRecipients(cfg.SMTPTo)) == 0 {
			return fmt.Errorf("email From and To addresses are required for email alerts")
		}
	}
	if cfg.TelegramEnabled {
		if strings.TrimSpace(cfg.TelegramToken) == "" || strings.TrimSpace(cfg.TelegramChatID) == "" {
			return fmt.Errorf("Telegram bot token and chat ID are required for Telegram alerts")
		}
	}
	return nil
}

type notificationView struct {
	NotificationConfig
	SMTPPasswordSet  bool `json:"smtp_password_set"`
	TelegramTokenSet bool `json:"telegram_token_set"`
}

func (s *Server) handleGetNotifications(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.loadNotificationConfig()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load notification settings.")
		return
	}
	logs, _ := s.store.ListNotificationLogs(60)
	writeJSON(w, http.StatusOK, map[string]any{
		"config": notificationView{NotificationConfig: sanitizedNotificationConfig(cfg), SMTPPasswordSet: cfg.SMTPPassword != "", TelegramTokenSet: cfg.TelegramToken != ""},
		"logs":   logs,
	})
}

func (s *Server) handleUpdateNotifications(w http.ResponseWriter, r *http.Request) {
	var in NotificationConfig
	if err := decodeJSON(r, &in); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, _ := s.loadNotificationConfig()
	cfg := in
	cfg.SMTPHost = strings.TrimSpace(cfg.SMTPHost)
	cfg.SMTPUsername = strings.TrimSpace(cfg.SMTPUsername)
	cfg.SMTPFrom = strings.TrimSpace(cfg.SMTPFrom)
	cfg.SMTPTo = strings.TrimSpace(cfg.SMTPTo)
	cfg.TelegramChatID = strings.TrimSpace(cfg.TelegramChatID)
	cfg.SMTPSecurity = strings.ToLower(strings.TrimSpace(cfg.SMTPSecurity))
	if cfg.SMTPSecurity == "" {
		cfg.SMTPSecurity = "starttls"
	}
	if cfg.SMTPPort == 0 {
		cfg.SMTPPort = 587
	}
	if cfg.SMTPPassword == "" {
		cfg.SMTPPassword = existing.SMTPPassword
	}
	if cfg.TelegramToken == "" {
		cfg.TelegramToken = existing.TelegramToken
	}
	if cfg.DiskThreshold == 0 {
		cfg.DiskThreshold = 85
	}
	if cfg.MemoryThreshold == 0 {
		cfg.MemoryThreshold = 85
	}
	if err := validateNotificationConfig(cfg); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.saveNotificationConfig(cfg); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not save notification settings.")
		return
	}
	state := "disabled"
	if cfg.Enabled {
		var channels []string
		if cfg.EmailEnabled {
			channels = append(channels, "email")
		}
		if cfg.TelegramEnabled {
			channels = append(channels, "telegram")
		}
		state = "enabled via " + strings.Join(channels, " + ")
	}
	s.audit(r, "notifications.update", "alert settings", "success", state)
	logs, _ := s.store.ListNotificationLogs(60)
	writeJSON(w, http.StatusOK, map[string]any{
		"config": notificationView{NotificationConfig: sanitizedNotificationConfig(cfg), SMTPPasswordSet: cfg.SMTPPassword != "", TelegramTokenSet: cfg.TelegramToken != ""},
		"logs":   logs,
	})
}

func (s *Server) sendNotification(cfg NotificationConfig, channel, event, subject, body string) error {
	var err error
	switch channel {
	case "email":
		err = s.notifySMTP(integrations.SMTPConfig{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, Security: cfg.SMTPSecurity,
			Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.SMTPFrom, To: parseRecipients(cfg.SMTPTo),
		}, subject, body)
	case "telegram":
		err = s.notifyTelegram(s.telegramAPIURL, cfg.TelegramToken, cfg.TelegramChatID, subject+"\n\n"+body, s.notifyHTTP)
	default:
		err = fmt.Errorf("unknown notification channel %q", channel)
	}
	entry := store.NotificationLog{Event: event, Channel: channel, Subject: subject, Status: "sent"}
	if err != nil {
		entry.Status = "failed"
		entry.Error = err.Error()
	}
	if lerr := s.store.AddNotificationLog(entry); lerr != nil {
		log.Printf("notification log: %v", lerr)
	}
	return err
}

func (s *Server) notificationChannels(cfg NotificationConfig) []string {
	if !cfg.Enabled {
		return nil
	}
	var out []string
	if cfg.EmailEnabled && strings.TrimSpace(cfg.SMTPHost) != "" && len(parseRecipients(cfg.SMTPTo)) > 0 {
		out = append(out, "email")
	}
	if cfg.TelegramEnabled && strings.TrimSpace(cfg.TelegramToken) != "" && strings.TrimSpace(cfg.TelegramChatID) != "" {
		out = append(out, "telegram")
	}
	return out
}

func (s *Server) dispatchNotification(cfg NotificationConfig, event, subject, body string) {
	channels := s.notificationChannels(cfg)
	if len(channels) == 0 {
		return
	}
	for _, ch := range channels {
		if err := s.sendNotification(cfg, ch, event, subject, body); err != nil {
			log.Printf("notification %s/%s failed: %v", event, ch, err)
		}
	}
}

func (s *Server) dispatchNotificationAsync(cfg NotificationConfig, event, subject, body string) {
	if len(s.notificationChannels(cfg)) == 0 {
		return
	}
	go s.dispatchNotification(cfg, event, subject, body)
}

func eventEnabled(cfg NotificationConfig, event string) bool {
	switch event {
	case "service.down":
		return cfg.EventServiceDown
	case "disk.high":
		return cfg.EventDiskHigh
	case "memory.high":
		return cfg.EventMemoryHigh
	case "backup.failed":
		return cfg.EventBackupFail
	case "admin.login":
		return cfg.EventAdminLogin
	}
	return false
}

func (s *Server) notifyEvent(event, subject, body string) {
	cfg, err := s.loadNotificationConfig()
	if err != nil || !cfg.Enabled || !eventEnabled(cfg, event) {
		return
	}
	if len(s.notificationChannels(cfg)) == 0 {
		return
	}
	s.dispatchNotificationAsync(cfg, event, subject, body)
}

func notificationTrailer() string {
	host, _ := os.Hostname()
	return fmt.Sprintf("\n\nSent by VPSDeck on %s at %s", host, time.Now().Format("2006-01-02 15:04:05 MST"))
}

func (s *Server) notifyAdminLogin(r *http.Request, user store.User, method string) {
	subject := fmt.Sprintf("New admin login: %s", user.Username)
	body := fmt.Sprintf("A new administrator sign-in was recorded.\n\nUser: %s\nMethod: %s\nIP address: %s\nUser agent: %s\nTime: %s",
		user.Username, method, clientIP(r), r.UserAgent(), time.Now().Format("2006-01-02 15:04:05 MST")) + notificationTrailer()
	s.notifyEvent("admin.login", subject, body)
}

func (s *Server) notifyBackupFailure(trigger string, res BackupRunResult) {
	if res.Failed == 0 {
		return
	}
	subject := fmt.Sprintf("Backup failures: %d failed", res.Failed)
	lines := []string{fmt.Sprintf("A %s backup run finished with %d failure(s) and %d success(es).", trigger, res.Failed, res.Created)}
	for i, e := range res.Errors {
		if i >= 6 {
			lines = append(lines, fmt.Sprintf("…and %d more", len(res.Errors)-i))
			break
		}
		lines = append(lines, "• "+e)
	}
	body := strings.Join(lines, "\n") + notificationTrailer()
	s.notifyEvent("backup.failed", subject, body)
}

func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Channel string `json:"channel"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := s.loadNotificationConfig()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load notification settings.")
		return
	}
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if channel != "email" && channel != "telegram" {
		s.fail(w, http.StatusBadRequest, "Choose email or telegram.")
		return
	}
	if channel == "email" && (strings.TrimSpace(cfg.SMTPHost) == "" || len(parseRecipients(cfg.SMTPTo)) == 0) {
		s.fail(w, http.StatusBadRequest, "Save SMTP host, From and To before sending a test email.")
		return
	}
	if channel == "telegram" && (cfg.TelegramToken == "" || cfg.TelegramChatID == "") {
		s.fail(w, http.StatusBadRequest, "Save the Telegram bot token and chat ID before sending a test message.")
		return
	}
	subject := "VPSDeck test notification"
	body := fmt.Sprintf("This is a test alert from VPSDeck.\n\nChannel: %s\nEvent: test\nTime: %s", channel, time.Now().Format("2006-01-02 15:04:05 MST")) + notificationTrailer()
	if err := s.sendNotification(cfg, channel, "test", subject, body); err != nil {
		s.audit(r, "notifications.test", channel, "failed", err.Error())
		s.fail(w, http.StatusBadGateway, fmt.Sprintf("Test %s failed: %v", channel, err))
		return
	}
	s.audit(r, "notifications.test", channel, "success", "Test notification sent")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": fmt.Sprintf("Test %s notification sent.", channel)})
}

// ---------- Alert monitor ----------

func alertEventKey(metric string) string {
	if metric == "disk" {
		return "disk.high"
	}
	return "memory.high"
}

func (s *Server) checkThresholdAlert(cfg NotificationConfig, metric, label string, value, threshold float64, now time.Time) {
	state, _ := s.store.AlertState(metric)
	event := alertEventKey(metric)
	nowUnix := now.Unix()
	if value >= threshold {
		repeatAfter := int64(alertCooldown / time.Second)
		if state.Active && nowUnix-state.LastSentAt < repeatAfter {
			return
		}
		subject := fmt.Sprintf("%s: %.1f%%", label, value)
		body := fmt.Sprintf("%s usage is %.1f%%, at or above the %.0f%% threshold.\n\nHost: %s", label, value, threshold, hostnameForAlert()) + notificationTrailer()
		s.dispatchNotification(cfg, event, subject, body)
		state.Active = true
		state.LastSentAt = nowUnix
		state.Detail = fmt.Sprintf("%.1f%%", value)
		state.UpdatedAt = nowUnix
		_ = s.store.SaveAlertState(state)
		return
	}
	if state.Active && value < threshold-recoveryHysteresis {
		subject := fmt.Sprintf("%s recovered: %.1f%%", label, value)
		body := fmt.Sprintf("%s usage is back to %.1f%% (below the %.0f%% threshold).\n\nHost: %s", label, value, threshold, hostnameForAlert()) + notificationTrailer()
		s.dispatchNotification(cfg, event, subject, body)
		state.Active = false
		state.LastSentAt = nowUnix
		state.Detail = fmt.Sprintf("%.1f%%", value)
		state.UpdatedAt = nowUnix
		_ = s.store.SaveAlertState(state)
	}
}

func hostnameForAlert() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "server"
	}
	return h
}

func (s *Server) runAlertMonitorTick(ctx context.Context) {
	cfg, err := s.loadNotificationConfig()
	if err != nil || !cfg.Enabled || len(s.notificationChannels(cfg)) == 0 {
		return
	}
	now := s.nowTime()
	usage := s.notifyUsage()
	if cfg.EventDiskHigh {
		s.checkThresholdAlert(cfg, "disk", "Disk usage high", usage.DiskPercent, cfg.DiskThreshold, now)
	}
	if cfg.EventMemoryHigh {
		s.checkThresholdAlert(cfg, "memory", "Memory usage high", usage.MemoryPercent, cfg.MemoryThreshold, now)
	}
	if cfg.EventServiceDown && s.notifyServices != nil {
		for _, svc := range s.notifyServices(ctx) {
			if !svc.Installed || svc.Name == "vpsdeck" {
				continue
			}
			key := "service:" + svc.Name
			state, _ := s.store.AlertState(key)
			nowUnix := now.Unix()
			if !svc.Active {
				if state.Active && nowUnix-state.LastSentAt < int64(serviceAlertCooldown/time.Second) {
					continue
				}
				subject := "Service down: " + svc.Label
				body := fmt.Sprintf("Service %s (%s) is not active.\n\nState: %s\nHost: %s", svc.Label, svc.Name, svc.State, hostnameForAlert()) + notificationTrailer()
				s.dispatchNotification(cfg, "service.down", subject, body)
				state.Active = true
				state.LastSentAt = nowUnix
				state.Detail = svc.State
				state.UpdatedAt = nowUnix
				_ = s.store.SaveAlertState(state)
			} else if state.Active {
				subject := "Service recovered: " + svc.Label
				body := fmt.Sprintf("Service %s (%s) is active again.\n\nHost: %s", svc.Label, svc.Name, hostnameForAlert()) + notificationTrailer()
				s.dispatchNotification(cfg, "service.down", subject, body)
				state.Active = false
				state.LastSentAt = nowUnix
				state.Detail = "active"
				state.UpdatedAt = nowUnix
				_ = s.store.SaveAlertState(state)
			}
		}
	}
}

// StartAlertMonitor runs the background alert loop until ctx is cancelled.
func (s *Server) StartAlertMonitor(ctx context.Context) {
	go func() {
		s.runAlertMonitorTick(ctx)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runAlertMonitorTick(ctx)
			}
		}
	}()
}
