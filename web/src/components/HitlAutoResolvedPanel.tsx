import React, { useState } from "react";
import { Bot, CheckCircle2, PauseCircle, Quote } from "lucide-react";
import type { HITLCheckpoint, HITLResolution } from "../types";
import { formatTimeShort } from "../lib/format";
import { HitlResumeBanner } from "./HitlResumeBanner";

export const HitlAutoResolvedPanel: React.FC<{
  pendingCheckpoints: HITLCheckpoint[];
  resolutions: HITLResolution[];
}> = ({ pendingCheckpoints, resolutions }) => {
  const autoResolved = resolutions.filter((r) => r.resolvedBy === "SYSTEM1_AUTO");
  const [tab, setTab] = useState<"pending" | "auto">(
    pendingCheckpoints.length > 0 ? "pending" : "auto"
  );

  if (pendingCheckpoints.length === 0 && autoResolved.length === 0) {
    return null;
  }

  const activeTab =
    pendingCheckpoints.length > 0 && tab === "pending"
      ? "pending"
      : autoResolved.length > 0
        ? tab
        : "pending";

  return (
    <div className="wm-gov-card">
      <div className="px-3.5 py-2.5 border-b border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
        <span className="text-[12.5px] font-semibold text-[var(--fg-strong)]">
          3-Tier HITL Escalation Funnel
        </span>
        <div className="inline-flex items-center gap-0.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] p-0.5">
          <button
            type="button"
            onClick={() => setTab("pending")}
            className={`inline-flex items-center gap-1.5 px-2.5 min-h-[28px] rounded text-[11.5px] font-medium cursor-pointer ${
              activeTab === "pending"
                ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--shadow-border-subtle)]"
                : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
            }`}
          >
            <PauseCircle className="w-3.5 h-3.5 text-[var(--status-warn)]" />
            Pending ({pendingCheckpoints.length})
          </button>
          <button
            type="button"
            onClick={() => setTab("auto")}
            className={`inline-flex items-center gap-1.5 px-2.5 min-h-[28px] rounded text-[11.5px] font-medium cursor-pointer ${
              activeTab === "auto"
                ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--shadow-border-subtle)]"
                : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
            }`}
          >
            <Bot className="w-3.5 h-3.5 text-[var(--status-pass)]" />
            Auto-Resolved ({autoResolved.length})
          </button>
        </div>
      </div>

      <div className="p-3.5 space-y-2.5">
        {activeTab === "pending" ? (
          pendingCheckpoints.length > 0 ? (
            <div className="space-y-2.5">
              {pendingCheckpoints.map((cp) => (
                <HitlResumeBanner key={cp.id} checkpoint={cp} />
              ))}
            </div>
          ) : (
            <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] px-3 py-2.5 text-[12px] text-[var(--fg-muted)]">
              No pending HITL checkpoints.
            </div>
          )
        ) : (
          <div className="space-y-2.5">
            {autoResolved.map((r) => (
              <div
                key={r.id}
                className={`rounded-md border p-3 space-y-2 ${
                  r.overriddenByHuman
                    ? "border-[var(--status-warn-border)] bg-[var(--status-warn-bg)]"
                    : "border-[var(--border-default)] bg-[var(--surface-t1)]"
                }`}
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2 min-w-0">
                    <CheckCircle2
                      className={`w-4 h-4 shrink-0 ${
                        r.overriddenByHuman ? "text-[var(--status-warn)]" : "text-[var(--status-pass)]"
                      }`}
                    />
                    <span className="text-[12.5px] font-semibold text-[var(--fg-strong)]">
                      {r.overriddenByHuman ? "Overridden by Human" : "Auto-Answered · System 1"}
                    </span>
                    <span className="px-2 py-0.5 rounded-full border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[10.5px] font-mono text-[var(--fg-secondary)] wm-tabular">
                      conf {(r.confidence ?? 0).toFixed(2)}
                    </span>
                    <span className="text-[10.5px] font-mono text-[var(--fg-muted)]">
                      {formatTimeShort(r.createdAt)}
                    </span>
                  </div>
                </div>

                <div className="text-[12px] text-[var(--fg-secondary)]">
                  <span className="font-mono text-[11px] text-[var(--fg-muted)]">Q: </span>
                  {r.question}
                </div>
                {r.answer ? (
                  <div className="text-[12.5px] text-[var(--fg-strong)]">
                    <span className="font-mono text-[11px] text-[var(--fg-muted)]">A: </span>
                    {r.answer}
                  </div>
                ) : null}
                {r.evidenceQuote ? (
                  <div className="wm-evidence-quote flex items-start gap-1.5">
                    <Quote className="w-3 h-3 text-[var(--fg-muted)] shrink-0 mt-0.5" />
                    <span>{r.evidenceQuote}</span>
                  </div>
                ) : null}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
