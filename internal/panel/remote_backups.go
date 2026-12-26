package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

const (
	offsiteType       = "backup_offsite_type"
	offsiteURL        = "backup_offsite_url"
	offsiteUser       = "backup_offsite_user"
	offsitePassword   = "backup_offsite_password"
	offsiteBucket     = "backup_offsite_bucket"
	offsiteRegion     = "backup_offsite_region"
	offsiteAccessKey  = "backup_offsite_access_key"
	offsiteSecretKey  = "backup_offsite_secret_key"
	offsitePrefix     = "backup_offsite_prefix"
	offsiteEncrypt    = "backup_offsite_encrypt"
	offsitePassphrase = "backup_offsite_passphrase"
	offsiteLastAt     = "backup_offsite_last_at"
	offsiteLastStatus = "backup_offsite_last_status"
	offsiteLastDetail = "backup_offsite_last_detail"
)

func (s *Server) remoteBackupConfig() (integrations.RemoteConfig, error) {
	get := func(key string) string {
		v, _ := s.store.GetSetting(key)
		return strings.TrimSpace(v)
	}
	cfg := integrations.RemoteConfig{
		Type: get(offsiteType), URL: get(offsiteURL), User: get(offsiteUser), Password: get(offsitePassword),
		Bucket: get(offsiteBucket), Region: get(offsiteRegion), AccessKey: get(offsiteAccessKey), SecretKey: get(offsiteSecretKey),
		Prefix: get(offsitePrefix), Encrypt: get(offsiteEncrypt) == "1", Passphrase: get(offsitePassphrase),
	}
	if cfg.Type == "" || cfg.Type == "none" {
		cfg.Type = ""
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "vpsdeck"
	}
	return cfg, nil
}

func (s *Server) offsiteView(cfg integrations.RemoteConfig) map[string]any {
	lastAt, _ := s.store.GetSetting(offsiteLastAt)
	lastStatus, _ := s.store.GetSetting(offsiteLastStatus)
	lastDetail, _ := s.store.GetSetting(offsiteLastDetail)
	at, _ := strconv.ParseInt(lastAt, 10, 64)
	pending := 0
	if backups, err := s.store.ListBackups(); err == nil {
		for _, b := range backups {
			if b.Status == "ready" && b.OffsiteAt == 0 {
				pending++
			}
		}
	}
	return map[string]any{
		"configured": cfg.Type != "", "type": cfg.Type, "url": cfg.URL, "user": cfg.User,
		"bucket": cfg.Bucket, "region": cfg.Region, "prefix": cfg.Prefix, "encrypt": cfg.Encrypt,
		"has_password": cfg.Password != "", "has_access_key": cfg.AccessKey != "", "has_secret_key": cfg.SecretKey != "",
		"has_passphrase": cfg.Passphrase != "", "last_at": at, "last_status": lastStatus, "last_detail": lastDetail,
		"pending": pending,
	}
}

func (s *Server) handleGetOffsiteBackups(w http.ResponseWriter, r *http.Request) {
	cfg, _ := s.remoteBackupConfig()
	writeJSON(w, http.StatusOK, s.offsiteView(cfg))
}

type offsiteUpdateRequest struct {
	Type       string `json:"type"`
	URL        string `json:"url"`
	User       string `json:"user"`
	Password   string `json:"password"`
	Bucket     string `json:"bucket"`
	Region     string `json:"region"`
	AccessKey  string `json:"access_key"`
	SecretKey  string `json:"secret_key"`
	Prefix     string `json:"prefix"`
	Encrypt    bool   `json:"encrypt"`
	Passphrase string `json:"passphrase"`
	ClearPass  bool   `json:"clear_passphrase"`
}

