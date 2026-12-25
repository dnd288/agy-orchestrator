import React, { useCallback, useEffect, useState } from "react";
import { ArrowUpRight, ExternalLink, GitBranch, GitMerge, Layers, RefreshCw } from "lucide-react";
import type { BatchDetail, BatchItem, BatchRun } from "../types";
import { api } from "../lib/api";
import { formatTimeShort, statusDotClass, statusLabel } from "../lib/format";

function safeHttpUrl(raw?: string): string | null {
  if (!raw) return null;
  const trimmed = raw.trim();
  if (trimmed.startsWith("https://") || trimmed.startsWith("http://")) {
    return trimmed;
  }
  return null;
}

function itemStatusClasses(status: string): string {
  switch (status.toUpperCase()) {
    case "SUCCEEDED":
      return "bg-[var(--status-pass-bg)] border-[var(--status-pass-border)] text-[var(--status-pass)]";
    case "RUNNING":
    case "MERGING":
    case "WAITING_HITL":
      return "bg-[var(--status-watch-bg)] border-[var(--status-watch-border)] text-[var(--status-watch)]";
    case "FAILED":
    case "MERGE_CONFLICT":
      return "bg-[var(--status-fail-bg)] border-[var(--status-fail-border)] text-[var(--status-fail-fg)]";
    case "SKIPPED":
    case "INTERRUPTED":
    case "CANCELLED":
      return "bg-[var(--surface-t2)] border-[var(--border-subtle)] text-[var(--fg-muted)]";
    default:
      return "bg-[var(--bg-inset)] border-[var(--border-subtle)] text-[var(--fg-secondary)]";
  }
}

