import React, { useState } from "react";
import { ChevronDown, ChevronRight, ShieldAlert, ShieldCheck } from "lucide-react";
import type { GuardrailReport } from "../types";
import { formatDurationMs, formatTimeShort } from "../lib/format";

const CheckPill: React.FC<{ label: string; ok: boolean }> = ({ label, ok }) => (
  <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[11px] font-mono text-[var(--fg-prose)]">
    <span className={`w-1.5 h-1.5 rounded-full ${ok ? "bg-[var(--status-pass)]" : "bg-[var(--status-fail)]"}`} />
    {label}
  </span>
);

export const GuardrailCard: React.FC<{ report: GuardrailReport }> = ({ report }) => {
  const [expanded, setExpanded] = useState(!report.passed);
  const rolledBack = report.rolledBackPaths ?? [];
  const violating = report.violatingPaths ?? [];
  const changed = report.changedPaths ?? [];
  const verifies = report.verifyOutputs ?? [];
  const hooks = report.hookSummary;
  const hasHookActivity =
    !!hooks &&
    (hooks.preToolDenies > 0 ||
      hooks.postToolFormats > 0 ||
      hooks.postToolWarnings > 0 ||
      hooks.stopRetries > 0 ||
      (hooks.events?.length ?? 0) > 0);
  const hookEvents = hooks?.events ?? [];

  return (
    <div
      className={
        report.passed
          ? "wm-gov-card"
          : "rounded-lg border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] overflow-hidden"
      }
    >
      <div className="px-3.5 py-2.5 border-b border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex items-center gap-2 text-left min-w-0 cursor-pointer"
        >
          {expanded ? (
            <ChevronDown className="w-3.5 h-3.5 text-[var(--fg-muted)] shrink-0" />
          ) : (
            <ChevronRight className="w-3.5 h-3.5 text-[var(--fg-muted)] shrink-0" />
          )}
          {report.passed ? (
            <ShieldCheck className="w-4 h-4 text-[var(--status-pass)] shrink-0" />
          ) : (
            <ShieldAlert className="w-4 h-4 text-[var(--status-fail-fg)] shrink-0" />
          )}
          <span className="text-[12.5px] font-semibold text-[var(--fg-strong)] truncate">
            4-Layer Guardrails · {report.passed ? "PASSED" : "BLOCKED"}
          </span>
          <span className="text-[11px] font-mono text-[var(--fg-muted)]">{formatTimeShort(report.createdAt)}</span>
        </button>

        <div className="flex flex-wrap items-center gap-1.5">
          <CheckPill label="Scope" ok={report.scopePassed} />
          <CheckPill label="Perm" ok={report.permissionPassed} />
          <CheckPill label="Budget" ok={report.budgetPassed} />
          <CheckPill label="Verify" ok={report.verifyPassed} />
          {hasHookActivity ? (
            <CheckPill label={`Hooks (${hooks!.preToolDenies}d/${hooks!.postToolFormats}f/${hooks!.stopRetries}r)`} ok={hooks!.preToolDenies === 0} />
          ) : null}
        </div>
      </div>

      <div className="p-3.5 space-y-2.5">
        {report.summary ? (
          <div className="text-[12px] text-[var(--fg-secondary)] font-mono break-words">{report.summary}</div>
        ) : null}

        {expanded ? (
          <div className="space-y-2.5 pt-1 text-[11.5px]">
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div className="wm-metric-well space-y-1.5">
                <div className="flex items-center justify-between">
                  <span className="text-[11px] font-semibold text-[var(--fg-strong)]">Scope Guard</span>
                  <span className={report.scopePassed ? "text-[10.5px] font-mono text-[var(--status-pass)]" : "text-[10.5px] font-mono text-[var(--status-fail-fg)]"}>
                    {report.scopePassed ? "PASS" : "ROLLBACK"}
                  </span>
                </div>
                {rolledBack.length > 0 ? (
                  <div className="flex flex-wrap gap-1">
                    {rolledBack.map((p) => (
                      <code key={p} className="px-1.5 py-0.5 rounded bg-[var(--status-fail-bg)] border border-[var(--status-fail-border)] text-[var(--status-fail-fg)] font-mono text-[10.5px] break-all">
                        {p}
                      </code>
                    ))}
                  </div>
                ) : violating.length > 0 ? (
                  <div className="flex flex-wrap gap-1">
                    {violating.map((p) => (
                      <code key={p} className="px-1.5 py-0.5 rounded bg-[var(--surface-t2)] border border-[var(--border-default)] text-[var(--fg-primary)] font-mono text-[10.5px] break-all">
                        {p}
                      </code>
                    ))}
                  </div>
                ) : changed.length > 0 ? (
                  <div className="flex flex-wrap gap-1">
                    {changed.map((p) => (
                      <code key={p} className="px-1.5 py-0.5 rounded bg-[var(--surface-t2)] border border-[var(--border-subtle)] text-[var(--fg-prose)] font-mono text-[10.5px] break-all">
                        {p}
                      </code>
                    ))}
                  </div>
                ) : (
                  <div className="text-[11px] font-mono text-[var(--fg-muted)]">No out-of-scope edits</div>
                )}
              </div>

              <div className="wm-metric-well space-y-1.5">
                <div className="flex items-center justify-between">
                  <span className="text-[11px] font-semibold text-[var(--fg-strong)]">Perm &amp; Budget</span>
                  <span className={report.permissionPassed && report.budgetPassed ? "text-[10.5px] font-mono text-[var(--status-pass)]" : "text-[10.5px] font-mono text-[var(--status-fail-fg)]"}>
                    {report.permissionPassed && report.budgetPassed ? "ENFORCED" : "BREACHED"}
                  </span>
                </div>
                <div className="text-[11px] font-mono text-[var(--fg-secondary)]">
                  {report.budgetReason || "Within token, cost, and permission caps"}
                </div>
              </div>
            </div>

            {hasHookActivity && hooks ? (
              <div className="space-y-1.5">
                <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                  Project Hooks (In-Flight)
                </div>
                <div className="wm-metric-well space-y-2">
                  <div className="flex flex-wrap items-center gap-2 text-[11px] font-mono text-[var(--fg-secondary)]">
                    <span className={hooks.preToolDenies > 0 ? "text-[var(--status-fail-fg)]" : ""}>
                      PreToolUse denies: {hooks.preToolDenies}
                    </span>
                    <span>·</span>
                    <span>PostToolUse formats: {hooks.postToolFormats}</span>
                    {hooks.postToolWarnings > 0 ? (
                      <>
                        <span>·</span>
                        <span className="text-[var(--status-watch)]">warnings: {hooks.postToolWarnings}</span>
                      </>
                    ) : null}
                    <span>·</span>
                    <span>Stop warm-retries: {hooks.stopRetries}</span>
                  </div>
                  {hookEvents.length > 0 ? (
                    <div className="max-h-36 overflow-auto space-y-1 font-mono text-[10.5px]">
                      {hookEvents.slice(0, 12).map((ev, idx) => (
                        <div key={idx} className="flex items-start gap-2 text-[var(--fg-prose)]">
                          <span
                            className={`shrink-0 uppercase ${
                              ev.action === "deny"
                                ? "text-[var(--status-fail-fg)]"
                                : ev.action === "continue" || ev.action === "lint_warn"
                                  ? "text-[var(--status-watch)]"
                                  : "text-[var(--status-pass)]"
                            }`}
                          >
                            {ev.action}
                          </span>
                          <span className="text-[var(--fg-muted)] shrink-0">{ev.event}</span>
                          <span className="truncate">
                            {ev.toolName ? `${ev.toolName} ` : ""}
                            {ev.target ? `${ev.target} — ` : ""}
                            {ev.reason || ""}
                          </span>
                        </div>
                      ))}
                    </div>
                  ) : null}
                </div>
              </div>
            ) : null}

            {verifies.length > 0 ? (
              <div className="space-y-1.5">
                <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                  Zero-Trust Verify Commands
                </div>
                {verifies.map((v, idx) => (
                  <div key={idx} className="rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] p-2.5">
                    <div className="flex items-center justify-between gap-2 font-mono">
                      <div className="flex items-center gap-1.5 text-[var(--fg-primary)] min-w-0">
                        <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${v.passed ? "bg-[var(--status-pass)]" : "bg-[var(--status-fail)]"}`} />
                        <span className="truncate">{v.command}</span>
                      </div>
                      <span className="text-[10.5px] text-[var(--fg-muted)] shrink-0 wm-tabular">
                        exit {v.exitCode} · {formatDurationMs(v.durationMs)}
                      </span>
                    </div>
                    {v.output ? (
                      <pre className="mt-2 max-h-36 overflow-auto text-[11px] font-mono text-[var(--fg-prose)] whitespace-pre-wrap break-words">
                        {v.output}
                      </pre>
                    ) : null}
                  </div>
                ))}
              </div>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  );
};
