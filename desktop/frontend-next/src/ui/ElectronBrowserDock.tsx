import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type FormEvent, type PointerEvent } from "react";
import { t } from "../i18n";
import { electronBrowser, type ElectronBrowserTheme } from "../port/electron";
import type { AgentPort, BrowserTab } from "../port/port";
import type { BrowserDockMode } from "./BrowserDock";

interface Props {
  port: AgentPort;
  mode: BrowserDockMode;
  suspended?: boolean;
  onMode: (mode: BrowserDockMode) => void;
  onMinimize: () => void;
  onClose: () => void;
  sideOpen: boolean;
  onSideToggle: () => void;
  width: number;
  onWidth: (width: number) => void;
}

type DockTab = BrowserTab & { poppedOut?: boolean; number?: number; certificateError?: { url: string; code: string } };

function address(raw: string): string {
  const value = raw.trim();
  if (!value) return "about:blank";
  if (/^[a-z][a-z\d+.-]*:/i.test(value)) return value;
  if (/^(localhost|127\.0\.0\.1|\[::1\]|\d{1,3}(\.\d{1,3}){3})(:\d+)?(\/|$)/i.test(value)) return `http://${value}`;
  return `https://${value}`;
}

function browserTheme(): ElectronBrowserTheme {
  const style = getComputedStyle(document.documentElement);
  const read = (name: string, fallback: string) => style.getPropertyValue(name).trim() || fallback;
  const explicit = document.documentElement.dataset.theme;
  const dark = explicit === "dark" || (explicit !== "light" && matchMedia("(prefers-color-scheme: dark)").matches);
  return {
    scheme: dark ? "dark" : "light",
    background: read("--surface", dark ? "#0c0e13" : "#fafbfd"),
    raised: read("--overlay", dark ? "#1d222b" : "#edf0f4"),
    text: read("--text", dark ? "#c6cede" : "#2c333e"),
    muted: read("--muted", dark ? "#9fa7b3" : "#484f58"),
    border: read("--border", dark ? "#292f39" : "#dbe0e7"),
    accent: read("--accent", dark ? "#dda144" : "#a7690c"),
  };
}

