"use strict";

const { app, BrowserWindow, clipboard, dialog, ipcMain, Menu, nativeImage, Notification, shell, Tray } = require("electron");
const { spawn } = require("child_process");
const crypto = require("crypto");
const fs = require("fs");
const http = require("http");
const net = require("net");
const path = require("path");
const readline = require("readline");
const { BrowserManager } = require("./browser_manager.cjs");

// Match electron-builder's appId so every native Reasonix window shares one
// Windows taskbar group while still remaining a normal top-level window.
const STUDIO_APP_USER_MODEL_ID = "io.reasonix.studio";

let mainWindow = null;
let sidecar = null;
let controlServer = null;
let manager = null;
let tray = null;
let launchHandshake = null;
let sidecarExit = Promise.resolve();
let shutdownPromise = null;
let quitting = false;

app.on("certificate-error", (event, webContents, url, error, certificate, callback) => {
  if (manager?.challengeCertificate(webContents, url, error, certificate, callback)) {
    event.preventDefault();
    return;
  }
  callback(false);
});

const PREFERENCE_KEYS = new Set(["rx-theme", "rx-contrast", "rx-weight", "rx-browser-width"]);
let preferences = null;

const preferenceFile = () => path.join(app.getPath("userData"), "ui-preferences.json");
const loadPreferences = () => {
  if (preferences) return preferences;
  try {
    const parsed = JSON.parse(fs.readFileSync(preferenceFile(), "utf8"));
    preferences = parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : {};
  } catch {
    preferences = {};
  }
  return preferences;
};
const savePreferences = () => {
  fs.mkdirSync(path.dirname(preferenceFile()), { recursive: true });
  fs.writeFileSync(preferenceFile(), JSON.stringify(loadPreferences(), null, 2), "utf8");
};

const reservePort = () => new Promise((resolve, reject) => {
  const server = net.createServer();
  server.once("error", reject);
  server.listen(0, "127.0.0.1", () => {
    const port = server.address().port;
    server.close((error) => error ? reject(error) : resolve(port));
  });
});

