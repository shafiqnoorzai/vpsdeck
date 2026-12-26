package integrations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// LatestReleaseAPI is the GitHub endpoint used to look up the latest VPSDeck
// release. Tests can point CheckForUpdate at a local server instead.
const LatestReleaseAPI = "https://api.github.com/repos/shafiqnoorzai/vpsdeck/releases/latest"

const (
	maxReleaseJSON    = 2 << 20
	maxReleaseArchive = 200 << 20
	maxChecksumsFile  = 1 << 20
)

// UpdateInfo describes the result of checking GitHub for a newer VPSDeck release.
type UpdateInfo struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
	ReleaseName     string `json:"release_name,omitempty"`
	ReleaseURL      string `json:"release_url,omitempty"`
	PublishedAt     string `json:"published_at,omitempty"`
	Notes           string `json:"notes,omitempty"`
	AssetName       string `json:"asset_name,omitempty"`
	AssetURL        string `json:"asset_url,omitempty"`
	ChecksumsURL    string `json:"checksums_url,omitempty"`
}

type githubRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	HTMLURL     string `json:"html_url"`
	Body        string `json:"body"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

var releaseVersionRe = regexp.MustCompile(`^v?([0-9]+\.[0-9]+\.[0-9]+)([-+][0-9A-Za-z.-]+)?$`)

func parseReleaseVersion(v string) (maj, min, patch int, pre bool, ok bool) {
	m := releaseVersionRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return 0, 0, 0, false, false
	}
	parts := strings.Split(m[1], ".")
	maj, _ = strconv.Atoi(parts[0])
	min, _ = strconv.Atoi(parts[1])
	patch, _ = strconv.Atoi(parts[2])
	return maj, min, patch, m[2] != "", true
}

// CompareVersions compares dotted versions (optionally prefixed with v and
// suffixed with a pre-release tag). It returns -1, 0 or 1.
func CompareVersions(a, b string) int {
	amaj, amin, apatch, apre, aok := parseReleaseVersion(a)
	bmaj, bmin, bp, bpre, bok := parseReleaseVersion(b)
	if !aok || !bok {
		if strings.TrimPrefix(strings.TrimSpace(a), "v") == strings.TrimPrefix(strings.TrimSpace(b), "v") {
			return 0
		}
		return strings.Compare(strings.TrimPrefix(strings.TrimSpace(a), "v"), strings.TrimPrefix(strings.TrimSpace(b), "v"))
	}
	av := [3]int{amaj, amin, apatch}
	bv := [3]int{bmaj, bmin, bp}
	for i := 0; i < 3; i++ {
		if av[i] < bv[i] {
			return -1
		}
		if av[i] > bv[i] {
			return 1
		}
	}
	if apre != bpre {
		if apre {
			return -1
		}
		return 1
	}
	return 0
}

// CheckForUpdate asks GitHub (or a compatible API URL) for the latest release
// and compares it with currentVersion.
func CheckForUpdate(ctx context.Context, client *http.Client, apiURL, currentVersion, goarch string) (UpdateInfo, error) {
	info := UpdateInfo{Current: currentVersion}
	if client == nil {
		client = http.DefaultClient
	}
	if apiURL == "" {
		apiURL = LatestReleaseAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "VPSDeck-updater")
	resp, err := client.Do(req)
	if err != nil {
		return info, fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return info, fmt.Errorf("GitHub update check returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseJSON+1))
	if err != nil {
		return info, fmt.Errorf("read release information: %w", err)
	}
	if len(raw) > maxReleaseJSON {
		return info, errors.New("release information was unexpectedly large")
	}
	var rel githubRelease
	if err := json.Unmarshal(raw, &rel); err != nil {
		return info, fmt.Errorf("invalid release information: %w", err)
	}
	if _, _, _, _, ok := parseReleaseVersion(rel.TagName); !ok {
		return info, fmt.Errorf("unexpected release tag %q", rel.TagName)
	}
	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	info.Latest = latest
	info.ReleaseName = rel.Name
	info.ReleaseURL = rel.HTMLURL
	info.PublishedAt = rel.PublishedAt
	info.Notes = rel.Body
	if len(info.Notes) > 4000 {
		info.Notes = info.Notes[:4000] + "…"
	}
	info.UpdateAvailable = CompareVersions(latest, currentVersion) > 0
	if info.UpdateAvailable {
		if goarch == "" {
			goarch = "amd64"
		}
		assetName := "vpsdeck-linux-" + goarch + ".tar.gz"
		for _, a := range rel.Assets {
			switch a.Name {
			case assetName:
				info.AssetName = a.Name
				info.AssetURL = a.BrowserDownloadURL
			case "checksums.txt":
				info.ChecksumsURL = a.BrowserDownloadURL
			}
		}
		if info.AssetURL == "" {
			return info, fmt.Errorf("latest release v%s has no %s asset for this architecture", latest, assetName)
		}
		if info.ChecksumsURL == "" {
			return info, fmt.Errorf("latest release v%s has no checksums.txt asset", latest)
		}
	}
	return info, nil
}

func downloadWithSHA256(ctx context.Context, client *http.Client, url, dest, ua string, maxBytes int64) (string, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("download failed: HTTP %d from %s", resp.StatusCode, url)
	}
	if resp.ContentLength > maxBytes {
		return "", 0, fmt.Errorf("%w: download is larger than %d MB", ErrTooLarge, maxBytes>>20)
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	n, cerr := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, maxBytes+1))
	closeErr := out.Close()
	if cerr != nil {
		return "", 0, fmt.Errorf("download failed: %w", cerr)
	}
	if closeErr != nil {
		return "", 0, closeErr
	}
	if n > maxBytes {
		_ = os.Remove(dest)
		return "", 0, fmt.Errorf("%w: download is larger than %d MB", ErrTooLarge, maxBytes>>20)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func parseChecksums(data []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && len(fields[0]) == 64 {
			name := strings.TrimPrefix(fields[1], "*")
			out[name] = strings.ToLower(fields[0])
		}
	}
	return out
}

func replaceExecutable(targetPath string, data []byte) error {
	if targetPath == "" {
		return errors.New("current executable path is unknown")
	}
	if st, err := os.Stat(targetPath); err == nil && st.IsDir() {
		return fmt.Errorf("%s is a directory", targetPath)
	}
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".vpsdeck-update-*")
	if err != nil {
		return fmt.Errorf("cannot write next to %s: %w", targetPath, err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("replace %s: %w", targetPath, err)
	}
	return nil
}

// ApplyUpdate downloads the asset from info, verifies it against the release
// checksums.txt and atomically replaces targetPath with the new vpsdeck binary.
func ApplyUpdate(ctx context.Context, client *http.Client, info UpdateInfo, targetPath string) error {
	if info.AssetURL == "" || info.ChecksumsURL == "" || info.AssetName == "" {
		return errors.New("update information is missing download URLs")
	}
	if !strings.HasSuffix(info.AssetName, ".tar.gz") || strings.Contains(info.AssetName, "/") {
		return fmt.Errorf("unexpected update asset name %q", info.AssetName)
	}
	if client == nil {
		client = http.DefaultClient
	}
	tmpDir, err := os.MkdirTemp("", "vpsdeck-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	if err := os.Chmod(tmpDir, 0o700); err != nil {
		return err
	}
	checksumsPath := filepath.Join(tmpDir, "checksums.txt")
	if _, _, err := downloadWithSHA256(ctx, client, info.ChecksumsURL, checksumsPath, "VPSDeck-updater", maxChecksumsFile); err != nil {
		return fmt.Errorf("download checksums: %w", err)
	}
	checksumData, err := os.ReadFile(checksumsPath)
	if err != nil {
		return err
	}
	checksums := parseChecksums(checksumData)
	expected := checksums[info.AssetName]
	if len(expected) != 64 {
		return fmt.Errorf("checksums.txt has no entry for %s", info.AssetName)
	}
	archivePath := filepath.Join(tmpDir, info.AssetName)
	actual, size, err := downloadWithSHA256(ctx, client, info.AssetURL, archivePath, "VPSDeck-updater", maxReleaseArchive)
	if err != nil {
		return fmt.Errorf("download %s: %w", info.AssetName, err)
	}
	if actual != expected {
		return fmt.Errorf("checksum mismatch for %s (expected %s, got %s)", info.AssetName, expected, actual)
	}
	extractDir := filepath.Join(tmpDir, "extract")
	if err := ExtractArchive(archivePath, "tar.gz", extractDir, 0); err != nil {
		return fmt.Errorf("unpack %s: %w", info.AssetName, err)
	}
	newBin, err := os.ReadFile(filepath.Join(extractDir, "vpsdeck"))
	if err != nil {
		return fmt.Errorf("release archive has no vpsdeck binary: %w", err)
	}
	if len(newBin) < 1024 {
		return errors.New("release archive contains an unexpectedly small vpsdeck binary")
	}
	if len(newBin) < 4 || string(newBin[:4]) != "\x7fELF" {
		return errors.New("release archive binary is not a Linux ELF executable")
	}
	if err := replaceExecutable(targetPath, newBin); err != nil {
		return err
	}
	_ = size
	return nil
}
