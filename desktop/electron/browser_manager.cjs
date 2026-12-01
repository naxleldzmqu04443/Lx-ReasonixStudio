"use strict";

const { BrowserWindow, WebContentsView, nativeImage } = require("electron");
const crypto = require("crypto");
const path = require("path");
const { CertificatePolicy, installCertificatePolicy } = require("./certificate_policy.cjs");
const { resetBrowserViewport } = require("./browser_hub.cjs");

const POPUP_BAR_HEIGHT = 36;
const POPUP_ERROR_HEIGHT = 36;
const BACKGROUND_CAPTURE_BOUNDS = { x: 0, y: 0, width: 1280, height: 900 };

const BROWSER_ICON = nativeImage.createFromPath(path.join(__dirname, "browser_icon.ico"));

const DEFAULT_THEME = {
  scheme: "dark",
  background: "#0c0e13",
  raised: "#1d222b",
  text: "#c6cede",
  muted: "#9fa7b3",
  border: "#292f39",
  accent: "#dda144",
};

const themeFor = (raw) => {
  const next = { ...DEFAULT_THEME, scheme: raw?.scheme === "light" ? "light" : "dark" };
  for (const key of ["background", "raised", "text", "muted", "border", "accent"]) {
    const value = String(raw?.[key] || "").trim();
    if (value && value.length <= 96) next[key] = value;
  }
  return next;
};

const partitionFor = (scope, context = "c1") => {
  const storageScope = context && context !== "c1" ? `${scope}\u0000${context}` : scope;
  if (!storageScope) return "persist:reasonix-browser";
  const key = crypto.createHash("sha256").update(storageScope).digest("hex").slice(0, 24);
  // No persist: prefix: a conversation gets a private in-memory cookie and
  // storage jar which disappears with the app instead of leaking to a later
  // conversation that happens to reuse the same runtime number.
  return `reasonix-browser-${key}`;
};

const safeBounds = (value) => ({
  x: Math.max(0, Math.round(Number(value?.x) || 0)),
  y: Math.max(0, Math.round(Number(value?.y) || 0)),
  width: Math.max(1, Math.round(Number(value?.width) || 1)),
  height: Math.max(1, Math.round(Number(value?.height) || 1)),
});

class BrowserManager {
  constructor(debugOrigin) {
    this.debugOrigin = debugOrigin;
    this.mainWindow = null;
    this.tabs = new Map();
    this.nextNumberByScope = new Map();
    this.active = "";
    this.visibleScope = "";
    this.bounds = { x: 0, y: 0, width: 1, height: 1 };
    this.dockVisible = false;
    this.captureWindow = null;
    this.captureTail = Promise.resolve();
    this.certificatePolicies = new Map();
    this.hubURL = "";
    this.hubToken = "";
  }

  setMainWindow(window) {
    this.mainWindow = window;
    this.layout();
  }

  setHub(url, token) {
    this.hubURL = String(url || "");
    this.hubToken = String(token || "");
  }

