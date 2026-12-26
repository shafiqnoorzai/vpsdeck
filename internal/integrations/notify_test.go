package integrations

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBuildEmailMessageAndSMTPValidation(t *testing.T) {
	msg := string(BuildEmailMessage("VPSDeck <vps@example.com>", []string{"admin@example.com"}, "Alert: disk high", "Line 1\nLine 2", time.Unix(0, 0).UTC()))
	for _, want := range []string{"From: VPSDeck <vps@example.com>\r\n", "To: admin@example.com\r\n", "Subject: Alert: disk high\r\n", "Date: ", "Line 1\r\nLine 2\r\n"} {
		if !strings.Contains(msg, want) {
			t.Errorf("email message missing %q:\n%s", want, msg)
		}
	}
	if err := SendSMTP(SMTPConfig{}, "x", "y"); err == nil {
		t.Error("empty SMTP config should fail")
	}
	if err := SendSMTP(SMTPConfig{Host: "localhost", Port: 25, From: "a@b.c", To: []string{"d@e.f"}, Security: "bogus"}, "x", "y"); err == nil || !strings.Contains(err.Error(), "security") {
		t.Errorf("invalid SMTP security error = %v", err)
	}
}

func TestSendTelegram(t *testing.T) {
	var gotPath, gotChat, gotText string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotChat = r.Form.Get("chat_id")
		gotText = r.Form.Get("text")
		if r.URL.Path == "/botbad-token/sendMessage" {
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"ok":false,"description":"Bad Request: chat not found"}`)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
	}))
	defer srv.Close()
	if err := SendTelegram(srv.URL, "123:abc", "-100123", "Disk usage high", srv.Client()); err != nil {
		t.Fatalf("SendTelegram: %v", err)
	}
	if gotPath != "/bot123:abc/sendMessage" || gotChat != "-100123" || gotText != "Disk usage high" {
		t.Errorf("Telegram request wrong: path=%q chat=%q text=%q", gotPath, gotChat, gotText)
	}
	if err := SendTelegram(srv.URL, "bad-token", "-100123", "x", srv.Client()); err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Errorf("Telegram API error = %v", err)
	}
	if err := SendTelegram(srv.URL, "", "chat", "x", srv.Client()); err == nil {
		t.Error("empty Telegram token should fail")
	}
	if err := SendTelegram(srv.URL, "tok", "", "x", srv.Client()); err == nil {
		t.Error("empty Telegram chat id should fail")
	}
	// Unreachable API surfaces an error.
	if err := SendTelegram("http://127.0.0.1:1", "tok", "chat", "x", &http.Client{Timeout: time.Second}); err == nil {
		t.Error("unreachable Telegram API should fail")
	}
}
