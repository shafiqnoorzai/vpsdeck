package panel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var smfTagsRe = regexp.MustCompile(`<[^>]+>`)

func smfErrorText(body string) string {
	start := strings.Index(body, `class="errorbox"`)
	if start < 0 {
		start = 0
	}
	snippet := body[start:]
	if len(snippet) > 1500 {
		snippet = snippet[:1500]
	}
	text := smfTagsRe.ReplaceAllString(snippet, " ")
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 500 {
		text = text[:500]
	}
	if text == "" {
		return "unknown installer error"
	}
	return text
}

func readSMFResponse(resp *http.Response) (string, error) {
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// installSMF completes the SMF web installer programmatically. VPSDeck copies
// the bundled installer, Settings template and schema from other/ into the
// site root, then drives install.php steps 2-5 over the live HTTPS site.
func (s *Server) installSMF(ctx context.Context, root, domain, title, adminUser, adminEmail, adminPass, dbName, dbUser, dbPass, phpVersion, tmpDir string, uid, gid int) error {
	if len(adminUser) > 25 {
		return appError(http.StatusUnprocessableEntity, "SMF admin usernames must be 25 characters or fewer.")
	}
	for _, name := range []string{"install.php", "Settings.php", "Settings_bak.php", "install_2-1_mysql.sql", "install_2-1_postgresql.sql"} {
		data, err := os.ReadFile(filepath.Join(root, "other", name))
		if err != nil {
			return fmt.Errorf("SMF package is missing other/%s: %w", name, err)
		}
		if err := writeFileOwned(filepath.Join(root, name), data, 0o644, uid, gid); err != nil {
			return err
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, "other", "db_last_error.php")); err == nil {
		if err := writeFileOwned(filepath.Join(root, "cache", "db_last_error.php"), data, 0o644, uid, gid); err != nil {
			return err
		}
	}
	// Make sure the installer files are owned by www-data after copying.
	if err := chownTree(root, uid, gid); err != nil {
		return err
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 90 * time.Second, Jar: jar}
	base := "https://" + domain + "/install.php"

	// Wait for Caddy/ACME to bring the new site up and serve the installer.
	var body string
	deadline := time.Now().Add(80 * time.Second)
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base, nil)
		if err == nil {
			resp, err := client.Do(req)
			if err == nil {
				body, _ = readSMFResponse(resp)
				if resp.StatusCode == http.StatusOK {
					break
				}
			}
		}
		if time.Now().After(deadline) {
			return appError(http.StatusBadGateway, "SMF site did not become reachable at https://%s/install.php. Make sure DNS points to this server and HTTPS can be issued.", domain)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	if !strings.Contains(body, "SMF") || strings.Contains(body, `class="errorbox"`) {
		return appError(http.StatusUnprocessableEntity, "SMF installer did not start correctly: %s", smfErrorText(body))
	}

	post := func(step int, values url.Values) (string, error) {
		target := fmt.Sprintf("%s?step=%d", base, step)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(values.Encode()))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", target)
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		text, rerr := readSMFResponse(resp)
		if rerr != nil {
			return "", rerr
		}
		if resp.StatusCode != http.StatusOK {
			return text, fmt.Errorf("installer returned HTTP %d", resp.StatusCode)
		}
		if strings.Contains(text, `class="errorbox"`) {
			return text, fmt.Errorf("%s", smfErrorText(text))
		}
		return text, nil
	}

	// Step 2: database settings (writes Settings.php, creates tables later).
	dbForm := url.Values{
		"db_type": {"mysql"}, "db_server": {"localhost"}, "db_port": {"3306"},
		"db_user": {dbUser}, "db_passwd": {dbPass}, "db_name": {dbName}, "db_prefix": {"smf_"},
	}
	body, err = post(2, dbForm)
	if err != nil {
		return appError(http.StatusUnprocessableEntity, "SMF database setup failed: %v", err)
	}
	if !strings.Contains(body, `name="boardurl"`) {
		return appError(http.StatusUnprocessableEntity, "SMF installer did not advance to forum settings: %s", smfErrorText(body))
	}

	// Step 3: forum settings and HTTPS board URL.
	// Deliberately omit db_type here: when db_type is posted, SMF 2.1.8 skips
	// load_database() and later crashes on a null $db_connection; without it the
	// installer reloads Settings.php and connects normally.
	forumForm := url.Values{
		"boardurl": {"https://" + domain}, "mbname": {title},
		"reg_mode": {"0"}, "compress": {"1"}, "dbsession": {"1"}, "stats": {"1"}, "force_ssl": {"1"},
	}
	body, err = post(3, forumForm)
	if err != nil {
		return appError(http.StatusUnprocessableEntity, "SMF forum settings failed: %v", err)
	}
	// Step 4: populate the database.
	if strings.Contains(body, `name="pop_done"`) {
		body, err = post(4, url.Values{"pop_done": {"1"}})
		if err != nil {
			return appError(http.StatusUnprocessableEntity, "SMF database population failed: %v", err)
		}
	}
	if !strings.Contains(body, `name="password1"`) {
		return appError(http.StatusUnprocessableEntity, "SMF installer did not reach the admin account step: %s", smfErrorText(body))
	}

	// Step 5: admin account. contbutt is the Continue submit button name.
	adminForm := url.Values{
		"contbutt": {"Continue"}, "username": {adminUser}, "password1": {adminPass}, "password2": {adminPass},
		"email": {adminEmail}, "server_email": {adminEmail}, "password3": {dbPass},
	}
	if _, err := post(5, adminForm); err != nil {
		return appError(http.StatusUnprocessableEntity, "SMF admin account setup failed: %v", err)
	}

	// Remove the installer and schema files so the forum is live and locked.
	for _, name := range []string{"install.php", "install_2-1_mysql.sql", "install_2-1_postgresql.sql"} {
		_ = os.Remove(filepath.Join(root, name))
	}

	// Verify the forum front page responds.
	var lastErr error
	front := "https://" + domain + "/"
	for i := 0; i < 15; i++ {
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, front, nil)
		if rerr == nil {
			resp, derr := client.Do(req)
			if derr == nil {
				page, _ := readSMFResponse(resp)
				if resp.StatusCode == http.StatusOK && (strings.Contains(page, "SMF") || strings.Contains(page, title)) {
					return nil
				}
				lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			} else {
				lastErr = derr
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return appError(http.StatusBadGateway, "SMF installation completed but the forum front page did not respond: %v", lastErr)
}
