package serve

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"reasonix/internal/browser"
)

// registerBrowserRoutes exposes the same browser session used by the model's
// browser tools to the desktop workbench. These routes contain no script
// execution surface: user input is translated to the browser package's typed
// actions, exactly like a person operating a normal browser window.
func (s *Server) registerBrowserRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /browser/tabs", s.browserTabs)
	mux.HandleFunc("POST /browser/open", s.browserOpen)
	mux.HandleFunc("POST /browser/activate", s.browserActivate)
	mux.HandleFunc("POST /browser/close", s.browserClose)
	mux.HandleFunc("GET /browser/screenshot", s.browserScreenshot)
	mux.HandleFunc("POST /browser/input", s.browserInput)
	mux.HandleFunc("POST /browser/popout", s.browserPopout)
}

func (s *Server) builtInBrowser() *browser.Session {
	s.bindMu.Lock()
	defer s.bindMu.Unlock()
	if s.lastBuild == nil {
		return nil
	}
	return s.lastBuild.Browser
}

func browserUnavailable(w http.ResponseWriter) {
	writeJSONStatus(w, http.StatusConflict, map[string]any{
		"code":  "browser.disabled",
		"error": "the built-in browser is disabled for this runtime",
	})
}

func browserFailed(w http.ResponseWriter, err error) {
	writeJSONStatus(w, http.StatusBadRequest, map[string]any{
		"code":  browser.CodeOf(err),
		"error": err.Error(),
	})
}

func (s *Server) browserTabs(w http.ResponseWriter, _ *http.Request) {
	b := s.builtInBrowser()
	if b == nil {
		browserUnavailable(w)
		return
	}
	writeJSON(w, map[string]any{"tabs": b.Tabs()})
}

func (s *Server) browserOpen(w http.ResponseWriter, r *http.Request) {
	b := s.builtInBrowser()
	if b == nil {
		browserUnavailable(w)
		return
	}
	var in struct {
		URL    string `json:"url"`
		Tab    string `json:"tab"`
		NewTab bool   `json:"newTab"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		browserFailed(w, err)
		return
	}
	if strings.TrimSpace(in.URL) == "" {
		in.URL = "about:blank"
	}
	tab, err := b.Visit(r.Context(), in.URL, in.Tab, in.NewTab)
	if err != nil {
		browserFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"tab": tab, "tabs": b.Tabs()})
}

func (s *Server) browserActivate(w http.ResponseWriter, r *http.Request) {
	b := s.builtInBrowser()
	if b == nil {
		browserUnavailable(w)
		return
	}
	var in struct {
		Tab string `json:"tab"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Tab == "" {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"error": "tab is required"})
		return
	}
	tab, err := b.Switch(in.Tab)
	if err != nil {
		browserFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"tab": tab, "tabs": b.Tabs()})
}

func (s *Server) browserClose(w http.ResponseWriter, r *http.Request) {
	b := s.builtInBrowser()
	if b == nil {
		browserUnavailable(w)
		return
	}
	var in struct {
		Tab string `json:"tab"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Tab == "" {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"error": "tab is required"})
		return
	}
	if err := b.CloseTab(r.Context(), in.Tab); err != nil {
		browserFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"tabs": b.Tabs()})
}

func (s *Server) browserScreenshot(w http.ResponseWriter, r *http.Request) {
	b := s.builtInBrowser()
	if b == nil {
		browserUnavailable(w)
		return
	}
	image, tab, err := b.Screenshot(r.Context(), r.URL.Query().Get("tab"))
	if err != nil {
		browserFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"image": image, "tab": tab})
}

func (s *Server) browserInput(w http.ResponseWriter, r *http.Request) {
	b := s.builtInBrowser()
	if b == nil {
		browserUnavailable(w)
		return
	}
	var in struct {
		Tab string `json:"tab"`
		browser.Step
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Action) == "" {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{"error": "action is required"})
		return
	}
	result, err := b.Act(r.Context(), in.Tab, []browser.Step{in.Step}, true, "")
	if err != nil {
		browserFailed(w, err)
		return
	}
	writeJSON(w, map[string]any{"result": result, "tabs": b.Tabs()})
}

// browserPopout opens the active page in a separate, visible Chrome window.
// The workbench panel drives a headless session; a second process with its own
// profile is the only way to get a real OS window out of the bundled Chromium
// without hitting the headless session's single-instance profile lock. With
// devtools set, Chrome opens its own DevTools so network requests and the
// console are available without adding a script surface to the workbench.
func (s *Server) browserPopout(w http.ResponseWriter, r *http.Request) {
	b := s.builtInBrowser()
	if b == nil {
		browserUnavailable(w)
		return
	}
	var in struct {
		Tab      string `json:"tab"`
		DevTools bool   `json:"devtools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		browserFailed(w, err)
		return
	}
	page := b.PageURL(in.Tab)
	if page == "" {
		for _, tab := range b.Tabs() {
			if tab.Active {
				page = tab.URL
				break
			}
		}
	}
	if !strings.HasPrefix(page, "http://") && !strings.HasPrefix(page, "https://") {
		writeJSONStatus(w, http.StatusBadRequest, map[string]any{
			"code":  "browser.no_page",
			"error": "the current tab has no http(s) page to open in a separate window",
		})
		return
	}
	exe := browser.BundledExecutable()
	if exe == "" {
		writeJSONStatus(w, http.StatusConflict, map[string]any{"error": "the bundled Chromium is unavailable"})
		return
	}
	profile, err := os.MkdirTemp("", "reasonix-popout-*")
	if err != nil {
		browserFailed(w, err)
		return
	}
	args := []string{
		"--user-data-dir=" + profile,
		"--no-first-run", "--no-default-browser-check",
		"--new-window", page,
	}
	if in.DevTools {
		args = append(args, "--auto-open-devtools-for-tabs")
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(profile)
		browserFailed(w, err)
		return
	}
	go func() {
		_ = cmd.Wait()
		_ = os.RemoveAll(profile)
	}()
	writeJSON(w, map[string]any{"ok": true, "url": page, "devtools": in.DevTools})
}
