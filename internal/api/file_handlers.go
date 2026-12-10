package api

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"ypanel/internal/auth"
)

func (s *Server) handleFilesList(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	clean, entries, err := s.files.List(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    clean,
		"roots":   s.files.AllowedRoots(),
		"entries": entries,
	})
}

func (s *Server) handleFilesRead(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	clean, content, err := s.files.ReadText(path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    clean,
		"content": content,
	})
}

func (s *Server) handleFilesWrite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	clean, err := s.files.WriteText(body.Path, body.Content)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("file.write", clean, "ok", "保存文件内容", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": clean})
}

func (s *Server) handleFilesMkdir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	clean, err := s.files.Mkdir(body.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("file.mkdir", clean, "ok", "创建目录", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": clean})
}

func (s *Server) handleFilesRename(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OldPath string `json:"old_path"`
		NewPath string `json:"new_path"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.files.Rename(body.OldPath, body.NewPath); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("file.rename", body.OldPath, "ok", "-> "+body.NewPath, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleFilesDelete(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if err := s.files.Delete(path); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("file.delete", path, "ok", "删除文件/目录", auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleFilesUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(128 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "解析上传文件失败: "+err.Error())
		return
	}
	dir := strings.TrimSpace(r.FormValue("dir"))
	if dir == "" {
		dir = "www"
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "缺少上传文件")
		return
	}
	defer file.Close()

	clean, err := s.files.SaveUpload(dir, filepath.Base(header.Filename), file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("file.upload", clean, "ok", fmt.Sprintf("%d bytes", header.Size), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": clean})
}

func (s *Server) handleFilesUnzip(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	cnt, err := s.files.Unzip(body.Path)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.store.AddAudit("file.unzip", body.Path, "ok", fmt.Sprintf("解压 %d 个文件", cnt), auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": cnt})
}

func (s *Server) handleFilesChmod(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path        string `json:"path"`
		Mode        string `json:"mode"`
		WebWritable bool   `json:"web_writable"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if err := s.files.Chmod(body.Path, body.Mode, body.WebWritable); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	detail := body.Mode
	if body.WebWritable {
		detail = "www-data(82:82) writable"
	}
	s.store.AddAudit("file.chmod", body.Path, "ok", detail, auth.ClientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
