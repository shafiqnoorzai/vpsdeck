package panel

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
)

type fileRootView struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Path   string `json:"path"`
	Domain string `json:"domain,omitempty"`
	Kind   string `json:"kind"` // webroot or site
	Exists bool   `json:"exists"`
}

// fileRoots builds the list of locations the file manager may touch: the base
// website root plus every static/PHP site's document root. Proxy sites have no
// files to manage. Roots outside VPSDECK_WEB_ROOT are only exposed when
// VPSDECK_ALLOW_EXTERNAL_ROOTS is enabled (the same rule used for sites).
func (s *Server) fileRoots() ([]fileRootView, map[string]string, error) {
	sites, err := s.store.ListSites()
	if err != nil {
		return nil, nil, err
	}
	base := filepath.Clean(s.cfg.WebRoot)
	roots := []fileRootView{{
		ID: "base", Label: "All websites", Path: base, Kind: "webroot",
		Exists: s.files.RootExists(base),
	}}
	allow := map[string]string{"base": base}
	seen := map[string]bool{base: true}
	for _, site := range sites {
		if site.Type == "proxy" || strings.TrimSpace(site.RootPath) == "" {
			continue
		}
		root := filepath.Clean(site.RootPath)
		if !filepath.IsAbs(root) {
			continue
		}
		if !s.cfg.AllowExternalDir && !pathWithin(root, base) {
			continue
		}
		if seen[root] {
			continue
		}
		seen[root] = true
		id := fmt.Sprintf("site-%d", site.ID)
		label := strings.TrimSpace(site.Name)
		if label == "" {
			label = site.Domain
		}
		roots = append(roots, fileRootView{
			ID: id, Label: label, Path: root, Domain: site.Domain, Kind: "site",
			Exists: s.files.RootExists(root),
		})
		allow[id] = root
	}
	return roots, allow, nil
}

func (s *Server) fileRootByID(id string) (fileRootView, error) {
	roots, _, err := s.fileRoots()
	if err != nil {
		return fileRootView{}, err
	}
	for _, r := range roots {
		if r.ID == id {
			return r, nil
		}
	}
	return fileRootView{}, fmt.Errorf("file location not found")
}

func fileAuditTarget(root fileRootView, rel string) string {
	if rel == "" {
		return root.Label
	}
	return root.Label + " / " + rel
}

func fileErrorStatus(err error) int {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return http.StatusNotFound
	case errors.Is(err, integrations.ErrExists), errors.Is(err, integrations.ErrDirNotEmpty), errors.Is(err, integrations.ErrUploadExists):
		return http.StatusConflict
	case errors.Is(err, integrations.ErrInvalidPath), errors.Is(err, integrations.ErrInvalidName),
		errors.Is(err, integrations.ErrSymlink), errors.Is(err, integrations.ErrIsDir),
		errors.Is(err, integrations.ErrNotDir), errors.Is(err, integrations.ErrNotText),
		errors.Is(err, integrations.ErrTooLarge):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func (s *Server) failFile(w http.ResponseWriter, err error) {
	status := fileErrorStatus(err)
	msg := err.Error()
	if status == http.StatusInternalServerError {
		msg = "File operation failed: " + err.Error()
	}
	s.fail(w, status, msg)
}

func (s *Server) handlePHPInfo(w http.ResponseWriter, r *http.Request) {
	installed := integrations.InstalledPHPVersions(s.cfg.PHPSocketDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"supported":  integrations.SupportedPHPVersions,
		"installed":  installed,
		"socket_dir": s.cfg.PHPSocketDir,
		"default":    integrations.PreferredPHPVersion(s.cfg.PHPSocketDir),
	})
}