func (s *Server) handleUpdateOffsiteBackups(w http.ResponseWriter, r *http.Request) {
	var req offsiteUpdateRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, _ := s.remoteBackupConfig()
	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	if req.Type == "" {
		req.Type = "none"
	}
	cfg := existing
	cfg.Type = req.Type
	if req.Type == "none" {
		cfg.Type = ""
	}
	cfg.URL = strings.TrimSpace(req.URL)
	cfg.User = strings.TrimSpace(req.User)
	if strings.TrimSpace(req.Password) != "" {
		cfg.Password = strings.TrimSpace(req.Password)
	}
	cfg.Bucket = strings.TrimSpace(req.Bucket)
	cfg.Region = strings.TrimSpace(req.Region)
	if strings.TrimSpace(req.AccessKey) != "" {
		cfg.AccessKey = strings.TrimSpace(req.AccessKey)
	}
	if strings.TrimSpace(req.SecretKey) != "" {
		cfg.SecretKey = strings.TrimSpace(req.SecretKey)
	}
	cfg.Prefix = strings.Trim(strings.TrimSpace(req.Prefix), "/")
	if cfg.Prefix == "" {
		cfg.Prefix = "vpsdeck"
	}
	cfg.Encrypt = req.Encrypt
	if req.ClearPass {
		cfg.Passphrase = ""
	} else if req.Passphrase != "" {
		cfg.Passphrase = req.Passphrase
	}
	if cfg.Type != "" {
		if err := integrations.ValidateRemoteConfig(cfg); err != nil {
			s.fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	values := map[string]string{
		offsiteType: cfg.Type, offsiteURL: cfg.URL, offsiteUser: cfg.User, offsitePassword: cfg.Password,
		offsiteBucket: cfg.Bucket, offsiteRegion: cfg.Region, offsiteAccessKey: cfg.AccessKey, offsiteSecretKey: cfg.SecretKey,
		offsitePrefix: cfg.Prefix, offsiteEncrypt: "0", offsitePassphrase: cfg.Passphrase,
	}
	if cfg.Encrypt {
		values[offsiteEncrypt] = "1"
	}
	for k, v := range values {
		if err := s.store.SetSetting(k, v); err != nil {
			s.fail(w, http.StatusInternalServerError, "Could not save off-site backup settings.")
			return
		}
	}
	state := "disabled"
	if cfg.Type != "" {
		state = cfg.Type + " " + cfg.URL + " prefix " + cfg.Prefix
		if cfg.Encrypt {
			state += " (encrypted)"
		}
	}
	s.audit(r, "backup.offsite", "off-site backups", "success", "Configuration updated: "+state)
	saved, _ := s.remoteBackupConfig()
	writeJSON(w, http.StatusOK, s.offsiteView(saved))
}

func (s *Server) handleTestOffsiteBackups(w http.ResponseWriter, r *http.Request) {
	cfg, _ := s.remoteBackupConfig()
	if cfg.Type == "" {
		s.fail(w, http.StatusBadRequest, "Configure an off-site destination first.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	name := "vpsdeck-test-" + time.Now().UTC().Format("20060102-150405") + ".txt"
	key, err := integrations.UploadRemoteBackup(ctx, s.appHTTP, cfg, name, []byte("VPSDeck off-site backup connectivity test\n"))
	if err != nil {
		s.audit(r, "backup.offsite", "off-site test", "failed", err.Error())
		s.fail(w, http.StatusBadGateway, "Test upload failed: "+err.Error())
		return
	}
	s.audit(r, "backup.offsite", "off-site test", "success", "Uploaded "+key)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": key, "message": "Test file uploaded to " + key + "."})
}

func (s *Server) uploadOffsiteBatch(ctx context.Context, r *http.Request, backups []store.Backup) (uploaded, failed int, errs []string) {
	cfg, _ := s.remoteBackupConfig()
	if cfg.Type == "" || len(backups) == 0 {
		return 0, 0, nil
	}
	errs = []string{}
	for _, b := range backups {
		if b.Status != "ready" || b.OffsiteAt != 0 {
			continue
		}
		if filepath.Base(b.Filename) != b.Filename || b.Filename == "" {
			failed++
			errs = append(errs, b.Filename+": invalid filename")
			_ = s.store.MarkBackupOffsite(b.ID, 0, "invalid filename")
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.backupsDir(), b.Filename))
		if err != nil {
			failed++
			errs = append(errs, b.Filename+": "+err.Error())
			_ = s.store.MarkBackupOffsite(b.ID, 0, "local file missing")
			continue
		}
		key, err := integrations.UploadRemoteBackup(ctx, s.appHTTP, cfg, b.Filename, data)
		if err != nil {
			failed++
			errs = append(errs, b.Filename+": "+err.Error())
			_ = s.store.MarkBackupOffsite(b.ID, 0, err.Error())
			continue
		}
		uploaded++
		_ = s.store.MarkBackupOffsite(b.ID, time.Now().Unix(), "")
		if r != nil {
			s.audit(r, "backup.offsite", b.Filename, "success", "Uploaded to "+key)
		}
	}
	status := "success"
	if failed > 0 && uploaded == 0 {
		status = "failed"
	} else if failed > 0 {
		status = "partial"
	}
	detail := fmt.Sprintf("Uploaded %d backup(s) to %s", uploaded, cfg.Prefix)
	if failed > 0 {
		detail += fmt.Sprintf(", %d failed", failed)
	}
	now := strconv.FormatInt(time.Now().Unix(), 10)
	_ = s.store.SetSetting(offsiteLastAt, now)
	_ = s.store.SetSetting(offsiteLastStatus, status)
	_ = s.store.SetSetting(offsiteLastDetail, detail)
	return uploaded, failed, errs
}

func (s *Server) handleRunOffsiteBackups(w http.ResponseWriter, r *http.Request) {
	cfg, _ := s.remoteBackupConfig()
	if cfg.Type == "" {
		s.fail(w, http.StatusBadRequest, "Configure an off-site destination first.")
		return
	}
	backups, err := s.store.ListBackups()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load backups.")
		return
	}
	pending := []store.Backup{}
	for _, b := range backups {
		if b.Status == "ready" && b.OffsiteAt == 0 {
			pending = append(pending, b)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	uploaded, failed, errs := s.uploadOffsiteBatch(ctx, r, pending)
	status := "success"
	if failed > 0 && uploaded == 0 {
		status = "failed"
	} else if failed > 0 {
		status = "partial"
	}
	detail := fmt.Sprintf("Uploaded %d backup(s)", uploaded)
	if failed > 0 {
		detail += fmt.Sprintf(", %d failed", failed)
	}
	if uploaded == 0 && failed == 0 {
		detail = "No new backups to upload"
	}
	if failed > 0 || uploaded > 0 {
		s.audit(r, "backup.offsite", "off-site sync", status, detail)
	}
	if errs == nil {
		errs = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": failed == 0, "uploaded": uploaded, "failed": failed, "errors": errs, "status": status, "message": detail})
}

func (s *Server) offsiteSettingsJSON(cfg integrations.RemoteConfig) string {
	b, _ := json.Marshal(cfg)
	return string(b)
}
