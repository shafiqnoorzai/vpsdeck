package panel

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

const (
	totpPeriod   = 30
	totpDigits   = 6
	twoFAIssuer  = "VPSDeck"
	twoFATTL     = 5 * time.Minute
	twoFAMaxTry  = 5
	recoveryCode = 8
)

type twoFactorChallenge struct {
	UserID    int64
	Remember  bool
	ExpiresAt time.Time
	Attempts  int
}

func GenerateTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

func totpCode(secret string, step int64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("invalid TOTP secret")
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset]&0x7f) << 24) | (uint32(sum[offset+1]) << 16) | (uint32(sum[offset+2]) << 8) | uint32(sum[offset+3])
	return fmt.Sprintf("%06d", value%1_000_000), nil
}

// VerifyTOTP checks a 6-digit TOTP code allowing one period of clock skew.
func VerifyTOTP(secret, code string, now time.Time) bool {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return false
	}
	step := now.Unix() / totpPeriod
	for _, delta := range []int64{0, -1, 1} {
		expected, err := totpCode(secret, step+delta)
		if err == nil && subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

func TwoFactorURI(account, secret string) string {
	label := url.PathEscape(twoFAIssuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", twoFAIssuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprintf("%d", totpDigits))
	q.Set("period", fmt.Sprintf("%d", totpPeriod))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

func recoveryHash(code string) string {
	norm := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

func GenerateRecoveryCodes() ([]string, string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	raw := make([]byte, recoveryCode*10)
	if _, err := rand.Read(raw); err != nil {
		return nil, "", err
	}
	codes := make([]string, recoveryCode)
	hashes := make([]string, recoveryCode)
	idx := 0
	for i := 0; i < recoveryCode; i++ {
		var b strings.Builder
		for j := 0; j < 10; j++ {
			if j == 5 {
				b.WriteByte('-')
			}
			b.WriteByte(alphabet[int(raw[idx])%len(alphabet)])
			idx++
		}
		code := b.String()
		codes[i] = code
		hashes[i] = recoveryHash(code)
	}
	return codes, strings.Join(hashes, "\n"), nil
}

func consumeRecoveryCode(stored, input string) (string, bool) {
	inHash := recoveryHash(input)
	if len(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(input))) < 8 {
		return stored, false
	}
	lines := strings.Split(strings.TrimSpace(stored), "\n")
	remaining := make([]string, 0, len(lines))
	matched := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !matched && subtle.ConstantTimeCompare([]byte(line), []byte(inHash)) == 1 {
			matched = true
			continue
		}
		remaining = append(remaining, line)
	}
	if !matched {
		return stored, false
	}
	return strings.Join(remaining, "\n"), true
}

func countRecoveryCodes(stored string) int {
	n := 0
	for _, line := range strings.Split(stored, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

func (s *Server) issueTwoFactorChallenge(userID int64, remember bool) (string, error) {
	token, err := randomToken(32)
	if err != nil {
		return "", err
	}
	key := hashToken(token)
	now := time.Now()
	s.twofaMu.Lock()
	if s.twofaChallenges == nil {
		s.twofaChallenges = map[string]twoFactorChallenge{}
	}
	for k, ch := range s.twofaChallenges {
		if now.After(ch.ExpiresAt) {
			delete(s.twofaChallenges, k)
		}
	}
	s.twofaChallenges[key] = twoFactorChallenge{UserID: userID, Remember: remember, ExpiresAt: now.Add(twoFATTL)}
	s.twofaMu.Unlock()
	return token, nil
}

type twoFactorVerifyRequest struct {
	Challenge string `json:"challenge"`
	Code      string `json:"code"`
	Remember  bool   `json:"remember"`
}

// handleTwoFactorVerify is the public second step of login.
func (s *Server) handleTwoFactorVerify(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "Too many sign-in attempts. Wait a few minutes and try again.")
		return
	}
	var req twoFactorVerifyRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	key := hashToken(strings.TrimSpace(req.Challenge))
	now := time.Now()
	s.twofaMu.Lock()
	if s.twofaChallenges == nil {
		s.twofaChallenges = map[string]twoFactorChallenge{}
	}
	ch, ok := s.twofaChallenges[key]
	if !ok || now.After(ch.ExpiresAt) || ch.Attempts >= twoFAMaxTry {
		delete(s.twofaChallenges, key)
		s.twofaMu.Unlock()
		writeError(w, http.StatusUnauthorized, "Verification expired. Sign in again.")
		return
	}
	s.twofaMu.Unlock()

	user, err := s.store.UserByID(ch.UserID)
	if err != nil || !user.TOTPEnabled || user.TOTPSecret == "" {
		s.twofaMu.Lock()
		delete(s.twofaChallenges, key)
		s.twofaMu.Unlock()
		writeError(w, http.StatusUnauthorized, "Verification is not available for this account.")
		return
	}
	code := strings.TrimSpace(req.Code)
	valid := VerifyTOTP(user.TOTPSecret, code, now)
	usedRecovery := false
	remaining := user.RecoveryCodes
	if !valid && code != "" {
		if rem, ok := consumeRecoveryCode(user.RecoveryCodes, code); ok {
			remaining = rem
			valid = true
			usedRecovery = true
		}
	}
	if !valid {
		s.twofaMu.Lock()
		if cur, exists := s.twofaChallenges[key]; exists {
			cur.Attempts++
			if cur.Attempts >= twoFAMaxTry {
				delete(s.twofaChallenges, key)
			} else {
				s.twofaChallenges[key] = cur
			}
		}
		s.twofaMu.Unlock()
		_ = s.store.AddActivity(store.Activity{Username: user.Username, Action: "auth.2fa", Target: user.Username, Status: "failed", Detail: "Invalid authentication code", IP: ip})
		writeError(w, http.StatusUnauthorized, "Invalid authentication code.")
		return
	}
	s.twofaMu.Lock()
	delete(s.twofaChallenges, key)
	s.twofaMu.Unlock()
	if usedRecovery {
		_ = s.store.UpdateUserRecoveryCodes(user.ID, remaining)
	}
	csrf, err := s.startSession(w, r, user, ch.Remember || req.Remember)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not start a session.")
		return
	}
	s.limiter.reset(ip)
	_ = s.store.TouchLogin(user.ID)
	user.LastLoginAt = time.Now().Unix()
	detail := "Signed in with two-factor authentication"
	if usedRecovery {
		detail = "Signed in with a recovery code"
	}
	_ = s.store.AddActivity(store.Activity{Username: user.Username, Action: "auth.login", Target: user.Username, Status: "success", Detail: detail, IP: ip})
	writeJSON(w, http.StatusOK, authResponse{Authenticated: true, User: &user, CSRF: csrf})
	s.notifyAdminLogin(r, user, "two-factor authentication")
}

func (s *Server) handleGetTwoFactor(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	user, err := s.store.UserByID(sess.User.ID)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load two-factor settings.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": user.TOTPEnabled, "pending": !user.TOTPEnabled && user.TOTPSecret != "",
		"recovery_codes_remaining": countRecoveryCodes(user.RecoveryCodes),
	})
}

