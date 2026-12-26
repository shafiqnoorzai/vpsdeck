package panel

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestTOTPRFCVectorsAndRecoveryCodes(t *testing.T) {
	// RFC 6238 SHA-1 secret "12345678901234567890" (base32, no padding).
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	cases := map[int64]string{
		59:         "287082",
		1111111109: "081804",
		1234567890: "005924",
	}
	for ts, want := range cases {
		now := time.Unix(ts, 0)
		if got := totpCodeMust(t, secret, now); got != want {
			t.Errorf("TOTP at %d = %s, want %s", ts, got, want)
		}
		if !VerifyTOTP(secret, want, now) {
			t.Errorf("VerifyTOTP rejected valid code at %d", ts)
		}
	}
	if VerifyTOTP(secret, "000000", time.Unix(59, 0)) {
		t.Error("VerifyTOTP accepted a wrong code")
	}
	if VerifyTOTP(secret, "12345", time.Unix(59, 0)) || VerifyTOTP(secret, "abcdef", time.Unix(59, 0)) {
		t.Error("VerifyTOTP accepted malformed codes")
	}
	// Accepts one 30s window either side, not two.
	code59 := totpCodeMust(t, secret, time.Unix(59, 0))
	if !VerifyTOTP(secret, code59, time.Unix(59+30, 0)) || !VerifyTOTP(secret, code59, time.Unix(59-30, 0)) {
		t.Error("VerifyTOTP should accept one period of skew")
	}
	if VerifyTOTP(secret, code59, time.Unix(59+90, 0)) {
		t.Error("VerifyTOTP accepted a code three periods away")
	}
	if uri := TwoFactorURI("admin", secret); !strings.HasPrefix(uri, "otpauth://totp/VPSDeck:admin?") || !strings.Contains(uri, "secret="+secret) || !strings.Contains(uri, "issuer=VPSDeck") {
		t.Errorf("TwoFactorURI = %q", uri)
	}

	codes, hashes, err := GenerateRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 8 || len(strings.Split(hashes, "\n")) != 8 {
		t.Fatalf("recovery codes count = %d/%d", len(codes), len(strings.Split(hashes, "\n")))
	}
	for _, c := range codes {
		if len(c) != 11 || c[5] != '-' {
			t.Errorf("recovery code format wrong: %q", c)
		}
	}
	remaining, ok := consumeRecoveryCode(hashes, strings.ToLower(strings.ReplaceAll(codes[2], "-", " ")))
	if !ok || len(strings.Split(remaining, "\n")) != 7 {
		t.Errorf("consumeRecoveryCode ok=%v remaining=%d", ok, len(strings.Split(remaining, "\n")))
	}
	if _, ok := consumeRecoveryCode(remaining, codes[2]); ok {
		t.Error("used recovery code was accepted twice")
	}
	if countRecoveryCodes(hashes) != 8 {
		t.Error("countRecoveryCodes wrong")
	}
}

