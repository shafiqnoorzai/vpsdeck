package panel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
)

var uploadIDRe = regexp.MustCompile(`^[a-f0-9]{32}$`)

type uploadSession struct {
	ID        string `json:"id"`
	RootID    string `json:"root"`
	Dir       string `json:"dir"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Overwrite bool   `json:"overwrite"`
	Mkdirs    bool   `json:"mkdirs"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Server) uploadsDir() (string, error) {
	dir := filepath.Join(s.cfg.DataDir, "uploads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func newUploadID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Server) uploadSessionPaths(id string) (dir, meta, part string, err error) {
	if !uploadIDRe.MatchString(id) {
		return "", "", "", fmt.Errorf("%w: invalid upload id", integrations.ErrInvalidPath)
	}
	dir, err = s.uploadsDir()
	if err != nil {
		return "", "", "", err
	}
	return dir, filepath.Join(dir, id+".json"), filepath.Join(dir, id+".part"), nil
}

func cleanupOldUploads(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func (s *Server) loadUploadSession(metaPath string) (uploadSession, error) {
	var session uploadSession
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return session, err
	}
	if err := json.Unmarshal(raw, &session); err != nil {
		return session, fmt.Errorf("corrupt upload session")
	}
	return session, nil
}

func (s *Server) handleFileUploadInit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root      string `json:"root"`
		Path      string `json:"path"`
		Name      string `json:"name"`
		Size      int64  `json:"size"`
		Overwrite bool   `json:"overwrite"`
		Mkdirs    bool   `json:"mkdirs"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	root, err := s.fileRootByID(req.Root)
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found. Reload the page and try again.")
		return
	}
	if err := integrations.ValidateFileName(req.Name); err != nil {
		s.failFile(w, err)
		return
	}
	relDir, err := integrations.CleanRelPath(req.Path)
	if err != nil {
		s.failFile(w, err)
		return
	}
	if req.Size <= 0 {
		s.fail(w, http.StatusBadRequest, "File size must be greater than zero.")
		return
	}
	if req.Size > integrations.MaxChunkedUploadSize {
		s.fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("File is too large: the chunked upload limit is %d MB.", integrations.MaxChunkedUploadSize>>20))
		return
	}
	exists, err := s.files.UploadTargetExists(root.Path, relDir, req.Name)
	if err != nil {
		if os.IsNotExist(err) {
			if !req.Mkdirs {
				s.fail(w, http.StatusNotFound, "Upload folder does not exist.")
				return
			}
		} else {
			s.failFile(w, err)
			return
		}
	}
	if req.Mkdirs {
		if err := s.files.EnsureDir(root.Path, relDir); err != nil {
			s.failFile(w, err)
			return
		}
	} else if relDir == "" {
		if err := s.files.EnsureDir(root.Path, ""); err != nil {
			s.failFile(w, err)
			return
		}
	}
	if exists && !req.Overwrite {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "A file with that name already exists.", "conflicts": []string{req.Name}})
		return
	}
	id, err := newUploadID()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not create an upload session.")
		return
	}
	dir, metaPath, partPath, err := s.uploadSessionPaths(id)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not create an upload session.")
		return
	}
	cleanupOldUploads(dir)
	session := uploadSession{ID: id, RootID: req.Root, Dir: relDir, Name: req.Name, Size: req.Size, Overwrite: req.Overwrite, Mkdirs: req.Mkdirs, CreatedAt: time.Now().Unix()}
	metaRaw, _ := json.Marshal(session)
	if err := os.WriteFile(metaPath, metaRaw, 0o600); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not save the upload session.")
		return
	}
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = os.Remove(metaPath)
		s.fail(w, http.StatusInternalServerError, "Could not save the upload session.")
		return
	}
	_ = f.Close()
	writeJSON(w, http.StatusCreated, map[string]any{"upload_id": id, "chunk_size": integrations.UploadChunkBytes, "size": req.Size, "received": 0, "name": req.Name})
}

func (s *Server) handleFileUploadChunk(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		s.fail(w, http.StatusBadRequest, "Invalid upload offset.")
		return
	}
	_, metaPath, partPath, err := s.uploadSessionPaths(id)
	if err != nil {
		s.failFile(w, err)
		return
	}
	session, err := s.loadUploadSession(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			s.fail(w, http.StatusNotFound, "Upload session not found or expired.")
		} else {
			s.fail(w, http.StatusBadRequest, "Upload session is invalid.")
		}
		return
	}
	if _, err := s.fileRootByID(session.RootID); err != nil {
		s.fail(w, http.StatusNotFound, "File location not found.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, integrations.UploadChunkBytes+1)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Chunk is too large: maximum %d MB per chunk.", integrations.UploadChunkBytes>>20))
		} else {
			s.fail(w, http.StatusBadRequest, "Could not read upload chunk.")
		}
		return
	}
	if len(data) == 0 {
		s.fail(w, http.StatusBadRequest, "Upload chunk was empty.")
		return
	}
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	fi, err := os.Stat(partPath)
	if err != nil {
		if os.IsNotExist(err) {
			s.fail(w, http.StatusNotFound, "Upload session not found or expired.")
		} else {
			s.failFile(w, err)
		}
		return
	}
	current := fi.Size()
	if offset != current {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "Upload offset mismatch.", "received": current, "size": session.Size})
		return
	}
	if current+int64(len(data)) > session.Size {
		s.fail(w, http.StatusBadRequest, "Chunk exceeds the declared file size.")
		return
	}
	f, err := os.OpenFile(partPath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		s.failFile(w, err)
		return
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		s.fail(w, http.StatusInternalServerError, "Could not write upload chunk.")
		return
	}
	if err := f.Close(); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not save upload chunk.")
		return
	}
	_ = os.Chtimes(metaPath, time.Now(), time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"received": current + int64(len(data)), "size": session.Size})
}

func (s *Server) handleFileUploadComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        string `json:"id"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	_, metaPath, partPath, err := s.uploadSessionPaths(req.ID)
	if err != nil {
		s.failFile(w, err)
		return
	}
	session, err := s.loadUploadSession(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			s.fail(w, http.StatusNotFound, "Upload session not found or expired.")
		} else {
			s.fail(w, http.StatusBadRequest, "Upload session is invalid.")
		}
		return
	}
	root, err := s.fileRootByID(session.RootID)
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found.")
		return
	}
	fi, err := os.Stat(partPath)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Uploaded data not found or expired.")
		return
	}
	if fi.Size() != session.Size {
		s.fail(w, http.StatusBadRequest, fmt.Sprintf("Upload is incomplete: received %d of %d bytes.", fi.Size(), session.Size))
		return
	}
	if session.Mkdirs {
		if err := s.files.EnsureDir(root.Path, session.Dir); err != nil {
			s.failFile(w, err)
			return
		}
	}
	uploaded, conflicts, err := s.files.CommitUpload(root.Path, session.Dir, session.Name, partPath, session.Overwrite || req.Overwrite)
	if err != nil {
		if errors.Is(err, integrations.ErrUploadExists) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "A file with that name already exists.", "conflicts": conflicts})
			return
		}
		s.failFile(w, err)
		return
	}
	rel := session.Name
	if session.Dir != "" {
		rel = session.Dir + "/" + session.Name
	}
	s.audit(r, "file.upload", fileAuditTarget(root, rel), "success", fmt.Sprintf("Uploaded %s (chunked, %d bytes)", session.Name, uploaded.Size))
	_ = os.Remove(metaPath)
	_ = os.Remove(partPath)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "uploaded": []integrations.UploadedFile{uploaded}, "path": session.Dir, "message": "Upload complete."})
}

