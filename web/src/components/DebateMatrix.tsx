import React, { useState } from "react";
import { AlertTriangle, Check, X } from "lucide-react";
import type { DebateFinding } from "../types";
import { api } from "../lib/api";
import { RichText } from "./RichText";
import { RuntimeModelBadge } from "./IdentityBadges";

export const DebateMatrix: React.FC<{
  roomId: string;
  findings: DebateFinding[];
  onResolved: () => void;
}> = ({ roomId, findings, onResolved }) => {
  const [busyId, setBusyId] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const resolve = async (findingId: string, verdict: string, chosenOption?: string) => {
    setBusyId(findingId);
    setError(null);
    try {
      await api.resolveFinding(roomId, { findingId, verdict, chosenOption });
      onResolved();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update finding");
    } finally {
      setBusyId(null);
    }
  };

  if (findings.length === 0) {
    return (
      <div className="p-8 text-center text-[13px] text-[var(--fg-muted)]">
        No adversarial review findings recorded for this room yet.
      </div>
    );
  }

  return (
    <div className="flex-1 overflow-y-auto p-3 sm:p-6">
      <div className="mx-auto max-w-[var(--wm-thread-max-w)] space-y-3">
        {error ? <div className="text-[12px] font-mono text-[var(--status-fail-fg)]">{error}</div> : null}

        {findings.map((f) => {
          const isOpen = f.status === "OPEN" || f.status === "NEEDS_HITL" || f.status === "MUST_FIX";
          const isBusy = busyId === f.id;
          const isCrit =
            f.severity === "HALLUCINATION" ||
            f.severity === "MUST_FIX" ||
            f.severity === "CRITICAL" ||
            f.severity === "HIGH";
          return (
            <div key={f.id} className="wm-gov-card p-3.5 sm:p-4 space-y-2.5">
              <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="flex items-start gap-2 min-w-0 flex-1">
                  <AlertTriangle
                    className={`w-4 h-4 shrink-0 mt-0.5 ${
                      isCrit ? "text-[var(--status-fail-fg)]" : "text-[var(--status-warn-fg)]"
                    }`}
                  />
                  <div className="min-w-0">
                    <div className="text-[13.5px] font-semibold text-[var(--fg-strong)]">{f.title}</div>
                    <div className="text-[11px] font-mono text-[var(--fg-muted)]">
                      {f.artifactKey} v{f.artifactVersion}
                    </div>
                  </div>
                </div>

                <span
                  className={`px-2 py-0.5 rounded-full border text-[10.5px] font-mono shrink-0 ${
                    isCrit
                      ? "border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] text-[var(--status-fail-fg)]"
                      : "border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[var(--fg-secondary)]"
                  }`}
                >
                  {f.severity} · {f.humanVerdict || f.status}
                </span>
              </div>

              <div className="flex flex-wrap items-center gap-2 text-[11.5px] font-mono text-[var(--fg-secondary)]">
                <span>Raised by</span>
                <RuntimeModelBadge harness={f.raisedByRole} model={f.raisedByModel} />
                <span>against</span>
                <RuntimeModelBadge harness={f.targetRole} model={f.targetModel} />
              </div>

              <div className="pt-1">
                <RichText content={f.critiqueMd} />
              </div>

              {isOpen ? (
                <div className="pt-2.5 border-t border-[var(--border-subtle)] flex flex-col sm:flex-row sm:flex-wrap items-stretch sm:items-center gap-2">
                  <button
                    type="button"
                    disabled={isBusy}
                    onClick={() => resolve(f.id, "ACCEPTED", f.optionALabel)}
                    className="inline-flex items-center justify-center gap-1.5 px-3 min-h-[38px] sm:min-h-[32px] rounded-md bg-[var(--accent)] text-[var(--accent-on)] hover:bg-[var(--accent-hover)] text-[12px] font-medium cursor-pointer disabled:opacity-50"
                  >
                    <Check className="w-3.5 h-3.5" />
                    Accept {f.optionALabel ? `(${f.optionALabel})` : ""}
                  </button>
                  {f.optionBLabel ? (
                    <button
                      type="button"
                      disabled={isBusy}
                      onClick={() => resolve(f.id, "ACCEPTED", f.optionBLabel)}
                      className="inline-flex items-center justify-center gap-1.5 px-3 min-h-[38px] sm:min-h-[32px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] text-[12px] cursor-pointer disabled:opacity-50"
                    >
                      Pick {f.optionBLabel}
                    </button>
                  ) : null}
                  <button
                    type="button"
                    disabled={isBusy}
                    onClick={() => resolve(f.id, "DISMISSED")}
                    className="inline-flex items-center justify-center gap-1.5 px-3 min-h-[38px] sm:min-h-[32px] rounded-md border border-[var(--border-subtle)] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)] text-[12px] cursor-pointer disabled:opacity-50"
                  >
                    <X className="w-3.5 h-3.5" />
                    Dismiss
                  </button>
                </div>
              ) : f.resolutionNote ? (
                <div className="pt-1.5 text-[11.5px] font-mono text-[var(--fg-muted)]">
                  Verdict note: {f.resolutionNote}
                </div>
              ) : null}
            </div>
          );
        })}
      </div>
    </div>
  );
};
