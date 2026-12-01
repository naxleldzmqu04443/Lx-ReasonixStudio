import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type KeyboardEvent, type MouseEvent, type PointerEvent, type WheelEvent } from "react";
import { t } from "../i18n";
import type { AgentPort, BrowserInput, BrowserTab } from "../port/port";
import { electronBrowser } from "../port/electron";
import { ElectronBrowserDock } from "./ElectronBrowserDock";

export type BrowserDockMode = "dock" | "max";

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

function address(raw: string): string {
  const value = raw.trim();
  if (!value) return "about:blank";
  if (/^[a-z][a-z\d+.-]*:/i.test(value)) return value;
  if (/^(localhost|127\.0\.0\.1|\[::1\]|\d{1,3}(\.\d{1,3}){3})(:\d+)?(\/|$)/i.test(value)) return `http://${value}`;
  return `https://${value}`;
}

const tabNumber = (tab: BrowserTab, index: number) => /^t(\d+)$/.exec(tab.id)?.[1] ?? String(index + 1);

const keyName = (e: KeyboardEvent<HTMLDivElement>) => {
  const parts: string[] = [];
  if (e.ctrlKey) parts.push("Control");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  if (e.metaKey) parts.push("Meta");
  parts.push(e.key === " " ? "Space" : e.key);
  return parts.join("+");
};