func (s *Server) handleFileUploadAbort(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	_, metaPath, partPath, err := s.uploadSessionPaths(id)
	if err != nil {
		s.failFile(w, err)
		return
	}
	s.uploadMu.Lock()
	defer s.uploadMu.Unlock()
	_ = os.Remove(metaPath)
	_ = os.Remove(partPath)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Upload cancelled."})
}

// isPublicIP rejects loopback, private, link-local, CGNAT, multicast and other
// non-public addresses (used to prevent SSRF in the upload-from-URL feature).
func isPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 || ip4[0] >= 240 {
			return false
		}
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 { // 100.64.0.0/10 CGNAT
			return false
		}
		if ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 0 { // 192.0.0.0/24
			return false
		}
		if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) { // benchmarking range
			return false
		}
	}
	return true
}

func validateRemoteURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("only http:// and https:// URLs are supported")
	}
	if u.User != nil {
		return nil, fmt.Errorf("URLs with embedded credentials are not allowed")
	}
	host := u.Hostname()
	if host == "" {
		return nil, fmt.Errorf("URL is missing a hostname")
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") {
		return nil, fmt.Errorf("private or loopback addresses are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
		return nil, fmt.Errorf("private or loopback addresses are not allowed")
	}
	return u, nil
}

// urlFetchClient returns a client that refuses to dial private or loopback IPs
// after DNS resolution. Tests may inject s.fileURLClient to use a local server.
func (s *Server) urlFetchClient() *http.Client {
	if s.fileURLClient != nil {
		return s.fileURLClient
	}
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			var ips []net.IP
			if ip := net.ParseIP(host); ip != nil {
				ips = []net.IP{ip}
			} else {
				addrs, lerr := net.DefaultResolver.LookupIPAddr(ctx, host)
				if lerr != nil {
					return nil, lerr
				}
				for _, a := range addrs {
					ips = append(ips, a.IP)
				}
			}
			var lastErr error
			for _, ip := range ips {
				if !isPublicIP(ip) {
					continue
				}
				conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if derr == nil {
					return conn, nil
				}
				lastErr = derr
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("refusing to connect to private or loopback address %s", host)
		},
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 45 * time.Second,
		ExpectContinueTimeout: time.Second,
		MaxIdleConns:          4,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   6 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("redirected to an unsupported URL scheme")
			}
			if req.URL.User != nil {
				return errors.New("redirect URL contains credentials")
			}
			return nil
		},
	}
}

