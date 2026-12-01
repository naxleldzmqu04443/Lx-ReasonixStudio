import { useState } from "react";
import { t } from "../i18n";
import type { ProviderEntry, ProviderModelLimits } from "../port/port";
import { ModelChoice } from "./ModelChoice";
import { ProviderModelDialog, type ModelSettingsDraft } from "./ProviderModelDialog";
import { CompatibilityToggle } from "./CompatibilityToggle";
import { modelLimitSummary } from "./providerFormat";
import type { Port } from "./Providers";

// The reasoning vocabularies the kernel knows, in config's own spelling. Auto
// is the absence of a declaration, not a seventh shape.
const THINKING: [string, string][] = [
  ["", "自动 · 按模型和地址推断"],
  ["openai", "OpenAI reasoning_effort"],
  ["anthropic", "Anthropic thinking"],
  ["deepseek", "DeepSeek"],
  ["glm", "GLM enable_thinking"],
  ["kimi-k3", "Kimi K3"],
  ["none", "不发思考参数"],
];
const THINKING_MODE: [string, string][] = [
  ["", "自动 · 由端点决定"], ["enabled", "强制开启"], ["disabled", "强制关闭"], ["adaptive", "自适应"],
];

// Editing a saved connection. Headers and the extra body are typed as text and
// parsed here, because what a relay needs is not a shape this side can know.
export // Editing a saved source. Only what this form owns is sent: the entry keeps its
// prices, effort vocabularies and everything else the panel cannot show.
function EditConn({
  entry, port, busy, setBusy, onDone, onChanged,
}: {
  entry: ProviderEntry; port: Port; busy: string; setBusy: (b: string) => void;
  onDone: () => void; onChanged: () => void;
}) {
  const [baseUrl, setBaseUrl] = useState(entry.baseUrl);
  const [apiKey, setApiKey] = useState("");
  const [models, setModels] = useState<string[]>(entry.models);
  const [picked, setPicked] = useState<string[]>(entry.models);
  const [vision, setVision] = useState<string[]>(entry.visionModels ?? []);
  const [def, setDef] = useState(entry.default || entry.models[0] || "");
  const [err, setErr] = useState("");
  const [more, setMore] = useState(false);
  const [win, setWin] = useState(entry.contextWindow ? String(entry.contextWindow) : "");
  const [maxOut, setMaxOut] = useState(entry.maxOutputTokens ? String(entry.maxOutputTokens) : "");
  const [thinkingMode, setThinkingMode] = useState(entry.thinking ?? "");
  const [limits, setLimits] = useState<Record<string, ProviderModelLimits>>(entry.modelOverrides ?? {});
  const [modelDialog, setModelDialog] = useState<string | null>(null);
  const [modelError, setModelError] = useState("");
  const [think, setThink] = useState(entry.reasoningProtocol ?? "");
  const [heads, setHeads] = useState(headerLines(entry.headers));
  const [sessionHeaderOn, setSessionHeaderOn] = useState(Boolean(entry.sessionIdHeader?.trim()));
  const [sessionHeader, setSessionHeader] = useState(entry.sessionIdHeader?.trim() || "x-opencode-session");
  const [extra, setExtra] = useState(entry.extraBody ? JSON.stringify(entry.extraBody, null, 2) : "");
  const saving = busy === `edit:${entry.name}`;
  const extraBad = extra.trim() !== "" && parseExtraBody(extra) === null;
  const sessionHeaderBad = sessionHeaderOn && sessionHeader.trim() === "";
  const configured = compatibilityCount(win, maxOut, thinkingMode, think, heads, extra, sessionHeaderOn);

  const toggle = (list: string[], set: (v: string[]) => void, m: string) =>
    set(list.includes(m) ? list.filter((x) => x !== m) : [...list, m]);

  // Which rows may take images. The kernel answers per model now — one endpoint
  // serves an image-taking model beside text-only ones — so an older kernel that
  // only sends the connection-wide boolean still gets the old answer.
  const visionLocked = (_m: string) => entry.canSetVision === false;

  // A name the endpoint never reported. It lands ticked because typing it out
  // is already the answer to "do you want this one", and at the head of the
  // list because a new row three hundred names down reads as nothing happening.
  const addModel = (m: string) => {
    setModelError("");
    setModelDialog(m);
  };

  // The dialog's Save is the persistence boundary for model settings. It
  // writes immediately, refreshes the live runtime through /providers/edit,
  // and leaves the outer connection editor open for unrelated draft fields.
  const applyModel = async (draft: ModelSettingsDraft) => {
    if (saving) return;
    const contextWindow = Number(draft.contextWindow) || 0;
    const maxOutputTokens = Number(draft.maxOutputTokens) || 0;
    // The switch is authoritative, while a non-empty ratio protects the value
    // from a batched checkbox/input event arriving in the same click as Save.
    // Explicitly unchecking clears the field in ProviderModelDialog.
    const customCompaction = draft.customCompaction || draft.compactionRatio.trim() !== "";
    const compactRatio = customCompaction ? Number(draft.compactionRatio) || 0 : 0;
    const nextModels = models.includes(draft.model) ? models : [draft.model, ...models];
    const nextPicked = picked.includes(draft.model) ? picked : [...picked, draft.model];
    const nextVision = draft.vision
      ? [...new Set([...vision, draft.model])]
      : vision.filter((model) => model !== draft.model);
    const nextDefault = nextPicked.includes(def) ? def : nextPicked[0] ?? "";

    setBusy(`edit:${entry.name}`);
    setModelError("");
    try {
      const saved = await port.editProviderModel({
        name: entry.name,
        model: draft.model,
        contextWindow,
        maxOutputTokens,
        compactRatio,
        compactionEffort: draft.compactionEffort,
        customCompaction,
        vision: draft.vision,
      });
      if (saved.customCompaction !== customCompaction ||
          (customCompaction && saved.compactRatio !== compactRatio)) {
        throw new Error(t("模型压缩阈值没有写入配置，请重试。"));
      }
      const savedLimits = {
        contextWindow: saved.contextWindow ?? 0,
        maxOutputTokens: saved.maxOutputTokens ?? 0,
        compactRatio: saved.customCompaction ? saved.compactRatio ?? 0 : 0,
        compactionEffort: saved.compactionEffort ?? "",
        efforts: limits[draft.model]?.efforts,
      };
      setModels(nextModels);
      setPicked(nextPicked);
      setVision(nextVision);
      setLimits({ ...limits, [draft.model]: savedLimits });
      setDef(nextDefault);
      setModelDialog(null);
      onChanged();
    } catch (e) {
      setModelError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  };

  // Re-asking the endpoint is how a source that gained models catches up; the
  // ticks the user already made survive it.
  // A blank key field means "keep the stored one", so re-probing has to go
  // through the saved source. Sending the empty field instead probes as a
  // provider with no credential at all, which fails before it reaches the host.
  const refetch = async () => {
    setBusy(`edit:${entry.name}`);
    setErr("");
    try {
      const found = apiKey.trim()
        ? (await port.probeProvider(baseUrl.trim(), apiKey.trim())).models
        : (await port.checkProvider(entry.name)).models ?? [];
      if (found.length === 0) throw new Error("这个端点没报出任何聊天模型");
      setModels([...new Set([...found, ...picked])]);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  };

  const save = async () => {
    setBusy(`edit:${entry.name}`);
    setErr("");
    try {
      await port.editProvider({
        name: entry.name,
        baseUrl: baseUrl.trim(),
        apiKey: apiKey.trim(),
        models: picked,
        default: picked.includes(def) ? def : picked[0] ?? "",
        vision: vision.filter((m) => picked.includes(m)),
        contextWindow: Number(win) || 0,
        maxOutputTokens: Number(maxOut) || 0,
        thinking: thinkingMode,
        modelOverrides: Object.fromEntries(Object.entries(limits).filter(([model]) => picked.includes(model))),
        reasoningProtocol: think,
        headers: parseHeaders(heads),
        sessionIdHeader: sessionHeaderOn ? sessionHeader.trim() : "",
        extraBody: parseExtraBody(extra) ?? {},
      });
      onDone();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy("");
    }
  };

  return (
    <div className="addp" data-edit>
      <div className="fields">
        <label className="grow full">
          <span>{t("接口地址")}</span>
          <input value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} spellCheck={false} />
        </label>
        <label className="grow full">
          <span>{t("API Key（留空就不动它）")}</span>
          <input type="password" value={apiKey} placeholder="········"
            onChange={(e) => setApiKey(e.target.value)} spellCheck={false} />
        </label>
      </div>

      <div className="mlist">
        <span className="mlb">
          {t("模型 · 已启用 {on}/{all}", { on: picked.length, all: models.length })}{" · "}
          {t(entry.canSetVision === false ? "这个端点不接受图片输入，勾了也不会生效" : "勾「读图」的才会收到图片")}
        </span>
        <ModelChoice
          models={models}
          picked={picked}
          vision={vision}
          def={def}
          visionLocked={visionLocked}
          onToggle={(m) => toggle(picked, setPicked, m)}
          onVision={(m) => toggle(vision, setVision, m)}
          onDefault={setDef}
          onAdd={addModel}
          onConfigure={addModel}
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
        efforts={limits[modelDialog]?.efforts ?? entry.efforts}
        isNew={!models.includes(modelDialog)} duplicate={(model) => models.includes(model)} visionLocked={visionLocked(modelDialog)}
        busy={saving} error={modelError} onClose={() => setModelDialog(null)} onApply={applyModel}
        onDelete={models.includes(modelDialog) ? () => { setModels((cur) => cur.filter((m) => m !== modelDialog)); setPicked((cur) => cur.filter((m) => m !== modelDialog)); setVision((cur) => cur.filter((m) => m !== modelDialog)); setModelDialog(null); } : undefined}
      />}

      <CompatibilityToggle expanded={more} configured={configured} onClick={() => setMore((v) => !v)} />

      {more && (
        <div className="fields compat">
          <label className="grow full">
            <span>{t("上下文窗口（tokens）")}</span>
            <input
              inputMode="numeric"
              value={win}
              placeholder={t("留空 = 用内置的已知值；自己加的来源没有内置值，那就是不压缩")}
              onChange={(e) => setWin(e.target.value.replace(/\D/g, ""))}
            />
            <i className="tip">
              {t("填模型文档写的上下文上限，不是最大输出。填小了会一直压缩，填大了会在真到上限时被端点拒绝。")}
            </i>
          </label>
          <label className="grow">
            <span>{t("默认最大输出 Tokens")}</span>
            <input type="number" min={-1} value={maxOut} placeholder={t("留空 = 自动")}
              onChange={(e) => setMaxOut(e.target.value)} />
            <i className="tip">{t("模型没有单独设置时继承这里；-1 表示不发送可选上限。")}</i>
          </label>
          <label className="grow">
            <span>{t("Thinking 模式覆盖")}</span>
            <select value={thinkingMode} onChange={(e) => setThinkingMode(e.target.value as NonNullable<ProviderEntry["thinking"]>)}>
              {THINKING_MODE.map(([value, label]) => <option key={value} value={value}>{t(label)}</option>)}
            </select>
            <i className="tip">{t("覆盖端点默认的 thinking.type；不确定时保持自动。")}</i>
          </label>
          <label className="grow full">
            <span>{t("思考参数")}</span>
            <select value={think} onChange={(e) => setThink(e.target.value)}>
              {THINKING.map(([value, label]) => (
                <option key={value} value={value}>
                  {t(label)}
                </option>
              ))}
            </select>
            <i className="tip">
              {t("端点用哪种写法控制思考深度。探不出来 —— 中转站转发的是别人的模型，只有你知道后面是什么。选了才有推理强度可调；选错了请求会被端点拒。")}
            </i>
          </label>
          <label className="grow full">
            <span>{t("额外请求头")}</span>
            <textarea
              rows={3}
              value={heads}
              spellCheck={false}
              placeholder={"HTTP-Referer: https://example.com\nX-Title: Reasonix"}
              onChange={(e) => setHeads(e.target.value)}
            />
            <i className="tip">{t("一行一个 名字: 值。中转站常要它来认站点；密钥仍然走上面那栏。")}</i>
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
            <textarea
              rows={4}
              value={extra}
              spellCheck={false}
              placeholder={'{\n  "enable_thinking": true\n}'}
              onChange={(e) => setExtra(e.target.value)}
              aria-invalid={extraBad || undefined}
            />
            <i className="tip">
              {t("会并进请求体的顶层。model、messages、tools、stream 这些仍由内核说了算，写了也不生效。")}
            </i>
          </label>
          {extraBad && <div className="why">{t("这段不是合法的 JSON 对象，保存会被拒绝。")}</div>}
        </div>
      )}

      {err && (
        <div className="find" data-lvl="warn">
          <span className="t">{t("没保存成功")}</span>
          <span className="why">{err}</span>
        </div>
      )}

      <div className="acts">
        <button className="act" data-primary onClick={save} disabled={busy !== "" || picked.length === 0 || extraBad || sessionHeaderBad}>
          {t(saving ? "保存中…" : "保存")}
        </button>
        <button className="act" onClick={refetch} disabled={busy !== ""}
          title={t("重新问这个端点要一次模型列表 —— 它上新或下架模型之后用")}>
          {t("重新问一次有哪些模型")}
        </button>
        <button className="act" onClick={onDone} disabled={busy !== ""}>{t("取消")}</button>
      </div>
    </div>
  );
}

