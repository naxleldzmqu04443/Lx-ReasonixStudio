"use strict";

const { contextBridge, ipcRenderer, webUtils } = require("electron");

const invoke = (name, ...args) => ipcRenderer.invoke(`reasonix:${name}`, ...args);
const browser = {
  list: () => invoke("browser-list"),
  activate: (target) => invoke("browser-activate", target),
  bounds: (bounds) => invoke("browser-bounds", bounds),
  hide: () => invoke("browser-hide"),
  navigate: (target, url) => invoke("browser-navigate", target, url),
  trustCertificate: (target) => invoke("browser-trust-certificate", target),
  back: (target) => invoke("browser-back", target),
  forward: (target) => invoke("browser-forward", target),
  reload: (target) => invoke("browser-reload", target),
  popout: (target, number) => invoke("browser-popout", target, number),
  theme: (target, theme) => invoke("browser-theme", target, theme),
  dock: (target) => invoke("browser-dock", target),
  devtools: (target) => invoke("browser-devtools", target),
  onState: (callback) => {
    const listener = (_event, state) => callback(state);
    ipcRenderer.on("reasonix:browser-state", listener);
    return () => ipcRenderer.removeListener("reasonix:browser-state", listener);
  },
};

const preferences = {
  get: (key) => ipcRenderer.sendSync("reasonix:preference-get", String(key)),
  set: (key, value) => invoke("preference-set", String(key), String(value)),
};

const app = {
  PickWorkspace: () => invoke("pick-workspace"),
  OpenExternal: (url) => invoke("open-external", url),
  Versions: () => desktopJSON("/desktop/version"),
  PinVersion: async (version) => {
    const response = await fetch("/desktop/version-pin", {
      method: "POST",
      credentials: "same-origin",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ version: String(version || "") }),
    });
    if (!response.ok) throw new Error(await response.text());
  },
  GoToVersion: async (target) => {
    const hub = await desktopJSON("/desktop/version");
    if (String(target) === hub.current) return;
    throw new Error("Electron 版不会安装旧 Wails 更新目录中的包；发布 Electron 安装包后才能安全切换版本");
  },
  SaveText: (name, content) => invoke("save-text", name, content),
  SavePluginExport: async (name) => {
    const response = await fetch(`/desktop/plugins/${encodeURIComponent(String(name))}/export`, { credentials: "same-origin" });
    if (!response.ok) throw new Error(await response.text());
    const required = (response.headers.get("X-Reasonix-Required-Env") || "").split(",").filter(Boolean);
    const path = await invoke("save-bytes", `${name}.zip`, await response.arrayBuffer());
    return { path, required };
  },
  OpenImagePreview: async (runtimeId, path) => invoke("image-preview", await attachmentData(runtimeId, path)),
  CopyImage: async (runtimeId, path) => invoke("image-copy", await attachmentData(runtimeId, path)),
  NotifyCompletion: (title) => invoke("notify", title),
  SetUnreadCount: (count) => invoke("unread", count),
  MinimiseWindow: () => invoke("window-minimise"),
  ToggleMaximiseWindow: () => invoke("window-toggle-maximise"),
  IsWindowMaximised: () => invoke("window-is-maximised"),
  CloseWindow: () => invoke("window-close"),
};

async function desktopJSON(route) {
  const response = await fetch(route, { credentials: "same-origin" });
  if (!response.ok) throw new Error(await response.text());
  return response.json();
}

async function attachmentData(runtimeId, imagePath) {
  const route = `/rt/${encodeURIComponent(String(runtimeId))}/attachments/preview?path=${encodeURIComponent(String(imagePath))}`;
  const response = await fetch(route, { credentials: "same-origin" });
  if (!response.ok) throw new Error(`image preview: ${response.status}`);
  const body = await response.json();
  if (typeof body.dataUrl !== "string" || !body.dataUrl.startsWith("data:image/")) throw new Error("image preview returned no image");
  return body.dataUrl;
}

const runtime = {
  Environment: async () => ({
    platform: process.platform === "win32" ? "windows" : process.platform === "darwin" ? "darwin" : "linux",
    arch: process.arch,
  }),
  OnFileDrop: (callback) => {
    addEventListener("drop", (event) => {
      const paths = [...(event.dataTransfer?.files || [])].map((file) => webUtils.getPathForFile(file)).filter(Boolean);
      if (paths.length) callback(0, 0, paths);
    }, true);
  },
};

contextBridge.exposeInMainWorld("reasonixElectron", { browser, preferences, platform: process.platform });
contextBridge.exposeInMainWorld("go", { main: { App: app } });
contextBridge.exposeInMainWorld("runtime", runtime);
