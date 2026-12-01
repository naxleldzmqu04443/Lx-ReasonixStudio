package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"reasonix/internal/boot"
	"reasonix/internal/browser"
	"reasonix/internal/config"
	"reasonix/internal/control"
	"reasonix/internal/serve"

	_ "reasonix/internal/provider/anthropic"
	_ "reasonix/internal/provider/openai"
	_ "reasonix/internal/provider/responses"
)

const runtimePrefix = "/rt/"

// version is stamped by the root Makefile so the Electron host reports the
// same build identity as the kernel and the previous desktop host.
var version = "dev"

var apiPaths = map[string]bool{
	"/events": true, "/events/replay": true, "/history": true, "/context": true, "/status": true,
	"/sessions": true, "/checkpoints": true, "/branches": true, "/models": true,
	"/submit": true, "/cancel": true, "/continue-response": true, "/approve": true, "/answer": true,
	"/plan": true, "/preset": true, "/model": true, "/effort": true, "/goal": true,
	"/resume": true, "/compact": true, "/new": true, "/rewind": true, "/fork": true,
	"/summarize": true, "/forget": true, "/tool-approval-mode": true, "/auto-approve-tools": true,
	"/bypass": true, "/provider-setup": true, "/delete-session": true, "/inbox": true,
	"/inbox/items": true, "/trajectory": true, "/slash": true, "/complete": true,
	"/workspace": true, "/workspaces": true, "/mcp": true, "/skills": true,
	"/capability-scope": true, "/account": true, "/hooks": true, "/memory": true,
	"/network": true, "/shell": true, "/todos": true, "/providers": true, "/changes": true,
	"/attachments": true, "/attachments/preview": true, "/drop": true, "/roles": true,
	"/themes": true, "/extensions": true, "/plugins": true, "/surfaces": true,
	"/welcome": true, "/appearance": true, "/compaction-ratio": true, "/permissions": true,
	"/sandbox": true, "/storage": true, "/usage": true, "/schedules": true,
}

var apiPrefixes = []string{
	"/mcp/", "/skills/", "/inbox/", "/account/", "/hooks/", "/memory/", "/network/",
	"/providers/", "/rewind/", "/extensions/", "/themes/", "/plugins/", "/appearance/",
	"/storage/", "/schedules/", "/plan/", "/browser/",
}

type handshake struct {
	URL           string `json:"url"`
	Token         string `json:"token"`
	PID           int    `json:"pid"`
	Version       string `json:"version"`
	CloseBehavior string `json:"closeBehavior"`
}

func main() {
	assets := flag.String("assets", "", "frontend-next dist directory")
	workspace := flag.String("workspace", "", "initial workspace")
	browserDebug := flag.String("browser-debug", "", "Electron remote debugging origin")
	browserControl := flag.String("browser-control", "", "Electron browser host control origin")
	browserToken := flag.String("browser-token", "", "Electron browser host bearer token")
	flag.Parse()
	if err := run(*assets, *workspace, *browserDebug, *browserControl, *browserToken); err != nil {
		fmt.Fprintln(os.Stderr, "reasonix-electron-host:", err)
		os.Exit(1)
	}
}

