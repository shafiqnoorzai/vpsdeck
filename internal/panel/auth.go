package panel

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/shafiqnoorzai/vpsdeck/internal/config"
	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{2,31}$`)

type authResponse struct {
	Authenticated bool        `json:"authenticated"`
	SetupRequired bool        `json:"setup_required"`
	User          *store.User `json:"user,omitempty"`
	CSRF          string      `json:"csrf,omitempty"`
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": version(), "time": time.Now().UTC()})
}

func version() string { return config.Version }

// handleAuthStatus is intentionally public so the SPA can decide between the
// setup screen, login screen and dashboard.
func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	count, err := s.store.CountUsers()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not read account state.")
		return
	}
	resp := authResponse{SetupRequired: count == 0}
	if sess := s.sessionFromRequest(r); sess != nil {
		resp.Authenticated = true
		resp.User = &sess.User
		resp.CSRF = sess.CSRFToken
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) sessionFromRequest(r *http.Request) *store.Session {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	sess, err := s.store.SessionByHash(hashToken(c.Value))
	if err != nil {
		return nil
	}
	if sess.ExpiresAt < time.Now().Unix() {
		_ = s.store.DeleteSession(sess.TokenHash)
		return nil
	}
	return &sess
}

// auth enforces a valid session and, for state-changing requests, a matching
// CSRF token.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess := s.sessionFromRequest(r)
		if sess == nil {
			writeError(w, http.StatusUnauthorized, "Your session has expired. Sign in again.")
			return
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
			csrf := r.Header.Get("X-CSRF-Token")
			if !tokensEqual(csrf, sess.CSRFToken) {
				writeError(w, http.StatusForbidden, "Invalid CSRF token. Reload the page and try again.")
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(withSession(r.Context(), sess)))
	})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, user store.User, remember bool) (string, error) {
	raw, err := randomToken(32)
	if err != nil {
		return "", err
	}
	csrf, err := randomToken(24)
	if err != nil {
		return "", err
	}
	nowT := time.Now()
	dur := 12 * time.Hour
	if remember {
		dur = 7 * 24 * time.Hour
	}
	sess := store.Session{
		TokenHash: hashToken(raw), UserID: user.ID, CSRFToken: csrf,
		IP: clientIP(r), UserAgent: truncate(r.UserAgent(), 200), CreatedAt: nowT.Unix(), ExpiresAt: nowT.Add(dur).Unix(),
	}
	if err := s.store.CreateSession(sess); err != nil {
		return "", err
	}
	_ = s.store.DeleteExpiredSessions()
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: raw, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.isHTTPS(r), MaxAge: int(dur.Seconds()),
	})
	return csrf, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

type setupRequest struct {
	Name     string `json:"name"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req setupRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Username = strings.TrimSpace(req.Username)
	req.Email = strings.TrimSpace(req.Email)
	if req.Name == "" || len(req.Name) > 80 {
		s.fail(w, http.StatusBadRequest, "Enter your name (up to 80 characters).")
		return
	}
	if !usernameRe.MatchString(req.Username) {
		s.fail(w, http.StatusBadRequest, "Username must be 3-32 characters using letters, digits, dot, dash or underscore.")
		return
	}
	if !integrations.IsValidEmail(req.Email) {
		s.fail(w, http.StatusBadRequest, "Enter a valid email address.")
		return
	}
	if err := validateAdminPassword(req.Password); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), 11)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not secure the password.")
		return
	}

	s.setupMu.Lock()
	count, err := s.store.CountUsers()
	if err != nil {
		s.setupMu.Unlock()
		s.fail(w, http.StatusInternalServerError, "Could not read account state.")
		return
	}
	if count > 0 {
		s.setupMu.Unlock()
		s.fail(w, http.StatusConflict, "VPSDeck is already set up. Sign in instead.")
		return
	}
	user, err := s.store.CreateUser(req.Username, req.Email, req.Name, string(hash))
	s.setupMu.Unlock()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not create the administrator account.")
		return
	}
	csrf, err := s.startSession(w, r, user, true)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Account created, but a session could not be started.")
		return
	}
	_ = s.store.SetSetting("panel_name", "VPSDeck")
	_ = s.store.AddActivity(store.Activity{UserID: user.ID, Username: user.Username, Action: "auth.setup", Target: user.Username, Status: "success", Detail: "Administrator account created", IP: clientIP(r)})
	writeJSON(w, http.StatusCreated, authResponse{Authenticated: true, User: &user, CSRF: csrf})
}