export function ElectronBrowserDock({ port, mode, suspended = false, onMode, onMinimize, onClose, sideOpen, onSideToggle, width, onWidth }: Props) {
  const bridge = electronBrowser();
  const [tabs, setTabs] = useState<DockTab[]>([]);
  const [url, setURL] = useState("about:blank");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const canvas = useRef<HTMLDivElement>(null);
  const tabsRef = useRef<DockTab[]>([]);
  const opening = useRef(false);
  const closingPanel = useRef(false);
  const sawTab = useRef(false);
  const emptyRefreshes = useRef(0);
  const placeTimer = useRef(0);
  const resizing = useRef<{ x: number; width: number } | null>(null);
  const active = useMemo(() => tabs.find((tab) => tab.active) ?? tabs[0], [tabs]);

  const placeNative = useCallback((target: string | undefined, poppedOut: boolean | undefined) => {
    window.clearTimeout(placeTimer.current);
    if (suspended) {
      void bridge?.hide();
      return;
    }
    if (!bridge || !target || poppedOut) return;
    placeTimer.current = window.setTimeout(() => {
      const box = canvas.current?.getBoundingClientRect();
      if (!box || box.width < 1 || box.height < 1) return;
      void bridge.bounds({ x: box.left, y: box.top, width: box.width, height: box.height });
    }, 0);
  }, [bridge, suspended]);

  useEffect(() => () => window.clearTimeout(placeTimer.current), []);

  const refresh = useCallback(async () => {
    if (!port.browserTabs) return [];
    const [browserTabs, nativeTabs] = await Promise.all([
      port.browserTabs(),
      bridge?.list() ?? Promise.resolve([]),
    ]);
    const nativeByTarget = new Map(nativeTabs.map((tab) => [tab.target, tab]));
    const next = browserTabs.map((tab) => {
      const native = nativeByTarget.get(tab.target);
      return { ...tab, poppedOut: native?.poppedOut ?? false, number: native?.number, certificateError: native?.certificateError };
    });
    if (next.length > 0) {
      sawTab.current = true;
      emptyRefreshes.current = 0;
    }
    else if (sawTab.current && !closingPanel.current) {
      emptyRefreshes.current++;
      if (emptyRefreshes.current < 2) return tabsRef.current;
      closingPanel.current = true;
      await bridge?.hide();
      onClose();
    }
    tabsRef.current = next;
    setTabs(next);
    const selected = next.find((tab) => tab.active) ?? next[0];
    const nativeSelected = selected?.target ? nativeByTarget.get(selected.target) : undefined;
    if (selected?.target && !nativeSelected?.active) await bridge?.activate(selected.target);
    placeNative(selected?.target, selected?.poppedOut);
    return next;
  }, [bridge, onClose, placeNative, port]);

  const open = useCallback(async (raw = "about:blank", newTab = true) => {
    if (!port.browserOpen || opening.current) return;
    opening.current = true;
    setBusy(true);
    setError("");
    try {
      const tab = await port.browserOpen(address(raw), newTab ? "" : active?.id ?? "", newTab);
      if (tab.target) await bridge?.activate(tab.target);
      await refresh();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      opening.current = false;
      setBusy(false);
    }
  }, [active?.id, bridge, port, refresh]);

  useEffect(() => {
    let live = true;
    void refresh().then((found) => {
      if (live && !closingPanel.current && found.length === 0) void open("about:blank", true);
    }).catch((reason) => live && setError(reason instanceof Error ? reason.message : String(reason)));
    const unsubscribe = bridge?.onState(() => void refresh().catch(() => {}));
    const timer = window.setInterval(() => void refresh().catch(() => {}), 1500);
    return () => {
      live = false;
      unsubscribe?.();
      window.clearInterval(timer);
    };
  }, [bridge, open, refresh]);

  useEffect(() => {
    if (active?.certificateError?.url) setURL(active.certificateError.url);
    else if (active?.url) setURL(active.url);
  }, [active?.certificateError?.url, active?.id, active?.url]);

  useEffect(() => {
    if (!bridge || !active?.target) return;
    const sync = () => void bridge.theme(active.target, browserTheme()).catch(() => {});
    const observer = new MutationObserver(sync);
    const media = matchMedia("(prefers-color-scheme: dark)");
    observer.observe(document.documentElement, { attributes: true });
    media.addEventListener("change", sync);
    sync();
    return () => {
      observer.disconnect();
      media.removeEventListener("change", sync);
    };
  }, [active?.target, bridge]);

  useLayoutEffect(() => {
    const node = canvas.current;
    if (!node || !bridge || !active?.target) return;
    if (suspended) {
      void bridge.hide();
      return;
    }
    if (active.poppedOut) {
      void bridge.hide();
      return;
    }
    let frame = 0;
    let retry = 0;
    const place = () => {
      window.cancelAnimationFrame(frame);
      frame = window.requestAnimationFrame(() => {
        const box = node.getBoundingClientRect();
        if (box.width < 1 || box.height < 1) {
          window.clearTimeout(retry);
          retry = window.setTimeout(place, 60);
          return;
        }
        const left = Math.round(box.left);
        const top = Math.round(box.top);
        const right = Math.max(left + 1, Math.round(box.right) - 1);
        const bottom = Math.max(top + 1, Math.round(box.bottom));
        void bridge.bounds({ x: left, y: top, width: right - left, height: bottom - top });
      });
    };
    const resize = new ResizeObserver(place);
    resize.observe(node);
    addEventListener("resize", place);
    addEventListener("scroll", place, true);
    void bridge.activate(active.target).then(place);
    place();
    return () => {
      window.cancelAnimationFrame(frame);
      window.clearTimeout(retry);
      resize.disconnect();
      removeEventListener("resize", place);
      removeEventListener("scroll", place, true);
      void bridge.hide();
    };
  }, [active?.poppedOut, active?.target, bridge, mode, suspended]);

  const navigate = (event: FormEvent) => {
    event.preventDefault();
    void open(url, !active);
  };

  const resetViewport = async () => {
    if (!active || !port.browserInput) return;
    try {
      setBusy(true);
      setError("");
      await port.browserInput({ tab: active.id, action: "reset_viewport" });
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  };

  const trustCertificate = async () => {
    if (!bridge || !active?.target) return;
    try {
      setBusy(true);
      setError("");
      await bridge.trustCertificate(active.target);
      await refresh();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  };

  const activate = async (tab: BrowserTab) => {
    const selected = await port.browserActivate?.(tab.id);
    if (selected?.target) await bridge?.activate(selected.target);
    await refresh();
  };

  const close = async (tab: BrowserTab) => {
    if (!port.browserClose) return;
    const remaining = await port.browserClose(tab.id);
    if (remaining.length === 0) {
      closingPanel.current = true;
      await bridge?.hide();
      onClose();
      return;
    }
    tabsRef.current = remaining;
    setTabs(remaining);
    await refresh();
  };

  const native = async (action: "back" | "forward" | "reload" | "popout" | "dock" | "devtools") => {
    if (!active?.target || !bridge) return;
    try {
      setError("");
      if (action === "popout") {
        await bridge.popout(active.target, active.number ?? tabs.indexOf(active) + 1);
        await bridge.theme(active.target, browserTheme());
      } else {
        await bridge[action](active.target);
      }
      await refresh();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    }
  };

  const resizeStart = (event: PointerEvent<HTMLButtonElement>) => {
    if (mode === "max") return;
    resizing.current = { x: event.clientX, width: event.currentTarget.parentElement?.getBoundingClientRect().width ?? width };
    event.currentTarget.setPointerCapture(event.pointerId);
  };
  const resizeMove = (event: PointerEvent<HTMLButtonElement>) => {
    if (resizing.current) onWidth(resizing.current.width + resizing.current.x - event.clientX);
  };
  const resizeEnd = (event: PointerEvent<HTMLButtonElement>) => {
    resizing.current = null;
    if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
  };

  return (
    <section className="browser-dock" data-mode={mode} aria-label={t("内置浏览器")}>
      <button className="browser-resize" aria-label={t("调整浏览器宽度")} onPointerDown={resizeStart} onPointerMove={resizeMove} onPointerUp={resizeEnd} onPointerCancel={resizeEnd}><i className="knurl" aria-hidden="true" /></button>
      <header className="browser-tabs">
        <div className="browser-tabstrip">
          {tabs.map((tab, index) => (
            <button className="browser-tab" data-active={tab.active ? "" : undefined} key={tab.id} onClick={() => void activate(tab)} title={tab.title || tab.url}>
              <span>({tab.number ?? index + 1}) {tab.title || tab.url || t("新标签页")}</span>
              <i role="button" aria-label={t("关闭标签页")} onClick={(event) => { event.stopPropagation(); void close(tab); }}>×</i>
            </button>
          ))}
          <button className="browser-icon-btn" aria-label={t("新建标签页")} title={t("新建标签页")} data-tip={t("新建标签页")} onClick={() => void open("about:blank", true)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 3.2v9.6M3.2 8h9.6" /></svg>
          </button>
        </div>
        <div className="browser-window-actions">
          <button className="browser-icon-btn" aria-label={t("关闭标签页")} title={t("关闭标签页")} data-tip={t("关闭标签页")} disabled={!active} onClick={() => active && void close(active)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4.2 4.2l7.6 7.6M11.8 4.2l-7.6 7.6" /></svg>
          </button>
          <button className="browser-icon-btn" aria-label={active?.poppedOut ? t("退出独立窗口") : t("独立窗口显示")} title={active?.poppedOut ? t("退出独立窗口") : t("独立窗口显示")} data-tip={active?.poppedOut ? t("退出独立窗口") : t("独立窗口显示")} disabled={!active} onClick={() => void native(active?.poppedOut ? "dock" : "popout")}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M9 3h4v4M13 3l-6 6M11.5 9.2v3.1a.7.7 0 0 1-.7.7H3.7a.7.7 0 0 1-.7-.7V5.2a.7.7 0 0 1 .7-.7H7" /></svg>
          </button>
          <button className="browser-icon-btn" aria-label={t("开发者模式")} title={t("开发者模式（右侧 DevTools）")} data-tip={t("开发者模式（右侧 DevTools）")} disabled={!active || active.poppedOut} onClick={() => void native("devtools")}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6 4L2.6 8 6 12M10 4l3.4 4L10 12M9.2 3l-2.4 10" /></svg>
          </button>
          <button className="browser-icon-btn" aria-label={sideOpen ? t("收起度量栏") : t("展开度量栏")} title={sideOpen ? t("收起度量栏") : t("展开度量栏")} data-tip={sideOpen ? t("收起度量栏") : t("展开度量栏")} onClick={onSideToggle}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2.7" y="3" width="10.6" height="10" rx="1" /><path d="M9.5 3v10" />{sideOpen ? <path d="M10.5 6.2L12.3 8l-1.8 1.8" /> : <path d="M7.2 6.2L5.4 8l1.8 1.8" />}</svg>
          </button>
          <button className="browser-icon-btn" aria-label={t("最小化浏览器")} title={t("最小化浏览器")} data-tip={t("最小化浏览器")} onClick={onMinimize}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.2 8h9.6" /></svg>
          </button>
          <button className="browser-icon-btn" aria-label={mode === "max" ? t("收回浏览器") : t("最大化浏览器")} title={mode === "max" ? t("收回浏览器") : t("最大化浏览器")} data-tip={mode === "max" ? t("收回浏览器") : t("最大化浏览器")} onClick={() => onMode(mode === "max" ? "dock" : "max")}>
            {mode === "max"
              ? <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.5 3.2v3.3H3.2M9.5 12.8V9.5h3.3M3.2 9.5h3.3v3.3M12.8 6.5H9.5V3.2" /></svg>
              : <svg viewBox="0 0 16 16" aria-hidden="true"><rect x="3.2" y="3.2" width="9.6" height="9.6" rx="1.2" /></svg>}
          </button>
        </div>
      </header>

      {!active?.poppedOut && <div className="browser-nav">
        <button className="browser-icon-btn" aria-label={t("后退")} title={t("后退")} data-tip={t("后退")} disabled={!active} onClick={() => void native("back")}>
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M9.5 3.5L5 8l4.5 4.5M5 8h7" /></svg>
        </button>
        <button className="browser-icon-btn" aria-label={t("前进")} title={t("前进")} data-tip={t("前进")} disabled={!active} onClick={() => void native("forward")}>
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.5 3.5L11 8l-4.5 4.5M11 8H4" /></svg>
        </button>
        <button className="browser-icon-btn" aria-label={t("刷新")} title={t("刷新")} data-tip={t("刷新")} disabled={!active} onClick={() => void native("reload")}>
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M12.6 6.4A5 5 0 1 0 13 9M12.6 3.2v3.2H9.4" /></svg>
        </button>
        <button className="browser-icon-btn" aria-label={t("恢复实际窗口尺寸")} title={t("恢复实际窗口尺寸")} data-tip={t("恢复实际窗口尺寸")} disabled={!active || busy} onClick={() => void resetViewport()}>
          <svg viewBox="0 0 16 16" aria-hidden="true"><rect x="3" y="3" width="10" height="10" rx="1" /><path d="M6.2 3v3.2H3M9.8 13V9.8H13" /></svg>
        </button>
        <form onSubmit={navigate}>
          <input aria-label={t("地址")} value={url} onChange={(event) => setURL(event.target.value)} spellCheck={false} />
        </form>
      </div>}

      {(error || active?.certificateError) && <div className="browser-native-error" role="alert">
        <span>{error || `${active?.certificateError?.code}: ${active?.certificateError?.url}`}</span>
        {active?.certificateError && <button onClick={() => void trustCertificate()}>{t("仍然继续访问")}</button>}
      </div>}
      <div className="browser-canvas browser-canvas-native" ref={canvas}>
        {active?.poppedOut ? (
          <div className="browser-popout-placeholder">
            <span>{t("此标签页正在独立窗口中显示")}</span>
            <button onClick={() => void native("dock")}>{t("退出独立窗口")}</button>
          </div>
        ) : !active ? (
          <div className="browser-empty"><span>{busy ? t("正在打开浏览器…") : t("暂无页面")}</span></div>
        ) : null}
      </div>
    </section>
  );
}
