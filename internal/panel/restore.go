package panel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

type restoreBackupRequest struct {
	Confirm bool `json:"confirm"`
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Backup not found.")
		return
	}
	var req restoreBackupRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.Confirm {
		s.fail(w, http.StatusBadRequest, "Set confirm to true to restore this backup.")
		return
	}
	b, err := s.store.BackupByID(id)
	if err != nil {
		s.fail(w, http.StatusNotFound, "Backup not found.")
		return
	}
	if b.Status != "ready" {
		s.fail(w, http.StatusBadRequest, "Only completed backups can be restored.")
		return
	}
	if filepath.Base(b.Filename) != b.Filename || b.Filename == "" {
		s.fail(w, http.StatusBadRequest, "Backup filename is invalid.")
		return
	}
	archive := filepath.Join(s.backupsDir(), b.Filename)
	if fi, err := os.Stat(archive); err != nil || !fi.Mode().IsRegular() {
		s.fail(w, http.StatusNotFound, "Backup file is missing from disk.")
		return
	}
	switch b.Kind {
	case "site":
		sites, err := s.store.ListSites()
		if err != nil {
			s.fail(w, http.StatusInternalServerError, "Could not load websites.")
			return
		}
		var site *store.Site
		for i := range sites {
			if sites[i].Domain == b.Target && sites[i].Type != "proxy" {
				site = &sites[i]
				break
			}
		}
		if site == nil || strings.TrimSpace(site.RootPath) == "" {
			s.fail(w, http.StatusNotFound, "The website for this backup ("+b.Target+") no longer exists.")
			return
		}
		safety, err := s.restoreSiteBackup(archive, *site)
		if err != nil {
			s.audit(r, "backup.restore", b.Target, "failed", err.Error())
			s.fail(w, http.StatusInternalServerError, "Restore failed: "+err.Error())
			return
		}
		s.audit(r, "backup.restore", b.Target, "success", "Restored from "+b.Filename+"; safety backup "+safety.Filename)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "kind": "site", "target": b.Target, "safety_backup": safety,
			"message": fmt.Sprintf("Restored %s files from %s. A safety copy of the previous files was saved as %s.", b.Target, b.Filename, safety.Filename),
		})
	case "database":
		parts := strings.SplitN(b.Target, "/", 2)
		if len(parts) != 2 || !integrations.IsValidIdentifier(parts[1]) {
			s.fail(w, http.StatusBadRequest, "Database backup target is invalid.")
			return
		}
		engine, dbName := parts[0], parts[1]
		if engine != "mysql" && engine != "postgres" {
			s.fail(w, http.StatusBadRequest, "Unsupported database engine for restore.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Minute)
		defer cancel()
		safety, serr := s.createDatabaseBackup(ctx, engine, dbName, true)
		if serr != nil {
			s.audit(r, "backup.restore", b.Target, "failed", "Safety backup failed: "+serr.Error())
			s.fail(w, http.StatusInternalServerError, "Could not create a safety backup before restoring, so the restore was aborted: "+serr.Error())
			return
		}
		if err := s.db.RestoreDatabase(ctx, engine, dbName, archive); err != nil {
			s.audit(r, "backup.restore", b.Target, "failed", err.Error())
			s.fail(w, http.StatusInternalServerError, "Restore failed: "+err.Error()+" (a safety dump was saved as "+safety.Filename+")")
			return
		}
		s.audit(r, "backup.restore", b.Target, "success", "Restored from "+b.Filename+"; safety backup "+safety.Filename)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "kind": "database", "target": b.Target, "safety_backup": safety,
			"message": fmt.Sprintf("Restored database %s from %s. A safety dump of the previous state was saved as %s.", dbName, b.Filename, safety.Filename),
		})
	default:
		s.fail(w, http.StatusBadRequest, "Only website and database backups can be restored from the panel. The panel snapshot is a manual restore while VPSDeck is stopped.")
	}
}

// restoreSiteBackup extracts a site archive to a temp directory beside the
// document root, then atomically swaps it into place. A safety backup of the
// current files is created first and returned so the caller can report it.
func (s *Server) restoreSiteBackup(archive string, site store.Site) (store.Backup, error) {
	root := filepath.Clean(site.RootPath)
	info, err := os.Lstat(root)
	if err != nil {
		return store.Backup{}, fmt.Errorf("site root is not readable: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return store.Backup{}, errors.New("site root is not a regular directory")
	}
	safety, err := s.createSiteBackup(site, true)
	if err != nil {
		return store.Backup{}, fmt.Errorf("could not create safety backup: %w", err)
	}
	parent := filepath.Dir(root)
	tmp, err := os.MkdirTemp(parent, ".vpsdeck-restore-*")
	if err != nil {
		return store.Backup{}, fmt.Errorf("could not create restore directory: %w", err)
	}
	keepTmp := false
	defer func() {
		if !keepTmp {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err := integrations.ExtractArchive(archive, "tar.gz", tmp, 0); err != nil {
		return store.Backup{}, fmt.Errorf("backup archive is invalid: %w", err)
	}
	var uid, gid int
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		uid, gid = int(st.Uid), int(st.Gid)
	}
	if err := os.Chmod(tmp, info.Mode().Perm()); err != nil {
		return store.Backup{}, err
	}
	if err := chownTree(tmp, uid, gid); err != nil {
		return store.Backup{}, fmt.Errorf("could not set restored file ownership: %w", err)
	}
	old := root + ".vpsdeck-old-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := os.Rename(root, old); err != nil {
		return store.Backup{}, fmt.Errorf("could not move the current site aside: %w", err)
	}
	if err := os.Rename(tmp, root); err != nil {
		_ = os.Rename(old, root)
		return store.Backup{}, fmt.Errorf("could not swap restored files into place: %w", err)
	}
	keepTmp = true
	if err := os.RemoveAll(old); err != nil {
		return safety, fmt.Errorf("restored files are in place, but the old directory %s could not be removed: %w", old, err)
	}
	return safety, nil
}
