package panel

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

func (s *Server) backupsDir() string { return filepath.Join(s.cfg.DataDir, "backups") }

func uniqueBackupName(dir, base, ext string) string {
	name := base + ext
	if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
		return name
	}
	for i := 2; i < 1000; i++ {
		name = fmt.Sprintf("%s-%d%s", base, i, ext)
		if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
			return name
		}
	}
	return fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext)
}

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListBackups()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not load backups.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "directory": s.backupsDir()})
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind     string `json:"kind"`
		SiteID   int64  `json:"site_id"`
		Engine   string `json:"engine"`
		Database string `json:"database"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	switch req.Kind {
	case "panel":
		b, err := s.createPanelBackup(false)
		if err != nil {
			s.audit(r, "backup.create", "panel", "failed", err.Error())
			s.fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(r, "backup.create", b.Target, "success", "Created "+b.Filename)
		writeJSON(w, http.StatusCreated, map[string]any{"backup": b, "message": "Panel backup created."})
	case "site":
		site, err := s.store.SiteByID(req.SiteID)
		if err != nil {
			s.fail(w, http.StatusBadRequest, "Choose a website to back up.")
			return
		}
		if site.Type == "proxy" || site.RootPath == "" {
			s.fail(w, http.StatusBadRequest, "Reverse-proxy sites have no files to back up.")
			return
		}
		b, err := s.createSiteBackup(site, false)
		if err != nil {
			s.audit(r, "backup.create", site.Domain, "failed", err.Error())
			s.fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(r, "backup.create", site.Domain, "success", "Created "+b.Filename)
		writeJSON(w, http.StatusCreated, map[string]any{"backup": b, "message": "Website backup created."})
	default:
		s.fail(w, http.StatusBadRequest, "Backup kind must be panel or site.")
	}
}

func (s *Server) createPanelBackup(auto bool) (store.Backup, error) {
	dir := s.backupsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return store.Backup{}, fmt.Errorf("create backup directory: %w", err)
	}
	filename := uniqueBackupName(dir, "panel-"+time.Now().UTC().Format("20060102-150405"), ".tar.gz")
	finalPath := filepath.Join(dir, filename)
	tmpPath := finalPath + ".tmp"
	snapPath := filepath.Join(dir, ".snapshot-"+strconv.FormatInt(time.Now().UnixNano(), 10)+".db")
	defer os.Remove(snapPath)
	if _, err := s.store.DB().Exec(`VACUUM INTO ?`, snapPath); err != nil {
		return store.Backup{}, fmt.Errorf("snapshot database: %w", err)
	}
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return store.Backup{}, err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	addFile := func(name, src string) error {
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = name
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(tw, in)
		return err
	}
	meta, _ := json.MarshalIndent(map[string]any{
		"product": "VPSDeck", "version": version(), "created_at": time.Now().UTC().Format(time.RFC3339),
		"note": "Contains the panel database snapshot. Website files are backed up separately.",
	}, "", "  ")
	if err := tw.WriteHeader(&tar.Header{Name: "metadata.json", Mode: 0o600, Size: int64(len(meta)), ModTime: time.Now()}); err != nil {
		f.Close()
		return store.Backup{}, err
	}
	if _, err := tw.Write(meta); err != nil {
		f.Close()
		return store.Backup{}, err
	}
	if err := addFile("vpsdeck.db", snapPath); err != nil {
		f.Close()
		return store.Backup{}, err
	}
	if err := tw.Close(); err != nil {
		f.Close()
		return store.Backup{}, err
	}
	if err := gz.Close(); err != nil {
		f.Close()
		return store.Backup{}, err
	}
	if err := f.Close(); err != nil {
		return store.Backup{}, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return store.Backup{}, err
	}
	info, _ := os.Stat(finalPath)
	size := int64(0)
	if info != nil {
		size = info.Size()
	}
	b, err := s.store.CreateBackup(store.Backup{Kind: "panel", Target: "panel state", Filename: filename, Size: size, Status: "ready", Auto: auto})
	if err != nil {
		return store.Backup{}, fmt.Errorf("backup written, but the record could not be saved: %w", err)
	}
	return b, nil
}

func (s *Server) createSiteBackup(site store.Site, auto bool) (store.Backup, error) {
	if _, err := os.Stat(site.RootPath); err != nil {
		return store.Backup{}, fmt.Errorf("site root %s is not readable: %v", site.RootPath, err)
	}
	dir := s.backupsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return store.Backup{}, err
	}
	filename := uniqueBackupName(dir, "site-"+site.Domain+"-"+time.Now().UTC().Format("20060102-150405"), ".tar.gz")
	finalPath := filepath.Join(dir, filename)
	tmpPath := finalPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return store.Backup{}, err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	walkErr := filepath.WalkDir(site.RootPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(site.RootPath, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		// Skip sockets, devices, named pipes and symlinks; only archive regular files and folders.
		if info.Mode()&os.ModeSymlink != 0 || (!info.Mode().IsRegular() && !info.IsDir()) {
			return nil
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if info.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(tw, in)
		return err
	})
	if walkErr != nil {
		f.Close()
		_ = os.Remove(tmpPath)
		return store.Backup{}, fmt.Errorf("archive website files: %w", walkErr)
	}
	if err := tw.Close(); err != nil {
		f.Close()
		_ = os.Remove(tmpPath)
		return store.Backup{}, err
	}
	if err := gz.Close(); err != nil {
		f.Close()
		_ = os.Remove(tmpPath)
		return store.Backup{}, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return store.Backup{}, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return store.Backup{}, err
	}
	info, _ := os.Stat(finalPath)
	size := int64(0)
	if info != nil {
		size = info.Size()
	}
	b, err := s.store.CreateBackup(store.Backup{Kind: "site", Target: site.Domain, Filename: filename, Size: size, Status: "ready", Auto: auto})
	if err != nil {
		return store.Backup{}, fmt.Errorf("backup written, but the record could not be saved: %w", err)
	}
	return b, nil
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid backup id.")
		return
	}
	b, err := s.store.BackupByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Backup not found.")
		return
	}
	if filepath.Base(b.Filename) != b.Filename || strings.Contains(b.Filename, "..") {
		s.fail(w, http.StatusBadRequest, "Invalid backup filename.")
		return
	}
	f, err := os.Open(filepath.Join(s.backupsDir(), b.Filename))
	if err != nil {
		s.fail(w, http.StatusNotFound, "Backup file is missing from disk.")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not read the backup file.")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", b.Filename))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, b.Filename, info.ModTime(), f)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusBadRequest, "Invalid backup id.")
		return
	}
	b, err := s.store.BackupByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Backup not found.")
		return
	}
	if filepath.Base(b.Filename) == b.Filename {
		_ = os.Remove(filepath.Join(s.backupsDir(), b.Filename))
	}
	if err := s.store.DeleteBackup(id); err != nil {
		s.fail(w, http.StatusInternalServerError, "Could not delete the backup.")
		return
	}
	s.audit(r, "backup.delete", b.Target, "success", "Deleted "+b.Filename)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Backup deleted."})
}
