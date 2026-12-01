"use strict";

const WebSocket = require("ws");

const port = Number(process.env.REASONIX_ELECTRON_DEBUG_PORT || 0);
if (!port) throw new Error("REASONIX_ELECTRON_DEBUG_PORT is required");

const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function pageTarget() {
  for (let attempt = 0; attempt < 80; attempt += 1) {
    try {
      const pages = await fetch(`http://127.0.0.1:${port}/json/list`).then((response) => response.json());
      const target = pages.find((page) => page.type === "page" && /^http:\/\/127\.0\.0\.1:/.test(page.url) && !page.url.includes("?token="));
      if (target?.webSocketDebuggerUrl) return target;
    } catch {}
    await delay(100);
  }
  throw new Error("Reasonix renderer target did not appear");
}

async function evaluate(target, expression) {
  const socket = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    socket.once("open", resolve);
    socket.once("error", reject);
  });
  const id = 1;
  const result = await new Promise((resolve, reject) => {
    socket.on("message", (raw) => {
      const message = JSON.parse(String(raw));
      if (message.id !== id) return;
      if (message.error) reject(new Error(message.error.message));
      else resolve(message.result);
    });
    socket.send(JSON.stringify({
      id,
      method: "Runtime.evaluate",
      params: { expression, awaitPromise: true, returnByValue: true },
    }));
  });
  socket.close();
  if (result.exceptionDetails) throw new Error(result.exceptionDetails.text || "renderer evaluation failed");
  return result.result.value;
}

