# Reasonix Studio Electron host

This shell replaces the Wails window without replacing the Reasonix kernel.
`electron-host` serves the existing frontend and HTTP/SSE runtime on a random
loopback port. Electron supplies native dialogs, window controls, notifications,
and the embedded browser surface through a context-isolated preload bridge.

The embedded browser is a native `WebContentsView`. The Go browser session uses
Electron's loopback DevTools endpoint, and Electron creates every target before
Go attaches to it. The workbench and the model therefore operate the same tab;
there is no screenshot polling or second pop-out Chromium profile.

Build the local platform with `make electron`, or Windows amd64 with
`make electron-win`. The Go sidecar must always be built with `-tags desktop`.
For a focused shared-browser check, start the app with a fixed
`REASONIX_ELECTRON_DEBUG_PORT`, then run `pnpm smoke:browser` in this directory.
