package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ypanel/internal/auth"
	"ypanel/internal/stacks"
)

func (s *Server) mirrorMode() string {
	v, _ := s.store.GetSetting("mirror_mode")
	if strings.EqualFold(strings.TrimSpace(v), "cn") {
		return "cn"
	}
	return "global"
}

func (s *Server) handleStacksCatalog(w http.ResponseWriter, r *http.Request) {
	dInfo := s.docker.Info(r.Context())
	hostMem := dInfo.MemTotalMB
	if hostMem <= 0 {
		hostMem = 2048
	}
	verCat := s.stacks.GetVersions(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"combos":           stacks.DefaultCombos(),
		"host_mem_mb":      hostMem,
		"docker_ready":     dInfo.Available,
		"mirror_mode":      s.mirrorMode(),
		"versions":         verCat.Versions,
		"versions_source":  verCat.Source,
		"versions_updated": verCat.UpdatedAt,
		"versions_ttl_hrs": verCat.TTLHours,
		"php_exts":         []string{"pdo_mysql", "mysqli", "redis", "gd", "zip", "opcache", "bcmath", "intl", "mongodb", "exif", "sockets"},
	})
}

func (s *Server) handleRefreshStackVersions(w http.ResponseWriter, r *http.Request) {
	cat, okCount, err := s.stacks.RefreshVersions(r.Context())
	if err != nil && okCount == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               false,
			"error":            "拉取 Docker Hub 标签失败（已保留内置/本地缓存版本）: " + err.Error(),
			"versions":         cat.Versions,
			"versions_source":  cat.Source,
			"versions_updated": cat.UpdatedAt,
			"fetched_repos":    0,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"versions":         cat.Versions,
		"versions_source":  cat.Source,
		"versions_updated": cat.UpdatedAt,
		"fetched_repos":    okCount,
	})
}

func (s *Server) handleStacksPreview(w http.ResponseWriter, r *http.Request) {
	var req stacks.BuildRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	dInfo := s.docker.Info(r.Context())
	gen, err := stacks.Generate(req, s.cfg, dInfo.MemTotalMB, s.mirrorMode())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, gen)
}

func (s *Server) handleListStacks(w http.ResponseWriter, r *http.Request) {
	list, err := s.stacks.ListStacks(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stacks":       list,
		"docker_ready": s.docker.Info(r.Context()).Available,
	})
}

func (s *Server) handleCreateStack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string                   `json:"name"`
		Components  []stacks.ComponentChoice `json:"components"`
		ComposeYAML string                   `json:"compose_yaml"`
		EnvContent  string                   `json:"env_content"`
		ExtraFiles      map[string]string        `json:"extra_files"`
		ValidateCompose bool                     `json:"validate_compose"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}

	var gen *stacks.GeneratedStack
	var err error
	if strings.TrimSpace(body.ComposeYAML) != "" {
		cleanName, nErr := stacks.SanitizeStackName(body.Name)
		if nErr != nil {
			writeErr(w, http.StatusBadRequest, nErr.Error())
			return
		}
		if body.ValidateCompose {
			if vErr := s.stacks.ValidateComposeYAML(r.Context(), body.ComposeYAML, body.EnvContent); vErr != nil {
				writeErr(w, http.StatusBadRequest, vErr.Error())
				return
			}
		}
		gen = &stacks.GeneratedStack{
			Name:        cleanName,
			ComposeYAML: body.ComposeYAML,
			EnvContent:  body.EnvContent,
			ExtraFiles:  body.ExtraFiles,
		}
	} else {
		dInfo := s.docker.Info(r.Context())
		gen, err = stacks.Generate(stacks.BuildRequest{
			Name:       body.Name,
			Components: body.Components,
		}, s.cfg, dInfo.MemTotalMB, s.mirrorMode())
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if err := s.stacks.SaveStack(gen); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.store.AddAudit("stack.create", gen.Name, "ok", "保存环境栈配置", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": gen.Name})
}

func (s *Server) handleGetStack(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	cYAML, envContent, err := s.stacks.ReadStackFiles(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, "环境栈不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":         name,
		"compose_yaml": cYAML,
		"env_content":  envContent,
	})
}

func (s *Server) handleUpdateStack(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var body struct {
		ComposeYAML string `json:"compose_yaml"`
		EnvContent  string `json:"env_content"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.stacks.UpdateStackFiles(name, body.ComposeYAML, body.EnvContent); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("stack.update", name, "ok", "更新 docker-compose.yml / .env", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteStack(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	rmVols := r.URL.Query().Get("volumes") == "1"
	if err := s.stacks.DeleteStack(r.Context(), name, rmVols); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("stack.delete", name, "ok", fmt.Sprintf("volumes=%v", rmVols), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleStackActionStream(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	op := strings.TrimSpace(r.URL.Query().Get("op"))
	if op == "" {
		op = "up"
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	s.store.AddAudit("stack."+op, name, "ok", "触发 docker compose "+op, auth.ClientIP(r))

	ch := make(chan string, 128)
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.stacks.RunComposeStream(r.Context(), name, op, ch)
	}()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case line, open := <-ch:
			if !open {
				err := <-errCh
				status := "ok"
				msg := ""
				if err != nil {
					status = "error"
					msg = err.Error()
				}
				b, _ := json.Marshal(map[string]string{"status": status, "error": msg})
				_, _ = fmt.Fprintf(w, "event: done\ndata: %s\n\n", b)
				flusher.Flush()
				return
			}
			b, _ := json.Marshal(line)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleStackLogsStream(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan string, 128)
	go s.stacks.StreamLogs(r.Context(), name, ch)

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case line, open := <-ch:
			if !open {
				return
			}
			b, _ := json.Marshal(line)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) handleStackEnvPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"presets": s.stacks.CollectDBEnvPresets(),
	})
}

func (s *Server) handleStackBindTargets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"targets": s.stacks.ListBindTargets(r.Context()),
	})
}

func (s *Server) handleGetStackFiles(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	files, err := s.stacks.ReadAllStackFiles(name)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "files": files})
}

func (s *Server) handleUpdateStackFiles(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var body struct {
		Files []stacks.StackFileItem `json:"files"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.Files) == 0 {
		writeErr(w, http.StatusBadRequest, "请提供待保存的文件列表")
		return
	}
	for _, f := range body.Files {
		if err := s.stacks.WriteStackFile(name, f.Path, f.Content); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	s.store.AddAudit("stack.update", name, "ok", fmt.Sprintf("更新 %d 个配置文件", len(body.Files)), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