func (s *Server) handleFileRoots(w http.ResponseWriter, r *http.Request) {
	roots, _, err := s.fileRoots()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load file locations.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":         roots,
		"max_upload_mb": integrations.MaxUploadBytes >> 20, "max_edit_kb": integrations.MaxEditableSize >> 10,
		"max_chunked_mb": integrations.MaxChunkedUploadSize >> 20, "max_url_mb": integrations.MaxURLUploadSize >> 20,
		"chunk_kb": integrations.UploadChunkBytes >> 10,
	})
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	root, err := s.fileRootByID(r.URL.Query().Get("root"))
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found. Reload the page and try again.")
		return
	}
	rel, err := integrations.CleanRelPath(r.URL.Query().Get("path"))
	if err != nil {
		s.failFile(w, err)
		return
	}
	entries, exists, err := s.files.List(root.Path, rel)
	if err != nil {
		s.failFile(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"root": root, "path": rel, "exists": exists, "entries": entries})
}

func (s *Server) handleFileRead(w http.ResponseWriter, r *http.Request) {
	root, err := s.fileRootByID(r.URL.Query().Get("root"))
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found. Reload the page and try again.")
		return
	}
	rel, err := integrations.CleanRelPath(r.URL.Query().Get("path"))
	if err != nil {
		s.failFile(w, err)
		return
	}
	content, entry, err := s.files.ReadText(root.Path, rel)
	if err != nil {
		s.failFile(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"root": root, "path": rel, "entry": entry, "content": content})
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root    string `json:"root"`
		Path    string `json:"path"`
		Content string `json:"content"`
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
	created, size, err := s.files.WriteText(root.Path, rel, req.Content)
	if err != nil {
		s.audit(r, "file.write", fileAuditTarget(root, rel), "failed", err.Error())
		s.failFile(w, err)
		return
	}
	detail := fmt.Sprintf("Saved file (%d bytes)", size)
	if created {
		detail = fmt.Sprintf("Created file (%d bytes)", size)
	}
	s.audit(r, "file.write", fileAuditTarget(root, rel), "success", detail)
	msg := "File saved."
	if created {
		msg = "File created."
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": rel, "created": created, "size": size, "message": msg})
}

