package panel

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/shafiqnoorzai/vpsdeck/internal/integrations"
)

func (s *Server) handleDockerOverview(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.docker.Overview(r.Context()))
}

func (s *Server) handleCreateContainer(w http.ResponseWriter, r *http.Request) {
	var req integrations.CreateContainerRequest
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.docker.CreateContainer(r.Context(), req)
	if err != nil {
		s.audit(r, "docker.container.create", req.Image, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	target := req.Name
	if target == "" {
		target = req.Image
	}
	s.audit(r, "docker.container.create", target, "success", "Started container from "+req.Image)
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "message": "Container started."})
}

func (s *Server) handleContainerAction(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("ref")
	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.docker.ContainerAction(r.Context(), ref, req.Action); err != nil {
		s.audit(r, "docker.container."+req.Action, ref, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.container."+req.Action, ref, "success", "Container "+req.Action)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": fmt.Sprintf("Container %s requested.", req.Action)})
}

func (s *Server) handleRemoveContainer(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("ref")
	force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
	if err := s.docker.RemoveContainer(r.Context(), ref, force); err != nil {
		s.audit(r, "docker.container.remove", ref, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.container.remove", ref, "success", "Container removed")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Container removed."})
}

func (s *Server) handleInspectContainer(w http.ResponseWriter, r *http.Request) {
	detail, err := s.docker.Inspect(r.Context(), r.PathValue("ref"))
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleContainerLogs(w http.ResponseWriter, r *http.Request) {
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	logs, err := s.docker.Logs(r.Context(), r.PathValue("ref"), tail)
	if err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) handlePullImage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Image string `json:"image"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	out, err := s.docker.PullImage(r.Context(), req.Image)
	if err != nil {
		s.audit(r, "docker.image.pull", req.Image, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.image.pull", req.Image, "success", "Image pulled")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Image pulled.", "output": out})
}

func (s *Server) handleRemoveImage(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("ref")
	if err := s.docker.RemoveImage(r.Context(), ref); err != nil {
		s.audit(r, "docker.image.remove", ref, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.image.remove", ref, "success", "Image removed")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Image removed."})
}

func (s *Server) handleCreateVolume(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.docker.CreateVolume(r.Context(), req.Name); err != nil {
		s.audit(r, "docker.volume.create", req.Name, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.volume.create", req.Name, "success", "Volume created")
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "message": "Volume created."})
}

func (s *Server) handleRemoveVolume(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.docker.RemoveVolume(r.Context(), name); err != nil {
		s.audit(r, "docker.volume.remove", name, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.volume.remove", name, "success", "Volume removed")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Volume removed."})
}

func (s *Server) handleCreateNetwork(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.docker.CreateNetwork(r.Context(), req.Name); err != nil {
		s.audit(r, "docker.network.create", req.Name, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.network.create", req.Name, "success", "Network created")
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "message": "Network created."})
}

func (s *Server) handleRemoveNetwork(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.docker.RemoveNetwork(r.Context(), id); err != nil {
		s.audit(r, "docker.network.remove", id, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.network.remove", id, "success", "Network removed")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Network removed."})
}

func (s *Server) handleDeployCompose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		YAML string `json:"yaml"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	stack, err := s.docker.DeployCompose(r.Context(), req.Name, req.YAML)
	if err != nil {
		s.audit(r, "docker.compose.deploy", req.Name, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.compose.deploy", stack.Name, "success", "Compose stack deployed from VPSDeck")
	msg := "Compose stack deployed."
	if s.cfg.DryRun {
		msg = "Dry-run: compose file validated but the stack was not started."
	}
	writeJSON(w, http.StatusCreated, map[string]any{"stack": stack, "message": msg})
}

func (s *Server) handleGetCompose(w http.ResponseWriter, r *http.Request) {
	yamlText, err := s.docker.ComposeYAML(r.PathValue("slug"))
	if err != nil {
		s.fail(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"yaml": yamlText})
}

func (s *Server) handleComposeAction(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(r, &req); err != nil {
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.docker.ComposeAction(r.Context(), slug, req.Action); err != nil {
		s.audit(r, "docker.compose."+req.Action, slug, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.compose."+req.Action, slug, "success", "Compose stack "+req.Action)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Compose stack " + req.Action + " requested."})
}

func (s *Server) handleDeleteCompose(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if err := s.docker.DeleteCompose(r.Context(), slug); err != nil {
		s.audit(r, "docker.compose.delete", slug, "failed", err.Error())
		s.fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.audit(r, "docker.compose.delete", slug, "success", "Compose stack removed")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Compose stack removed."})
}
