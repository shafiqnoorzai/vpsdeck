package panel

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
)

func (s *Server) securitySnapshot(ctx context.Context) map[string]any {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	fw := integrations.FirewallStatusInfo(ctx, s.runner)
	ssh := integrations.SSHStatusInfo(ctx, s.runner)
	f2b := integrations.Fail2banStatusInfo(ctx, s.runner)
	updates := integrations.UpdatesStatusInfo(ctx, s.runner)
	return map[string]any{
		"firewall": fw, "ssh": ssh, "fail2ban": f2b, "updates": updates,
		"dry_run": s.cfg.DryRun, "checked_at": time.Now().Unix(),
	}
}

func (s *Server) handleSecurityStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.securitySnapshot(r.Context()))
}

func (s *Server) securityMutationBlocked(w http.ResponseWriter) bool {
	if s.cfg.DryRun {
		s.fail(w, http.StatusBadRequest, "Security changes are disabled while VPSDeck runs in dry-run mode.")
		return true
	}
	return false
}

type firewallRuleRequest struct {
	Port   int    `json:"port"`
	Proto  string `json:"proto"`
	Source string `json:"source"`
}

func (s *Server) handleFirewallAllow(w http.ResponseWriter, r *http.Request) {
	if s.securityMutationBlocked(w) {
		return
	}
	var req firewallRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := integrations.FirewallAllow(r.Context(), s.runner, req.Port, req.Proto, req.Source); err != nil {
		s.audit(r, "security.firewall", fmt.Sprintf("allow %d/%s", req.Port, req.Proto), "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	desc := fmt.Sprintf("allow %d/%s", req.Port, strings.ToLower(req.Proto))
	if strings.TrimSpace(req.Source) != "" {
		desc += " from " + strings.TrimSpace(req.Source)
	}
	s.audit(r, "security.firewall", desc, "success", "Firewall rule added")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Firewall rule added: " + desc})
}

func (s *Server) handleFirewallDelete(w http.ResponseWriter, r *http.Request) {
	if s.securityMutationBlocked(w) {
		return
	}
	var req firewallRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := integrations.FirewallDelete(r.Context(), s.runner, req.Port, req.Proto, req.Source); err != nil {
		s.audit(r, "security.firewall", fmt.Sprintf("delete %d/%s", req.Port, req.Proto), "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	desc := fmt.Sprintf("delete allow %d/%s", req.Port, strings.ToLower(req.Proto))
	if strings.TrimSpace(req.Source) != "" {
		desc += " from " + strings.TrimSpace(req.Source)
	}
	s.audit(r, "security.firewall", desc, "success", "Firewall rule removed")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Firewall rule removed."})
}

func (s *Server) handleFirewallEnable(w http.ResponseWriter, r *http.Request) {
	if s.securityMutationBlocked(w) {
		return
	}
	status := integrations.FirewallStatusInfo(r.Context(), s.runner)
	if !status.Installed {
		s.fail(w, http.StatusBadRequest, "UFW is not installed on this server.")
		return
	}
	ssh := integrations.SSHStatusInfo(r.Context(), s.runner)
	if !integrations.HasSSHAllow(status.Rules, ssh.Port) {
		s.fail(w, http.StatusBadRequest, fmt.Sprintf("Add an allow rule for TCP port %d (SSH) before enabling the firewall, otherwise you could lock yourself out.", ssh.Port))
		return
	}
	if err := integrations.FirewallSetEnabled(r.Context(), s.runner, true); err != nil {
		s.audit(r, "security.firewall", "enable", "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "security.firewall", "enable", "success", "UFW enabled")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Firewall enabled."})
}

func (s *Server) handleFirewallDisable(w http.ResponseWriter, r *http.Request) {
	if s.securityMutationBlocked(w) {
		return
	}
	if err := integrations.FirewallSetEnabled(r.Context(), s.runner, false); err != nil {
		s.audit(r, "security.firewall", "disable", "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "security.firewall", "disable", "success", "UFW disabled")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Firewall disabled."})
}

type unbanRequest struct {
	Jail string `json:"jail"`
	IP   string `json:"ip"`
}

func (s *Server) handleFail2banUnban(w http.ResponseWriter, r *http.Request) {
	if s.securityMutationBlocked(w) {
		return
	}
	var req unbanRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := integrations.Fail2banUnban(r.Context(), s.runner, req.Jail, req.IP); err != nil {
		s.audit(r, "security.fail2ban", req.Jail+" "+req.IP, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "security.fail2ban", req.Jail+" "+req.IP, "success", "IP unbanned")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "IP unbanned from " + req.Jail + "."})
}

type sshHardeningRequest struct {
	PasswordAuthentication bool   `json:"password_authentication"`
	PermitRootLogin        string `json:"permit_root_login"`
}

func (s *Server) handleSSHHardening(w http.ResponseWriter, r *http.Request) {
	if s.securityMutationBlocked(w) {
		return
	}
	var req sshHardeningRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := integrations.ApplySSHConfig(r.Context(), s.runner, "", req.PasswordAuthentication, req.PermitRootLogin); err != nil {
		s.audit(r, "security.ssh", "sshd_config", "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	detail := fmt.Sprintf("PasswordAuthentication=%v, PermitRootLogin=%s", req.PasswordAuthentication, strings.ToLower(req.PermitRootLogin))
	s.audit(r, "security.ssh", "sshd_config", "success", "SSH hardening updated: "+detail)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "SSH configuration updated and reloaded."})
}
