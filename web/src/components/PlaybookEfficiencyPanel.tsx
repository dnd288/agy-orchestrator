import React, { useCallback, useEffect, useState } from "react";
import { AlertCircle, Check, Copy, RefreshCw, Sparkles } from "lucide-react";
import type { PlaybookEfficiencyReport } from "../types";
import { api } from "../lib/api";
import { copyToClipboard } from "../lib/clipboard";
import { formatDurationMs, formatTokens, statusDotClass, statusLabel } from "../lib/format";

export const PlaybookEfficiencyPanel: React.FC<{
  playbookId: string;
  playbookName: string;
}> = ({ playbookId, playbookName }) => {
  const [report, setReport] = useState<PlaybookEfficiencyReport | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [copiedPrompt, setCopiedPrompt] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await api.playbookEfficiency(playbookId, 30);
      setReport(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load playbook efficiency");
    } finally {
      setLoading(false);
    }
  }, [playbookId]);

  useEffect(() => {
    load();
  }, [load]);

  const copyTunePrompt = async () => {
    if (!report) return;
    const hintsText = (report.recommendations ?? [])
      .map((h) => `- [${h.severity}] ${h.title}: ${h.suggestion}`)
      .join("\n");
    const prompt = [
      `Use ao-builder via ao MCP to optimize playbook "${playbookId}" (${playbookName}) based on cross-run efficiency telemetry:`,
      `Call ao_analyze_playbook(playbook_id="${playbookId}") first.`,
      `Observed metrics across ${report.runsAnalyzed} runs: Tokens/task=${report.avgTokensPerTaskK.toFixed(2)}k (median ${(report.medianTokensPerTask / 1000).toFixed(2)}k), Success=${(report.successRate * 100).toFixed(1)}%, CacheHit=${(report.avgCacheHitRate * 100).toFixed(1)}%, Waste=${report.wasteTokenPct.toFixed(1)}%, BypassedLLM=${report.totalBypassedLlmCalls}.`,
      hintsText ? `Hints:\n${hintsText}` : "",
    ]
      .filter(Boolean)
      .join("\n\n");

    if (await copyToClipboard(prompt)) {
      setCopiedPrompt(true);
      window.setTimeout(() => setCopiedPrompt(false), 1600);
    }
  };

  if (loading && !report) {
    return (
      <div className="p-8 text-center text-[12.5px] font-mono text-[var(--fg-muted)]">
        Aggregating cross-run telemetry for {playbookId}...
      </div>
    );
  }

  if (error) {
    return (
      <div className="p-6">
        <div className="mx-auto max-w-xl wm-gov-card p-4 space-y-2 text-[12px] font-mono text-[var(--status-fail-fg)]">
          <div>{error}</div>
          <button
            type="button"
            onClick={load}
            className="inline-flex items-center gap-1.5 px-2.5 min-h-[30px] rounded border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] cursor-pointer"
          >
            <RefreshCw className="w-3 h-3" />
            Retry
          </button>
        </div>
      </div>
    );
  }

  if (!report || report.runsAnalyzed === 0) {
    return (
      <div className="p-8 text-center space-y-2">
        <div className="text-[13px] text-[var(--fg-muted)]">
          No historical runs recorded for <code className="font-mono text-[var(--fg-primary)]">{playbookId}</code> yet.
        </div>
        <button
          type="button"
          onClick={load}
          className="inline-flex items-center gap-1.5 px-3 min-h-[32px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[12px] text-[var(--fg-primary)] cursor-pointer"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? "animate-spin" : ""}`} />
          Refresh
        </button>
      </div>
    );
  }

  const byRole = report.byRole ?? [];
  const recentRuns = report.recentRuns ?? [];
  const recs = report.recommendations ?? [];

  return (
    <div className="flex-1 overflow-y-auto p-3 sm:p-6">
      <div className="mx-auto max-w-6xl space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="text-[12px] font-mono text-[var(--fg-secondary)]">
            Aggregated across <span className="text-[var(--fg-strong)]">{report.roomsAnalyzed}</span> rooms /{" "}
            <span className="text-[var(--fg-strong)]">{report.runsAnalyzed}</span> runs ({report.completedRuns} passed,{" "}
            {report.failedRuns} failed)
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={copyTunePrompt}
              className="inline-flex items-center gap-1.5 px-3 min-h-[32px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] cursor-pointer"
            >
              {copiedPrompt ? <Check className="w-3.5 h-3.5 text-[var(--status-pass)]" /> : <Copy className="w-3.5 h-3.5" />}
              {copiedPrompt ? "Copied Tune Prompt" : "Copy ao-builder Tune Prompt"}
            </button>
            <button
              type="button"
              onClick={load}
              title="Refresh cross-run efficiency"
              className="inline-flex items-center justify-center w-8 h-8 rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer"
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? "animate-spin" : ""}`} />
            </button>
          </div>
        </div>

        {/* 8 KPI Cards */}
        <div className="grid grid-cols-2 sm:grid-cols-4 xl:grid-cols-8 gap-2">
          {[
            { label: "Tokens / Task", val: `${(report.avgTokensPerTaskK ?? 0).toFixed(2)}k` },
            { label: "Median / Task", val: `${((report.medianTokensPerTask ?? 0) / 1000).toFixed(2)}k` },
            {
              label: "Success Rate",
              val: `${((report.successRate ?? 0) * 100).toFixed(0)}%`,
              warn: report.runsAnalyzed > 0 && report.successRate < 0.75,
            },
            { label: "Cache Hit", val: `${((report.avgCacheHitRate ?? 0) * 100).toFixed(0)}%` },
            {
              label: "Waste Tokens",
              val: `${(report.wasteTokenPct ?? 0).toFixed(1)}%`,
              warn: (report.wasteTokenPct ?? 0) >= 15,
            },
            { label: "Bypassed LLM", val: String(report.totalBypassedLlmCalls ?? 0) },
            { label: "Avg Wall Time", val: formatDurationMs(report.avgWallTimeMs) },
            {
              label: "Guard Blocks",
              val: String(report.totalGuardrailBlocks ?? 0),
              warn: (report.totalGuardrailBlocks ?? 0) > 0,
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

        {/* Recommendations */}
        {recs.length > 0 ? (
          <div className="wm-gov-card p-3.5 space-y-2.5">
            <div className="flex items-center gap-1.5 text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              <Sparkles className="w-3.5 h-3.5 text-[var(--accent-hover)]" />
              Optimization Hints (0-Token Heuristic Analysis)
            </div>
            <div className="space-y-2">
              {recs.map((h, idx) => (
                <div
                  key={`${h.code}-${h.roleId ?? idx}`}
                  className="flex items-start gap-2.5 border-t border-[var(--border-subtle)] pt-2 first:border-t-0 first:pt-0 text-[12px]"
                >
                  <AlertCircle
                    className={`w-3.5 h-3.5 mt-0.5 shrink-0 ${
                      h.severity === "high"
                        ? "text-[var(--status-fail-fg)]"
                        : h.severity === "medium"
                          ? "text-[var(--status-warn-fg)]"
                          : "text-[var(--status-pass)]"
                    }`}
                  />
                  <div className="min-w-0">
                    <div className="font-medium text-[var(--fg-strong)]">
                      {h.title}{" "}
                      <span className="font-mono text-[10.5px] text-[var(--fg-muted)]">({h.code})</span>
                    </div>
                    <div className="text-[var(--fg-secondary)]">{h.detail}</div>
                    <div className="text-[11.5px] font-mono text-[var(--fg-muted)] mt-0.5">→ {h.suggestion}</div>
                  </div>
                </div>
              ))}
            </div>
          </div>
        ) : null}

        {/* Per-Role Breakdown */}
        {byRole.length > 0 ? (
          <div className="wm-gov-card overflow-hidden">
            <div className="px-3.5 py-2.5 border-b border-[var(--border-subtle)] text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              Per-Role Token &amp; Latency Breakdown
            </div>
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-[12px] font-mono wm-tabular">
                <thead className="bg-[var(--bg-inset)] border-b border-[var(--border-subtle)] text-[10.5px] text-[var(--fg-muted)]">
                  <tr>
                    <th className="px-3 py-2">Role</th>
                    <th className="px-3 py-2">Models</th>
                    <th className="px-3 py-2 text-right">Execs</th>
                    <th className="px-3 py-2 text-right">Errors</th>
                    <th className="px-3 py-2 text-right">Share</th>
                    <th className="px-3 py-2 text-right">Avg Tok</th>
                    <th className="px-3 py-2 text-right">Avg Cached</th>
                    <th className="px-3 py-2 text-right">Avg Dur</th>
                    <th className="px-3 py-2 text-right">Waste</th>
                  </tr>
                </thead>
                <tbody>
                  {byRole.map((r) => (
                    <tr key={r.roleId} className="border-b border-[var(--border-subtle)] last:border-b-0">
                      <td className="px-3 py-2 text-[var(--fg-strong)] font-semibold">@{r.roleId}</td>
                      <td className="px-3 py-2 text-[var(--fg-secondary)] max-w-[220px] truncate">
                        {(r.models ?? []).join(", ") || "—"}
                      </td>
                      <td className="px-3 py-2 text-right">{r.executions}</td>
                      <td className={`px-3 py-2 text-right ${r.errorCount > 0 ? "text-[var(--status-warn-fg)]" : ""}`}>
                        {r.errorCount} ({(r.retryRate * 100).toFixed(0)}%)
                      </td>
                      <td className="px-3 py-2 text-right text-[var(--fg-primary)]">{r.tokenSharePct.toFixed(1)}%</td>
                      <td className="px-3 py-2 text-right">{formatTokens(r.avgTotalTokens)}</td>
                      <td className="px-3 py-2 text-right text-[var(--fg-secondary)]">{formatTokens(r.avgCachedTokens)}</td>
                      <td className="px-3 py-2 text-right">{formatDurationMs(r.avgDurationMs)}</td>
                      <td className={`px-3 py-2 text-right ${r.wasteTokens > 0 ? "text-[var(--status-warn-fg)]" : "text-[var(--fg-muted)]"}`}>
                        {formatTokens(r.wasteTokens)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : null}

        {/* Recent Runs */}
        {recentRuns.length > 0 ? (
          <div className="wm-gov-card overflow-hidden">
            <div className="px-3.5 py-2.5 border-b border-[var(--border-subtle)] text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              Recent Runs ({recentRuns.length})
            </div>
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left text-[12px] font-mono wm-tabular">
                <thead className="bg-[var(--bg-inset)] border-b border-[var(--border-subtle)] text-[10.5px] text-[var(--fg-muted)]">
                  <tr>
                    <th className="px-3 py-2">Room</th>
                    <th className="px-3 py-2">Status</th>
                    <th className="px-3 py-2 text-right">Tokens (in/out)</th>
                    <th className="px-3 py-2 text-right">Cache Hit</th>
                    <th className="px-3 py-2 text-right">Waste</th>
                    <th className="px-3 py-2 text-right">Blocks</th>
                    <th className="px-3 py-2 text-right">Bypassed</th>
                    <th className="px-3 py-2 text-right">Wall Time</th>
                  </tr>
                </thead>
                <tbody>
                  {recentRuns.map((run) => (
                    <tr key={run.runId} className="border-b border-[var(--border-subtle)] last:border-b-0">
                      <td className="px-3 py-2 text-[var(--fg-primary)] max-w-[260px] truncate" title={run.roomId}>
                        {run.roomTitle || run.roomId}
                      </td>
                      <td className="px-3 py-2">
                        <span className="inline-flex items-center gap-1.5">
                          <span className={`w-1.5 h-1.5 rounded-full ${statusDotClass(run.status)}`} />
                          <span>{statusLabel(run.status)}</span>
                        </span>
                      </td>
                      <td className="px-3 py-2 text-right">
                        {formatTokens(run.inputTokens)}/{formatTokens(run.outputTokens)}
                      </td>
                      <td className="px-3 py-2 text-right text-[var(--fg-secondary)]">
                        {(run.cacheHitRate * 100).toFixed(0)}%
                      </td>
                      <td className={`px-3 py-2 text-right ${run.wasteTokens > 0 ? "text-[var(--status-warn-fg)]" : "text-[var(--fg-muted)]"}`}>
                        {formatTokens(run.wasteTokens)}
                      </td>
                      <td className={`px-3 py-2 text-right ${run.guardrailBlocks > 0 ? "text-[var(--status-fail-fg)]" : "text-[var(--fg-muted)]"}`}>
                        {run.guardrailBlocks}
                      </td>
                      <td className="px-3 py-2 text-right text-[var(--status-pass)]">{run.bypassedLlmCalls}</td>
                      <td className="px-3 py-2 text-right">{formatDurationMs(run.wallTimeMs)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : null}
      </div>
    </div>
  );
};