  async createTab(rawURL = "about:blank", rawScope = "", rawContext = "c1", rawStorageKey = "", ignoreHTTPSErrors = false) {
    const scope = String(rawScope || "");
    const context = String(rawContext || "c1");
    const storageKey = String(rawStorageKey || context);
    const partition = partitionFor(scope, storageKey);
    const view = new WebContentsView({
      webPreferences: {
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: true,
        spellcheck: true,
        partition,
      },
    });
    const certificatePolicy = this.certificatePolicy(view.webContents.session, partition, ignoreHTTPSErrors);
    view.setBackgroundColor(DEFAULT_THEME.background);
    view.webContents.setWindowOpenHandler(({ url }) => {
      void this.createTab(url, scope, context, storageKey, ignoreHTTPSErrors).catch(() => {});
      return { action: "deny" };
    });
    view.webContents.on("will-navigate", (_event, url) => {
      if (!/^(https?|file|about):/i.test(url)) _event.preventDefault();
    });

    // A private marker identifies this WebContents among every page target and
    // also starts its renderer before Go sends Page.enable.
    const marker = `about:blank#reasonix-${crypto.randomUUID()}`;
    await view.webContents.loadURL(marker);
    const target = await this.targetID(view, marker);
    const number = (this.nextNumberByScope.get(scope) || 0) + 1;
    this.nextNumberByScope.set(scope, number);
    const tab = { target, scope, context, storageKey, ignoreHTTPSErrors, certificatePolicy, certificateError: null, certificateChallenge: null, view, owner: null, popout: null, number, title: "", url: "about:blank", loading: false, theme: { ...DEFAULT_THEME } };
    this.tabs.set(target, tab);
    const changed = () => this.changed(tab);
    view.webContents.on("page-title-updated", changed);
    view.webContents.on("did-navigate", (_event, url) => {
      if (!String(url).startsWith("chrome-error://")) tab.certificateError = null;
      changed();
    });
    view.webContents.on("did-navigate-in-page", changed);
    view.webContents.on("did-start-loading", changed);
    view.webContents.on("did-stop-loading", changed);
    view.webContents.on("did-fail-load", (_event, errorCode, errorDescription, validatedURL, isMainFrame) => {
      if (isMainFrame && errorCode <= -200 && errorCode >= -299 && /^https:/i.test(validatedURL)) {
        tab.certificateError = { url: validatedURL, code: errorDescription || `Certificate error ${errorCode}` };
        changed();
      }
    });
    view.webContents.on("destroyed", () => {
      if (tab.certificateChallenge) {
        clearTimeout(tab.certificateChallenge.timer);
        tab.certificateChallenge.callback(false);
        tab.certificateChallenge = null;
      }
      if (tab.popout && !tab.popout.isDestroyed()) {
        tab.popout.removeAllListeners("close");
        tab.popout.destroy();
      }
      this.tabs.delete(target);
      if (![...this.tabs.values()].some((candidate) => candidate.scope === scope)) {
        this.nextNumberByScope.delete(scope);
      }
      if (this.active === target) {
        this.active = "";
        this.visibleScope = "";
      }
      this.layout();
      this.emit();
    });
    // A background conversation may create a target while the person is
    // watching another one. It can never replace the visible target. A popup
    // from the currently visible scope may still become active immediately.
    if (!this.active || (this.dockVisible && scope && scope === this.visibleScope)) {
      this.active = target;
      this.visibleScope = scope;
    }
    // A newly constructed WebContents has a target before its renderer exists.
    // Commit even about:blank before Go attaches; Page.enable otherwise waits
    // forever on a target whose renderer was never started.
    await view.webContents.loadURL(rawURL || "about:blank");
    this.layout();
    this.emit();
    return this.describe(tab);
  }