export const BatchWavesView: React.FC<{
  onOpenRoom: (roomId: string) => void;
  sseVersion?: number;
}> = ({ onOpenRoom, sseVersion = 0 }) => {
  const [batches, setBatches] = useState<BatchRun[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [detail, setDetail] = useState<BatchDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState<string | null>(null);

  const loadList = useCallback(async () => {
    try {
      const res = await api.batches();
      const list = res.batches ?? [];
      setBatches(list);
      setSelectedId((prev) => {
        if (prev && list.some((b) => b.id === prev)) return prev;
        return list[0]?.id ?? null;
      });
      setErr(null);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Failed to load batches");
    } finally {
      setLoading(false);
    }
  }, []);

  const loadDetail = useCallback(async (id: string) => {
    try {
      const d = await api.getBatch(id);
      setDetail(d);
    } catch {
      setDetail(null);
    }
  }, []);

  useEffect(() => {
    loadList();
  }, [loadList, sseVersion]);

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      return;
    }
    loadDetail(selectedId);
  }, [selectedId, loadDetail, sseVersion]);

  useEffect(() => {
    const hasRunning = batches.some((b) => b.status === "RUNNING" || b.status === "PENDING");
    if (!hasRunning) return;
    const t = window.setInterval(() => {
      loadList();
      if (selectedId) loadDetail(selectedId);
    }, 3000);
    return () => window.clearInterval(t);
  }, [batches, selectedId, loadList, loadDetail]);

  return (
    <div className="flex-1 flex flex-col lg:flex-row min-h-0 overflow-hidden bg-[var(--bg-default)]">
      {/* Left Rail: Batch Runs */}
      <aside className="lg:w-72 shrink-0 border-b lg:border-b-0 lg:border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col max-h-56 lg:max-h-none">
        <div className="px-3 py-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
          <span className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
            Batch Waves ({batches.length})
          </span>
          <button
            type="button"
            onClick={() => {
              loadList();
              if (selectedId) loadDetail(selectedId);
            }}
            aria-label="Refresh batches"
            className="p-1.5 rounded-md border border-[var(--border-subtle)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] hover:bg-[var(--surface-t2)] cursor-pointer"
          >
            <RefreshCw className="w-3.5 h-3.5" />
          </button>
        </div>
        <div className="flex-1 overflow-y-auto p-2 space-y-1">
          {loading ? (
            <div className="px-3 py-4 text-[12px] text-[var(--fg-muted)]">Loading batches...</div>
          ) : batches.length === 0 ? (
            <div className="px-3 py-6 text-center text-[12px] text-[var(--fg-muted)] space-y-1">
              <div>No batch wave runs yet.</div>
              <div className="font-mono text-[10.5px]">
                Run <span className="text-[var(--fg-primary)]">ao batch --queue ...</span> from CLI or{" "}
                <span className="text-[var(--fg-primary)]">ao.startBatch(...)</span> via MCP.
              </div>
            </div>
          ) : (
            batches.map((b) => {
              const active = b.id === selectedId;
              return (
                <div
                  key={b.id}
                  onClick={() => setSelectedId(b.id)}
                  className={`rounded-md px-2.5 py-2 cursor-pointer border transition-colors ${
                    active
                      ? "bg-[var(--bg-elevated)] border-[var(--border-default)]"
                      : "bg-transparent border-transparent hover:bg-[var(--surface-t2)]"
                  }`}
                >
                  <div className="flex items-start gap-2 min-w-0">
                    <span className={`w-1.5 h-1.5 rounded-full shrink-0 mt-1.5 ${statusDotClass(b.status)}`} />
                    <span className="text-[12.5px] font-medium text-[var(--fg-strong)] truncate">
                      {b.title}
                    </span>
                  </div>
                  <div className="mt-1 pl-3.5 flex items-center justify-between gap-2 text-[10.5px] font-mono text-[var(--fg-secondary)]">
                    <span>
                      W{b.currentWave}/{b.totalWaves} · {b.totalItems} items
                    </span>
                    <span className="text-[var(--fg-muted)]">{formatTimeShort(b.startedAt)}</span>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </aside>

      {/* Main Panel: Wave Graph / Matrix */}
      <div className="flex-1 overflow-y-auto p-3 sm:p-6">
        {err ? (
          <div className="wm-gov-card p-4 text-[12.5px] text-[var(--status-fail-fg)]">{err}</div>
        ) : !detail ? (
          <div className="mx-auto max-w-xl wm-gov-card p-6 text-center space-y-2 mt-8">
            <Layers className="w-6 h-6 text-[var(--fg-muted)] mx-auto" />
            <div className="text-[14px] font-semibold text-[var(--fg-strong)]">
              System 0 Batch Wave Monitor
            </div>
            <p className="text-[12.5px] text-[var(--fg-secondary)] leading-relaxed">
              Launch dependency-ordered parallel rooms via{" "}
              <code className="font-mono text-[var(--fg-primary)]">ao batch --queue ... --concurrency 3</code>{" "}
              or <code className="font-mono text-[var(--fg-primary)]">ao_execute(ao.startBatch)</code>; waves,
              serialized auto-merges, and queue sync status stream here read-only.
            </p>
          </div>
        ) : (
          <div className="mx-auto max-w-6xl space-y-5">
            {/* Batch Header Card */}
            <div className="wm-gov-card p-4 space-y-3">
              <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className={`w-2 h-2 rounded-full shrink-0 ${statusDotClass(detail.batch.status)}`} />
                    <h2 className="text-[15px] font-semibold text-[var(--fg-strong)] truncate">
                      {detail.batch.title}
                    </h2>
                    <span className="px-2 py-0.5 rounded-full border border-[var(--border-subtle)] bg-[var(--surface-t2)] text-[10.5px] font-mono text-[var(--fg-secondary)]">
                      {statusLabel(detail.batch.status)}
                    </span>
                  </div>
                  <div className="mt-1 text-[11px] font-mono text-[var(--fg-muted)] truncate">
                    {detail.batch.id} · {detail.batch.repoPath}
                  </div>
                </div>
                {detail.batch.parentRoomId ? (
                  <button
                    type="button"
                    onClick={() => onOpenRoom(detail.batch.parentRoomId!)}
                    className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] font-medium text-[var(--fg-primary)] hover:text-[var(--fg-strong)] cursor-pointer shrink-0"
                  >
                    Parent Room
                    <ArrowUpRight className="w-3.5 h-3.5" />
                  </button>
                ) : null}
              </div>

              <div className="flex flex-wrap items-center gap-2 text-[11px] font-mono text-[var(--fg-secondary)]">
                <span className="px-2 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)]">
                  playbook:{detail.batch.playbookId}
                </span>
                <span className="px-2 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] inline-flex items-center gap-1">
                  <GitBranch className="w-3 h-3" />
                  {detail.batch.baseBranch}
                </span>
                <span className="px-2 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)]">
                  max_concurrency:{detail.batch.maxConcurrency}
                </span>
                <span className="px-2 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] inline-flex items-center gap-1">
                  <GitMerge className="w-3 h-3" />
                  auto_merge:{detail.batch.autoMerge ? "on" : "off"}
                </span>
                <span className="px-2 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)]">
                  avoid_overlap:{detail.batch.avoidPathOverlap ? "on" : "off"}
                </span>
              </div>
            </div>

            {/* Waves */}
            <div className="space-y-4">
              {(detail.waves ?? []).map((waveItems, idx) => {
                const waveIdx = waveItems[0]?.waveIndex ?? idx + 1;
                return (
                  <section key={waveIdx} className="space-y-2">
                    <div className="flex items-center justify-between px-1">
                      <h3 className="text-[12px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                        Wave {waveIdx} ({waveItems.length} item{waveItems.length === 1 ? "" : "s"})
                      </h3>
                    </div>
                    <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3">
                      {waveItems.map((it: BatchItem) => (
                        <div key={it.id || it.itemKey} className="wm-gov-card p-3.5 flex flex-col gap-2">
                          <div className="flex items-start justify-between gap-2">
                            <div className="min-w-0">
                              <div className="text-[11px] font-mono text-[var(--fg-muted)]">{it.itemKey}</div>
                              <div className="text-[13px] font-medium text-[var(--fg-strong)] leading-snug line-clamp-2">
                                {it.title}
                              </div>
                            </div>
                            <span
                              className={`px-2 py-0.5 rounded-full border text-[10px] font-mono shrink-0 ${itemStatusClasses(it.status)}`}
                            >
                              {it.status}
                            </span>
                          </div>

                          {(it.dependsOn ?? []).length > 0 ? (
                            <div className="flex flex-wrap gap-1 text-[10px] font-mono text-[var(--fg-muted)]">
                              <span>deps:</span>
                              {it.dependsOn!.map((d) => (
                                <span
                                  key={d}
                                  className="px-1.5 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)]"
                                >
                                  {d}
                                </span>
                              ))}
                            </div>
                          ) : null}

                          {safeHttpUrl(it.sourceUrl) ? (
                            <a
                              href={safeHttpUrl(it.sourceUrl)!}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="inline-flex items-center gap-1 text-[10.5px] font-mono text-[var(--accent)] hover:underline w-fit max-w-full truncate"
                            >
                              <ExternalLink className="w-3 h-3 shrink-0" />
                              <span className="truncate">{it.sourceType ? `${it.sourceType}: ` : ""}{it.sourceUrl}</span>
                            </a>
                          ) : it.sourceType ? (
                            <div className="text-[10.5px] font-mono text-[var(--fg-muted)]">
                              source: {it.sourceType}
                            </div>
                          ) : null}

                          {it.mergeSha ? (
                            <div className="text-[10.5px] font-mono text-[var(--status-pass)]">
                              merged: {it.mergeSha.slice(0, 8)}
                            </div>
                          ) : null}

                          {it.conflictFiles && it.conflictFiles.length > 0 ? (
                            <div className="text-[10.5px] font-mono text-[var(--status-fail-fg)] break-all">
                              conflicts: {it.conflictFiles.join(", ")}
                            </div>
                          ) : null}

                          {it.errorMessage ? (
                            <div className="text-[11px] text-[var(--status-fail-fg)] line-clamp-2">
                              {it.errorMessage}
                            </div>
                          ) : null}

                          {it.roomId ? (
                            <div className="pt-1 mt-auto flex justify-end">
                              <button
                                type="button"
                                onClick={() => onOpenRoom(it.roomId!)}
                                className="inline-flex items-center gap-1 px-2 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-inset)] text-[11px] font-mono text-[var(--fg-primary)] hover:text-[var(--fg-strong)] cursor-pointer"
                              >
                                Open Room
                                <ArrowUpRight className="w-3 h-3" />
                              </button>
                            </div>
                          ) : null}
                        </div>
                      ))}
                    </div>
                  </section>
                );
              })}
            </div>
          </div>
        )}
      </div>
    </div>
  );
};
