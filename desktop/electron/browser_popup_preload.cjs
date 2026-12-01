"use strict";

const { contextBridge, ipcRenderer } = require("electron");

const prefix = "--reasonix-browser-target=";
const target = process.argv.find((arg) => arg.startsWith(prefix))?.slice(prefix.length) || "";
const invoke = (name, ...args) => ipcRenderer.invoke(`reasonix:${name}`, ...args);

contextBridge.exposeInMainWorld("reasonixPopup", {
  target,
  list: () => invoke("browser-list"),
  navigate: (url) => invoke("browser-navigate", target, url),
  trustCertificate: () => invoke("browser-trust-certificate", target),
  back: () => invoke("browser-back", target),
  forward: () => invoke("browser-forward", target),
  reload: () => invoke("browser-reload", target),
  resetViewport: () => invoke("browser-reset-viewport", target),
  devtools: () => invoke("browser-devtools", target),
  dock: () => invoke("browser-dock", target),
  onTheme: (callback) => {
    const listener = (_event, theme) => callback(theme);
    ipcRenderer.on("reasonix:browser-theme", listener);
    return () => ipcRenderer.removeListener("reasonix:browser-theme", listener);
  },
  onState: (callback) => {
    const listener = (_event, state) => callback(state);
    ipcRenderer.on("reasonix:browser-state", listener);
    return () => ipcRenderer.removeListener("reasonix:browser-state", listener);
  },
});