func run(assetsDir, workspace, browserDebug, browserControl, browserToken string) error {
	assetsDir, err := validAssetsDir(assetsDir)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	ctx, cancel := context.WithCancel(signalCtx)
	defer cancel()

	root := boot.ResolveWorkspaceRoot(firstWorkspace(workspace))
	var browserPool *browser.Pool
	if strings.TrimSpace(browserDebug) != "" && strings.TrimSpace(browserControl) != "" {
		browserPool = newElectronBrowserPool(browserDebug, browserControl, browserToken)
	}
	bc := serve.NewBroadcaster()
	built, err := boot.BuildRuntime(ctx, boot.Options{
		WorkspaceRoot: root,
		SessionDir:    serve.SessionDirFor(root),
		Sink:          bc,
		Stderr:        os.Stderr,
		BrowserPool:   browserPool,
		BrowserScope:  "r1",
	})
	if err != nil {
		return err
	}
	built.Controller.SetToolApprovalMode(cfg.DesktopDefaultToolApprovalMode())

	serveCfg := cfg.Serve
	serveCfg.AuthMode = "token"
	serveCfg.Token = ""
	hub := serve.NewHub(serve.HubOptions{Serve: serveCfg, Grant: grantDesktop, BrowserPool: browserPool})
	defer hub.Shutdown()
	srv := serve.New(built.Controller, bc, serveCfg)
	srv.AdoptRuntime(built)
	if err := adopt(hub, srv, bc, built.Controller); err != nil {
		return err
	}
	hub.StartRecoveryGC(ctx)
	for _, rt := range hub.Runtimes() {
		rt.Server.Controller().EnableInteractiveApproval()
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	token := hub.AuthToken()
	app := &desktopHandler{assets: assetsDir, token: token, api: hub.Handler(), shutdown: cancel}
	httpServer := &http.Server{Handler: app, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	url := "http://" + ln.Addr().String() + "/?token=" + token
	if err := json.NewEncoder(os.Stdout).Encode(handshake{
		URL:           url,
		Token:         token,
		PID:           os.Getpid(),
		Version:       version,
		CloseBehavior: cfg.DesktopCloseBehavior(),
	}); err != nil {
		_ = ln.Close()
		return err
	}
	err = httpServer.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func grantDesktop(srv *serve.Server) {
	srv.AllowWorkspaceSwitch()
	srv.AllowAccountAuth()
	srv.AllowProviderEdit()
	srv.EnableProviderSetup()
}

func adopt(hub *serve.Hub, srv *serve.Server, bc *serve.Broadcaster, ctrl *control.Controller) error {
	if _, err := hub.Adopt(srv, bc); err == nil {
		return nil
	}
	slog.Warn("electron host: previous session is occupied; opening a new session")
	if err := ctrl.NewSession(); err != nil {
		return err
	}
	_, err := hub.Adopt(srv, bc)
	return err
}

func firstWorkspace(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		return explicit
	}
	for _, dir := range serve.Workspaces() {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}

func validAssetsDir(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("--assets is required")
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(filepath.Join(abs, "index.html")); err != nil || st.IsDir() {
		return "", fmt.Errorf("frontend assets not found in %s", abs)
	}
	return abs, nil
}

type desktopHandler struct {
	assets   string
	token    string
	api      http.Handler
	shutdown context.CancelFunc
}

func (h *desktopHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if token := r.URL.Query().Get("token"); token != "" && token == h.token {
		http.SetCookie(w, &http.Cookie{Name: "reasonix_token", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		clean := *r.URL
		clean.RawQuery = ""
		http.Redirect(w, r, clean.String(), http.StatusSeeOther)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/desktop/") {
		h.serveDesktop(w, r)
		return
	}
	if isAPIPath(r.URL.Path) {
		h.api.ServeHTTP(w, r)
		return
	}
	h.serveAsset(w, r)
}

func (h *desktopHandler) serveAsset(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(filepath.Clean("/"+r.URL.Path), "/")
	if rel == "" || rel == "." {
		rel = "index.html"
	}
	target := filepath.Join(h.assets, filepath.FromSlash(rel))
	if pathWithin(h.assets, target) {
		if st, err := os.Stat(target); err == nil && !st.IsDir() {
			http.ServeFile(w, r, target)
			return
		}
	}
	http.ServeFile(w, r, filepath.Join(h.assets, "index.html"))
}

func pathWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isAPIPath(path string) bool {
	p := strings.TrimSuffix(path, "/")
	if strings.HasPrefix(p, runtimePrefix) || p == "/runtimes" || strings.HasPrefix(p, "/runtimes/") || p == "/tree" || strings.HasPrefix(p, "/tree/") {
		return true
	}
	if apiPaths[p] {
		return true
	}
	for _, prefix := range apiPrefixes {
		if strings.HasPrefix(p+"/", prefix) && p+"/" != prefix {
			return true
		}
	}
	return false
}
