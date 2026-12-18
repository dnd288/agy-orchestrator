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
      <div className="p-8 text-center text-[13px] text-[var(--fg-tertiary)]">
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

  return (
    <div className="flex-1 overflow-y-auto p-4 sm:p-6 space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Activity className="w-4 h-4 text-[var(--fg-secondary)]" />
          <span className="text-[13px] font-semibold text-[var(--fg-strong)]">Execution Trace &amp; Telemetry</span>
        </div>

        <div className="flex items-center gap-2">
          <select
            value={activeRunId}
            onChange={(e) => setSelectedRunId(e.target.value)}
            className="px-2.5 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] text-[12px] font-mono text-[var(--fg-primary)]"
          >
            {runs.map((r, idx) => (
              <option key={r.id} value={r.id}>
                Run #{idx + 1} · {r.status} · {r.id.slice(0, 8)}
              </option>
            ))}
          </select>
        </div>
      </div>

      {error ? <div className="text-[12px] font-mono text-[var(--status-fail)]">{error}</div> : null}

      {analysis ? (
        <div className="grid grid-cols-2 sm:grid-cols-4 lg:grid-cols-8 gap-2">
          {[
            { label: "Wall Time", val: formatDurationMs(analysis.kpis.wallTimeMs) },
            { label: "Speedup", val: `${analysis.kpis.parallelSpeedup.toFixed(2)}x` },
            { label: "Cache Hit", val: `${(analysis.kpis.cacheHitRate * 100).toFixed(0)}%` },
            {
              label: "Tokens",
              val: `${formatTokens(analysis.kpis.totalInputTokens)}/${formatTokens(analysis.kpis.totalOutputTokens)}`,
            },
            { label: "Cost", val: `$${analysis.kpis.totalCostUsd.toFixed(4)}` },
            { label: "Guardrail Blocks", val: String(analysis.kpis.guardrailBlockCount), warn: analysis.kpis.guardrailBlockCount > 0 },
            { label: "Sys0 Gates", val: String(analysis.kpis.system0GateCount) },
            { label: "Errors", val: String(analysis.kpis.errorSpanCount), warn: analysis.kpis.errorSpanCount > 0 },
          ].map((kpi) => (
            <div
              key={kpi.label}
              className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 py-2"
            >
              <div className="text-[10.5px] font-mono text-[var(--fg-tertiary)]">{kpi.label}</div>
              <div
                className={`mt-0.5 text-[13px] font-semibold font-mono wm-tabular ${
                  kpi.warn ? "text-[var(--status-warn)]" : "text-[var(--fg-strong)]"
                }`}
              >
                {kpi.val}
              </div>
            </div>
          ))}
        </div>
      ) : null}

      {analysis && analysis.bottlenecks.length > 0 ? (
        <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-3.5 space-y-2">
          <div className="text-[11.5px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
            Detected Bottlenecks
          </div>
          {analysis.bottlenecks.map((b, idx) => (
            <div key={idx} className="flex items-start gap-2.5 text-[12px] border-t border-[var(--border-subtle)] pt-2 first:border-t-0 first:pt-0">
              <AlertCircle className="w-3.5 h-3.5 text-[var(--status-warn)] mt-0.5 shrink-0" />
              <div>
                <div className="font-medium text-[var(--fg-primary)]">
                  {b.title} <span className="font-mono text-[10.5px] text-[var(--fg-tertiary)]">({b.code})</span>
                </div>
                <div className="text-[var(--fg-secondary)]">{b.detail}</div>
                <div className="text-[11.5px] font-mono text-[var(--fg-tertiary)] mt-0.5">→ {b.suggestion}</div>
              </div>
            </div>
          ))}
        </div>
      ) : null}

      {/* Span Waterfall */}
      <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] overflow-hidden">
        <div className="px-3.5 py-2 border-b border-[var(--border-subtle)] text-[11.5px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
          Span Waterfall ({spans.length})
        </div>
        <div className="divide-y divide-[var(--border-subtle)]">
          {spans.map((sp) => {
            const st = new Date(sp.startedAt).getTime();
            const en = new Date(sp.endedAt).getTime();
            const leftPct = Math.max(0, Math.min(98, ((st - minStart) / totalWindow) * 100));
            const widthPct = Math.max(1.5, Math.min(100 - leftPct, ((en - st) / totalWindow) * 100));
            return (
              <div key={sp.id} className="px-3.5 py-2 grid grid-cols-12 gap-3 items-center text-[11.5px]">
                <div className="col-span-5 sm:col-span-4 min-w-0 flex items-center gap-2">
                  <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(sp.status)}`} />
                  <div className="min-w-0">
                    <div className="font-medium text-[var(--fg-primary)] truncate">{sp.name}</div>
                    <div className="font-mono text-[10.5px] text-[var(--fg-tertiary)] truncate">
                      {sp.spanKind}
                      {sp.roleId ? ` · @${sp.roleId}` : ""}
                      {sp.modelName ? ` · ${sp.modelName}` : ""}
                    </div>
                  </div>
                </div>
                <div className="col-span-5 sm:col-span-6">
                  <div className="h-2.5 rounded-full bg-[var(--bar-track)] relative overflow-hidden">
                    <div
                      className="h-full rounded-full"
                      style={{
                        marginLeft: `${leftPct}%`,
                        width: `${widthPct}%`,
                        background:
                          sp.status === "ERROR" || sp.status === "FAILED"
                            ? "var(--status-fail)"
                            : sp.spanKind === "guardrail"
                              ? "var(--status-pass)"
                              : "var(--bar-fill-active)",
                      }}
                    />
                  </div>
                </div>
                <div className="col-span-2 text-right font-mono text-[11px] text-[var(--fg-secondary)] wm-tabular">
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