func validateAdminPassword(pw string) error {
	if len(pw) < 12 {
		return errors.New("Use a password with at least 12 characters.")
	}
	if len(pw) > 128 {
		return errors.New("Password must be 128 characters or fewer.")
	}
	return nil
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "Too many sign-in attempts. Wait a few minutes and try again.")
		return
	}
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	user, err := s.store.UserByUsername(req.Username)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
		_ = s.store.AddActivity(store.Activity{Username: truncate(req.Username, 64), Action: "auth.login", Target: truncate(req.Username, 64), Status: "failed", Detail: "Invalid credentials", IP: ip})
		writeError(w, http.StatusUnauthorized, "Incorrect username or password.")
		return
	}
	if user.TOTPEnabled {
		token, err := s.issueTwoFactorChallenge(user.ID, req.Remember)
		if err != nil {
			s.fail(w, http.StatusInternalServerError, "Could not start two-factor verification.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"two_factor_required": true, "challenge": token})
		return
	}
	csrf, err := s.startSession(w, r, user, req.Remember)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not start a session.")
		return
	}
	s.limiter.reset(ip)
	_ = s.store.TouchLogin(user.ID)
	user.LastLoginAt = time.Now().Unix()
	_ = s.store.AddActivity(store.Activity{UserID: user.ID, Username: user.Username, Action: "auth.login", Target: user.Username, Status: "success", Detail: "Signed in", IP: ip})
	writeJSON(w, http.StatusOK, authResponse{Authenticated: true, User: &user, CSRF: csrf})
	s.notifyAdminLogin(r, user, "password")
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if sess, err := s.store.SessionByHash(hashToken(c.Value)); err == nil {
			sessCopy := sess
			r = r.WithContext(withSession(r.Context(), &sessCopy))
			s.audit(r, "auth.logout", sess.User.Username, "success", "Signed out")
			_ = s.store.DeleteSession(sess.TokenHash)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1, Secure: s.isHTTPS(r)})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	writeJSON(w, http.StatusOK, authResponse{Authenticated: true, User: &sess.User, CSRF: sess.CSRFToken})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	var req changePasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(sess.User.PasswordHash), []byte(req.CurrentPassword)) != nil {
		s.audit(r, "auth.password", sess.User.Username, "failed", "Current password was incorrect")
		s.fail(w, http.StatusBadRequest, "Current password is incorrect.")
		return
	}
	if err := validateAdminPassword(req.NewPassword); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), 11)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not secure the new password.")
		return
	}
	if err := s.store.UpdateUserPassword(sess.User.ID, string(hash)); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not update the password.")
		return
	}
	_ = s.store.DeleteUserSessions(sess.User.ID, sess.TokenHash)
	s.audit(r, "auth.password", sess.User.Username, "success", "Password changed; other sessions signed out")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Password updated. Other sessions were signed out."})
}

type profileRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	var req profileRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.TrimSpace(req.Email)
	if req.Name == "" || len(req.Name) > 80 {
		s.fail(w, http.StatusBadRequest, "Enter a name up to 80 characters.")
		return
	}
	if !integrations.IsValidEmail(req.Email) {
		s.fail(w, http.StatusBadRequest, "Enter a valid email address.")
		return
	}
	if err := s.store.UpdateUserProfile(sess.User.ID, req.Name, req.Email); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not update the profile.")
		return
	}
	_ = s.store.AddActivity(store.Activity{UserID: sess.User.ID, Username: sess.User.Username, Action: "auth.profile", Target: sess.User.Username, Status: "success", Detail: "Profile updated", IP: clientIP(r)})
	user, _ := s.store.UserByID(sess.User.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": user, "message": "Profile saved."})
}
