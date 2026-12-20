import React, { useState } from "react";
import ReactMarkdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import { Check, Copy } from "lucide-react";
import { copyToClipboard } from "../lib/clipboard";

function extractNodeText(node: React.ReactNode): string {
  if (typeof node === "string" || typeof node === "number") {
    return String(node);
  }
  if (Array.isArray(node)) {
    return node.map(extractNodeText).join("");
  }
  if (React.isValidElement(node)) {
    const props = node.props as { children?: React.ReactNode };
    return extractNodeText(props.children);
  }
  return "";
}

function safeUrl(href?: string): string | undefined {
  if (!href) return undefined;
  return /^(https?:\/\/|\/|#)/i.test(href) ? href : undefined;
}

const CodeBlock: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [copied, setCopied] = useState(false);

  let lang = "";
  let rawText = "";
  if (React.isValidElement(children)) {
    const childProps = children.props as { className?: string; children?: React.ReactNode };
    const cls = childProps.className ?? "";
    const langMatch = /(?:^|\s)language-([^\s]+)/.exec(cls);
    if (langMatch?.[1]) {
      lang = langMatch[1];
    }
    rawText = extractNodeText(childProps.children).replace(/\n$/, "");
  } else {
    rawText = extractNodeText(children).replace(/\n$/, "");
  }

  const handleCopy = async () => {
    if (!rawText) return;
    if (await copyToClipboard(rawText)) {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1400);
    }
  };

  return (
    <div className="my-2.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] overflow-hidden">
      <div className="flex items-center justify-between px-3 py-1 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[10.5px] font-mono text-[var(--fg-tertiary)]">
        <span>{lang || "code"}</span>
        {rawText ? (
          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10.5px] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer"
          >
            {copied ? <Check className="w-3 h-3 text-[var(--status-pass)]" /> : <Copy className="w-3 h-3" />}
            {copied ? "Copied" : "Copy"}
          </button>
        ) : null}
      </div>
      <pre className="p-3 overflow-x-auto text-[12px] leading-relaxed font-mono text-[var(--fg-prose)]">
        {children}
      </pre>
    </div>
  );
};