function ScreenshotBrowserDock({ port, mode, onMode, onMinimize, onClose, sideOpen, onSideToggle, width, onWidth }: Props) {
  const [tabs, setTabs] = useState<BrowserTab[]>([]);
  const [image, setImage] = useState("");
  const [url, setURL] = useState("about:blank");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const canvas = useRef<HTMLDivElement>(null);
  const shot = useRef<HTMLImageElement>(null);
  const closingPanel = useRef(false);
  const sawTab = useRef(false);
  const resizing = useRef<{ x: number; width: number } | null>(null);
  const active = useMemo(() => tabs.find((tab) => tab.active) ?? tabs[0], [tabs]);
  const openable = !!active && /^https?:\/\//i.test(active.url);

  const refreshTabs = useCallback(async () => {
    if (!port.browserTabs) return [];
    const next = await port.browserTabs();
    if (next.length > 0) sawTab.current = true;
    else if (sawTab.current && !closingPanel.current) {
      closingPanel.current = true;
      onClose();
    }
    setTabs(next);
    return next;
  }, [onClose, port]);

  const open = useCallback(async (raw = "about:blank", newTab = true) => {
    if (!port.browserOpen) return;
    setBusy(true);
    setError("");
    try {
      await port.browserOpen(address(raw), newTab ? "" : active?.id ?? "", newTab);
      await refreshTabs();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }, [active?.id, port, refreshTabs]);

  useEffect(() => {
    let live = true;
    void refreshTabs().then((found) => {
      if (live && !closingPanel.current && found.length === 0) void open("about:blank", true);
    }).catch((err) => live && setError(err instanceof Error ? err.message : String(err)));
    const timer = window.setInterval(() => void refreshTabs().catch(() => undefined), 1200);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [open, refreshTabs]);

  useEffect(() => {
    if (active?.url) setURL(active.url);
  }, [active?.id, active?.url]);

  useEffect(() => {
    if (!active || !port.browserScreenshot) {
      setImage("");
      return;
    }
    let live = true;
    let timer = 0;
    const poll = async () => {
      try {
        const next = await port.browserScreenshot?.(active.id);
        if (!live || !next) return;
        setImage(next.image);
        setError("");
        setTabs((old) => old.map((tab) => tab.id === next.tab.id ? next.tab : { ...tab, active: false }));
      } catch (err) {
        if (live) setError(err instanceof Error ? err.message : String(err));
      } finally {
        if (live) timer = window.setTimeout(poll, 850);
      }
    };
    void poll();
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [active?.id, port]);

  const input = useCallback(async (step: Omit<BrowserInput, "tab">) => {
    if (!active || !port.browserInput) return;
    try {
      await port.browserInput({ ...step, tab: active.id });
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [active, port]);

  useEffect(() => {
    const node = canvas.current;
    if (!node || !active || !port.browserInput) return;
    let lastW = 0;
    let lastH = 0;
    let timer = 0;
    const resize = new ResizeObserver(([entry]) => {
      const width = Math.max(320, Math.round(entry.contentRect.width));
      const height = Math.max(240, Math.round(entry.contentRect.height));
      if (Math.abs(width - lastW) < 2 && Math.abs(height - lastH) < 2) return;
      lastW = width;
      lastH = height;
      window.clearTimeout(timer);
      timer = window.setTimeout(() => void input({ action: "resize", width, height }), 120);
    });
    resize.observe(node);
    return () => {
      window.clearTimeout(timer);
      resize.disconnect();
    };
  }, [active?.id, input, port.browserInput]);

  const point = (e: MouseEvent<HTMLImageElement>) => {
    const el = shot.current;
    if (!el) return null;
    const box = el.getBoundingClientRect();
    return {
      x: (e.clientX - box.left) * (el.naturalWidth / box.width),
      y: (e.clientY - box.top) * (el.naturalHeight / box.height),
    };
  };

  const click = (e: MouseEvent<HTMLImageElement>) => {
    const at = point(e);
    if (!at) return;
    canvas.current?.focus();
    void input({ action: e.detail > 1 ? "double_click" : "click", ...at });
  };

  const wheel = (e: WheelEvent<HTMLDivElement>) => {
    e.preventDefault();
    void input({ action: "scroll", delta_x: e.deltaX, delta_y: e.deltaY });
  };

  const key = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Process" || e.nativeEvent.isComposing) return;
    e.preventDefault();
    if (e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey) {
      void input({ action: "type", text: e.key });
      return;
    }
    void input({ action: "press", key: keyName(e) });
  };

  const navigate = (e: FormEvent) => {
    e.preventDefault();
    void open(url, !active);
  };

  const activate = async (tab: BrowserTab) => {
    await port.browserActivate?.(tab.id);
    await refreshTabs();
  };

  const close = async (tab: BrowserTab) => {
    if (!port.browserClose) return;
    const remaining = await port.browserClose(tab.id);
    if (remaining.length === 0) {
      closingPanel.current = true;
      onClose();
      return;
    }
    setTabs(remaining);
  };

  const closeCurrent = async () => {
    if (!active) {
      onMinimize();
      return;
    }
    await close(active);
  };

  const popout = async (devtools: boolean) => {
    if (!active || !openable || !port.browserPopout) return;
    try {
      setError("");
      await port.browserPopout(active.id, devtools);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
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
              <span>({tabNumber(tab, index)}) {tab.title || tab.url || t("新标签页")}</span>
              <i role="button" aria-label={t("关闭标签页")} onClick={(e) => { e.stopPropagation(); void close(tab); }}>×</i>
            </button>
          ))}
          <button className="browser-icon-btn" aria-label={t("新建标签页")} data-tip={t("新建标签页")} onClick={() => void open("about:blank", true)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 3.2v9.6M3.2 8h9.6" /></svg>
          </button>
        </div>
        <div className="browser-window-actions">
          <button className="browser-icon-btn" aria-label={t("关闭标签页")} data-tip={t("关闭标签页")} disabled={!active} onClick={() => void closeCurrent()}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4.2 4.2l7.6 7.6M11.8 4.2l-7.6 7.6" /></svg>
          </button>
          <button className="browser-icon-btn" aria-label={t("独立窗口显示")} data-tip={t("独立窗口显示（新会话）")} disabled={!openable} onClick={() => void popout(false)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M9 3h4v4M13 3l-6 6M11.5 9.2v3.1a.7.7 0 0 1-.7.7H3.7a.7.7 0 0 1-.7-.7V5.2a.7.7 0 0 1 .7-.7H7" /></svg>
          </button>
          <button className="browser-icon-btn" aria-label={t("开发者模式")} data-tip={t("开发者模式（DevTools）")} disabled={!openable} onClick={() => void popout(true)}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6 4L2.6 8 6 12M10 4l3.4 4L10 12M9.2 3l-2.4 10" /></svg>
          </button>
          <button className="browser-icon-btn" aria-label={sideOpen ? t("收起度量栏") : t("展开度量栏")} data-tip={sideOpen ? t("收起度量栏") : t("展开度量栏")} onClick={onSideToggle}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2.7" y="3" width="10.6" height="10" rx="1" /><path d="M9.5 3v10" />{sideOpen ? <path d="M10.5 6.2L12.3 8l-1.8 1.8" /> : <path d="M7.2 6.2L5.4 8l1.8 1.8" />}</svg>
          </button>
          <button className="browser-icon-btn" aria-label={t("最小化浏览器")} data-tip={t("最小化浏览器")} onClick={onMinimize}>
            <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.2 8h9.6" /></svg>
          </button>
          <button className="browser-icon-btn" aria-label={mode === "max" ? t("收回浏览器") : t("最大化浏览器")} data-tip={mode === "max" ? t("收回浏览器") : t("最大化浏览器")} onClick={() => onMode(mode === "max" ? "dock" : "max")}>
            {mode === "max"
              ? <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.5 3.2v3.3H3.2M9.5 12.8V9.5h3.3M3.2 9.5h3.3v3.3M12.8 6.5H9.5V3.2" /></svg>
              : <svg viewBox="0 0 16 16" aria-hidden="true"><rect x="3.2" y="3.2" width="9.6" height="9.6" rx="1.2" /></svg>}
          </button>
        </div>
      </header>

      <div className="browser-nav">
        <button className="browser-icon-btn" aria-label={t("后退")} disabled={!active} onClick={() => void input({ action: "back" })}>
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M9.5 3.5L5 8l4.5 4.5M5 8h7" /></svg>
        </button>
        <button className="browser-icon-btn" aria-label={t("前进")} disabled={!active} onClick={() => void input({ action: "forward" })}>
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.5 3.5L11 8l-4.5 4.5M11 8H4" /></svg>
        </button>
        <button className="browser-icon-btn" aria-label={t("刷新")} disabled={!active} onClick={() => void input({ action: "reload" })}>
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M12.6 6.4A5 5 0 1 0 13 9M12.6 3.2v3.2H9.4" /></svg>
        </button>
        <form onSubmit={navigate}>
          <input aria-label={t("地址")} value={url} onChange={(e) => setURL(e.target.value)} spellCheck={false} />
        </form>
      </div>

      <div className="browser-canvas" ref={canvas} tabIndex={0} onKeyDown={key} onPaste={(e) => { e.preventDefault(); void input({ action: "type", text: e.clipboardData.getData("text") }); }} onWheel={wheel}>
        {image ? <img ref={shot} src={image} alt="" draggable={false} onClick={click} /> : (
          <div className="browser-empty">
            <span>{busy ? t("正在打开浏览器…") : t("暂无页面")}</span>
            {!busy && <button onClick={() => void open("about:blank", true)}>{t("打开空白页")}</button>}
          </div>
        )}
        {error && <div className="browser-error">{error}</div>}
      </div>
    </section>
  );
}

export function BrowserDock(props: Props) {
  return electronBrowser() ? <ElectronBrowserDock {...props} /> : <ScreenshotBrowserDock {...props} />;
}