func (s *Server) handleSetupTwoFactor(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	user, err := s.store.UserByID(sess.User.ID)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load your account.")
		return
	}
	if user.TOTPEnabled {
		s.fail(w, http.StatusBadRequest, "Two-factor authentication is already enabled. Disable it first to set up a new authenticator.")
		return
	}
	secret, err := GenerateTOTPSecret()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not generate a two-factor secret.")
		return
	}
	if err := s.store.SetUserTOTPSecret(user.ID, secret); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not save the two-factor secret.")
		return
	}
	uri := TwoFactorURI(user.Username, secret)
	png, err := qrcode.Encode(uri, qrcode.Medium, 256)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not generate the QR code.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"secret": secret, "account": user.Username, "issuer": twoFAIssuer, "otpauth_uri": uri,
		"qr_data_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	})
}

type twoFactorEnableRequest struct {
	Code string `json:"code"`
}

func (s *Server) handleEnableTwoFactor(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	var req twoFactorEnableRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	user, err := s.store.UserByID(sess.User.ID)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load your account.")
		return
	}
	if user.TOTPEnabled {
		s.fail(w, http.StatusBadRequest, "Two-factor authentication is already enabled.")
		return
	}
	if user.TOTPSecret == "" {
		s.fail(w, http.StatusBadRequest, "Start two-factor setup first.")
		return
	}
	if !VerifyTOTP(user.TOTPSecret, req.Code, time.Now()) {
		_ = s.store.AddActivity(store.Activity{UserID: sess.User.ID, Username: sess.User.Username, Action: "auth.2fa", Target: sess.User.Username, Status: "failed", Detail: "Invalid setup code", IP: clientIP(r)})
		s.fail(w, http.StatusBadRequest, "That code didn't match. Check your authenticator app's time and try again.")
		return
	}
	codes, hashes, err := GenerateRecoveryCodes()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not generate recovery codes.")
		return
	}
	if err := s.store.EnableUserTOTP(user.ID, user.TOTPSecret, hashes); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not enable two-factor authentication.")
		return
	}
	s.audit(r, "auth.2fa", user.Username, "success", "Two-factor authentication enabled")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "recovery_codes": codes, "message": "Two-factor authentication is now enabled."})
}

type twoFactorDisableRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (s *Server) handleDisableTwoFactor(w http.ResponseWriter, r *http.Request) {
	sess := sessionFrom(r)
	var req twoFactorDisableRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	user, err := s.store.UserByID(sess.User.ID)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load your account.")
		return
	}
	if !user.TOTPEnabled {
		s.fail(w, http.StatusBadRequest, "Two-factor authentication is not enabled.")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
		s.audit(r, "auth.2fa", user.Username, "failed", "Disable attempt with incorrect password")
		s.fail(w, http.StatusBadRequest, "Current password is incorrect.")
		return
	}
	valid := VerifyTOTP(user.TOTPSecret, req.Code, time.Now())
	if !valid {
		_, ok := consumeRecoveryCode(user.RecoveryCodes, req.Code)
		valid = ok
	}
	if !valid {
		s.audit(r, "auth.2fa", user.Username, "failed", "Disable attempt with invalid authentication code")
		s.fail(w, http.StatusBadRequest, "Enter a valid 6-digit authentication code or recovery code.")
		return
	}
	if err := s.store.DisableUserTOTP(user.ID); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not disable two-factor authentication.")
		return
	}
	s.audit(r, "auth.2fa", user.Username, "success", "Two-factor authentication disabled")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Two-factor authentication disabled."})
}