  async targetID(view, marker) {
    for (let attempt = 0; attempt < 100; attempt += 1) {
      const targets = await this.debugTargets();
      const target = targets.find((candidate) => candidate.type === "page" && candidate.url === marker);
      if (target?.id) return target.id;
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
    view.webContents.close();
    throw new Error("Electron did not publish the browser tab's DevTools target");
  }

  certificatePolicy(session, partition, allowAll) {
    let policy = this.certificatePolicies.get(partition);
    if (policy) {
      if (allowAll) policy.allowAll = true;
      return policy;
    }
    policy = new CertificatePolicy(allowAll);
    installCertificatePolicy(session, policy);
    this.certificatePolicies.set(partition, policy);
    return policy;
  }

  async debugTargets() {
    const response = await fetch(`${this.debugOrigin}/json/list`);
    if (!response.ok) throw new Error(`Electron DevTools target list returned ${response.status}`);
    return await response.json();
  }

  changed(tab) {
    if (tab.view.webContents.isDestroyed()) return;
    tab.title = tab.view.webContents.getTitle();
    tab.url = tab.view.webContents.getURL() || "about:blank";
    tab.loading = tab.view.webContents.isLoading();
    if (tab.popout && !tab.popout.isDestroyed()) this.layoutPopout(tab);
    this.emit();
  }

  layoutPopout(tab) {
    const [width, height] = tab.popout.getContentSize();
    const top = POPUP_BAR_HEIGHT + (tab.certificateError ? POPUP_ERROR_HEIGHT : 0);
    tab.view.setBounds({ x: 0, y: top, width, height: Math.max(1, height - top) });
    tab.view.setVisible(true);
  }

  describe(tab) {
    this.changedFields(tab);
    return {
      target: tab.target,
      title: tab.title,
      url: tab.url,
      loading: tab.loading,
      active: tab.target === this.active,
      docked: tab.owner === "dock" && this.dockVisible,
      poppedOut: !!tab.popout,
      number: tab.number,
      scope: tab.scope,
      context: tab.context,
      certificateError: tab.certificateError,
    };
  }

  changedFields(tab) {
    if (tab.view.webContents.isDestroyed()) return;
    tab.title = tab.view.webContents.getTitle();
    tab.url = tab.view.webContents.getURL() || "about:blank";
    tab.loading = tab.view.webContents.isLoading();
  }

  list() {
    return [...this.tabs.values()].map((tab) => this.describe(tab));
  }

  activate(target) {
    const tab = this.tabs.get(target);
    if (!tab) return false;
    this.active = target;
    this.visibleScope = tab.scope;
    this.layout();
    this.emit();
    return true;
  }

  setBounds(bounds) {
    this.bounds = safeBounds(bounds);
    this.dockVisible = true;
    this.layout();
  }

  hide() {
    this.dockVisible = false;
    this.visibleScope = "";
    for (const tab of this.tabs.values()) {
      if (tab.owner === "dock") this.detach(tab);
    }
    this.emit();
  }

  layout() {
    if (!this.mainWindow || this.mainWindow.isDestroyed()) return;
    for (const tab of this.tabs.values()) {
      if (tab.popout) continue;
      if (this.dockVisible && tab.target === this.active) {
        this.attach(this.mainWindow, tab, "dock");
        tab.view.setBounds(this.bounds);
        tab.view.setVisible(true);
      } else if (tab.owner === "dock") {
        this.detach(tab);
      }
    }
  }

  attach(window, tab, owner) {
    if (tab.owner === owner) return;
    this.detach(tab);
    window.contentView.addChildView(tab.view);
    tab.owner = owner;
  }

  detach(tab) {
    if (!tab.owner) return;
    const window = tab.owner === "dock" ? this.mainWindow : tab.owner === "capture" ? this.captureWindow : tab.popout;
    try {
      if (window && !window.isDestroyed()) window.contentView.removeChildView(tab.view);
    } catch {}
    tab.owner = null;
    tab.view.setVisible(false);
  }

  async navigate(target, url) {
    const tab = this.require(target);
    await tab.view.webContents.loadURL(url);
    this.activate(target);
    return this.describe(tab);
  }

  async trustCertificate(target) {
    const tab = this.require(target);
    const failure = tab.certificateError;
    if (!failure) throw new Error("This tab has no certificate error to continue past");
    // Treat the explicit Continue action like Playwright's
    // ignoreHTTPSErrors option for this tab. Trusting only the main document's
    // certificate leaves XHR, images and scripts on other self-signed hosts
    // broken and can prompt repeatedly during one page load. Keeping this flag
    // on the tab avoids weakening sibling tabs that share its cookie session.
    tab.ignoreHTTPSErrors = true;
    tab.certificateError = null;
    if (tab.certificateChallenge) {
      const challenge = tab.certificateChallenge;
      tab.certificateChallenge = null;
      clearTimeout(challenge.timer);
      challenge.callback(true);
      this.emit();
      return this.describe(tab);
    }
    const session = tab.view.webContents.session;
    installCertificatePolicy(session, tab.certificatePolicy);
    await session.closeAllConnections();
    await tab.view.webContents.loadURL(failure.url);
    this.activate(target);
    return this.describe(tab);
  }

  challengeCertificate(webContents, url, error, certificate, callback) {
    const tab = [...this.tabs.values()].find((candidate) => candidate.view.webContents === webContents);
    if (!tab) return false;
    if (tab.ignoreHTTPSErrors) {
      callback(true);
      return true;
    }
    let host = "";
    try { host = new URL(url).hostname; } catch { return false; }
    tab.certificatePolicy.observe({ hostname: host, certificate });
    if (tab.certificateChallenge) {
      clearTimeout(tab.certificateChallenge.timer);
      tab.certificateChallenge.callback(false);
    }
    const timer = setTimeout(() => {
      if (!tab.certificateChallenge || tab.certificateChallenge.callback !== callback) return;
      tab.certificateChallenge = null;
      callback(false);
      this.emit();
    }, 30_000);
    timer.unref?.();
    tab.certificateChallenge = { callback, timer };
    tab.certificateError = { url, code: error || "Certificate error" };
    this.emit();
    return true;
  }

  back(target) {
    const wc = this.require(target).view.webContents;
    if (wc.navigationHistory.canGoBack()) wc.navigationHistory.goBack();
  }

  forward(target) {
    const wc = this.require(target).view.webContents;
    if (wc.navigationHistory.canGoForward()) wc.navigationHistory.goForward();
  }

  reload(target) { this.require(target).view.webContents.reload(); }

  async resetViewport(target) {
    this.require(target);
    if (!this.hubURL || !this.hubToken) throw new Error("Reasonix browser runtime is unavailable");
    await resetBrowserViewport(this.hubURL, this.hubToken, target);
  }

  capture(target) {
    const run = () => this.captureNow(target);
    // One WebContentsView can have only one native parent. Serialize background
    // captures so two conversations never race through the shared capture host.
    const result = this.captureTail.then(run, run);
    this.captureTail = result.catch(() => {});
    return result;
  }

  ensureCaptureWindow() {
    if (this.captureWindow && !this.captureWindow.isDestroyed()) return this.captureWindow;
    const host = new BrowserWindow({
      ...BACKGROUND_CAPTURE_BOUNDS,
      x: -32000,
      y: -32000,
      show: false,
      frame: false,
      skipTaskbar: true,
      focusable: false,
      autoHideMenuBar: true,
      backgroundColor: DEFAULT_THEME.background,
      webPreferences: {
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: true,
        backgroundThrottling: false,
      },
    });
    host.on("closed", () => {
      if (this.captureWindow === host) this.captureWindow = null;
    });
    this.captureWindow = host;
    return host;
  }

  async captureNow(target) {
    const tab = this.require(target);
    if (tab.owner) {
      const image = await tab.view.webContents.capturePage(undefined, { stayHidden: true, stayAwake: false });
      if (image.isEmpty()) throw new Error("Electron returned an empty browser capture");
      return image.toJPEG(80).toString("base64");
    }
    const host = this.ensureCaptureWindow();
    try {
      this.attach(host, tab, "capture");
      tab.view.setBounds(BACKGROUND_CAPTURE_BOUNDS);
      tab.view.setVisible(true);
      // This is a real compositor surface, but it remains off-screen,
      // unfocused and absent from the taskbar.
      host.showInactive();
      await new Promise((resolve) => setTimeout(resolve, 50));
      const image = await tab.view.webContents.capturePage(undefined, { stayHidden: false, stayAwake: false });
      if (image.isEmpty()) throw new Error("Electron returned an empty browser capture");
      return image.toJPEG(80).toString("base64");
    } finally {
      this.detach(tab);
      if (!host.isDestroyed()) host.hide();
    }
  }

  devtools(target) {
    const wc = this.require(target).view.webContents;
    if (wc.isDevToolsOpened()) wc.closeDevTools();
    else wc.openDevTools({ mode: "right", activate: true });
  }

  theme(target, rawTheme) {
    const tab = this.require(target);
    tab.theme = themeFor(rawTheme);
    tab.view.setBackgroundColor(tab.theme.background);
    if (tab.popout && !tab.popout.isDestroyed()) {
      tab.popout.setBackgroundColor(tab.theme.background);
      tab.popout.webContents.send("reasonix:browser-theme", tab.theme);
    }
  }

  async popout(target, number) {
    const tab = this.require(target);
    if (Number.isInteger(number) && number > 0) tab.number = number;
    if (tab.popout && !tab.popout.isDestroyed()) {
      tab.popout.focus();
      return;
    }
    this.detach(tab);
    const popup = new BrowserWindow({
      width: 1120,
      height: 760,
      minWidth: 480,
      minHeight: 320,
      title: tab.title || "Reasonix Browser",
      backgroundColor: tab.theme.background,
      icon: BROWSER_ICON,
      autoHideMenuBar: true,
      show: false,
      webPreferences: {
        preload: path.join(__dirname, "browser_popup_preload.cjs"),
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: true,
        additionalArguments: [`--reasonix-browser-target=${target}`],
      },
    });
    tab.popout = popup;
    const layout = () => this.layoutPopout(tab);
    popup.on("resize", layout);
    popup.on("close", (event) => {
      if (!tab.popout) return;
      event.preventDefault();
      this.returnToDock(tab);
    });
    popup.on("closed", () => {
      if (tab.popout === popup) tab.popout = null;
    });
    await popup.loadFile(path.join(__dirname, "browser_popup.html"));
    popup.webContents.send("reasonix:browser-theme", tab.theme);
    this.attach(popup, tab, "popout");
    layout();
    popup.show();
    popup.focus();
    this.emit();
  }

  dock(target) {
    this.returnToDock(this.require(target));
  }

  returnToDock(tab) {
    const popup = tab.popout;
    if (!popup) return;
    this.detach(tab);
    tab.popout = null;
    popup.removeAllListeners("close");
    popup.destroy();
    this.layout();
    this.emit();
  }

  require(target) {
    const tab = this.tabs.get(target);
    if (!tab || tab.view.webContents.isDestroyed()) throw new Error("Browser tab is no longer available");
    return tab;
  }

  emit() {
    if (!this.mainWindow || this.mainWindow.isDestroyed()) return;
    const state = this.list();
    this.mainWindow.webContents.send("reasonix:browser-state", state);
    for (const tab of this.tabs.values()) {
      if (tab.popout && !tab.popout.isDestroyed()) {
        tab.popout.webContents.send("reasonix:browser-state", state);
      }
    }
  }

  close() {
    for (const tab of this.tabs.values()) {
      if (tab.certificateChallenge) {
        clearTimeout(tab.certificateChallenge.timer);
        tab.certificateChallenge.callback(false);
        tab.certificateChallenge = null;
      }
      if (tab.popout && !tab.popout.isDestroyed()) {
        tab.popout.removeAllListeners("close");
        tab.popout.destroy();
      }
      if (!tab.view.webContents.isDestroyed()) tab.view.webContents.close();
    }
    this.tabs.clear();
    if (this.captureWindow && !this.captureWindow.isDestroyed()) {
      this.captureWindow.removeAllListeners("close");
      this.captureWindow.destroy();
    }
    this.captureWindow = null;
  }
}

module.exports = { BrowserManager };
