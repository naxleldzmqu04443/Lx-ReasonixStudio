import { memo, useMemo } from "react";
import { highlightToHtml } from "./highlight";

// A fenced code block from model output. Highlight.js escapes everything it
// emits, so the injected HTML is safe; a block with an unknown language (or
// one past the highlight budget) renders escaped plain text in the same box,
// so nothing reads as missing. The fence's own class — .term — keeps the
// block visually identical to the terminal boxes every tool result renders in.
export const CodeBlock = memo(function CodeBlock({ value, language }: { value: string; language?: string }) {
  const html = useMemo(() => highlightToHtml(value, language), [language, value]);
  return (
    <pre className="term code">
      <code dangerouslySetInnerHTML={{ __html: html }} data-lang={language} />
    </pre>
  );
});