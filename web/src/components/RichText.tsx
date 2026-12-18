import React from "react";

function renderInline(text: string): React.ReactNode[] {
  const parts: React.ReactNode[] = [];
  const pattern = /(`[^`]+`|\*\*[^*]+\*\*|\[[^\]]+\]\([^)]+\))/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let keyIdx = 0;

  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      parts.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith("`") && token.endsWith("`")) {
      parts.push(
        <code
          key={`c-${keyIdx++}`}
          className="px-1.5 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] text-[var(--fg-primary)] font-mono text-[12px]"
        >
          {token.slice(1, -1)}
        </code>
      );
    } else if (token.startsWith("**") && token.endsWith("**")) {
      parts.push(
        <strong key={`b-${keyIdx++}`} className="font-semibold text-[var(--fg-strong)]">
          {token.slice(2, -2)}
        </strong>
      );
    } else {
      const linkMatch = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(token);
      if (linkMatch) {
        const [, label, href] = linkMatch;
        const safeHref = href && /^(https?:\/\/|\/|#)/i.test(href) ? href : undefined;
        parts.push(
          safeHref ? (
            <a
              key={`a-${keyIdx++}`}
              href={safeHref}
              target={safeHref.startsWith("http") ? "_blank" : undefined}
              rel="noreferrer"
              className="text-[var(--data-secondary)] hover:underline"
            >
              {label}
            </a>
          ) : (
            <span key={`a-${keyIdx++}`} className="underline">
              {label}
            </span>
          )
        );
      } else {
        parts.push(token);
      }
    }
    lastIndex = pattern.lastIndex;
  }

  if (lastIndex < text.length) {
    parts.push(text.slice(lastIndex));
  }
  return parts;
}

export const RichText: React.FC<{ content: string; className?: string }> = ({ content, className = "" }) => {
  if (!content || !content.trim()) return null;

  const lines = content.replace(/\r\n/g, "\n").split("\n");
  const blocks: React.ReactNode[] = [];
  let i = 0;
  let key = 0;

  while (i < lines.length) {
    const line = lines[i] ?? "";

    if (line.startsWith("```")) {
      const lang = line.slice(3).trim();
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !(lines[i] ?? "").startsWith("```")) {
        codeLines.push(lines[i] ?? "");
        i++;
      }
      i++; // skip closing fence
      blocks.push(
        <div key={`code-${key++}`} className="my-2 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] overflow-hidden">
          {lang ? (
            <div className="px-3 py-1 text-[10.5px] font-mono text-[var(--fg-tertiary)] border-b border-[var(--border-subtle)]">
              {lang}
            </div>
          ) : null}
          <pre className="p-3 overflow-x-auto text-[12px] leading-relaxed font-mono text-[var(--fg-prose)]">
            <code>{codeLines.join("\n")}</code>
          </pre>
        </div>
      );
      continue;
    }

    if (line.startsWith("# ")) {
      blocks.push(
        <h2 key={`h1-${key++}`} className="text-[15px] font-semibold text-[var(--fg-strong)] mt-3 mb-1.5">
          {renderInline(line.slice(2))}
        </h2>
      );
      i++;
      continue;
    }

    if (line.startsWith("## ")) {
      blocks.push(
        <h3 key={`h2-${key++}`} className="text-[13.5px] font-semibold text-[var(--fg-strong)] mt-2.5 mb-1">
          {renderInline(line.slice(3))}
        </h3>
      );
      i++;
      continue;
    }

    if (line.startsWith("### ")) {
      blocks.push(
        <h4 key={`h3-${key++}`} className="text-[12.5px] font-semibold text-[var(--fg-primary)] mt-2 mb-0.5">
          {renderInline(line.slice(4))}
        </h4>
      );
      i++;
      continue;
    }

    if (/^\s*[-*]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*[-*]\s+/.test(lines[i] ?? "")) {
        items.push((lines[i] ?? "").replace(/^\s*[-*]\s+/, ""));
        i++;
      }
      blocks.push(
        <ul key={`ul-${key++}`} className="my-1.5 pl-4 space-y-1 list-disc text-[var(--fg-prose)]">
          {items.map((item, idx) => (
            <li key={idx} className="leading-[1.55]">
              {renderInline(item)}
            </li>
          ))}
        </ul>
      );
      continue;
    }

    if (!line.trim()) {
      i++;
      continue;
    }

    const paraLines: string[] = [];
    while (
      i < lines.length &&
      (lines[i] ?? "").trim() !== "" &&
      !(lines[i] ?? "").startsWith("```") &&
      !(lines[i] ?? "").startsWith("#") &&
      !/^\s*[-*]\s+/.test(lines[i] ?? "")
    ) {
      paraLines.push(lines[i] ?? "");
      i++;
    }
    blocks.push(
      <p key={`p-${key++}`} className="my-1.5 leading-[1.6] text-[var(--fg-prose)] whitespace-pre-wrap">
        {renderInline(paraLines.join("\n"))}
      </p>
    );
  }

  return <div className={`text-[13.5px] ${className}`}>{blocks}</div>;
};
