import React, { useState } from "react";
import { ChevronDown, ChevronRight, ShieldAlert, ShieldCheck } from "lucide-react";
import type { GuardrailReport } from "../types";
import { formatDurationMs, formatTimeShort } from "../lib/format";

const CheckPill: React.FC<{ label: string; ok: boolean }> = ({ label, ok }) => (
  <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[11px] font-mono text-[var(--fg-secondary)]">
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

  return (
    <div
      className={`rounded-lg border px-3.5 py-2.5 ${
        report.passed
          ? "border-[var(--border-subtle)] bg-[var(--bg-surface)]"
          : "border-[var(--status-fail-border)] bg-[var(--status-fail-bg)]"
      }`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="flex items-center gap-2 text-left min-w-0"
        >
          {expanded ? (
            <ChevronDown className="w-3.5 h-3.5 text-[var(--fg-tertiary)] shrink-0" />
          ) : (
            <ChevronRight className="w-3.5 h-3.5 text-[var(--fg-tertiary)] shrink-0" />
          )}
          {report.passed ? (
            <ShieldCheck className="w-4 h-4 text-[var(--status-pass)] shrink-0" />
          ) : (
            <ShieldAlert className="w-4 h-4 text-[var(--status-fail)] shrink-0" />
          )}
          <span className="text-[12.5px] font-medium text-[var(--fg-primary)] truncate">
            System 0 Guardrails · {report.passed ? "PASSED" : "BLOCKED"}
          </span>
          <span className="text-[11px] font-mono text-[var(--fg-tertiary)]">{formatTimeShort(report.createdAt)}</span>
        </button>

        <div className="flex flex-wrap items-center gap-1.5">
          <CheckPill label="Scope" ok={report.scopePassed} />
          <CheckPill label="Perm" ok={report.permissionPassed} />
          <CheckPill label="Budget" ok={report.budgetPassed} />
          <CheckPill label="Verify" ok={report.verifyPassed} />
        </div>
      </div>

      {report.summary ? (
        <div className="mt-1.5 pl-6 text-[12px] text-[var(--fg-secondary)] font-mono">{report.summary}</div>
      ) : null}

      {expanded ? (
        <div className="mt-2.5 pl-6 space-y-2 border-t border-[var(--border-subtle)] pt-2.5 text-[11.5px]">
          {rolledBack.length > 0 ? (
            <div>
              <div className="font-mono text-[var(--status-fail)] mb-1">Rolled Back Out-of-Scope Paths:</div>
              <div className="flex flex-wrap gap-1.5">
                {rolledBack.map((p) => (
                  <code key={p} className="px-1.5 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--status-fail-border)] text-[var(--fg-primary)] font-mono">
                    {p}
                  </code>
                ))}
              </div>
            </div>
          ) : null}

          {violating.length > 0 && rolledBack.length === 0 ? (
            <div>
              <div className="font-mono text-[var(--status-warn)] mb-1">Violating Paths:</div>
              <div className="flex flex-wrap gap-1.5">
                {violating.map((p) => (
                  <code key={p} className="px-1.5 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-default)] text-[var(--fg-primary)] font-mono">
                    {p}
                  </code>
                ))}
              </div>
            </div>
          ) : null}

          {changed.length > 0 ? (
            <div>
              <div className="font-mono text-[var(--fg-tertiary)] mb-1">Changed Paths ({changed.length}):</div>
              <div className="flex flex-wrap gap-1.5">
                {changed.map((p) => (
                  <code key={p} className="px-1.5 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] text-[var(--fg-secondary)] font-mono">
                    {p}
                  </code>
                ))}
              </div>
            </div>
          ) : null}

          {report.budgetReason ? (
            <div className="font-mono text-[var(--status-warn)]">Budget: {report.budgetReason}</div>
          ) : null}

          {verifies.length > 0 ? (
            <div className="space-y-1.5">
              <div className="font-mono text-[var(--fg-tertiary)]">Zero-Trust Verify Commands:</div>
              {verifies.map((v, idx) => (
                <div key={idx} className="rounded border border-[var(--border-subtle)] bg-[var(--bg-inset)] p-2">
                  <div className="flex items-center justify-between gap-2 font-mono">
                    <div className="flex items-center gap-1.5 text-[var(--fg-primary)] truncate">
                      <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${v.passed ? "bg-[var(--status-pass)]" : "bg-[var(--status-fail)]"}`} />
                      <span className="truncate">{v.command}</span>
                    </div>
                    <span className="text-[10.5px] text-[var(--fg-tertiary)] shrink-0">
                      exit {v.exitCode} · {formatDurationMs(v.durationMs)}
                    </span>
                  </div>
                  {v.output ? (
                    <pre className="mt-1.5 max-h-36 overflow-auto text-[11px] font-mono text-[var(--fg-secondary)] whitespace-pre-wrap">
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
  );
};
