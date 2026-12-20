import React from "react";
import { AlertTriangle } from "lucide-react";
import type { DebateFinding } from "../types";
import { RichText } from "./RichText";
import { RuntimeModelBadge } from "./IdentityBadges";

export const DebateMatrix: React.FC<{
  findings: DebateFinding[];
}> = ({ findings }) => {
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
        {findings.map((f) => {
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

              {f.resolutionNote ? (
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
