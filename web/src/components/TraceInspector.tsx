import React, { useEffect, useState } from "react";
import { Activity, AlertCircle } from "lucide-react";
import type { Run, TraceAnalysis, TraceSpan } from "../types";
import { api } from "../lib/api";
import { formatDurationMs, formatTokens, statusDotClass } from "../lib/format";

export const TraceInspector: React.FC<{
  roomId: string;
  runs: Run[];
}> = ({ roomId, runs }) => {
  const [selectedRunId, setSelectedRunId] = useState<string>("");
  const [spans, setSpans] = useState<TraceSpan[]>([]);
  const [analysis, setAnalysis] = useState<TraceAnalysis | null>(null);
  const [error, setError] = useState<string | null>(null);

  const activeRunId = selectedRunId || runs[runs.length - 1]?.id || "";

  useEffect(() => {
    if (!activeRunId) return;
    let cancelled = false;
    setError(null);
    Promise.all([api.trace(roomId, activeRunId), api.analyzeTrace(roomId, activeRunId)])
      .then(([trRes, anRes]) => {
        if (cancelled) return;
        setSpans(trRes.spans ?? []);
        setAnalysis(anRes);
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : "Failed to load trace");
      });
    return () => {
      cancelled = true;
    };
  }, [roomId, activeRunId]);

  if (!activeRunId) {
    return (
      <div className="p-8 text-center text-[13px] text-[var(--fg-muted)]">
        No runs recorded for this room yet.
      </div>
    );
  }

  const minStart = spans.reduce((min, s) => {
    const t = new Date(s.startedAt).getTime();
    return Number.isFinite(t) && (min === 0 || t < min) ? t : min;
  }, 0);
  const maxEnd = spans.reduce((max, s) => {
    const t = new Date(s.endedAt).getTime();
    return Number.isFinite(t) && t > max ? t : max;
  }, minStart + 1);
  const totalWindow = Math.max(1, maxEnd - minStart);

  const barColor = (sp: TraceSpan) => {
    if (sp.status === "ERROR" || sp.status === "FAILED") return "var(--status-fail)";
    if (sp.spanKind === "guardrail") return "var(--status-pass)";
    if (sp.spanKind === "system0_watch" || sp.spanKind === "system0_gate" || sp.spanKind === "system0_hook") return "var(--status-watch)";
    return "var(--accent)";
  };

  return (
    <div className="flex-1 overflow-y-auto p-3 sm:p-6 space-y-4">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Activity className="w-4 h-4 text-[var(--fg-secondary)]" />
          <span className="text-[13.5px] font-semibold text-[var(--fg-strong)]">Execution Trace &amp; Telemetry</span>
        </div>

        <select
          value={activeRunId}
          onChange={(e) => setSelectedRunId(e.target.value)}
          className="w-full sm:w-auto min-h-[36px] px-2.5 py-1 rounded-md border border-[var(--border-default)] bg-[var(--bg-surface)] text-[12px] font-mono text-[var(--fg-primary)]"
        >
          {runs.map((r, idx) => (
            <option key={r.id} value={r.id}>
              Run #{idx + 1} · {r.status} · {r.id.slice(0, 8)}
            </option>
          ))}
        </select>
      </div>

      {error ? <div className="text-[12px] font-mono text-[var(--status-fail-fg)]">{error}</div> : null}

      {analysis ? (
        <div className="grid grid-cols-2 sm:grid-cols-3 xl:grid-cols-9 gap-2">
          {[
            { label: "Wall Time", val: formatDurationMs(analysis.kpis?.wallTimeMs ?? 0) },
            { label: "Speedup", val: `${(analysis.kpis?.parallelSpeedup ?? 0).toFixed(2)}x` },
            { label: "Cache Hit", val: `${((analysis.kpis?.cacheHitRate ?? 0) * 100).toFixed(0)}%` },
            {
              label: "Tokens",
              val: `${formatTokens(analysis.kpis?.totalInputTokens ?? 0)}/${formatTokens(analysis.kpis?.totalOutputTokens ?? 0)}`,
            },
            { label: "Cost", val: `$${(analysis.kpis?.totalCostUsd ?? 0).toFixed(4)}` },
            {
              label: "Guardrail Blocks",
              val: String(analysis.kpis?.guardrailBlockCount ?? 0),
              warn: (analysis.kpis?.guardrailBlockCount ?? 0) > 0,
            },
            { label: "Sys0 Gates", val: String(analysis.kpis?.system0GateCount ?? 0) },
            { label: "Bypassed LLM", val: String(analysis.kpis?.bypassedLlmCalls ?? 0) },
            {
              label: "Errors",
              val: String(analysis.kpis?.errorSpanCount ?? 0),
              warn: (analysis.kpis?.errorSpanCount ?? 0) > 0,
            },
          ].map((kpi) => (
            <div key={kpi.label} className="wm-metric-well">
              <div className="text-[10px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">{kpi.label}</div>
              <div
                className={`mt-1 text-[13.5px] font-semibold font-mono wm-tabular ${
                  kpi.warn ? "text-[var(--status-warn-fg)]" : "text-[var(--fg-strong)]"
                }`}
              >
                {kpi.val}
              </div>
            </div>
          ))}
        </div>
      ) : null}

      {analysis && (analysis.bottlenecks ?? []).length > 0 ? (
        <div className="wm-gov-card p-3.5 space-y-2">
          <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
            Detected Bottlenecks
          </div>
          {(analysis.bottlenecks ?? []).map((b, idx) => (
            <div key={idx} className="flex items-start gap-2.5 text-[12px] border-t border-[var(--border-subtle)] pt-2 first:border-t-0 first:pt-0">
              <AlertCircle className="w-3.5 h-3.5 text-[var(--status-warn)] mt-0.5 shrink-0" />
              <div className="min-w-0">
                <div className="font-medium text-[var(--fg-strong)]">
                  {b.title} <span className="font-mono text-[10.5px] text-[var(--fg-muted)]">({b.code})</span>
                </div>
                <div className="text-[var(--fg-secondary)]">{b.detail}</div>
                <div className="text-[11.5px] font-mono text-[var(--fg-muted)] mt-0.5">→ {b.suggestion}</div>
              </div>
            </div>
          ))}
        </div>
      ) : null}

      {/* Mobile Stacked Waterfall (< sm) */}
      <div className="sm:hidden space-y-2">
        {spans.map((sp) => {
          const st = new Date(sp.startedAt).getTime();
          const en = new Date(sp.endedAt).getTime();
          const leftPct = Math.max(0, Math.min(96, ((st - minStart) / totalWindow) * 100));
          const widthPct = Math.max(3, Math.min(100 - leftPct, ((en - st) / totalWindow) * 100));
          return (
            <div key={sp.id} className="wm-gov-card p-3 space-y-2">
              <div className="flex items-start justify-between gap-2">
                <div className="flex items-center gap-2 min-w-0">
                  <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(sp.status)}`} />
                  <span className="text-[12.5px] font-semibold text-[var(--fg-strong)] truncate">{sp.name}</span>
                </div>
                <span className="text-[11px] font-mono text-[var(--fg-secondary)] wm-tabular shrink-0">
                  {formatDurationMs(sp.durationMs)}
                </span>
              </div>
              <div className="text-[10.5px] font-mono text-[var(--fg-muted)] truncate">
                {sp.spanKind}
                {sp.roleId ? ` · @${sp.roleId}` : ""}
                {sp.modelName ? ` · ${sp.modelName}` : ""}
              </div>
              <div className="h-3 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] relative overflow-hidden">
                <div
                  className="h-full rounded-sm"
                  style={{
                    marginLeft: `${leftPct}%`,
                    width: `${widthPct}%`,
                    background: barColor(sp),
                  }}
                />
              </div>
            </div>
          );
        })}
      </div>

      {/* Desktop / Tablet Span Waterfall (sm+) */}
      <div className="hidden sm:block wm-gov-card overflow-hidden">
        <div className="px-4 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
          Span Waterfall ({spans.length})
        </div>
        <div className="divide-y divide-[var(--border-subtle)]">
          {spans.map((sp) => {
            const st = new Date(sp.startedAt).getTime();
            const en = new Date(sp.endedAt).getTime();
            const leftPct = Math.max(0, Math.min(98, ((st - minStart) / totalWindow) * 100));
            const widthPct = Math.max(1.5, Math.min(100 - leftPct, ((en - st) / totalWindow) * 100));
            return (
              <div key={sp.id} className="px-4 py-2.5 grid grid-cols-12 gap-3 items-center text-[11.5px]">
                <div className="col-span-4 min-w-0 flex items-center gap-2">
                  <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(sp.status)}`} />
                  <div className="min-w-0">
                    <div className="font-medium text-[var(--fg-strong)] truncate">{sp.name}</div>
                    <div className="font-mono text-[10.5px] text-[var(--fg-muted)] truncate">
                      {sp.spanKind}
                      {sp.roleId ? ` · @${sp.roleId}` : ""}
                      {sp.modelName ? ` · ${sp.modelName}` : ""}
                    </div>
                  </div>
                </div>
                <div className="col-span-6">
                  <div className="h-3 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] relative overflow-hidden">
                    <div
                      className="h-full rounded-sm"
                      style={{
                        marginLeft: `${leftPct}%`,
                        width: `${widthPct}%`,
                        background: barColor(sp),
                      }}
                    />
                  </div>
                </div>
                <div className="col-span-2 text-right font-mono text-[11px] text-[var(--fg-prose)] wm-tabular">
                  {formatDurationMs(sp.durationMs)}
                </div>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
};
