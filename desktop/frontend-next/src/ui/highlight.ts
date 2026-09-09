// highlight — the syntax engine behind markdown code blocks.
//
// highlight.js core with the same language set the desktop frontend
// registers, so a fence tag that lights up there lights up here too. Token
// colors are themed in app.css (.hljs-*) against this app's palette instead
// of a stock highlight.js theme.
//
// A fence with no resolvable language renders escaped plain text, and the
// budget caps keep a single enormous block from stalling the transcript —
// both policies match the desktop frontend. The LRU cache absorbs the
// re-renders of a settled block while a later block is still streaming.

import hljs from "highlight.js/lib/core";
import apache from "highlight.js/lib/languages/apache";
import bash from "highlight.js/lib/languages/bash";
import c from "highlight.js/lib/languages/c";
import clojure from "highlight.js/lib/languages/clojure";
import cmake from "highlight.js/lib/languages/cmake";
import coffeescript from "highlight.js/lib/languages/coffeescript";
import cpp from "highlight.js/lib/languages/cpp";
import csharp from "highlight.js/lib/languages/csharp";
import css from "highlight.js/lib/languages/css";
import dart from "highlight.js/lib/languages/dart";
import diff from "highlight.js/lib/languages/diff";
import dockerfile from "highlight.js/lib/languages/dockerfile";
import elixir from "highlight.js/lib/languages/elixir";
import erlang from "highlight.js/lib/languages/erlang";
import fsharp from "highlight.js/lib/languages/fsharp";
import go from "highlight.js/lib/languages/go";
import gradle from "highlight.js/lib/languages/gradle";
import graphql from "highlight.js/lib/languages/graphql";
import groovy from "highlight.js/lib/languages/groovy";
import haskell from "highlight.js/lib/languages/haskell";
import ini from "highlight.js/lib/languages/ini";
import java from "highlight.js/lib/languages/java";
import javascript from "highlight.js/lib/languages/javascript";
import json from "highlight.js/lib/languages/json";
import julia from "highlight.js/lib/languages/julia";
import kotlin from "highlight.js/lib/languages/kotlin";
import latex from "highlight.js/lib/languages/latex";
import less from "highlight.js/lib/languages/less";
import lua from "highlight.js/lib/languages/lua";
import makefile from "highlight.js/lib/languages/makefile";
import markdown from "highlight.js/lib/languages/markdown";
import matlab from "highlight.js/lib/languages/matlab";
import nginx from "highlight.js/lib/languages/nginx";
import objectivec from "highlight.js/lib/languages/objectivec";
import perl from "highlight.js/lib/languages/perl";
import php from "highlight.js/lib/languages/php";
import powershell from "highlight.js/lib/languages/powershell";
import properties from "highlight.js/lib/languages/properties";
import protobuf from "highlight.js/lib/languages/protobuf";
import python from "highlight.js/lib/languages/python";
import r from "highlight.js/lib/languages/r";
import ruby from "highlight.js/lib/languages/ruby";
import rust from "highlight.js/lib/languages/rust";
import scala from "highlight.js/lib/languages/scala";
import scss from "highlight.js/lib/languages/scss";
import sql from "highlight.js/lib/languages/sql";
import swift from "highlight.js/lib/languages/swift";
import typescript from "highlight.js/lib/languages/typescript";
import vbnet from "highlight.js/lib/languages/vbnet";
import vim from "highlight.js/lib/languages/vim";
import xml from "highlight.js/lib/languages/xml";
import yaml from "highlight.js/lib/languages/yaml";

hljs.registerLanguage("apache", apache);
hljs.registerLanguage("bash", bash);
hljs.registerLanguage("c", c);
hljs.registerLanguage("clojure", clojure);
hljs.registerLanguage("cmake", cmake);
hljs.registerLanguage("coffeescript", coffeescript);
hljs.registerLanguage("cpp", cpp);
hljs.registerLanguage("csharp", csharp);
hljs.registerLanguage("css", css);
hljs.registerLanguage("dart", dart);
hljs.registerLanguage("diff", diff);
hljs.registerLanguage("dockerfile", dockerfile);
hljs.registerLanguage("elixir", elixir);
hljs.registerLanguage("erlang", erlang);
hljs.registerLanguage("fsharp", fsharp);
hljs.registerLanguage("go", go);
hljs.registerLanguage("gradle", gradle);
hljs.registerLanguage("graphql", graphql);
hljs.registerLanguage("groovy", groovy);
hljs.registerLanguage("haskell", haskell);
hljs.registerLanguage("ini", ini);
hljs.registerLanguage("java", java);
hljs.registerLanguage("javascript", javascript);
hljs.registerLanguage("json", json);
hljs.registerLanguage("julia", julia);
hljs.registerLanguage("kotlin", kotlin);
hljs.registerLanguage("latex", latex);
hljs.registerLanguage("less", less);
hljs.registerLanguage("lua", lua);
hljs.registerLanguage("makefile", makefile);
hljs.registerLanguage("markdown", markdown);
hljs.registerLanguage("matlab", matlab);
hljs.registerLanguage("nginx", nginx);
hljs.registerLanguage("objectivec", objectivec);
hljs.registerLanguage("perl", perl);
hljs.registerLanguage("php", php);
hljs.registerLanguage("powershell", powershell);
hljs.registerLanguage("properties", properties);
hljs.registerLanguage("protobuf", protobuf);
hljs.registerLanguage("python", python);
hljs.registerLanguage("r", r);
hljs.registerLanguage("ruby", ruby);
hljs.registerLanguage("rust", rust);
hljs.registerLanguage("scala", scala);
hljs.registerLanguage("scss", scss);
hljs.registerLanguage("sql", sql);
hljs.registerLanguage("swift", swift);
hljs.registerLanguage("typescript", typescript);
hljs.registerLanguage("vbnet", vbnet);
hljs.registerLanguage("vim", vim);
hljs.registerLanguage("xml", xml);
hljs.registerLanguage("yaml", yaml);

