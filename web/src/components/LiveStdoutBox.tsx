import React, { useEffect, useRef, useState } from "react";
import { ChevronDown, ChevronRight, Terminal } from "lucide-react";

export const LiveStdoutBox: React.FC<{
  title?: string;
  content: string;
  defaultOpen?: boolean;
  live?: boolean;
}> = ({ title = "Stdout Stream", content, defaultOpen = false, live = false }) => {
  const [open, setOpen] = useState(defaultOpen || live);
  const [autoScroll, setAutoScroll] = useState(true);
  const preRef = useRef<HTMLPreElement | null>(null);

  useEffect(() => {
    if (open && autoScroll && preRef.current) {
      preRef.current.scrollTop = preRef.current.scrollHeight;
    }
  }, [content, open, autoScroll]);

  if (!content) return null;

  const lineCount = content.split("\n").length;

  return (
    <div className="mt-2 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] overflow-hidden">
      <div className="flex items-center justify-between px-2.5 py-1.5 bg-[var(--bg-surface)] border-b border-[var(--border-subtle)]">
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          className="flex items-center gap-1.5 text-[11.5px] font-mono text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
        >
          {open ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
          <Terminal className="w-3 h-3 text-[var(--fg-tertiary)]" />
          <span>{title}</span>
          <span className="text-[var(--fg-tertiary)]">({lineCount} lines)</span>
          {live ? <span className="w-1.5 h-1.5 rounded-full bg-[var(--status-running)] wm-sse-pulse ml-1" /> : null}
        </button>
        {open ? (
          <button
            type="button"
            onClick={() => setAutoScroll((v) => !v)}
            className={`text-[10.5px] font-mono px-1.5 py-0.5 rounded border ${
              autoScroll
                ? "border-[var(--border-default)] text-[var(--fg-primary)] bg-[var(--bg-elevated)]"
                : "border-transparent text-[var(--fg-tertiary)]"
            }`}
          >
            {autoScroll ? "Auto-scroll: ON" : "Auto-scroll: OFF"}
          </button>
        ) : null}
      </div>
      {open ? (
        <pre
          ref={preRef}
          className="p-2.5 max-h-60 overflow-y-auto overflow-x-auto text-[11.5px] leading-relaxed font-mono text-[var(--fg-secondary)] whitespace-pre-wrap"
        >
          {content}
        </pre>
      ) : null}
    </div>
  );
};
