import { useEffect, useState } from "react";
import { t } from "../i18n";
import type { Protocol, ProviderEntry, ProviderModelLimits, ProviderProbe } from "../port/port";
import { ModelChoice } from "./ModelChoice";
import { ProviderModelDialog, type ModelSettingsDraft } from "./ProviderModelDialog";
import { CompatibilityToggle } from "./CompatibilityToggle";
import { modelLimitSummary } from "./providerFormat";
import { KIND_LABEL, hostOf, nameFrom, vendorLabel } from "./vendors";
import type { Port } from "./Providers";

// Adding a connection asks two questions — where, and with what key. Everything
// else is knowable by asking the endpoint, so it is asked rather than typed.
export function AddProvider({
  port, taken, known, onDone, onCancel,
}: {
  port: Port; taken: string[]; known: ProviderEntry[]; onDone: () => void; onCancel: () => void;
}) {
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [probe, setProbe] = useState<ProviderProbe | null>(null);
  const [catalog, setCatalog] = useState<Protocol[]>([]);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  // The endpoint says which wires are on the table and the kernel says what
  // each one is, so neither list is written here.
  useEffect(() => {
    port.protocols().then(setCatalog).catch(() => setCatalog([]));
  }, [port]);
  const choices = probe ? (probe.kinds?.length ? probe.kinds : [probe.kind]) : [];
  const searchOn = choices.filter((k) => catalog.find((p) => p.kind === k)?.serverWebSearch);
  const searchSplit = searchOn.length > 0 && searchOn.length < choices.length;

  // Everything below is editable after the probe, because every one of these
  // is something the endpoint could not tell us for certain.
  const [name, setName] = useState("");
  const [kind, setKind] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  // What the probe reported, plus anything typed in. Kept apart from `probe` so
  // an added name survives without pretending the endpoint reported it.
  const [models, setModels] = useState<string[]>([]);
  const [vision, setVision] = useState<string[]>([]);
  const [limits, setLimits] = useState<Record<string, ProviderModelLimits>>({});
  const [modelDialog, setModelDialog] = useState<string | null>(null);
  const [more, setMore] = useState(false);
  const [win, setWin] = useState("");
  const [maxOut, setMaxOut] = useState("");
  const [reasoningProtocol, setReasoningProtocol] = useState("");
  const [thinkingMode, setThinkingMode] = useState("");
  const [heads, setHeads] = useState("");
  const [sessionHeaderOn, setSessionHeaderOn] = useState(false);
  const [sessionHeader, setSessionHeader] = useState("x-opencode-session");
  const [extra, setExtra] = useState("");
  const extraParsed = parseExtraBody(extra);
  const extraBad = extra.trim() !== "" && extraParsed === null;
  const sessionHeaderBad = sessionHeaderOn && sessionHeader.trim() === "";
  const configured = compatibilityCount(win, maxOut, thinkingMode, reasoningProtocol, heads, extra, sessionHeaderOn);

  // A source already at this host changes what a blank key means: another door
  // onto that account rather than an account with no credential.
  const sibling = known.find((p) => hostOf(p.baseUrl) === hostOf(baseUrl) && baseUrl.trim() !== "");

  const connect = async () => {
    setBusy(true);
    setErr("");
    try {
      const got = await port.probeProvider(baseUrl.trim(), apiKey.trim());
      setProbe(got);
      setKind(got.kind);
      setModels(got.models);
      setPicked(got.models.slice(0, 8));
      setVision(got.vision.filter((model) => got.models.slice(0, 8).includes(model)));
      setLimits({});
      setName(uniqueName(nameFrom(baseUrl), taken));
    } catch (e) {
      setProbe(null);
      setErr(String(e instanceof Error ? e.message : e));
    } finally {
      setBusy(false);
    }
  };

  const save = async () => {
    if (!probe) return;
    setBusy(true);
    setErr("");
    try {
      await port.saveProvider({
        name: name.trim(),
        kind,
        baseUrl: baseUrl.trim(),
        apiKey: apiKey.trim(),
        models: picked,
        default: picked[0] ?? "",
        authHeader: probe.authHeader,
        noProxy: probe.noProxy,
        effort: "",
        vision: vision.filter((m) => picked.includes(m)),
        contextWindow: Number(win) || 0,
        maxOutputTokens: maxOut.trim() === "-1" ? -1 : Number(maxOut) || 0,
        thinking: thinkingMode,
        modelOverrides: Object.fromEntries(Object.entries(limits).filter(([model]) => picked.includes(model))),
        headers: parseHeaders(heads),
        sessionIdHeader: sessionHeaderOn ? sessionHeader.trim() : "",
        extraBody: extraParsed ?? {},
        reasoningProtocol,
      });
      onDone();
    } catch (e) {
      setErr(String(e instanceof Error ? e.message : e));
    } finally {
      setBusy(false);
    }
  };

  const toggle = (m: string) =>
    setPicked((cur) => (cur.includes(m) ? cur.filter((x) => x !== m) : [...cur, m]));

  const addModel = (m: string) => {
    setModelDialog(m);
  };

  const applyModel = (draft: ModelSettingsDraft) => {
    setModels((cur) => cur.includes(draft.model) ? cur : [draft.model, ...cur]);
    setPicked((cur) => cur.includes(draft.model) ? cur : [...cur, draft.model]);
    setLimits((cur) => ({ ...cur, [draft.model]: {
      contextWindow: Number(draft.contextWindow) || 0,
      maxOutputTokens: Number(draft.maxOutputTokens) || 0,
      compactRatio: draft.customCompaction ? Number(draft.compactionRatio) || 0 : 0,
      compactionEffort: draft.compactionEffort,
    } }));
    setVision((cur) => draft.vision ? [...new Set([...cur, draft.model])] : cur.filter((m) => m !== draft.model));
    setModelDialog(null);
  };

  return (
    <div className="addp">
      <div className="fields">
        <label className="grow full">
          <span>{t("接口地址")}</span>
          <input
            value={baseUrl}
            placeholder="https://api.moonshot.cn/v1"
            onChange={(e) => setBaseUrl(e.target.value)}
            spellCheck={false}
          />
        </label>
        <label className="grow full">
          <span>API Key{t(sibling ? "（留空就用现有那个来源的 key）" : "")}</span>
          <input type="password" value={apiKey} placeholder={sibling ? "········" : ""}
            onChange={(e) => setApiKey(e.target.value)} spellCheck={false} />
        </label>
        {sibling && (
          <p className="acct-note">
            这个地址上已经有「{vendorLabel(hostOf(sibling.baseUrl))}」了。留空 key
            {t("就是给它再开一扇门，两条会并成同一个来源、由「接入方式」切换；填了 key就是这台机器上的另一个账号，各算各的。")}
          </p>
        )}
      </div>

      <div className="acts">
        <button className="act" data-primary onClick={connect} disabled={busy || baseUrl.trim() === ""}>
          {t(busy && !probe ? "连接中…" : "连一下试试")}
        </button>
        <button className="act" onClick={onCancel} disabled={busy}>
          {t("取消")}
        </button>
      </div>

      {err && (
        <div className="find" data-lvl="warn">
          <span className="t">{t("连不上")}</span>
          <span className="why">{err}</span>
        </div>
      )}

      {probe && (
        <>
          {/* The heading says these are guesses, so no row has to repeat it. */}
          <p className="acct-note">{t("探到了下面这些。都是猜的，不对就改。")}</p>

          <div className="fields">
            <label className="grow">
              <span>{t("名字")}</span>
              <input value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} />
            </label>
            <label className="grow">
              <span>{t("接入方式")}</span>
              <select value={kind} onChange={(e) => setKind(e.target.value)}>
                {choices.map((k) => (
                  <option key={k} value={k}>{t(KIND_LABEL[k] ?? k)}</option>
                ))}
              </select>
            </label>
          </div>
          {searchSplit && (
            <p className="acct-note">
              {t("这个地址两条线都答得上来。{on} 那条上联网搜索由供应商自己跑，另一条没有 —— 那是协议的差别，不是设置。", {
                on: searchOn.map((k) => t(KIND_LABEL[k] ?? k)).join("、"),
              })}
            </p>
          )}
          {probe.ambiguous && (
            <p className="acct-note">
              {t("两种接入方式的模型列表它都答得上来，光看列表分不出来 —— 聊天入口通常不在同一个路径下，选错了聊天会报错。要两条都用就再添加一次、选另一个。")}
            </p>
          )}
          {probe.noProxy && (
            <p className="acct-note">{t("走代理连不上、直连可以，已经记成「这个来源不走代理」。")}</p>
          )}

          <div className="mlist">
            <span className="mlb">
              {t("模型 · 已启用 {on}/{all}", { on: picked.length, all: models.length })}
            </span>
            <ModelChoice
              models={models}
              picked={picked}
              vision={vision}
              onToggle={toggle}
              onVision={(m) => setVision((cur) => cur.includes(m) ? cur.filter((x) => x !== m) : [...cur, m])}
              onAdd={addModel}
              onConfigure={setModelDialog}
              modelSummary={(m) => modelLimitSummary(limits[m], Number(win) || 0)}
            />
          </div>

          {modelDialog && <ProviderModelDialog
            initial={{ model: modelDialog, contextWindow: limits[modelDialog]?.contextWindow ? String(limits[modelDialog].contextWindow) : "",
              maxOutputTokens: limits[modelDialog]?.maxOutputTokens ? String(limits[modelDialog].maxOutputTokens) : "",
              customCompaction: Boolean(limits[modelDialog]?.compactRatio),
              compactionRatio: limits[modelDialog]?.compactRatio ? String(limits[modelDialog].compactRatio) : "",
              compactionEffort: limits[modelDialog]?.compactionEffort ?? "",
          vision: vision.includes(modelDialog) }}
            efforts={probe?.efforts}
            isNew={!models.includes(modelDialog)} duplicate={(model) => models.includes(model)} visionLocked={false} onClose={() => setModelDialog(null)} onApply={applyModel}
            onDelete={models.includes(modelDialog) ? () => { setModels((cur) => cur.filter((m) => m !== modelDialog)); setPicked((cur) => cur.filter((m) => m !== modelDialog)); setVision((cur) => cur.filter((m) => m !== modelDialog)); setModelDialog(null); } : undefined}
          />}

          <CompatibilityToggle expanded={more} configured={configured} onClick={() => setMore((value) => !value)} />
          {more && <div className="fields compat">
            <label className="grow">
              <span>{t("默认上下文窗口（tokens）")}</span>
              <input type="number" min={0} value={win} placeholder={t("留空 = 使用内置值")}
                onChange={(e) => setWin(e.target.value)} />
              <i className="tip">{t("模型没有单独设置时继承这里。")}</i>
            </label>
            <label className="grow">
              <span>{t("默认最大输出 Tokens")}</span>
              <input type="number" min={-1} value={maxOut} placeholder={t("留空 = 自动")}
                onChange={(e) => setMaxOut(e.target.value)} />
              <i className="tip">{t("-1 表示不发送可选的输出上限。")}</i>
            </label>
            <label className="grow">
              <span>{t("推理参数协议")}</span>
              <select value={reasoningProtocol} onChange={(e) => setReasoningProtocol(e.target.value)}>
                {[["", "自动"], ["openai", "OpenAI reasoning_effort"], ["anthropic", "Anthropic thinking"], ["deepseek", "DeepSeek"], ["glm", "GLM enable_thinking"], ["kimi-k3", "Kimi K3"], ["none", "不发送"]].map(([value, label]) => <option key={value} value={value}>{t(label)}</option>)}
              </select>
            </label>
            <label className="grow">
              <span>{t("Thinking 模式覆盖")}</span>
              <select value={thinkingMode} onChange={(e) => setThinkingMode(e.target.value)}>
                {[["", "自动 · 由端点决定"], ["enabled", "强制开启"], ["disabled", "强制关闭"], ["adaptive", "自适应"]].map(([value, label]) => <option key={value} value={value}>{t(label)}</option>)}
              </select>
            </label>
            <label className="grow full">
              <span>{t("额外请求头")}</span>
              <textarea rows={3} value={heads} placeholder={"HTTP-Referer: https://example.com\nX-Title: Reasonix"} onChange={(e) => setHeads(e.target.value)} />
            </label>
            <div className="session-header full">
              <label className="session-header-toggle">
                <input type="checkbox" checked={sessionHeaderOn} onChange={(e) => setSessionHeaderOn(e.target.checked)} />
                <span>{t("请求头自动填充会话 ID")}</span>
              </label>
              <input value={sessionHeader} disabled={!sessionHeaderOn} aria-invalid={sessionHeaderBad || undefined}
                onChange={(e) => setSessionHeader(e.target.value)} spellCheck={false} />
              <i className="tip">{t("同一会话始终发送相同 ID，新会话使用新的 ID。右侧只填写请求头字段名，值由 Studio 自动生成（OpenCode 可能需要此项）")}</i>
            </div>
            <label className="grow full">
              <span>{t("额外请求体")}</span>
              <textarea rows={4} value={extra} placeholder={'{\n  "enable_thinking": true\n}'} aria-invalid={extraBad || undefined} onChange={(e) => setExtra(e.target.value)} />
            </label>
            {extraBad && <div className="why">{t("这段不是合法的 JSON 对象，保存会被拒绝。")}</div>}
          </div>}

          <div className="acts">
            <button className="act" data-primary onClick={save} disabled={busy || picked.length === 0 || name.trim() === "" || extraBad || sessionHeaderBad}>
              {t(busy ? "保存中…" : "添加")}
            </button>
          </div>
        </>
      )}
    </div>
  );
}

function parseHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const at = line.indexOf(":");
    if (at <= 0) continue;
    const key = line.slice(0, at).trim();
    const value = line.slice(at + 1).trim();
    if (key && value) out[key] = value;
  }
  return out;
}

function parseExtraBody(text: string): Record<string, unknown> | null {
  if (!text.trim()) return {};
  try {
    const value: unknown = JSON.parse(text);
    return value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : null;
  } catch { return null; }
}

function compatibilityCount(win: string, maxOut: string, thinking: string, protocol: string, heads: string, extra: string, sessionHeader: boolean): number {
  const body = parseExtraBody(extra);
  return [win.trim(), maxOut.trim(), thinking, protocol, Object.keys(parseHeaders(heads)).length,
    body ? Object.keys(body).length : 0, sessionHeader].filter(Boolean).length;
}

// A second provider from the same vendor must not overwrite the first.

// A second provider from the same vendor must not overwrite the first.
function uniqueName(base: string, taken: string[]): string {
  if (!taken.includes(base)) return base;
  for (let i = 2; i < 100; i++) {
    if (!taken.includes(`${base}-${i}`)) return `${base}-${i}`;
  }
  return base;
}

// The three compatibility fields move between a config object and the text the
// user types. Headers are one "name: value" per line because that is how the
// gateway's own documentation writes them.