// Text-node escaping only: used where the result is injected as element
// content, never as an attribute value — quotes are deliberately left alone.
export function escapeHtml(s: string): string {
  return s.replace(/[&<>]/g, (c) => (c === "&" ? "&amp;" : c === "<" ? "&lt;" : "&gt;"));
}

export const MAX_HIGHLIGHT_BYTES = 512 * 1024;
export const MAX_HIGHLIGHT_LINES = 20_000;

// The same highlight budget the desktop frontend applies to chat blocks: a
// block that breaks either cap renders as escaped plain text, nothing is ever
// truncated. Measured here without allocating another copy of the source.
export function shouldHighlightSource(source: string): boolean {
  let bytes = 0;
  let lines = 1;
  for (let i = 0; i < source.length; i += 1) {
    const codeUnit = source.charCodeAt(i);
    if (codeUnit === 10) {
      lines += 1;
      if (lines > MAX_HIGHLIGHT_LINES) return false;
    }
    if (codeUnit < 0x80) {
      bytes += 1;
    } else if (codeUnit < 0x800) {
      bytes += 2;
    } else if (
      codeUnit >= 0xd800
      && codeUnit <= 0xdbff
      && i + 1 < source.length
      && source.charCodeAt(i + 1) >= 0xdc00
      && source.charCodeAt(i + 1) <= 0xdfff
    ) {
      bytes += 4;
      i += 1;
    } else {
      bytes += 3;
    }
    if (bytes > MAX_HIGHLIGHT_BYTES) return false;
  }
  return true;
}

// resolveLang maps a fence tag to a registered language; hljs.getLanguage
// also honors each language's own alias table (js→javascript, sh→bash, …).
// Returns "" when nothing can highlight it (caller renders plain text).
export function resolveLang(lang?: string): string {
  if (!lang) return "";
  const l = lang.toLowerCase();
  return hljs.getLanguage(l) ? l : "";
}

// LRU cache for highlighted output. The same block re-renders while a later
// block streams; a highlight() walk for a large block shows up in the profile,
// and a settled block costs a Map.get() thereafter.
const HL_CACHE_MAX = 200;

function hashCode(s: string): number {
  let h = 5381;
  for (let i = 0; i < s.length; i++) h = ((h << 5) + h + s.charCodeAt(i)) | 0;
  return h;
}

interface CacheEntry {
  code: string;
  html: string;
}
const hlCache = new Map<number, CacheEntry>();

function cacheGet(code: string, lang: string): string | null {
  const key = hashCode(lang + "\0" + code);
  const e = hlCache.get(key);
  if (!e) return null;
  // Defend against the (rare) hash collision: the stored code must match.
  if (e.code !== code) return null;
  hlCache.delete(key);
  hlCache.set(key, e);
  return e.html;
}

function cachePut(code: string, lang: string, html: string): void {
  const key = hashCode(lang + "\0" + code);
  if (hlCache.has(key)) hlCache.delete(key);
  hlCache.set(key, { code, html });
  while (hlCache.size > HL_CACHE_MAX) {
    const oldest = hlCache.keys().next().value;
    if (oldest === undefined) break;
    hlCache.delete(oldest);
  }
}

// highlightToHtml returns highlighted token HTML for the given code, or
// escaped plain text when the language is unknown or the block exceeds the
// budget. ignoreIllegals so partial/streaming snippets never throw.
export function highlightToHtml(code: string, lang?: string): string {
  const resolved = resolveLang(lang);
  if (!resolved) return escapeHtml(code);
  if (!shouldHighlightSource(code)) return escapeHtml(code);
  const cached = cacheGet(code, resolved);
  if (cached !== null) return cached;
  let html: string;
  try {
    html = hljs.highlight(code, { language: resolved, ignoreIllegals: true }).value;
  } catch {
    return escapeHtml(code);
  }
  cachePut(code, resolved, html);
  return html;
}