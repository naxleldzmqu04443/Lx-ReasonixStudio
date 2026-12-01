import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type Dispatch, type SetStateAction } from "react";
import { flushSync } from "react-dom";
import { reason } from "../i18n/kernel";
import { t } from "../i18n";
import type { AccountState, AgentPort, Appearance as Look, ProviderSetup, ThemePack } from "../port/port";
import type { HubPort, RuntimeView, TreeWorkspace } from "../port/hub";
import { Chrome } from "./Chrome";
import { BrowserDock, type BrowserDockMode } from "./BrowserDock";
import { apply as applyThemePack } from "./theme";
import { apply as applyLook } from "./look";
import { adopt as adoptLang } from "../i18n";
import { Pane, type PaneReport } from "./Pane";
import { Gutter, RAIL, SIDE, widthOf } from "./Gutter";
import { folded as roomGaveUp, onFolds } from "./viewport";
import { Workspaces } from "./Workspaces";
import { useAddWorkspace } from "./addws";
import { PaneTabs } from "./PaneTabs";
import { Settings } from "./Settings";
import { Onboarding } from "./Onboarding";
import { Welcome } from "./Welcome";
import type { WailsBind } from "../port/wails";
import { savePreference, storedPreference } from "../port/electron";

const NO_REPORT: PaneReport = { status: null, title: "", steer: 0, run: "idle", live: false, cost: "" };
const BROWSER_SAFE_RATIO = .07;

function initialBrowserWidth() {
  const saved = Number(storedPreference("rx-browser-width"));
  const fallback = Math.round(window.innerWidth * .44);
  return Math.min(Math.max(Number.isFinite(saved) && saved > 0 ? saved : fallback, 320), Math.max(320, Math.floor(window.innerWidth * (1 - BROWSER_SAFE_RATIO))));
}

// Swapping a pane was a hard replace: the old one gone, the new one there, with
// nothing expressing the relation. Only the current pane carries a
// view-transition-name, and handing that name over lets the browser join the two
// frames into one action. flushSync is required — the callback has to finish
// mutating the DOM before it returns, or the transition captures the old frame.
function swapping(apply: () => void, kind: string) {
  const root = document.documentElement;
  // WebKitGTK can wedge its web process when a view transition enters
  // accelerated compositing on Linux, especially on Ubuntu's NVIDIA path.
  // The state change itself is safe, so keep the interaction and skip only the
  // decorative transition there.
  if (
    root.dataset.platform === "linux" ||
    !document.startViewTransition ||
    matchMedia("(prefers-reduced-motion: reduce)").matches
  ) {
    apply();
    return;
  }
  // Which switch this is has to reach the root: a named element is lifted out of
  // every transition regardless of what triggered it, so without the mark opening
  // settings would slide the pane too. An attribute predates view-transition
  // types by a long way, and this only needs that much of it.
  root.dataset.vt = kind;
  document.startViewTransition(() => flushSync(apply)).finished.finally(() => {
    if (root.dataset.vt === kind) delete root.dataset.vt;
  });
}

// 两栏共用一条规则：窄到放不下就收起，缝和把手留在原处。宽档下的那个选择要留
// 着 —— 拖窄一下再拖回来，不该把用户自己收起或展开的决定抹掉。
function useFoldAway(name: string, set: Dispatch<SetStateAction<boolean>>) {
  const wide = useRef(true);
  useEffect(() => {
    let tight = roomGaveUp(name);
    return onFolds((f) => {
      const now = f.split(" ").includes(name);
      if (now === tight) return;
      tight = now;
      set((cur) => {
        if (!now) return wide.current;
        wide.current = cur;
        return false;
      });
    });
  }, [name, set]);
}