func totpCodeMust(t *testing.T, secret string, now time.Time) string {
	t.Helper()
	code, err := totpCode(secret, now.Unix()/totpPeriod)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestTwoFactorAPIFlow(t *testing.T) {
	_, c, _ := newFileTestServer(t)
	ip := c.base

	// Default state.
	st := c.expect("GET", "/api/auth/2fa", nil, 200)
	if st["enabled"] != false || st["pending"] != false {
		t.Fatalf("unexpected initial 2FA state: %v", st)
	}
	// Start setup -> secret + otpauth URI.
	setup := c.expect("POST", "/api/auth/2fa/setup", map[string]any{}, 200)
	secret, _ := setup["secret"].(string)
	if len(secret) < 20 || !strings.HasPrefix(setup["otpauth_uri"].(string), "otpauth://totp/VPSDeck:filetest?") {
		t.Fatalf("setup response wrong: %v", setup)
	}
	qr, _ := setup["qr_data_url"].(string)
	if !strings.HasPrefix(qr, "data:image/png;base64,") {
		t.Fatalf("setup QR data URL missing: %v", setup["qr_data_url"])
	}
	if png, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(qr, "data:image/png;base64,")); err != nil || len(png) < 100 || string(png[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Errorf("setup QR is not a valid PNG (len=%d err=%v)", len(png), err)
	}
	// Enabling also needs a valid code; setup cannot be confirmed with a bad one.
	c.expect("POST", "/api/auth/2fa/enable", map[string]any{"code": "000000"}, 400)
	now := time.Now()
	enable := c.expect("POST", "/api/auth/2fa/enable", map[string]any{"code": totpCodeMust(t, secret, now)}, 200)
	recovery := arr(enable["recovery_codes"])
	if len(recovery) != 8 {
		t.Fatalf("expected 8 recovery codes, got %v", recovery)
	}
	rec1 := recovery[0].(string)
	st = c.expect("GET", "/api/auth/2fa", nil, 200)
	if st["enabled"] != true || st["recovery_codes_remaining"].(float64) != 8 {
		t.Errorf("enabled state wrong: %v", st)
	}

	// Password login now returns a challenge instead of a session.
	fresh := newTestClient(t, ip)
	login := fresh.expect("POST", "/api/auth/login", map[string]any{"username": "filetest", "password": "VPSDeck-File-Test-2026!", "remember": true}, 200)
	if login["two_factor_required"] != true || login["challenge"] == "" {
		t.Fatalf("login did not require 2FA: %v", login)
	}
	if login["authenticated"] == true || login["csrf"] != nil {
		t.Errorf("2FA challenge must not create a session: %v", login)
	}
	// Wrong code is rejected and does not create a session.
	fresh.expect("POST", "/api/auth/2fa", map[string]any{"challenge": login["challenge"], "code": "000000"}, 401)
	fresh.expect("GET", "/api/auth/me", nil, 401)
	// Valid TOTP completes login.
	verify := fresh.expect("POST", "/api/auth/2fa", map[string]any{"challenge": login["challenge"], "code": totpCodeMust(t, secret, time.Now())}, 200)
	if verify["authenticated"] != true {
		t.Fatalf("2FA verification failed: %v", verify)
	}
	fresh.csrf, _ = verify["csrf"].(string)
	fresh.expect("GET", "/api/auth/me", nil, 200)
	// Challenge token is single-use.
	fresh2 := newTestClient(t, ip)
	fresh2.expect("POST", "/api/auth/2fa", map[string]any{"challenge": login["challenge"], "code": totpCodeMust(t, secret, time.Now())}, 401)

	// Recovery code login: consumes exactly one code.
	login2 := fresh2.expect("POST", "/api/auth/login", map[string]any{"username": "filetest", "password": "VPSDeck-File-Test-2026!"}, 200)
	verify2 := fresh2.expect("POST", "/api/auth/2fa", map[string]any{"challenge": login2["challenge"], "code": rec1}, 200)
	if verify2["authenticated"] != true {
		t.Fatalf("recovery code login failed: %v", verify2)
	}
	fresh2.csrf, _ = verify2["csrf"].(string)
	st = fresh2.expect("GET", "/api/auth/2fa", nil, 200)
	if st["recovery_codes_remaining"].(float64) != 7 {
		t.Errorf("recovery code not consumed: %v", st)
	}
	// Reusing the consumed recovery code fails.
	fresh3 := newTestClient(t, ip)
	login3 := fresh3.expect("POST", "/api/auth/login", map[string]any{"username": "filetest", "password": "VPSDeck-File-Test-2026!"}, 200)
	fresh3.expect("POST", "/api/auth/2fa", map[string]any{"challenge": login3["challenge"], "code": rec1}, 401)

	// Disable requires password + valid code.
	c.expect("POST", "/api/auth/2fa/disable", map[string]any{"password": "wrong", "code": totpCodeMust(t, secret, time.Now())}, 400)
	c.expect("POST", "/api/auth/2fa/disable", map[string]any{"password": "VPSDeck-File-Test-2026!", "code": "000000"}, 400)
	c.expect("POST", "/api/auth/2fa/disable", map[string]any{"password": "VPSDeck-File-Test-2026!", "code": totpCodeMust(t, secret, time.Now())}, 200)
	st = c.expect("GET", "/api/auth/2fa", nil, 200)
	if st["enabled"] != false {
		t.Errorf("2FA still enabled after disable: %v", st)
	}
	// Login works directly again after disabling.
	fresh4 := newTestClient(t, ip)
	login4 := fresh4.expect("POST", "/api/auth/login", map[string]any{"username": "filetest", "password": "VPSDeck-File-Test-2026!"}, 200)
	if login4["authenticated"] != true || login4["csrf"] == nil {
		t.Errorf("login after disabling 2FA failed: %v", login4)
	}
	// Audit entries recorded.
	act := c.expect("GET", "/api/activity?q=auth.2fa", nil, 200)
	if len(arr(act["items"])) < 2 {
		t.Errorf("expected 2FA audit entries, got %v", act["items"])
	}
}
