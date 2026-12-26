package panel

import (
	"strings"
	"testing"
)

func TestSMFErrorText(t *testing.T) {
	body := `<html><body><div class="errorbox"><h3>An error has occurred</h3><p>The database password is wrong.</p></div></body></html>`
	got := smfErrorText(body)
	if !strings.Contains(got, "An error has occurred") || !strings.Contains(got, "database password is wrong") {
		t.Errorf("smfErrorText = %q", got)
	}
	if strings.Contains(got, "<") {
		t.Errorf("smfErrorText left HTML tags: %q", got)
	}
	if got := smfErrorText("plain error"); got != "plain error" && !strings.Contains(got, "plain error") {
		t.Errorf("fallback smfErrorText = %q", got)
	}
}