func filenameFromURLAndHeaders(u *url.URL, disposition string) string {
	if disposition != "" {
		if _, params, err := mime.ParseMediaType(disposition); err == nil {
			if fn := strings.TrimSpace(params["filename"]); fn != "" {
				return fn
			}
		}
	}
	base := path.Base(u.Path)
	if decoded, err := url.PathUnescape(base); err == nil {
		base = decoded
	}
	base = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(base, "\\", "/"), "\x00", ""))
	if base == "" || base == "." || base == "/" {
		return ""
	}
	return base
}

func (s *Server) handleFileUploadURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root      string `json:"root"`
		Path      string `json:"path"`
		URL       string `json:"url"`
		Filename  string `json:"filename"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	root, err := s.fileRootByID(req.Root)
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found. Reload the page and try again.")
		return
	}
	relDir, err := integrations.CleanRelPath(req.Path)
	if err != nil {
		s.failFile(w, err)
		return
	}
	u, err := validateRemoteURL(req.URL)
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Filename) != "" {
		if err := integrations.ValidateFileName(strings.TrimSpace(req.Filename)); err != nil {
			s.failFile(w, err)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid URL.")
		return
	}
	httpReq.Header.Set("User-Agent", "VPSDeck/1.0 file uploader")
	httpReq.Header.Set("Accept", "*/*")
	resp, err := s.urlFetchClient().Do(httpReq)
	if err != nil {
		s.fail(w, http.StatusBadGateway, "Could not download the URL: "+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.fail(w, http.StatusBadGateway, fmt.Sprintf("The remote server returned HTTP %d.", resp.StatusCode))
		return
	}
	if resp.ContentLength > integrations.MaxURLUploadSize {
		s.fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Remote file is too large: the URL upload limit is %d MB.", integrations.MaxURLUploadSize>>20))
		return
	}
	name := strings.TrimSpace(req.Filename)
	if name == "" {
		// Prefer the final redirected URL and Content-Disposition when no name was given.
		name = filenameFromURLAndHeaders(resp.Request.URL, resp.Header.Get("Content-Disposition"))
		if name == "" {
			name = filenameFromURLAndHeaders(u, "")
		}
	}
	if name == "" {
		s.fail(w, http.StatusBadRequest, "Could not determine a file name from the URL. Enter a file name and try again.")
		return
	}
	if err := integrations.ValidateFileName(name); err != nil {
		s.fail(w, http.StatusBadRequest, "The URL does not provide a valid file name. Enter a file name and try again.")
		return
	}
	exists, err := s.files.UploadTargetExists(root.Path, relDir, name)
	if err != nil {
		if os.IsNotExist(err) {
			if relDir != "" {
				s.fail(w, http.StatusNotFound, "Upload folder does not exist.")
				return
			}
		} else {
			s.failFile(w, err)
			return
		}
	}
	if exists && !req.Overwrite {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "A file with that name already exists.", "conflicts": []string{name}})
		return
	}
	if relDir == "" && !s.files.RootExists(root.Path) {
		if err := s.files.EnsureDir(root.Path, ""); err != nil {
			s.failFile(w, err)
			return
		}
	}
	dir, err := s.uploadsDir()
	if err != nil {
		s.failFile(w, err)
		return
	}
	cleanupOldUploads(dir)
	id, err := newUploadID()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not create a temporary file.")
		return
	}
	tmpPath := filepath.Join(dir, id+".urlpart")
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not create a temporary file.")
		return
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, integrations.MaxURLUploadSize+1))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		s.fail(w, http.StatusBadGateway, "Could not download the URL: "+copyErr.Error())
		return
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		s.failFile(w, closeErr)
		return
	}
	if n > integrations.MaxURLUploadSize {
		_ = os.Remove(tmpPath)
		s.fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("Remote file is too large: the URL upload limit is %d MB.", integrations.MaxURLUploadSize>>20))
		return
	}
	uploaded, conflicts, err := s.files.CommitUpload(root.Path, relDir, name, tmpPath, req.Overwrite)
	_ = os.Remove(tmpPath)
	if err != nil {
		if errors.Is(err, integrations.ErrUploadExists) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "A file with that name already exists.", "conflicts": conflicts})
			return
		}
		s.failFile(w, err)
		return
	}
	rel := name
	if relDir != "" {
		rel = relDir + "/" + name
	}
	s.audit(r, "file.upload", fileAuditTarget(root, rel), "success", fmt.Sprintf("Uploaded %s from %s (%d bytes)", name, u.Hostname(), uploaded.Size))
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "uploaded": []integrations.UploadedFile{uploaded}, "path": relDir, "name": name, "message": fmt.Sprintf("%s downloaded (%d bytes).", name, uploaded.Size)})
}

func (s *Server) handleFileExtract(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root string `json:"root"`
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	root, err := s.fileRootByID(req.Root)
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found. Reload the page and try again.")
		return
	}
	rel, err := integrations.CleanRelPath(req.Path)
	if err != nil {
		s.failFile(w, err)
		return
	}
	target, err := s.files.ExtractFile(root.Path, rel, "")
	if err != nil {
		s.audit(r, "file.extract", fileAuditTarget(root, rel), "failed", err.Error())
		s.failFile(w, err)
		return
	}
	s.audit(r, "file.extract", fileAuditTarget(root, rel), "success", "Extracted to "+target)
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "target": target, "message": "Extracted to " + target + "."})
}