func (s *Server) handleFileMkdir(w http.ResponseWriter, r *http.Request) {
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
	if err := s.files.Mkdir(root.Path, rel); err != nil {
		s.audit(r, "file.mkdir", fileAuditTarget(root, rel), "failed", err.Error())
		s.failFile(w, err)
		return
	}
	s.audit(r, "file.mkdir", fileAuditTarget(root, rel), "success", "Created folder")
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "path": rel, "message": "Folder created."})
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Root string `json:"root"`
		Path string `json:"path"`
		Name string `json:"name"`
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
	newRel, err := s.files.Rename(root.Path, rel, req.Name)
	if err != nil {
		s.audit(r, "file.rename", fileAuditTarget(root, rel), "failed", err.Error())
		s.failFile(w, err)
		return
	}
	s.audit(r, "file.rename", fileAuditTarget(root, rel), "success", "Renamed to "+req.Name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": newRel, "name": req.Name, "message": "Renamed."})
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	root, err := s.fileRootByID(r.URL.Query().Get("root"))
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found. Reload the page and try again.")
		return
	}
	rel, err := integrations.CleanRelPath(r.URL.Query().Get("path"))
	if err != nil {
		s.failFile(w, err)
		return
	}
	recursive := r.URL.Query().Get("recursive") == "1" || r.URL.Query().Get("recursive") == "true"
	if err := s.files.Delete(root.Path, rel, recursive); err != nil {
		s.audit(r, "file.delete", fileAuditTarget(root, rel), "failed", err.Error())
		s.failFile(w, err)
		return
	}
	detail := "Deleted file"
	if recursive {
		detail = "Deleted file or folder (recursive)"
	}
	s.audit(r, "file.delete", fileAuditTarget(root, rel), "success", detail)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Deleted."})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	root, err := s.fileRootByID(r.URL.Query().Get("root"))
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found. Reload the page and try again.")
		return
	}
	rel, err := integrations.CleanRelPath(r.URL.Query().Get("path"))
	if err != nil {
		s.failFile(w, err)
		return
	}
	full, info, err := s.files.DownloadFile(root.Path, rel)
	if err != nil {
		s.failFile(w, err)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		s.fail(w, http.StatusNotFound, "File could not be opened.")
		return
	}
	defer f.Close()
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()})
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	// Allow a little room for multipart boundaries and form fields.
	r.Body = http.MaxBytesReader(w, r.Body, integrations.MaxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.fail(w, http.StatusRequestEntityTooLarge, "Upload is too large: 64 MB maximum per request.")
			return
		}
		s.fail(w, http.StatusBadRequest, "Could not read the upload. Use the Upload button or drag files onto the page.")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	root, err := s.fileRootByID(r.FormValue("root"))
	if err != nil {
		s.fail(w, http.StatusNotFound, "File location not found. Reload the page and try again.")
		return
	}
	relDir, err := integrations.CleanRelPath(r.FormValue("path"))
	if err != nil {
		s.failFile(w, err)
		return
	}
	overwrite := r.FormValue("overwrite") == "1" || r.FormValue("overwrite") == "true"
	if r.FormValue("mkdirs") == "1" || r.FormValue("mkdirs") == "true" {
		if err := s.files.EnsureDir(root.Path, relDir); err != nil {
			s.failFile(w, err)
			return
		}
	}

	var headers []*multipart.FileHeader
	if r.MultipartForm != nil {
		for _, key := range []string{"files", "file"} {
			headers = append(headers, r.MultipartForm.File[key]...)
		}
	}
	if len(headers) == 0 {
		s.fail(w, http.StatusBadRequest, "Choose at least one file to upload.")
		return
	}
	if len(headers) > 100 {
		s.fail(w, http.StatusBadRequest, "Upload at most 100 files at once.")
		return
	}
	items := make([]integrations.UploadItem, 0, len(headers))
	var total int64
	for _, h := range headers {
		name := h.Filename
		if err := integrations.ValidateFileName(name); err != nil {
			s.fail(w, http.StatusBadRequest, fmt.Sprintf("%s. Rename the file and try again.", err.Error()))
			return
		}
		f, err := h.Open()
		if err != nil {
			s.fail(w, http.StatusBadRequest, "Could not read uploaded file "+name+".")
			return
		}
		data, rerr := io.ReadAll(io.LimitReader(f, integrations.MaxUploadBytes+1))
		_ = f.Close()
		if rerr != nil {
			s.fail(w, http.StatusBadRequest, "Could not read uploaded file "+name+".")
			return
		}
		total += int64(len(data))
		if total > integrations.MaxUploadBytes || len(data) > integrations.MaxUploadBytes {
			s.fail(w, http.StatusRequestEntityTooLarge, "Upload is too large: 64 MB maximum per request.")
			return
		}
		items = append(items, integrations.UploadItem{Name: name, Data: data})
	}
	res, err := s.files.Upload(root.Path, relDir, items, overwrite)
	if err != nil {
		if errors.Is(err, integrations.ErrUploadExists) {
			detail := "Conflicts: " + strings.Join(res.Conflicts, ", ")
			s.audit(r, "file.upload", fileAuditTarget(root, relDir), "failed", detail)
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":     "Some files already exist in this folder.",
				"conflicts": res.Conflicts,
			})
			return
		}
		s.audit(r, "file.upload", fileAuditTarget(root, relDir), "failed", err.Error())
		s.failFile(w, err)
		return
	}
	detail := fmt.Sprintf("Uploaded %d file(s)", len(res.Uploaded))
	if len(res.Failed) > 0 {
		detail += fmt.Sprintf(", %d failed", len(res.Failed))
	}
	s.audit(r, "file.upload", fileAuditTarget(root, relDir), "success", detail)
	msg := fmt.Sprintf("Uploaded %d file(s).", len(res.Uploaded))
	if len(res.Failed) > 0 {
		msg = fmt.Sprintf("Uploaded %d file(s); %d failed.", len(res.Uploaded), len(res.Failed))
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok": true, "uploaded": res.Uploaded, "failed": res.Failed, "path": relDir, "message": msg,
	})
}
