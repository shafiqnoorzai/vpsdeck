package panel

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
)

func reexecSelf(path string) error {
	return syscall.Exec(path, os.Args, os.Environ())
}

type updateCheckResponse struct {
	integrations.UpdateInfo
	CanUpdate bool   `json:"can_update"`
	Reason    string `json:"reason,omitempty"`
	CheckedAt int64  `json:"checked_at"`
}

func (s *Server) selfUpdateExecutable() (string, error) {
	if s.updateExe != "" {
		return s.updateExe, nil
	}
	return os.Executable()
}

// selfUpdateCapability checks whether the panel can replace its binary. The
// real test is whether the executable's directory is writable.
func (s *Server) selfUpdateCapability() (bool, string) {
	if s.cfg.DryRun {
		return false, "Self-update is disabled while VPSDeck runs in dry-run mode."
	}
	if runtime.GOOS != "linux" {
		return false, "Self-update is supported on Linux only."
	}
	exe, err := s.selfUpdateExecutable()
	if err != nil {
		return false, "Could not locate the VPSDeck executable."
	}
	if _, err := os.Stat(exe); err != nil {
		return false, "The VPSDeck executable was not found at " + exe + "."
	}
	dir := filepath.Dir(exe)
	probe, err := os.CreateTemp(dir, ".vpsdeck-write-test-*")
	if err != nil {
		return false, "The panel binary directory (" + dir + ") is not writable. Run the installer as root or update over SSH."
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true, ""
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
	now := time.Now()
	var info integrations.UpdateInfo
	cached := false
	if !force {
		s.updateCacheMu.Lock()
		if s.updateCache != nil && now.Sub(s.updateCacheAt) < 10*time.Minute {
			info = *s.updateCache
			cached = true
		}
		s.updateCacheMu.Unlock()
	}
	if !cached {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		var err error
		info, err = integrations.CheckForUpdate(ctx, s.appHTTP, s.updateAPIURL, config.Version, runtime.GOARCH)
		if err != nil {
			s.fail(w, http.StatusBadGateway, "Could not check for updates: "+err.Error())
			return
		}
		copyInfo := info
		s.updateCacheMu.Lock()
		s.updateCache = &copyInfo
		s.updateCacheAt = now
		s.updateCacheMu.Unlock()
	}
	can, reason := s.selfUpdateCapability()
	writeJSON(w, http.StatusOK, updateCheckResponse{
		UpdateInfo: info,
		CanUpdate:  can,
		Reason:     reason,
		CheckedAt:  now.Unix(),
	})
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()

	if s.cfg.DryRun {
		s.fail(w, http.StatusBadRequest, "Self-update is disabled while VPSDeck runs in dry-run mode.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	info, err := integrations.CheckForUpdate(ctx, s.appHTTP, s.updateAPIURL, config.Version, runtime.GOARCH)
	if err != nil {
		s.fail(w, http.StatusBadGateway, "Could not check for updates: "+err.Error())
		return
	}
	if !info.UpdateAvailable {
		s.fail(w, http.StatusBadRequest, fmt.Sprintf("VPSDeck is already up to date (v%s).", config.Version))
		return
	}
	can, reason := s.selfUpdateCapability()
	if !can {
		s.fail(w, http.StatusConflict, reason)
		return
	}
	exe, err := s.selfUpdateExecutable()
	if err != nil {
		s.fail(w, http.StatusConflict, "Could not locate the VPSDeck executable.")
		return
	}
	if err := integrations.ApplyUpdate(ctx, s.appHTTP, info, exe); err != nil {
		s.audit(r, "update.apply", "v"+info.Latest, "failed", err.Error())
		s.fail(w, http.StatusInternalServerError, "Update failed: "+err.Error())
		return
	}
	s.audit(r, "update.apply", "v"+info.Latest, "success", fmt.Sprintf("Updated from v%s; restarting", config.Version))
	// Refresh the cached check so the next dashboard load after re-exec is fast.
	copyInfo := info
	copyInfo.UpdateAvailable = false
	copyInfo.Current = info.Latest
	s.updateCacheMu.Lock()
	s.updateCache = &copyInfo
	s.updateCacheAt = time.Now()
	s.updateCacheMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"version":    info.Latest,
		"previous":   config.Version,
		"restarting": true,
		"message":    fmt.Sprintf("VPSDeck updated to v%s. Restarting the panel…", info.Latest),
	})
	delay := s.updateDelay
	if delay <= 0 {
		delay = 600 * time.Millisecond
	}
	reexec := s.reexec
	if reexec == nil {
		reexec = reexecSelf
	}
	time.AfterFunc(delay, func() {
		if err := reexec(exe); err != nil {
			log.Printf("self-update: could not re-exec %s: %v", exe, err)
		}
	})
}
