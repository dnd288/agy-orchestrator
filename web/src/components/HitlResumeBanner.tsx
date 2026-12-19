import React, { useState } from "react";
import { Check, Copy, PauseCircle, X } from "lucide-react";
import type { HITLCheckpoint } from "../types";
import { api } from "../lib/api";
import { copyToClipboard } from "../lib/clipboard";
import { RichText } from "./RichText";

export const HitlResumeBanner: React.FC<{
  roomId: string;
  checkpoint: HITLCheckpoint;
  onResolved: () => void;
}> = ({ roomId, checkpoint, onResolved }) => {
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const options = checkpoint.options && checkpoint.options.length > 0 ? checkpoint.options : ["Approve", "Reject"];

  const submit = async (decision: string, rejected = false) => {
    setBusy(true);
    setError(null);
    try {
      await api.resolveCheckpoint(roomId, {
        checkpointId: checkpoint.id,
        decision,
        note: note.trim() || undefined,
        rejected,
      });
      setNote("");
      onResolved();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to submit HITL decision");
    } finally {
      setBusy(false);
    }
  };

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

      <div className="space-y-2">
        <input
          type="text"
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder="Optional note or steering instruction for agy --resume..."
          disabled={busy}
          className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[12.5px] text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)]"
        />
        <div className="flex flex-col sm:flex-row sm:flex-wrap items-stretch sm:items-center gap-2">
          {options.map((opt) => {
            const isReject = /reject|abort|deny|cancel/i.test(opt);
            return (
              <button
                key={opt}
                type="button"
                disabled={busy}
                onClick={() => submit(opt, isReject)}
                className={`inline-flex items-center justify-center gap-1.5 px-3.5 min-h-[40px] sm:min-h-[34px] rounded-md text-[12px] font-medium transition-colors cursor-pointer disabled:opacity-50 ${
                  isReject
                    ? "border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] text-[var(--status-fail-fg)]"
                    : "bg-[var(--accent)] text-[var(--accent-on)] hover:bg-[var(--accent-hover)]"
                }`}
              >
                {isReject ? <X className="w-3.5 h-3.5" /> : <Check className="w-3.5 h-3.5" />}
                {opt}
              </button>
            );
          })}
        </div>
      </div>

      {error ? <div className="text-[11.5px] font-mono text-[var(--status-fail-fg)]">{error}</div> : null}
    </div>
  );
};
