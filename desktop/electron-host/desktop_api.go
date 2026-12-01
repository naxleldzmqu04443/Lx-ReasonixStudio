package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"reasonix/internal/config"
	"reasonix/internal/pluginpkg"
)

func (h *desktopHandler) serveDesktop(w http.ResponseWriter, r *http.Request) bool {
	if !h.desktopAuthenticated(r) {
		writeDesktopError(w, http.StatusUnauthorized, "desktop authentication required")
		return true
	}
	if r.Method == http.MethodPost && r.URL.Path == "/desktop/shutdown" {
		w.WriteHeader(http.StatusAccepted)
		if h.shutdown != nil {
			go h.shutdown()
		}
		return true
	}
	if r.Method == http.MethodGet && r.URL.Path == "/desktop/version" {
		h.serveVersion(w)
		return true
	}
	if r.Method == http.MethodPost && r.URL.Path == "/desktop/version-pin" {
		h.pinVersion(w, r)
		return true
	}
	const pluginPrefix = "/desktop/plugins/"
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, pluginPrefix) && strings.HasSuffix(r.URL.Path, "/export") {
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, pluginPrefix), "/export")
		decoded, err := url.PathUnescape(strings.Trim(name, "/"))
		if err != nil || decoded == "" || strings.Contains(decoded, "/") {
			writeDesktopError(w, http.StatusBadRequest, "invalid plugin name")
			return true
		}
		h.exportPlugin(w, decoded)
		return true
	}
	writeDesktopError(w, http.StatusNotFound, "desktop route not found")
	return true
}

type desktopVersionEntry struct {
	Version string `json:"version"`
	Current bool   `json:"current"`
	Older   bool   `json:"older"`
}

type desktopVersionHub struct {
	Current  string                `json:"current"`
	Pinned   string                `json:"pinned"`
	StalePin bool                  `json:"stalePin"`
	Latest   string                `json:"latest"`
	Newer    bool                  `json:"newer"`
	Versions []desktopVersionEntry `json:"versions"`
}

func (h *desktopHandler) serveVersion(w http.ResponseWriter) {
	pinned := ""
	if cfg, err := config.Load(); err == nil && cfg != nil {
		pinned = cfg.DesktopPinnedVersion()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(desktopVersionHub{
		Current: version,
		Pinned:  pinned,
		Latest:  version,
		Versions: []desktopVersionEntry{{
			Version: version,
			Current: true,
		}},
	})
}

func (h *desktopHandler) pinVersion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeDesktopError(w, http.StatusBadRequest, "invalid version pin")
		return
	}
	cfg := config.LoadForEdit(config.UserConfigPath())
	if err := cfg.SetDesktopPinnedVersion(body.Version); err != nil {
		writeDesktopError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := cfg.SaveTo(config.UserConfigPath()); err != nil {
		writeDesktopError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *desktopHandler) desktopAuthenticated(r *http.Request) bool {
	if r.Header.Get("Authorization") == "Bearer "+h.token {
		return true
	}
	cookie, err := r.Cookie("reasonix_token")
	return err == nil && cookie.Value == h.token
}

func (h *desktopHandler) exportPlugin(w http.ResponseWriter, name string) {
	home := config.ReasonixHomeDir()
	state, err := pluginpkg.LoadState(home)
	if err != nil {
		writeDesktopError(w, http.StatusInternalServerError, err.Error())
		return
	}
	root := ""
	for _, plugin := range state.Plugins {
		if plugin.Name == name {
			root = pluginpkg.ResolveRoot(home, plugin.Root)
			break
		}
	}
	if root == "" {
		writeDesktopError(w, http.StatusNotFound, fmt.Sprintf("plugin %q is not installed", name))
		return
	}
	archive, required, err := pluginpkg.Export(name, root)
	if err != nil {
		writeDesktopError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+".zip"))
	w.Header().Set("X-Reasonix-Required-Env", strings.Join(required, ","))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(archive)
}

func writeDesktopError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(message))
}
