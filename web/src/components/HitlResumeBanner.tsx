import React, { useState } from "react";
import { Check, Copy, PauseCircle } from "lucide-react";
import type { HITLCheckpoint } from "../types";
import { copyToClipboard } from "../lib/clipboard";
import { RichText } from "./RichText";

export const HitlResumeBanner: React.FC<{
  checkpoint: HITLCheckpoint;
}> = ({ checkpoint }) => {
  const [copied, setCopied] = useState(false);

  const options = checkpoint.options && checkpoint.options.length > 0 ? checkpoint.options : ["Approve", "Reject"];

  const copyResume = async () => {
    if (!checkpoint.agyConversationId) return;
    if (await copyToClipboard(`agy --resume ${checkpoint.agyConversationId}`)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1400);
    }
  };

  return (
    <div className="rounded-lg border border-[var(--status-warn-border)] bg-[var(--surface-t2)] p-3.5 sm:p-4 space-y-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <PauseCircle className="w-4 h-4 text-[var(--status-warn-fg)] shrink-0" />
          <span className="text-[13px] font-semibold text-[var(--fg-strong)] leading-snug">
            {checkpoint.title || "Human Decision Required"}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {checkpoint.agyConversationId ? (
            <button
              type="button"
              onClick={copyResume}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[11px] font-mono text-[var(--fg-prose)] hover:border-[var(--border-strong)] cursor-pointer"
            >
              <span>agy --resume {checkpoint.agyConversationId.slice(0, 8)}</span>
              {copied ? <Check className="w-3 h-3 text-[var(--status-pass)]" /> : <Copy className="w-3 h-3 text-[var(--fg-muted)]" />}
            </button>
          ) : null}
          <span className="px-2 py-0.5 rounded-full border border-[var(--status-warn-border)] bg-[var(--status-warn-bg)] text-[10px] font-mono text-[var(--status-warn-fg)]">
            WAITING HITL
          </span>
        </div>
      </div>

      {checkpoint.questionMd ? (
        <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] px-3 py-2.5">
          <RichText content={checkpoint.questionMd} />
        </div>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
        <div className="flex flex-wrap items-center gap-1.5">
          {options.map((opt) => (
            <span
              key={opt}
              className="px-2.5 py-1 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[11.5px] font-mono text-[var(--fg-secondary)]"
            >
              {opt}
            </span>
          ))}
        </div>
        <span className="text-[11px] font-mono text-[var(--fg-muted)]">
          Respond via agy CLI / ao MCP
        </span>
      </div>
    </div>
  );
};