// App is the window around the panes, not a session itself: the workspace tree,
// the chrome, the settings sheet and the theme are the window's, while every
// conversation — its transcript, metrics and event stream — lives in the Pane
// that owns it. That split is what lets two sessions run side by side.
export function App({ hub }: { hub: HubPort }) {
  const [runtimes, setRuntimes] = useState<RuntimeView[]>([]);
  const [active, setActive] = useState("");
  const [tree, setTree] = useState<TreeWorkspace[]>([]);
  const [folded, setFolded] = useState<Set<string>>(new Set());
  // 窄到放不下工作区栏时它是收起的，而不是消失的：栏一旦从 DOM 里拿掉，把手也
  // 跟着没了，剩下的入口只有一个没人知道的快捷键。
  const [rail, setRail] = useState(() => !roomGaveUp("rail"));
  const [side, setSide] = useState(() => !roomGaveUp("side"));
  const [railW, setRailW] = useState(() => widthOf(RAIL));
  const [sideW, setSideW] = useState(() => widthOf(SIDE));
  const [browserW, setBrowserW] = useState(initialBrowserWidth);
  const [report, setReport] = useState<PaneReport>(NO_REPORT);
  const [error, setError] = useState("");
  // false = closed, true = open at its last section, a string = open there.
  const [settings, setSettings] = useState<string | boolean>(false);
  const [theme, setTheme] = useState(() => storedPreference("rx-theme") ?? "auto");
  // Missing values and the legacy empty value used to follow the operating
  // system's contrast preference. Keep explicit user choices, but make the
  // product default deterministic: standard contrast on every platform.
  const [contrast, setContrast] = useState(() => {
    const saved = storedPreference("rx-contrast");
    return saved === "soft" || saved === "strong" || saved === "normal" ? saved : "normal";
  });
  // 空串是「跟随语言」：中文界面本来就该比西文粗一档，样式表按 :lang 给默认。
  const [weight, setWeight] = useState(() => storedPreference("rx-weight") ?? "");
  const [setupSkipped, setSetupSkipped] = useState(() => localStorage.getItem("rx-provider-setup-skipped") === "1");
  const [setup, setSetup] = useState<ProviderSetup | null | undefined>(undefined);
  // undefined until asked; false means the opening sequence is still owed.
  const [welcomed, setWelcomed] = useState<boolean | undefined>(undefined);
  const [account, setAccount] = useState<AccountState | null>(null);
  const [pack, setPack] = useState<ThemePack | null>(null);
  const [look, setLook] = useState<Look>({});
  const [browserMode, setBrowserMode] = useState<"hidden" | "min" | BrowserDockMode>("hidden");
  const [browserHasTabs, setBrowserHasTabs] = useState(false);
  // The metrics column is the window's, but its contents belong to the focused
  // pane, which renders into it through a portal.
  const [sideHost, setSideHost] = useState<HTMLElement | null>(null);
  // Every pane's run state, so a tab can show that the conversation behind it
  // is still working. Read through a ref by the report handler, which must stay
  // stable or each frame would re-render every pane.
  const [runs, setRuns] = useState<Record<string, { run: string; live: boolean }>>({});
  const [drafts, setDrafts] = useState<Record<string, boolean>>({});
  const [unread, setUnread] = useState<Set<string>>(new Set());
  const [pendingSteers, setPendingSteers] = useState<Set<string>>(new Set());
  // Ephemeral by design: blue means this window has actually sent to the pane.
  // A restored/opened conversation stays grey until its first successful send.
  const [sent, setSent] = useState<Set<string>>(new Set());
  const activeRef = useRef("");
  activeRef.current = active;
  const runsRef = useRef(runs);
  runsRef.current = runs;
  const liveRef = useRef<Record<string, boolean>>({});
  const lookRef = useRef(look);
  lookRef.current = look;
  // Keep the last complete report for every pane without making background
  // activity repaint the whole window. A tab switch can then adopt that pane's
  // report synchronously instead of waiting for its next status change.
  const reportsRef = useRef<Record<string, PaneReport>>({});
  const attentionPort = useRef<AgentPort | null>(null);

  const fail = useCallback((e: unknown) => setError(reason(e)), []);

  // Asked at the moment a confirmation opens, never subscribed to: runs moves
  // on every usage round, and handing the sidebar that would rebuild a tree of
  // a few hundred sessions each frame — which is what its memo is there for.
  const liveIds = useCallback((ids: string[]) => ids.filter((id) => runsRef.current[id]?.live), []);

  const onReport = useCallback((id: string, next: PaneReport) => {
    reportsRef.current[id] = next;
    const wasLive = liveRef.current[id] === true;
    liveRef.current[id] = next.live;
    setRuns((prev) =>
      prev[id]?.run === next.run && prev[id]?.live === next.live ? prev : { ...prev, [id]: { run: next.run, live: next.live } },
    );
    if (id === activeRef.current) setReport(next);
    setPendingSteers((current) => {
      const pending = next.steer > 0;
      if (current.has(id) === pending) return current;
      const updated = new Set(current);
      if (pending) updated.add(id);
      else updated.delete(id);
      return updated;
    });
    if (wasLive && !next.live) {
      const alreadyReading = id === activeRef.current && document.visibilityState === "visible" && document.hasFocus();
      if (!alreadyReading) {
        setUnread((current) => current.has(id) ? current : new Set(current).add(id));
        if (lookRef.current.completionNotificationsEnabled) {
          void attentionPort.current?.notifyCompletion(next.title || t("会话"));
        }
      }
    }
  }, []);

  const onSent = useCallback((id: string) => {
    setSent((current) => current.has(id) ? current : new Set(current).add(id));
  }, []);

  const onDraft = useCallback((id: string, hasText: boolean) => {
    setDrafts((prev) => {
      if (!!prev[id] === hasText) return prev;
      const next = { ...prev };
      if (hasText) next[id] = true;
      else delete next[id];
      return next;
    });
  }, []);

  const runningIds = useMemo(() => new Set(runtimes.flatMap((rt) => runs[rt.id]?.run === "running" ? [rt.id] : [])), [runtimes, runs]);
  const attentionIds = useMemo(() => new Set(runtimes.flatMap((rt) => drafts[rt.id] ? [rt.id] : [])), [runtimes, drafts]);

  const reloadTree = useCallback(
    () =>
      hub
        .tree()
        .then(setTree)
        .catch(() => setTree([])),
    [hub],
  );

  // Panes and tree move together: opening a session marks its row live, closing
  // one hands the row back.
  const reloadPanes = useCallback(async () => {
    const list = await hub.runtimes().catch(() => [] as RuntimeView[]);
    setRuntimes(list);
    setActive((cur) => (list.some((rt) => rt.id === cur) ? cur : (list[0]?.id ?? "")));
    await reloadTree();
  }, [hub, reloadTree]);

  useEffect(() => {
    void reloadPanes();
  }, [reloadPanes]);

  useEffect(() => {
    const open = new Set(runtimes.map((rt) => rt.id));
    setUnread((current) => {
      const next = new Set([...current].filter((id) => open.has(id)));
      return next.size === current.size ? current : next;
    });
    setSent((current) => {
      const next = new Set([...current].filter((id) => open.has(id)));
      return next.size === current.size ? current : next;
    });
    setPendingSteers((current) => {
      const next = new Set([...current].filter((id) => open.has(id)));
      return next.size === current.size ? current : next;
    });
  }, [runtimes]);

  // One port per pane, held across renders — a fresh instance would resubscribe
  // the event stream and drop the frames in between.
  const panePorts = useMemo(() => {
    const map = new Map<string, AgentPort>();
    for (const rt of runtimes) map.set(rt.id, hub.portFor(rt));
    return map;
  }, [hub, runtimes]);
  const activePort = panePorts.get(active) ?? panePorts.values().next().value ?? null;

  useEffect(() => {
    if (look.builtinBrowserEnabled === false) {
      setBrowserMode("hidden");
      setBrowserHasTabs(false);
    }
  }, [look.builtinBrowserEnabled]);

  const openBrowser = useCallback(() => {
    if (!activePort || look.builtinBrowserEnabled === false) return;
    setBrowserMode((mode) => mode === "dock" || mode === "max" ? "hidden" : "dock");
  }, [activePort, look.builtinBrowserEnabled]);
  const closeBrowser = useCallback(() => setBrowserMode("hidden"), []);
  const toggleSide = useCallback(() => setSide((open) => !open), []);

  // Browser activity belongs to the session's real tabs, not to whether the
  // dock happens to be visible. The agent may call browser_open while the dock
  // is hidden, so keep polling in every display mode: a real tab lights the
  // chrome icon and exposes the restore affordance without forcing the dock
  // open; closing the last tab clears both signals again.
  useEffect(() => setBrowserHasTabs(false), [activePort]);
  useEffect(() => {
    if (!activePort?.browserTabs || look.builtinBrowserEnabled === false) {
      setBrowserHasTabs(false);
      return;
    }
    let live = true;
    let timer = 0;
    const check = async () => {
      try {
        const tabs = await activePort.browserTabs?.();
        if (live) {
          const hasTabs = (tabs?.length ?? 0) > 0;
          setBrowserHasTabs(hasTabs);
          if (!hasTabs) setBrowserMode((mode) => mode === "min" ? "hidden" : mode);
        }
      } catch {
        // A transient host failure is not proof that the tabs disappeared;
        // preserve the last known state until the next successful poll.
      }
      if (live) timer = window.setTimeout(check, 1200);
    };
    void check();
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [activePort, look.builtinBrowserEnabled]);
  attentionPort.current = activePort;

  useEffect(() => {
    const native = (window as unknown as WailsBind).go?.main?.App?.SetUnreadCount;
    if (native) void native(unread.size).catch(() => {});
    else void activePort?.setUnreadCount(unread.size).catch(() => {});
  }, [activePort, unread.size]);

  const markRead = useCallback((id: string) => {
    if (!id) return;
    setUnread((current) => {
      if (!current.has(id)) return current;
      const next = new Set(current);
      next.delete(id);
      return next;
    });
  }, []);

  useEffect(() => {
    const readVisible = () => {
      if (document.visibilityState === "visible" && document.hasFocus()) markRead(active);
    };
    // Enforce the invariant immediately as well as on window activation. A
    // notification can bring Studio forward without changing the selected tab.
    readVisible();
    window.addEventListener("focus", readVisible);
    window.addEventListener("pageshow", readVisible);
    document.addEventListener("visibilitychange", readVisible);
    return () => {
      window.removeEventListener("focus", readVisible);
      window.removeEventListener("pageshow", readVisible);
      document.removeEventListener("visibilitychange", readVisible);
    };
  }, [active, markRead]);

  useEffect(() => {
    if (!activePort) return;
    let alive = true;
    activePort.providerSetup().then((v) => alive && setSetup(v)).catch(() => alive && setSetup(null));
    // A machine that cannot answer has met the app before as far as we care:
    // the sequence must never be what stands between someone and their session.
    activePort.welcomeSeen().then((v) => alive && setWelcomed(v)).catch(() => alive && setWelcomed(true));
    return () => {
      alive = false;
    };
  }, [activePort]);

  const reloadAccount = useCallback(() => {
    activePort?.account().then(setAccount).catch(() => setAccount(null));
  }, [activePort]);
  useEffect(reloadAccount, [reloadAccount]);

  const reloadThemes = useCallback(() => {
    activePort
      ?.themes()
      .then((list) => setPack(list.find((p) => p.active) ?? null))
      .catch(() => setPack(null));
  }, [activePort]);
  useEffect(reloadThemes, [reloadThemes]);

  useEffect(() => {
    activePort
      ?.appearance()
      .then((look) => {
        // The kernel's copy is the authority across machines; adopt reloads if
        // this window booted in the wrong language from a stale local cache.
        if (adoptLang(look.language)) return;
        setLook(look);
      })
      .catch(() => {});
  }, [activePort]);

  // The control moves now and the config catches up: a size or a colour that
  // waits on a round trip reads as a dead click. The kernel's answer is what
  // is kept, since it clamps what the slider sent.
  const onLook = useCallback(
    (next: Look) => {
      setLook(next);
      activePort?.saveAppearance(next).then(setLook).catch((e) => {
        fail(e);
        // Image input can be refused while any tab is working because changing
        // it rebuilds the tool surface. Return every optimistic appearance
        // control to the persisted answer rather than leaving a false switch.
        void activePort.appearance().then(setLook).catch(() => {});
      });
    },
    [activePort, fail],
  );

  const running = report.run === "running";
  // A pack carries a light and a dark set, so it is repainted with the scheme
  // rather than once at load: switching the OS to dark has to move both. The
  // running flag rides along because a pack's picture recedes while a turn is
  // in flight — the transition is in CSS, this only moves the target.
  useEffect(() => {
    const mq = matchMedia("(prefers-color-scheme: dark)");
    const paint = () => {
      const scheme = theme === "auto" ? (mq.matches ? "dark" : "light") : theme;
      document.documentElement.dataset.theme = scheme;
      applyThemePack(pack, scheme as "light" | "dark", running);
      // After the pack, never before: size and type are the reader's, and a
      // palette someone else authored does not get to overrule them.
      applyLook(look, running);
    };
    paint();
    mq.addEventListener("change", paint);
    savePreference("rx-theme", theme);
    return () => mq.removeEventListener("change", paint);
  }, [theme, pack, running, look]);

  useEffect(() => {
    if (contrast) document.documentElement.dataset.contrast = contrast;
    else delete document.documentElement.dataset.contrast;
    savePreference("rx-contrast", contrast);
    if (weight) document.documentElement.dataset.weight = weight;
    else delete document.documentElement.dataset.weight;
    savePreference("rx-weight", weight);
  }, [contrast, weight]);

  const focusPane = useCallback((id: string) => swapping(() => {
    setActive(id);
    setReport(reportsRef.current[id] ?? NO_REPORT);
    markRead(id);
  }, "pane"), [markRead]);
  // Settings is the next layer over the whole screen and had entry but no exit: it
  // simply vanished on unmount. A view transition can animate out an element that
  // is absent from the new state, so the tree need not stay mounted.
  const showPrefs = useCallback((sec?: string) => swapping(() => setSettings(sec ?? true), "prefs"), []);
  const hidePrefs = useCallback(() => swapping(() => setSettings(false), "prefs"), []);

  const openPane = useCallback(
    async (req: { root?: string; sessionPath?: string }) => {
      const blank = runtimes.find((rt) => !rt.sessionPath);
      // Asking for a new session when an unused one is already open in that
      // folder: it is the pane being asked for. Rebuilding it would cost a full
      // assembly to arrive back where we started.
      if (blank && !req.sessionPath && blank.root === req.root) {
        focusPane(blank.id);
        return;
      }
      // An unsent new session is a real tab, not spare storage for the next
      // history row the user opens. Rebinding or retiring it here made it vanish
      // merely because another conversation was selected.
      const rt = await hub.open(req);
      await reloadPanes();
      focusPane(rt.id);
    },
    [hub, reloadPanes, runtimes, focusPane],
  );

  // Awaitable because deleting a conversation has to close its pane first and
  // then wait: the kernel refuses to erase a transcript its runtime still holds,
  // so firing the close off and deleting in the same breath races the teardown.
  // Batched because the reload behind it walks every session on disk, and a
  // folder's worth of panes must not pay for that once each.
  const closePanes = useCallback(
    async (ids: string[]) => {
      for (const id of ids) await hub.close(id);
      await reloadPanes();
    },
    [hub, reloadPanes],
  );

  // Stable, or the sidebar's memo is defeated by its own handlers and a window
  // with a few hundred sessions rebuilds that whole tree on every repaint.
  const onFold = useCallback((root: string, shut: boolean) => {
    setFolded((prev) => {
      const next = new Set(prev);
      if (shut) next.add(root);
      else next.delete(root);
      return next;
    });
  }, []);

  const adder = useAddWorkspace(hub, reloadTree, fail);
  // 每个窗口都有一个根 —— 没选过项目时那是它碰巧启动的地方。两者读起来一样，
  // 于是「从哪加项目」这句问题永远问不出口；只有内核说的 remembered 分得开。
  const [claimed, setClaimed] = useState(() => localStorage.getItem("rx-claim") === "off");
  const needsProject = !claimed && tree.every((ws) => !ws.remembered);

  useFoldAway("rail", setRail);
  useFoldAway("side", setSide);

  const onRailW = useCallback((w: number) => {
    setRailW(w);
    localStorage.setItem(RAIL.key, String(Math.round(w)));
  }, []);
  const onSideW = useCallback((w: number) => {
    setSideW(w);
    localStorage.setItem(SIDE.key, String(Math.round(w)));
  }, []);
  const onBrowserW = useCallback((w: number) => {
    const mainWidth = document.querySelector<HTMLElement>(".main")?.clientWidth ?? window.innerWidth;
    const next = Math.min(Math.max(w, 320), Math.max(320, Math.floor(mainWidth * (1 - BROWSER_SAFE_RATIO))));
    setBrowserW(next);
    savePreference("rx-browser-width", String(Math.round(next)));
  }, []);

  // A webview has nowhere to put a new tab, so target="_blank" opens nothing at
  // all, and letting the link navigate in place would replace the session with
  // the page. Every link leaves through the host instead.
  useEffect(() => {
    if (!activePort) return;
    const onClick = (e: MouseEvent) => {
      if (e.defaultPrevented || e.button !== 0) return;
      const link = (e.target as Element | null)?.closest?.("a[href]");
      const href = link?.getAttribute("href") ?? "";
      if (!/^https?:\/\//i.test(href)) return;
      e.preventDefault();
      void activePort.openExternal(href).catch(fail);
    };
    addEventListener("click", onClick);
    return () => removeEventListener("click", onClick);
  }, [activePort, fail]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === "\\") {
        e.preventDefault();
        if (e.shiftKey) setSide((v) => !v);
        else setRail((v) => !v);
      }
      if ((e.metaKey || e.ctrlKey) && e.key === ",") {
        e.preventDefault();
        showPrefs();
      }
      // Ctrl+F / ⌘F：当前聚焦 pane 的会话内查找。拦下浏览器自带的查找。
      if ((e.metaKey || e.ctrlKey) && (e.key === "f" || e.key === "F")) {
        e.preventDefault();
        setFindPulse((n) => n + 1);
      }
      // Escape stops the turn you are looking at, not every live turn in the
      // window — the other panes are someone else's work in progress. A pane
      // over that turn owns the press first: closing it is not stopping it.
      if (e.key === "Escape" && running && !settings) activePort?.cancel();
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [activePort, running, settings, showPrefs]);

  // A setting changed in the pane is a fact about the session behind it, and
  // the pane is what holds that fact. Without a nudge it keeps polling only
  // while a turn runs — so approving mode, preset and model all changed on disk
  // while the screen went on showing what they were when it opened.
  const [settingsPulse, setSettingsPulse] = useState(0);
  // Ctrl+F 的会话内查找脉冲：谁 focused，谁的轨道弹搜索条。
  const [findPulse, setFindPulse] = useState(0);
  // The chrome's own controls change this session's posture — its preset, its
  // plan mode. Nothing about the pane list or the account moved, so reloading
  // those left the button showing the posture it had when the window opened.
  // What has to hear about it is the pane holding that fact.
  const onSessionSettingChanged = useCallback(() => setSettingsPulse((n) => n + 1), []);

  const onSettingsChanged = useCallback(() => {
    reloadAccount();
    setSettingsPulse((n) => n + 1);
    void reloadPanes();
  }, [reloadAccount, reloadPanes]);

  // A pane's label comes from the tree row it opened, so the sidebar and the
  // tab never disagree. An unnamed session gets a number rather than a third
  // "新会话" — with several open, identical labels are the same as no labels.
  const titleFor = useCallback(
    (rt: RuntimeView, at: number) => {
      for (const ws of tree) {
        for (const session of ws.sessions) {
          if (session.runtimeId === rt.id) return session.title || session.name;
        }
      }
      return at === 0 ? t("新会话") : t("新会话 {n}", { n: at + 1 });
    },
    [tree],
  );

  const tabs = useMemo(
    () => runtimes.map((rt, i) => ({ rt, title: titleFor(rt, i), run: runs[rt.id]?.run ?? "idle", live: runs[rt.id]?.live ?? false })),
    [runtimes, titleFor, runs],
  );
  const activeTab = tabs.find((tab) => tab.rt.id === active);
  // The folder only earns tab space when the panes actually span more than one.
  const manyRoots = useMemo(() => new Set(runtimes.map((rt) => rt.root)).size > 1, [runtimes]);

  // The tab strip has nowhere to await: closing is the end of the gesture there,
  // so a refusal has to land in the error bar rather than in a caller.
  const dropPanes = useCallback((ids: string[]) => void closePanes(ids).catch(fail), [closePanes, fail]);

  // One rename for both surfaces: the tab renames by the pane's session path,
  // the sidebar by the row's — the same file either way.
  const renameSession = useCallback(
    (path: string, title: string) => {
      if (!path) return;
      void hub.renameSession(path, title).then(reloadTree).catch(fail);
    },
    [hub, reloadTree, fail],
  );

  if (setup === undefined || welcomed === undefined) return <div className="app" data-run="idle" />;
  // The sequence and the first connection are one scene, not two screens: the
  // card rises inside it after the collapse, with the introduction still above.
  // A machine that has seen the sequence but still owes a key gets the card
  // over a still scene rather than a replay.
  const setupRequired = setup?.required && !setupSkipped;
  if ((!welcomed || setupRequired) && activePort) {
    const finishSetup = () => {
      setSetup(null);
      if (!welcomed) {
        setWelcomed(true);
        void activePort.markWelcomed().catch(() => {});
      }
    };
    const card = setup && setupRequired ? (
      <Onboarding
        port={activePort}
        setup={setup}
        onDone={() => {
          finishSetup();
          void reloadPanes();
        }}
        onSkip={() => {
          setSetupSkipped(true);
          localStorage.setItem("rx-provider-setup-skipped", "1");
          finishSetup();
        }}
      />
    ) : undefined;
    return (
      <Welcome
        variant={setupRequired ? "full" : "short"}
        replay={!welcomed}
        onDone={() => {
          setWelcomed(true);
          void activePort.markWelcomed().catch(() => {});
        }}
      >
        {card}
      </Welcome>
    );
  }

  return (
    <div
      className="app"
      data-run={report.run}
      data-rail={rail ? "on" : "off"}
      data-side={side ? "on" : "off"}
      data-plan={report.status?.plan ? "on" : "off"}
      data-apv={report.status?.toolApprovalMode ?? "ask"}
      data-prefs={settings ? "" : undefined}
      data-tabs={runtimes.length > 1 ? "" : undefined}
      style={{ "--rail-open": `${railW}px`, "--side-open": `${sideW}px`, "--browser-w": `${browserW}px` } as CSSProperties}
    >
      <Chrome
        port={activePort}
        status={report.status}
        title={activeTab?.title ?? report.title}
        sessionPath={activeTab?.rt.sessionPath}
        steer={pendingSteers.size}
        theme={theme}
        onTheme={setTheme}
        onSettings={showPrefs}
        onChanged={onSessionSettingChanged}
        account={account}
        onFind={() => setFindPulse((n) => n + 1)}
        browserEnabled={look.builtinBrowserEnabled !== false}
        browserOpen={browserHasTabs}
        onBrowser={openBrowser}
      />

      <div className="cols">
        <div className="rail">
          <Workspaces
            hub={hub}
            tree={tree}
            runtimes={runtimes}
            active={active}
            folded={folded}
            onFold={onFold}
            reload={reloadTree}
            onOpen={openPane}
            onFocus={focusPane}
            onClose={closePanes}
            liveIds={liveIds}
            attentionIds={attentionIds}
            runningIds={runningIds}
            unreadIds={unread}
            sentIds={sent}
            onRename={renameSession}
            onError={fail}
            adder={adder}
          />
        </div>

        <div className="main">
          <Gutter
            edge="l"
            span={RAIL}
            width={railW}
            label={t("调整工作区栏宽度")}
            open={rail}
            onWidth={onRailW}
            onOpen={setRail}
          />
          <Gutter
            edge="r"
            span={SIDE}
            width={sideW}
            label={t("调整度量栏宽度")}
            open={side}
            onWidth={onSideW}
            onOpen={setSide}
          />

          {/* One conversation on screen at a time. Side by side, two panes
              squeezed each other and a glance could not tell which composer
              belonged to which run; the ones behind keep streaming either way. */}
          {tabs.length > 1 && (
            <PaneTabs
              tabs={tabs}
              active={active}
              unreadIds={unread}
              sentIds={sent}
              showRoot={manyRoots}
              onFocus={focusPane}
              onClose={dropPanes}
              onRename={(rt, title) => renameSession(rt.sessionPath ?? "", title)}
            />
          )}

          <div className="panes">
            {runtimes.map((rt) => {
              const port = panePorts.get(rt.id);
              return port ? (
                <Pane
                  key={rt.id}
                  rt={rt}
                  port={port}
                  title={tabs.find((tab) => tab.rt.id === rt.id)?.title ?? t("新会话")}
                  active={rt.id === active}
                  sideHost={sideHost}
                  side={side}
                  onFocus={() => focusPane(rt.id)}
                  visible={rt.id === active}
                  onReport={onReport}
                  onDraft={onDraft}
                  onSent={() => onSent(rt.id)}
                  imageInputEnabled={look.imageInputEnabled !== false}
                  // Panes, not just the tree: the first turn gives this pane a
                  // session path, and until /runtimes reports it the pane still
                  // looks blank — the next history row would take it over.
                  onSessionChanged={reloadPanes}
                  waitHintEnabled={look.waitTimeoutHintEnabled !== false}
                  timestampsEnabled={look.sendTimestampsEnabled !== false}
                  pulse={settingsPulse}
                  findPulse={findPulse}
                  needsProject={needsProject}
                  // 手输那条逃生口只在侧栏有一份 UI，所以先把栏打开再问。
                  onOpenProject={() => {
                    setRail(true);
                    adder.add("rail");
                  }}
                  onKeepHere={() => {
                    localStorage.setItem("rx-claim", "off");
                    setClaimed(true);
                  }}
                  onSettings={() => showPrefs()}
                />
              ) : null;
            })}
            {runtimes.length === 0 && (
              <div className="panes-empty">
                <span className="mk" aria-hidden="true">
                  ⌘
                </span>
                <p className="t">{t("没有打开的会话")}</p>
                <p className="h">{t("从左边挑一个，或者在当前文件夹开一个新的")}</p>
                <button onClick={() => void openPane({ root: tree[0]?.root }).catch(fail)}>{t("开一个新会话")}</button>
              </div>
            )}
          </div>

          {activePort && look.builtinBrowserEnabled !== false && (browserMode === "dock" || browserMode === "max") && (
            <BrowserDock
              key={active}
              port={activePort}
              mode={browserMode}
              suspended={!!settings}
              onMode={setBrowserMode}
              onMinimize={() => setBrowserMode("min")}
              onClose={closeBrowser}
              sideOpen={side}
              onSideToggle={toggleSide}
              width={browserW}
              onWidth={onBrowserW}
            />
          )}
          {!settings && activePort && look.builtinBrowserEnabled !== false && browserHasTabs && (browserMode === "min" || browserMode === "hidden") && (
            <button className="browser-restore" onClick={openBrowser} aria-label={t("恢复内置浏览器")}>
              <svg viewBox="0 0 16 16" aria-hidden="true">
                <circle cx="8" cy="8" r="5.4" />
                <path d="M2.8 8h10.4M8 2.6c1.7 1.5 2.6 3.3 2.6 5.4S9.7 11.9 8 13.4M8 2.6C6.3 4.1 5.4 5.9 5.4 8s.9 3.9 2.6 5.4" />
              </svg>
              <span>{t("浏览器")}</span>
            </button>
          )}

          {error && (
            <div className="errbar" role="alert">
              <span>{error}</span>
              <button onClick={() => setError("")}>{t("知道了")}</button>
            </div>
          )}
        </div>

        {/* 栏横过来时缝也横过来，把手跟着走：位置仍是「主区和度量之间」，形状和
            左边那枚一样，只是转了 90°。DOM 在栏之前，收起后它就落到窗口底边。 */}
        <button
          className="sidepeek"
          data-shut={side ? undefined : ""}
          title={side ? t("收起") : t("展开")}
          aria-label={side ? t("收起度量栏") : t("展开度量栏")}
          onClick={() => setSide(!side)}
        >
          <i className="knurl" aria-hidden="true" />
          <span className="dir" aria-hidden="true">
            {side ? "⌄" : "⌃"}
          </span>
        </button>

        <div className="side" ref={setSideHost} />
      </div>

      {settings && activePort && (
        <Settings
          port={activePort}
          status={report.status}
          theme={theme}
          onTheme={setTheme}
          contrast={contrast}
          weight={weight}
          onWeight={setWeight}
          look={look}
          onLook={onLook}
          onContrast={setContrast}
          onClose={hidePrefs}
          onChanged={onSettingsChanged}
          reloadThemes={reloadThemes}
          at={typeof settings === "string" ? settings : undefined}
          account={account}
          reloadAccount={reloadAccount}
        />
      )}
    </div>
  );
}