// The three compatibility fields move between a config object and the text the
// user types. Headers are one "name: value" per line because that is how the
// gateway's own documentation writes them.
function headerLines(headers?: Record<string, string>): string {
  return Object.entries(headers ?? {})
    .map(([k, v]) => `${k}: ${v}`)
    .join("\n");
}

function parseHeaders(text: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const at = line.indexOf(":");
    if (at <= 0) continue;
    const name = line.slice(0, at).trim();
    const value = line.slice(at + 1).trim();
    if (name && value) out[name] = value;
  }
  return out;
}

// null means "typed but not valid JSON yet", which is different from an empty
// object — the save button reads the difference rather than sending garbage.

// null means "typed but not valid JSON yet", which is different from an empty
// object — the save button reads the difference rather than sending garbage.
function parseExtraBody(text: string): Record<string, unknown> | null {
  if (!text.trim()) return {};
  try {
    const parsed: unknown = JSON.parse(text);
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
    return parsed as Record<string, unknown>;
  } catch {
    return null;
  }
}

function compatibilityCount(win: string, maxOut: string, thinking: string, protocol: string, heads: string, extra: string, sessionHeader: boolean): number {
  const body = parseExtraBody(extra);
  return [win.trim(), maxOut.trim(), thinking, protocol, Object.keys(parseHeaders(heads)).length,
    body ? Object.keys(body).length : 0, sessionHeader].filter(Boolean).length;
}