const waitForDebug = async (origin) => {
  let last = null;
  for (let attempt = 0; attempt < 80; attempt += 1) {
    try {
      const response = await fetch(`${origin}/json/version`);
      if (response.ok) return;
      last = new Error(`DevTools endpoint returned ${response.status}`);
    } catch (error) {
      last = error;
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw last || new Error("Electron DevTools endpoint did not start");
};

const readControlBody = async (request) => {
  const chunks = [];
  let size = 0;
  for await (const chunk of request) {
    size += chunk.length;
    if (size > 16 * 1024) throw new Error("control request body is too large");
    chunks.push(chunk);
  }
  if (!size) return {};
  return JSON.parse(Buffer.concat(chunks).toString("utf8"));
};

const startControlServer = (browserManager, token) => new Promise((resolve, reject) => {
  const server = http.createServer(async (request, response) => {
    response.setHeader("content-type", "application/json; charset=utf-8");
    if (request.headers.authorization !== `Bearer ${token}`) {
      response.statusCode = 401;
      response.end(JSON.stringify({ error: "unauthorized" }));
      return;
    }
    if (request.method !== "POST" || !["/create-tab", "/capture-target"].includes(request.url)) {
      response.statusCode = 404;
      response.end(JSON.stringify({ error: "not found" }));
      return;
    }
    try {
      const input = await readControlBody(request);
      if (request.url === "/capture-target") {
        const target = String(input?.target || "");
        if (!target) throw new Error("target is required");
        const data = await browserManager.capture(target);
        response.end(JSON.stringify({ data }));
        return;
      }
      const tab = await browserManager.createTab(
        "about:blank",
        String(input?.scope || ""),
        String(input?.context || "c1"),
        String(input?.storageKey || input?.context || "c1"),
        input?.ignoreHTTPSErrors === true,
      );
      response.end(JSON.stringify({ target: tab.target }));
    } catch (error) {
      response.statusCode = 500;
      response.end(JSON.stringify({ error: error instanceof Error ? error.message : String(error) }));
    }
  });
  server.once("error", reject);
  server.listen(0, "127.0.0.1", () => {
    const address = server.address();
    resolve({ server, origin: `http://127.0.0.1:${address.port}` });
  });
});

const appPaths = () => {
  if (app.isPackaged) {
    return {
      host: path.join(process.resourcesPath, "bin", process.platform === "win32" ? "reasonix-electron-host.exe" : "reasonix-electron-host"),
      assets: path.join(process.resourcesPath, "frontend"),
      icon: path.join(process.resourcesPath, "icons", process.platform === "win32" ? "appicon.ico" : "reasonix-studio.png"),
    };
  }
  const platform = process.platform === "win32" ? "win" : process.platform === "darwin" ? "mac" : "linux";
  const arch = process.arch === "x64" ? "x64" : process.arch;
  return {
    host: process.env.REASONIX_ELECTRON_HOST || path.join(__dirname, "bin", `${platform}-${arch}`, process.platform === "win32" ? "reasonix-electron-host.exe" : "reasonix-electron-host"),
    assets: process.env.REASONIX_ELECTRON_ASSETS || path.resolve(__dirname, "../frontend-next/dist"),
    icon: process.platform === "win32"
      ? path.resolve(__dirname, "../next/build/windows/appicon.ico")
      : path.resolve(__dirname, "../next/build/linux/icons/reasonix-studio.png"),
  };
};

const startSidecar = ({ debugOrigin, controlOrigin, token }) => new Promise((resolve, reject) => {
  const located = appPaths();
  if (!fs.existsSync(located.host)) return reject(new Error(`Reasonix kernel host is missing: ${located.host}`));
  if (!fs.existsSync(path.join(located.assets, "index.html"))) return reject(new Error(`Reasonix frontend is missing: ${located.assets}`));
  const child = spawn(located.host, [
    "--assets", located.assets,
    "--browser-debug", debugOrigin,
    "--browser-control", controlOrigin,
    "--browser-token", token,
  ], { windowsHide: true, stdio: ["ignore", "pipe", "pipe"] });
  sidecar = child;
  sidecarExit = new Promise((resolve) => child.once("exit", resolve));
  child.stderr.on("data", (chunk) => process.stderr.write(chunk));
  child.once("error", reject);
  child.once("exit", (code, signal) => {
    if (!quitting) dialog.showErrorBox("Reasonix kernel stopped", `The kernel process exited (${signal || code}).`);
  });
  const lines = readline.createInterface({ input: child.stdout });
  const timeout = setTimeout(() => reject(new Error("Reasonix kernel did not publish its startup address")), 30000);
  lines.once("line", (line) => {
    clearTimeout(timeout);
    try {
      resolve(JSON.parse(line));
    } catch (error) {
      reject(new Error(`Invalid Reasonix kernel handshake: ${line}`));
    }
  });
});

const showMainWindow = () => {
  if (!mainWindow) return;
  if (mainWindow.isMinimized()) mainWindow.restore();
  mainWindow.show();
  mainWindow.focus();
};

const createTray = () => {
  const iconPath = appPaths().icon;
  if (!fs.existsSync(iconPath)) return;
  const image = nativeImage.createFromPath(iconPath);
  if (image.isEmpty()) return;
  tray = new Tray(image);
  tray.setToolTip("Reasonix Studio");
  tray.setContextMenu(Menu.buildFromTemplate([
    { label: "打开 Reasonix Studio", click: showMainWindow },
    { type: "separator" },
    { label: "退出", click: () => void gracefulQuit() },
  ]));
  tray.on("click", showMainWindow);
};

const currentWindow = (event) => BrowserWindow.fromWebContents(event.sender) || mainWindow;

const wireIPC = () => {
  ipcMain.on("reasonix:preference-get", (event, key) => {
    const name = String(key || "");
    event.returnValue = PREFERENCE_KEYS.has(name) ? String(loadPreferences()[name] ?? "") || null : null;
  });
  ipcMain.handle("reasonix:preference-set", (_event, key, value) => {
    const name = String(key || "");
    if (!PREFERENCE_KEYS.has(name)) throw new Error("unsupported UI preference");
    const next = String(value ?? "");
    const store = loadPreferences();
    if (store[name] === next) return;
    store[name] = next;
    savePreferences();
  });
  ipcMain.handle("reasonix:browser-list", () => manager.list());
  ipcMain.handle("reasonix:browser-activate", (_event, target) => manager.activate(String(target)));
  ipcMain.handle("reasonix:browser-bounds", (_event, bounds) => manager.setBounds(bounds));
  ipcMain.handle("reasonix:browser-hide", () => manager.hide());
  ipcMain.handle("reasonix:browser-navigate", (_event, target, url) => manager.navigate(String(target), String(url)));
  ipcMain.handle("reasonix:browser-trust-certificate", (_event, target) => manager.trustCertificate(String(target)));
  ipcMain.handle("reasonix:browser-back", (_event, target) => manager.back(String(target)));
  ipcMain.handle("reasonix:browser-forward", (_event, target) => manager.forward(String(target)));
  ipcMain.handle("reasonix:browser-reload", (_event, target) => manager.reload(String(target)));
  ipcMain.handle("reasonix:browser-reset-viewport", (_event, target) => manager.resetViewport(String(target)));
  ipcMain.handle("reasonix:browser-popout", (_event, target, number) => manager.popout(String(target), Number(number)));
  ipcMain.handle("reasonix:browser-theme", (_event, target, theme) => manager.theme(String(target), theme));
  ipcMain.handle("reasonix:browser-dock", (_event, target) => manager.dock(String(target)));
  ipcMain.handle("reasonix:browser-devtools", (_event, target) => manager.devtools(String(target)));
  ipcMain.handle("reasonix:pick-workspace", async (event) => {
    const result = await dialog.showOpenDialog(currentWindow(event), { properties: ["openDirectory", "createDirectory"] });
    return result.canceled ? "" : result.filePaths[0] || "";
  });
  ipcMain.handle("reasonix:open-external", async (_event, raw) => {
    const url = new URL(String(raw));
    if (!["http:", "https:", "mailto:"].includes(url.protocol)) throw new Error("Unsupported external URL");
    await shell.openExternal(url.toString());
  });
  ipcMain.handle("reasonix:save-text", async (event, name, content) => {
    if (!String(content).trim()) throw new Error("nothing to save");
    const result = await dialog.showSaveDialog(currentWindow(event), { defaultPath: String(name || "reasonix.txt") });
    if (result.canceled || !result.filePath) return "";
    await fs.promises.writeFile(result.filePath, String(content), "utf8");
    return result.filePath;
  });
  ipcMain.handle("reasonix:save-bytes", async (event, name, content) => {
    const result = await dialog.showSaveDialog(currentWindow(event), { defaultPath: String(name || "reasonix.bin") });
    if (result.canceled || !result.filePath) return "";
    await fs.promises.writeFile(result.filePath, Buffer.from(content));
    return result.filePath;
  });
  ipcMain.handle("reasonix:image-copy", (_event, dataURL) => {
    const image = nativeImage.createFromDataURL(String(dataURL));
    if (image.isEmpty()) return false;
    clipboard.writeImage(image);
    return true;
  });
  ipcMain.handle("reasonix:image-preview", async (event, dataURL) => {
    const source = String(dataURL);
    if (!source.startsWith("data:image/")) return false;
    const preview = new BrowserWindow({
      // The old Windows host used WS_EX_APPWINDOW without an owner: Explorer
      // grouped it under Reasonix, but minimize/restore stayed native. An
      // Electron parent turns it into an owned window and Windows collapses it
      // into a small desktop caption instead of the grouped taskbar thumbnail.
      ...(process.platform === "win32" ? {} : { parent: currentWindow(event) || undefined }),
      width: 960,
      height: 720,
      minWidth: 360,
      minHeight: 260,
      title: "Reasonix Image Preview",
      backgroundColor: "#101319",
      autoHideMenuBar: true,
      show: false,
      skipTaskbar: false,
      minimizable: true,
      webPreferences: { contextIsolation: true, nodeIntegration: false, sandbox: true },
    });
    const html = `<!doctype html><meta charset="utf-8"><meta name="color-scheme" content="dark"><style>html,body{margin:0;width:100%;height:100%;background:#101319;display:grid;place-items:center}img{max-width:100%;max-height:100%;object-fit:contain}</style><img alt="preview" src="${source}">`;
    await preview.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(html)}`);
    preview.show();
    return true;
  });
  ipcMain.handle("reasonix:notify", (_event, title) => {
    if (Notification.isSupported()) {
      const notification = new Notification({ title: "Reasonix Studio", body: String(title || "会话已完成") });
      notification.on("click", () => {
        showMainWindow();
        mainWindow?.flashFrame(false);
      });
      notification.show();
    }
    if (mainWindow && !mainWindow.isFocused()) mainWindow.flashFrame(true);
  });
  ipcMain.handle("reasonix:unread", (_event, count) => {
    const unread = Math.max(0, Number(count) || 0);
    app.setBadgeCount(unread);
    tray?.setToolTip(unread > 0 ? `Reasonix Studio · ${unread} 个任务已完成` : "Reasonix Studio");
    if (unread === 0) mainWindow?.flashFrame(false);
  });
  ipcMain.handle("reasonix:window-minimise", (event) => currentWindow(event)?.minimize());
  ipcMain.handle("reasonix:window-toggle-maximise", (event) => {
    const window = currentWindow(event);
    if (!window) return;
    if (window.isMaximized()) window.unmaximize(); else window.maximize();
  });
  ipcMain.handle("reasonix:window-is-maximised", (event) => !!currentWindow(event)?.isMaximized());
  ipcMain.handle("reasonix:window-close", (event) => currentWindow(event)?.close());
};

const createWindow = async (url) => {
  const windowsFrame = process.platform === "linux";
  const window = new BrowserWindow({
    width: 1440,
    height: 920,
    minWidth: 880,
    minHeight: 620,
    show: false,
    frame: windowsFrame,
    titleBarStyle: process.platform === "darwin" ? "hiddenInset" : "default",
    backgroundColor: "#0b0e13",
    autoHideMenuBar: true,
    webPreferences: {
      preload: path.join(__dirname, "preload.cjs"),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });
  window.webContents.setWindowOpenHandler(({ url: requested }) => {
    if (/^https?:/i.test(requested)) void shell.openExternal(requested);
    return { action: "deny" };
  });
  window.webContents.on("will-navigate", (event, requested) => {
    const current = new URL(url).origin;
    if (new URL(requested).origin !== current) event.preventDefault();
  });
  window.once("ready-to-show", () => window.show());
  window.on("focus", () => window.flashFrame(false));
  window.on("close", (event) => {
    if (quitting) return;
    if (launchHandshake?.closeBehavior === "background" && tray) {
      event.preventDefault();
      window.hide();
      return;
    }
    event.preventDefault();
    void gracefulQuit();
  });
  window.on("closed", () => {
    if (mainWindow === window) mainWindow = null;
  });
  await window.loadURL(url);
  mainWindow = window;
  manager.setMainWindow(window);
};

const forceShutdown = () => {
  manager?.close();
  controlServer?.close();
  tray?.destroy();
  tray = null;
  if (sidecar && !sidecar.killed) sidecar.kill();
};

const gracefulQuit = () => {
  if (shutdownPromise) return shutdownPromise;
  quitting = true;
  shutdownPromise = (async () => {
    if (launchHandshake) {
      const shutdownURL = new URL("/desktop/shutdown", launchHandshake.url);
      try {
        await fetch(shutdownURL, {
          method: "POST",
          headers: { Authorization: `Bearer ${launchHandshake.token}` },
          signal: AbortSignal.timeout(8000),
        });
        await Promise.race([
          sidecarExit,
          new Promise((resolve) => setTimeout(resolve, 8000)),
        ]);
      } catch (error) {
        console.error("Reasonix kernel graceful shutdown failed", error);
      }
    }
    forceShutdown();
    app.quit();
  })();
  return shutdownPromise;
};

async function bootstrap() {
  if (process.platform === "win32") app.setAppUserModelId(STUDIO_APP_USER_MODEL_ID);
  const requestedPort = Number(process.env.REASONIX_ELECTRON_DEBUG_PORT || 0);
  const debugPort = Number.isInteger(requestedPort) && requestedPort > 0 && requestedPort < 65536
    ? requestedPort
    : await reservePort();
  app.commandLine.appendSwitch("remote-debugging-address", "127.0.0.1");
  app.commandLine.appendSwitch("remote-debugging-port", String(debugPort));
  app.commandLine.appendSwitch("disable-features", "CalculateNativeWinOcclusion");
  if (!app.requestSingleInstanceLock()) {
    app.quit();
    return;
  }
  app.on("second-instance", () => {
    if (!mainWindow) return;
    if (mainWindow.isMinimized()) mainWindow.restore();
    mainWindow.show();
    mainWindow.focus();
  });
  await app.whenReady();
  const debugOrigin = `http://127.0.0.1:${debugPort}`;
  await waitForDebug(debugOrigin);
  manager = new BrowserManager(debugOrigin);
  const token = crypto.randomBytes(32).toString("hex");
  const control = await startControlServer(manager, token);
  controlServer = control.server;
  wireIPC();
  const handshake = await startSidecar({ debugOrigin, controlOrigin: control.origin, token });
  launchHandshake = handshake;
  manager.setHub(handshake.url, handshake.token);
  await createWindow(handshake.url);
  createTray();
  app.on("activate", () => {
    if (mainWindow) showMainWindow();
    else void createWindow(handshake.url);
  });
}

app.on("before-quit", (event) => {
  if (quitting) return;
  event.preventDefault();
  void gracefulQuit();
});
app.on("window-all-closed", () => {
  if (process.platform !== "darwin" && !quitting) void gracefulQuit();
});

bootstrap().catch((error) => {
  const message = error instanceof Error ? error.stack || error.message : String(error);
  dialog.showErrorBox("Reasonix Studio could not start", message);
  quitting = true;
  forceShutdown();
  app.quit();
});
