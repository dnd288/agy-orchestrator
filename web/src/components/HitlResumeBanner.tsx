import React, { useState } from "react";
import { Check, PauseCircle, X } from "lucide-react";
import type { HITLCheckpoint } from "../types";
import { api } from "../lib/api";
import { RichText } from "./RichText";

export const HitlResumeBanner: React.FC<{
  roomId: string;
  checkpoint: HITLCheckpoint;
  onResolved: () => void;
}> = ({ roomId, checkpoint, onResolved }) => {
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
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

  return (
    <div className="rounded-lg border border-[var(--status-warn-border)] bg-[var(--status-warn-bg)] p-4 mb-4">
      <div className="flex flex-wrap items-center justify-between gap-2 mb-2">
        <div className="flex items-center gap-2">
          <PauseCircle className="w-4 h-4 text-[var(--status-warn)] shrink-0" />
          <span className="text-[13px] font-semibold text-[var(--fg-strong)]">{checkpoint.title || "Human Decision Required"}</span>
        </div>
        <div className="flex items-center gap-2">
          {checkpoint.agyConversationId ? (
            <span className="px-2 py-0.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] text-[10.5px] font-mono text-[var(--fg-secondary)]">
              agy --resume {checkpoint.agyConversationId.slice(0, 8)}
            </span>
          ) : null}
          <span className="px-2 py-0.5 rounded border border-[var(--status-warn-border)] text-[10.5px] font-mono text-[var(--status-warn)]">
            WAITING HITL
          </span>
        </div>
      </div>

      {checkpoint.questionMd ? (
        <div className="mb-3 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2">
          <RichText content={checkpoint.questionMd} />
        </div>
      ) : null}

      <div className="flex flex-col sm:flex-row gap-2 items-stretch sm:items-center">
        <input
          type="text"
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder="Optional note or steering instruction for agy --resume..."
          disabled={busy}
          className="flex-1 px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-surface)] text-[12.5px] text-[var(--fg-primary)] placeholder:text-[var(--fg-tertiary)]"
        />
        <div className="flex flex-wrap items-center gap-2">
          {options.map((opt) => {
            const isReject = /reject|abort|deny|cancel/i.test(opt);
            return (
              <button
                key={opt}
                type="button"
                disabled={busy}
                onClick={() => submit(opt, isReject)}
                className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-[12px] font-medium transition-colors cursor-pointer disabled:opacity-50 ${
                  isReject
                    ? "border border-[var(--status-fail-border)] bg-[var(--bg-surface)] text-[var(--status-fail)] hover:bg-[var(--status-fail-bg)]"
                    : "bg-[var(--cta-bg)] text-[var(--cta-fg)] hover:bg-[var(--cta-hover)]"
                }`}
              >
                {isReject ? <X className="w-3.5 h-3.5" /> : <Check className="w-3.5 h-3.5" />}
                {opt}
              </button>
            );
          })}
        </div>
      </div>

      {error ? <div className="mt-2 text-[11.5px] font-mono text-[var(--status-fail)]">{error}</div> : null}
    </div>
  );
};
