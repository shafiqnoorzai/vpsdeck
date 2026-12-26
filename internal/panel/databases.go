package panel

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/shafiqnoorzai/vpsdeck/internal/store"
)

const passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#%_-+"

func generatePassword(n int) (string, error) {
	if n < 8 {
		n = 8
	}
	out := make([]byte, n)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := range out {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = passwordAlphabet[v.Int64()]
	}
	return string(out), nil
}

func validEngine(engine string) bool { return engine == "mysql" || engine == "postgres" }

func (s *Server) handleDatabasesOverview(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"engines": s.db.Overview(r.Context())})
}

func (s *Server) handleCreateDatabase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Engine   string `json:"engine"`
		Name     string `json:"name"`
		Username string `json:"username"`
		Password string `json:"password"`
		Remote   bool   `json:"remote"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validEngine(req.Engine) {
		s.fail(w, http.StatusBadRequest, "Choose MariaDB/MySQL or PostgreSQL.")
		return
	}
	generated := false
	if req.Password == "" {
		pw, err := generatePassword(24)
		if err != nil {
			s.fail(w, http.StatusInternalServerError, "Could not generate a password.")
			return
		}
		req.Password = pw
		generated = true
	}
	if err := s.db.CreateDatabase(r.Context(), req.Engine, req.Name, req.Username, req.Password, req.Remote); err != nil {
		s.audit(r, "database.create", req.Engine+"/"+req.Name, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "database.create", req.Engine+"/"+strings.ToLower(req.Name), "success", "Database and user created")
	writeJSON(w, http.StatusCreated, map[string]any{
		"engine":    req.Engine,
		"database":  strings.ToLower(req.Name),
		"username":  strings.ToLower(req.Username),
		"password":  req.Password,
		"generated": generated,
		"remote":    req.Remote,
		"message":   "Database created. Copy the password now; it is not stored by VPSDeck.",
	})
}

func (s *Server) handleDropDatabase(w http.ResponseWriter, r *http.Request) {
	engine, name := r.PathValue("engine"), r.PathValue("name")
	if !validEngine(engine) {
		s.fail(w, http.StatusBadRequest, "Unknown database engine.")
		return
	}
	dropUser := r.URL.Query().Get("drop_user") == "1" || r.URL.Query().Get("drop_user") == "true"
	username := strings.TrimSpace(r.URL.Query().Get("username"))
	if err := s.db.DropDatabase(r.Context(), engine, name, username, dropUser); err != nil {
		s.audit(r, "database.drop", engine+"/"+name, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "database.drop", engine+"/"+name, "success", "Database dropped")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Database dropped."})
}

func (s *Server) handleResetDBPassword(w http.ResponseWriter, r *http.Request) {
	engine, user := r.PathValue("engine"), r.PathValue("user")
	if !validEngine(engine) {
		s.fail(w, http.StatusBadRequest, "Unknown database engine.")
		return
	}
	var req struct {
		Host     string `json:"host"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	generated := false
	if req.Password == "" {
		pw, err := generatePassword(24)
		if err != nil {
			s.fail(w, http.StatusInternalServerError, "Could not generate a password.")
			return
		}
		req.Password = pw
		generated = true
	}
	if err := s.db.ResetPassword(r.Context(), engine, user, req.Host, req.Password); err != nil {
		s.audit(r, "database.password", engine+"/"+user, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "database.password", engine+"/"+user, "success", "Database user password changed")
	writeJSON(w, http.StatusOK, map[string]any{"password": req.Password, "generated": generated, "message": "Password updated. Copy it now; it is not stored by VPSDeck."})
}

func (s *Server) handleDropDBUser(w http.ResponseWriter, r *http.Request) {
	engine, user := r.PathValue("engine"), r.PathValue("user")
	if !validEngine(engine) {
		s.fail(w, http.StatusBadRequest, "Unknown database engine.")
		return
	}
	if err := s.db.DropUser(r.Context(), engine, user, r.URL.Query().Get("host")); err != nil {
		s.audit(r, "database.user.drop", engine+"/"+user, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "database.user.drop", engine+"/"+user, "success", "Database user removed")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Database user removed."})
}

func (s *Server) handleDatabaseQuery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Engine   string `json:"engine"`
		Database string `json:"database"`
		SQL      string `json:"sql"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validEngine(req.Engine) {
		s.fail(w, http.StatusBadRequest, "Choose MariaDB/MySQL or PostgreSQL.")
		return
	}
	res, err := s.db.Query(r.Context(), req.Engine, req.Database, req.SQL)
	if err != nil {
		s.audit(r, "database.query", req.Engine+"/"+req.Database, "failed", truncate(strings.Join(strings.Fields(req.SQL), " "), 160))
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "database.query", req.Engine+"/"+req.Database, "success", truncate(strings.Join(strings.Fields(req.SQL), " "), 160))
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBackupDatabase(w http.ResponseWriter, r *http.Request) {
	engine, name := r.PathValue("engine"), r.PathValue("name")
	if !validEngine(engine) {
		s.fail(w, http.StatusBadRequest, "Unknown database engine.")
		return
	}
	b, err := s.createDatabaseBackup(r.Context(), engine, name, false)
	if err != nil {
		s.audit(r, "backup.create", engine+"/"+name, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "backup.create", engine+"/"+name, "success", "Created "+b.Filename)
	writeJSON(w, http.StatusCreated, map[string]any{"backup": b, "message": "Database dump created. Download it from Backups."})
}

func (s *Server) createDatabaseBackup(ctx context.Context, engine, database string, auto bool) (store.Backup, error) {
	dir := s.backupsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return store.Backup{}, err
	}
	filename := uniqueBackupName(dir, fmt.Sprintf("db-%s-%s-%s", engine, database, time.Now().UTC().Format("20060102-150405")), ".sql")
	path := filepath.Join(dir, filename)
	size, err := s.db.DumpDatabase(ctx, engine, database, path)
	if err != nil {
		_ = os.Remove(path)
		return store.Backup{}, err
	}
	b, err := s.store.CreateBackup(store.Backup{Kind: "database", Target: engine + "/" + database, Filename: filename, Size: size, Status: "ready", Auto: auto})
	if err != nil {
		return store.Backup{}, fmt.Errorf("dump written, but the record could not be saved: %w", err)
	}
	return b, nil
}
