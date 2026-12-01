package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"reasonix/internal/browser"
)

type electronEndpoint struct {
	conn       *websocket.Conn
	controlURL string
	token      string
	writeMu    sync.Mutex
}

func newElectronBrowserPool(debugURL, controlURL, token string) *browser.Pool {
	pool := &browser.Pool{}
	pool.SetEndpoint(func(ctx context.Context, _ string) (browser.Endpoint, error) {
		return dialElectronEndpoint(ctx, debugURL, controlURL, token)
	})
	return pool
}

func dialElectronEndpoint(ctx context.Context, debugURL, controlURL, token string) (*electronEndpoint, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(debugURL, "/")+"/json/version", nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("read Electron DevTools endpoint: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Electron DevTools endpoint returned %s", response.Status)
	}
	var version struct {
		WebSocketURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(response.Body).Decode(&version); err != nil {
		return nil, err
	}
	if strings.TrimSpace(version.WebSocketURL) == "" {
		return nil, fmt.Errorf("Electron DevTools endpoint did not publish a browser websocket")
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, version.WebSocketURL, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to Electron DevTools: %w", err)
	}
	return &electronEndpoint{conn: conn, controlURL: strings.TrimRight(controlURL, "/"), token: token}, nil
}

func (e *electronEndpoint) ReadMessage() ([]byte, error) {
	_, data, err := e.conn.ReadMessage()
	return data, err
}

func (e *electronEndpoint) WriteMessage(data []byte) error {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return e.conn.WriteMessage(websocket.TextMessage, data)
}

func (e *electronEndpoint) Close() error { return e.conn.Close() }

// CreateTarget asks Electron to create a real WebContentsView. The browser
// package then attaches its normal CDP session to that target, so the person
// and the model operate the same page instead of mirrored browser processes.
func (e *electronEndpoint) CreateTarget(ctx context.Context, spec browser.HostedTargetSpec) (string, error) {
	payload, err := json.Marshal(struct {
		Scope             string `json:"scope"`
		Context           string `json:"context"`
		StorageKey        string `json:"storageKey"`
		IgnoreHTTPSErrors bool   `json:"ignoreHTTPSErrors"`
	}{Scope: spec.Scope, Context: spec.Context, StorageKey: spec.StorageKey, IgnoreHTTPSErrors: spec.IgnoreHTTPSErrors})
	if err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.controlURL+"/create-tab", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+e.token)
	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("ask Electron to create a browser tab: %w", err)
	}
	defer response.Body.Close()
	var out struct {
		Target string `json:"target"`
		Error  string `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK || strings.TrimSpace(out.Target) == "" {
		if out.Error == "" {
			out.Error = response.Status
		}
		return "", fmt.Errorf("Electron browser host: %s", out.Error)
	}
	return out.Target, nil
}

// CaptureTarget delegates to Electron's webContents.capturePage. Unlike the
// DevTools screenshot command, it keeps rendering a WebContentsView while the
// workbench dock is hidden and the view is detached from the visible window.
func (e *electronEndpoint) CaptureTarget(ctx context.Context, target string) ([]byte, error) {
	payload, err := json.Marshal(struct {
		Target string `json:"target"`
	}{Target: target})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.controlURL+"/capture-target", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+e.token)
	client := &http.Client{Timeout: 20 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("ask Electron to capture browser tab: %w", err)
	}
	defer response.Body.Close()
	var out struct {
		Data  string `json:"data"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK || strings.TrimSpace(out.Data) == "" {
		if out.Error == "" {
			out.Error = response.Status
		}
		return nil, fmt.Errorf("Electron browser capture: %s", out.Error)
	}
	data, err := base64.StdEncoding.DecodeString(out.Data)
	if err != nil {
		return nil, fmt.Errorf("decode Electron browser capture: %w", err)
	}
	return data, nil
}