const markdownComponents: Components = {
  h1: ({ children }) => (
    <h1 className="text-[16px] font-semibold text-[var(--fg-strong)] mt-4 first:mt-0 mb-2 pb-1.5 border-b border-[var(--border-subtle)] leading-snug">
      {children}
    </h1>
  ),
  h2: ({ children }) => (
    <h2 className="text-[14px] font-semibold text-[var(--fg-strong)] mt-3.5 first:mt-0 mb-1.5 pb-1 border-b border-[var(--border-subtle)] leading-snug">
      {children}
    </h2>
  ),
  h3: ({ children }) => (
    <h3 className="text-[13px] font-semibold text-[var(--fg-strong)] mt-3 first:mt-0 mb-1 leading-snug">
      {children}
    </h3>
  ),
  h4: ({ children }) => (
    <h4 className="text-[12.5px] font-semibold text-[var(--fg-primary)] mt-2.5 first:mt-0 mb-0.5 leading-snug">
      {children}
    </h4>
  ),
  h5: ({ children }) => (
    <h5 className="text-[12px] font-semibold text-[var(--fg-secondary)] mt-2 first:mt-0 mb-0.5 leading-snug">
      {children}
    </h5>
  ),
  h6: ({ children }) => (
    <h6 className="text-[11.5px] font-semibold text-[var(--fg-muted)] mt-2 first:mt-0 mb-0.5 leading-snug">
      {children}
    </h6>
  ),
  p: ({ children }) => (
    <p className="my-1.5 leading-[1.6] text-[var(--fg-prose)] break-words">{children}</p>
  ),
  ul: ({ children }) => (
    <ul className="my-1.5 pl-5 space-y-1 list-disc text-[var(--fg-prose)] marker:text-[var(--fg-muted)]">
      {children}
    </ul>
  ),
  ol: ({ children }) => (
    <ol className="my-1.5 pl-5 space-y-1 list-decimal text-[var(--fg-prose)] marker:text-[var(--fg-muted)]">
      {children}
    </ol>
  ),
  li: ({ children }) => <li className="leading-[1.6]">{children}</li>,
  blockquote: ({ children }) => (
    <blockquote className="my-2.5 pl-3.5 pr-3 py-1.5 border-l-2 border-[var(--accent-border)] bg-[var(--bg-inset)] rounded-r-md text-[var(--fg-secondary)]">
      {children}
    </blockquote>
  ),
  hr: () => <hr className="my-3.5 border-0 border-t border-[var(--border-default)]" />,
  strong: ({ children }) => <strong className="font-semibold text-[var(--fg-strong)]">{children}</strong>,
  em: ({ children }) => <em className="italic text-[var(--fg-primary)]">{children}</em>,
  del: ({ children }) => <del className="line-through text-[var(--fg-muted)]">{children}</del>,
  a: ({ href, children }) => {
    const safeHref = safeUrl(href);
    if (!safeHref) {
      return <span className="underline text-[var(--fg-secondary)]">{children}</span>;
    }
    const isExternal = safeHref.startsWith("http");
    return (
      <a
        href={safeHref}
        target={isExternal ? "_blank" : undefined}
        rel={isExternal ? "noreferrer" : undefined}
        className="text-[var(--data-secondary)] hover:underline break-words"
      >
        {children}
      </a>
    );
  },
  pre: ({ children }) => <CodeBlock>{children}</CodeBlock>,
  code: ({ className, children }) => (
    <code
      className={`px-1.5 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] text-[var(--fg-primary)] font-mono text-[12px] break-words ${className ?? ""}`}
    >
      {children}
    </code>
  ),
  table: ({ children }) => (
    <div className="my-3 w-full overflow-x-auto rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)]">
      <table className="w-full border-collapse text-left text-[12.5px] leading-[1.55]">{children}</table>
    </div>
  ),
  thead: ({ children }) => (
    <thead className="bg-[var(--bg-surface)] border-b border-[var(--border-default)]">{children}</thead>
  ),
  tbody: ({ children }) => <tbody>{children}</tbody>,
  tr: ({ children }) => (
    <tr className="border-b border-[var(--border-subtle)] last:border-b-0 even:bg-[var(--surface-t1)]">
      {children}
    </tr>
  ),
  th: ({ children }) => (
    <th className="px-3 py-2 font-semibold text-[var(--fg-strong)] border-r border-[var(--border-subtle)] last:border-r-0 whitespace-nowrap">
      {children}
    </th>
  ),
  td: ({ children }) => (
    <td className="px-3 py-2 text-[var(--fg-prose)] border-r border-[var(--border-subtle)] last:border-r-0 align-top">
      {children}
    </td>
  ),
  img: ({ src, alt }) => {
    const safeSrc = safeUrl(src);
    if (!safeSrc) return null;
    return (
      <img
        src={safeSrc}
        alt={alt ?? ""}
        loading="lazy"
        className="my-2 max-w-full rounded-md border border-[var(--border-default)]"
      />
    );
  },
  input: ({ type, checked }) => {
    if (type === "checkbox") {
      return (
        <input
          type="checkbox"
          checked={Boolean(checked)}
          readOnly
          className="mr-1.5 align-middle accent-[var(--accent)] cursor-default"
        />
      );
    }
    return null;
  },
};

export const RichText: React.FC<{ content: string; className?: string }> = ({ content, className = "" }) => {
  if (typeof content !== "string" || !content.trim()) return null;

  return (
    <div className={`wm-md text-[13.5px] min-w-0 ${className}`}>
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={markdownComponents}>
        {content}
      </ReactMarkdown>
    </div>
  );
};