async function main() {
  const target = await pageTarget();
  const result = await evaluate(target, `(async () => {
    const runtimes = await fetch('/runtimes').then(r => r.json());
    const runtime = (runtimes.runtimes || runtimes)[0];
    const id = runtime.id || runtime.runtimeId;
    const opened = await fetch('/rt/' + id + '/browser/open', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ url: 'about:blank', newTab: true })
    }).then(async r => ({ ok: r.ok, body: await r.json() }));
    const browser = window.reasonixElectron.browser;
    const nativeTabs = await browser.list();
    const target = opened.body?.tab?.target;
    let concurrency = null;
    if (target) {
      let browserButton = null;
      for (let attempt = 0; attempt < 80 && !browserButton; attempt += 1) {
        browserButton = document.querySelector('.qtools button[aria-label="打开内置浏览器"]');
        if (!browserButton) await new Promise(resolve => setTimeout(resolve, 50));
      }
      if (!browserButton) throw new Error('browser toolbar button did not appear');
      browserButton.click();
      for (let attempt = 0; attempt < 40 && !document.querySelector('.browser-dock'); attempt += 1) {
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      if (!document.querySelector('.browser-dock')) throw new Error('browser panel did not open');
      const dock = document.querySelector('.browser-dock');
      const dockStyle = getComputedStyle(dock);
      if (dockStyle.borderRightWidth !== '1px' || dockStyle.borderRightColor !== dockStyle.borderLeftColor) {
        throw new Error('browser divider did not match its left edge: ' + JSON.stringify({
          left: dockStyle.borderLeftColor,
          right: dockStyle.borderRightColor,
          width: dockStyle.borderRightWidth,
        }));
      }
      const resizeHandle = document.querySelector('.browser-resize');
      if (!resizeHandle) throw new Error('browser resize handle did not appear');
      const resizeStyle = getComputedStyle(resizeHandle);
      const safeArea = getComputedStyle(document.documentElement).getPropertyValue('--browser-safe').trim();
      if (resizeStyle.width !== '20px' || resizeStyle.left !== '-10px' || safeArea !== '7%') {
        throw new Error('browser resize or safe area did not apply: ' + JSON.stringify({
          width: resizeStyle.width, left: resizeStyle.left, safeArea,
        }));
      }
      const minimize = document.querySelector('.browser-icon-btn[aria-label="最小化浏览器"]');
      if (!minimize) throw new Error('browser minimize button did not appear');
      minimize.click();
      for (let attempt = 0; attempt < 40 && !document.querySelector('.browser-restore'); attempt += 1) {
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      const restore = document.querySelector('.browser-restore');
      if (!restore) throw new Error('browser restore button did not appear');
      const hiddenCapture = await fetch('/rt/' + id + '/browser/screenshot?tab=' + encodeURIComponent(opened.body.tab.id))
        .then(async r => ({ ok: r.ok, body: await r.json() }));
      if (!hiddenCapture.ok || !String(hiddenCapture.body?.image || '').startsWith('data:image/')) {
        throw new Error('hidden browser tab could not be captured: ' + JSON.stringify(hiddenCapture.body));
      }
      const restoreStyle = getComputedStyle(restore);
      const restoreBox = restore.getBoundingClientRect();
      const mainBox = document.querySelector('.main').getBoundingClientRect();
      const restoreTop = Math.round(restoreBox.top - mainBox.top);
      if (restoreStyle.top !== '16px' || restoreTop !== 16) {
        throw new Error('browser restore button did not move to the top: ' + JSON.stringify({
          top: restoreStyle.top, offsetTop: restoreTop,
        }));
      }
      restore.click();
      for (let attempt = 0; attempt < 40 && !document.querySelector('.browser-dock'); attempt += 1) {
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      if (!document.querySelector('.browser-dock')) throw new Error('browser panel did not restore');
      await browser.activate(target);
      dispatchEvent(new KeyboardEvent('keydown', { key: ',', ctrlKey: true, bubbles: true }));
      for (let attempt = 0; attempt < 40 && !document.querySelector('.prefs'); attempt += 1) {
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      if (!document.querySelector('.prefs')) throw new Error('settings did not open');
      if ((await browser.list()).some(tab => tab.target === target && tab.docked)) {
        throw new Error('native browser stayed above settings');
      }
      const back = document.querySelector('.prefs .back');
      if (!back) throw new Error('settings back button did not appear');
      back.click();
      for (let attempt = 0; attempt < 40; attempt += 1) {
        if (!document.querySelector('.prefs') && (await browser.list()).some(tab => tab.target === target && tab.docked)) break;
        await new Promise(resolve => setTimeout(resolve, 50));
      }
      const afterSettings = await browser.list();
      if (!afterSettings.some(tab => tab.target === target && tab.docked)) {
        const canvas = document.querySelector('.browser-canvas-native')?.getBoundingClientRect();
        if (canvas) await browser.bounds({ x: canvas.x, y: canvas.y, width: canvas.width, height: canvas.height });
        throw new Error('native browser did not return after settings closed: ' + JSON.stringify({ prefs: !!document.querySelector('.prefs'), dock: !!document.querySelector('.browser-dock'), canvas: canvas && { x: canvas.x, y: canvas.y, width: canvas.width, height: canvas.height }, tabs: afterSettings, afterManualBounds: await browser.list() }));
      }
      const secondCreated = await fetch('/runtimes', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ root: runtime.root })
      }).then(async r => ({ ok: r.ok, body: await r.json() }));
      if (!secondCreated.ok) throw new Error('second runtime failed: ' + JSON.stringify(secondCreated.body));
      const secondID = secondCreated.body.id || secondCreated.body.runtimeId;
      const secondOpened = await fetch('/rt/' + secondID + '/browser/open', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ url: 'about:blank', newTab: true })
      }).then(async r => ({ ok: r.ok, body: await r.json() }));
      if (!secondOpened.ok) throw new Error('second browser failed: ' + JSON.stringify(secondOpened.body));
      await new Promise(resolve => setTimeout(resolve, 120));
      const secondTarget = secondOpened.body?.tab?.target;
      const concurrentTabs = await browser.list();
      const firstNative = concurrentTabs.find(tab => tab.target === target);
      const secondNative = concurrentTabs.find(tab => tab.target === secondTarget);
      if (!firstNative?.active || secondNative?.active) {
        throw new Error('background runtime stole the visible browser: ' + JSON.stringify(concurrentTabs));
      }
      if (!firstNative.scope || !secondNative?.scope || firstNative.scope === secondNative.scope) {
        throw new Error('runtime browser scopes were not isolated: ' + JSON.stringify(concurrentTabs));
      }
      const closed = await fetch('/runtimes/' + secondID + '/close', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: '{}'
      });
      if (!closed.ok) throw new Error('second runtime close failed: ' + closed.status);
      await new Promise(resolve => setTimeout(resolve, 180));
      const afterClose = await browser.list();
      if (!afterClose.some(tab => tab.target === target && tab.active) || afterClose.some(tab => tab.target === secondTarget)) {
        throw new Error('closing one runtime damaged another browser: ' + JSON.stringify(afterClose));
      }
      concurrency = { firstScope: firstNative.scope, secondScope: secondNative.scope };
      await browser.theme(target, {
        scheme: 'light', background: '#fafbfd', raised: '#edf0f4', text: '#2c333e',
        muted: '#484f58', border: '#dbe0e7', accent: '#a7690c'
      });
      await browser.popout(target, 1);
      await new Promise(resolve => setTimeout(resolve, 120));
      const popped = await browser.list();
      if (!popped.some(tab => tab.target === target && tab.poppedOut && tab.number === 1)) {
        throw new Error('tab did not move into the numbered popout');
      }
      await browser.dock(target);
      await new Promise(resolve => setTimeout(resolve, 80));
      const docked = await browser.list();
      if (!docked.some(tab => tab.target === target && !tab.poppedOut)) {
        throw new Error('tab did not return to the dock');
      }
      await browser.devtools(target);
      await new Promise(resolve => setTimeout(resolve, 80));
      await browser.devtools(target);
    }
    if (opened.body?.tab?.id) {
      await fetch('/rt/' + id + '/browser/close', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ tab: opened.body.tab.id })
      });
      await new Promise(resolve => setTimeout(resolve, 220));
      if (document.querySelector('.browser-dock')) throw new Error('last tab close did not close the browser panel');
      if ((await browser.list()).some(tab => tab.target === target)) throw new Error('last tab was recreated after close');
      const reopened = await fetch('/rt/' + id + '/browser/open', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ url: 'about:blank', newTab: true })
      }).then(async r => ({ ok: r.ok, body: await r.json() }));
      if (!reopened.ok) throw new Error('browser reopen failed: ' + JSON.stringify(reopened.body));
      await new Promise(resolve => setTimeout(resolve, 180));
      const reopenedTarget = reopened.body?.tab?.target;
      const reopenedNative = (await browser.list()).find(tab => tab.target === reopenedTarget);
      if (reopenedNative?.number !== 1) {
        throw new Error('visible tab numbering did not reset after all tabs closed: ' + JSON.stringify(reopenedNative));
      }
      await fetch('/rt/' + id + '/browser/close', {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ tab: reopened.body?.tab?.id })
      });
    }
    setTimeout(() => window.go.main.App.CloseWindow(), 100);
    return { opened, nativeTabs, concurrency };
  })()`);
  if (!result.opened.ok) throw new Error(`browser/open failed: ${JSON.stringify(result.opened.body)}`);
  const targetID = result.opened.body?.tab?.target;
  if (!targetID || !result.nativeTabs.some((tab) => tab.target === targetID)) {
    throw new Error(`native and agent tabs did not match: ${JSON.stringify(result)}`);
  }
  process.stdout.write(`shared browser target ${targetID}\n`);
  process.stdout.write(`isolated browser scopes ${result.concurrency.firstScope} / ${result.concurrency.secondScope}\n`);
}

main().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
