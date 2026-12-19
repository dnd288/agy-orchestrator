import React, { useEffect, useState } from "react";
import { CheckCircle2, FileJson, Radio, Zap } from "lucide-react";
import type { WatchCursor } from "../types";
import { api } from "../lib/api";
import { statusDotClass, statusLabel } from "../lib/format";

function computeSecs(iso?: string): number {
  if (!iso) return 0;
  const ms = new Date(iso).getTime();
  if (Number.isNaN(ms)) return 0;
  return Math.max(0, Math.ceil((ms - Date.now()) / 1000));
}

export const WatchStatusCard: React.FC<{
  roomId: string;
  cursor: WatchCursor;
  onTriggered?: () => void;
}> = ({ roomId, cursor, onTriggered }) => {
  const isWatching = cursor.status === "WATCHING";
  const [countdown, setCountdown] = useState<number>(() => computeSecs(cursor.nextPollAt));
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!isWatching || !cursor.nextPollAt) {
      setCountdown(0);
      return;
    }
    setCountdown(computeSecs(cursor.nextPollAt));
    const timer = window.setInterval(() => {
      setCountdown(computeSecs(cursor.nextPollAt));
    }, 1000);
    return () => window.clearInterval(timer);
  }, [isWatching, cursor.nextPollAt]);

  const triggerNow = async () => {
    setBusy(true);
    try {
      await api.triggerWatch(roomId, cursor.stageId);
      onTriggered?.();
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={isWatching ? "wm-watch-card" : "wm-gov-card"}>
      <div className="px-3.5 py-2.5 border-b border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          {isWatching ? (
            <Radio className="w-4 h-4 text-[var(--status-watch)] wm-sse-pulse shrink-0" />
          ) : (
            <CheckCircle2 className="w-4 h-4 text-[var(--status-pass)] shrink-0" />
          )}
          <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(cursor.status)}`} />
          <span className="text-[13px] font-semibold text-[var(--fg-strong)] truncate">
            System 0 Watch · {cursor.stageId}
          </span>
          <span
            className={`px-2 py-0.5 rounded-full border text-[10px] font-mono ${
              isWatching
                ? "border-[var(--status-watch-border)] bg-[var(--status-watch-bg)] text-[var(--status-watch)]"
                : "border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[var(--fg-secondary)]"
            }`}
          >
            {statusLabel(cursor.status)}
          </span>
        </div>

        {isWatching ? (
          <button
            type="button"
            disabled={busy}
            onClick={triggerNow}
            className="w-full sm:w-auto inline-flex items-center justify-center gap-1.5 px-3 min-h-[34px] rounded-md border border-[var(--status-watch-border)] bg-[var(--bg-surface)] text-[11.5px] font-medium text-[var(--fg-strong)] hover:bg-[var(--bg-surface-hover)] cursor-pointer disabled:opacity-50"
          >
            <Zap className="w-3.5 h-3.5 text-[var(--status-watch)]" />
            {busy ? "Polling..." : "Trigger Now"}
          </button>
        ) : null}
      </div>

      <div className="p-3.5 space-y-2.5">
        <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
          <div className="wm-metric-well">
            <div className="text-[10px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">Poll Count</div>
            <div className="mt-0.5 text-[13px] font-mono font-medium text-[var(--fg-strong)] wm-tabular">
              #{cursor.pollCount}/{cursor.maxPolls || "∞"}
            </div>
          </div>
          <div className="wm-metric-well">
            <div className="text-[10px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              {isWatching ? "Next Poll" : "Delta Items"}
            </div>
            <div className="mt-0.5 text-[13px] font-mono font-medium text-[var(--fg-strong)] wm-tabular">
              {isWatching ? `${countdown}s` : `${cursor.deltaCount}`}
            </div>
          </div>
          <div className="wm-metric-well">
            <div className="text-[10px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">Token Cost</div>
            <div className="mt-0.5 text-[13px] font-mono font-medium text-[var(--status-watch)] wm-tabular">
              0 tokens
            </div>
          </div>
          <div className="wm-metric-well">
            <div className="text-[10px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">Exit Code</div>
            <div className="mt-0.5 text-[13px] font-mono font-medium text-[var(--fg-strong)] wm-tabular">
              {cursor.lastExitCode}
            </div>
          </div>
        </div>

        {cursor.deltaArtifact ? (
          <div className="flex items-center justify-between gap-2 px-3 py-2 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] font-mono text-[11.5px] text-[var(--fg-prose)] overflow-x-auto no-scrollbar">
            <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
              <FileJson className="w-3.5 h-3.5 text-[var(--fg-muted)] shrink-0" />
              {cursor.deltaArtifact}
            </span>
            <span className="text-[10.5px] text-[var(--fg-muted)] shrink-0">delta={cursor.deltaCount}</span>
          </div>
        ) : null}
      </div>
    </div>
  );
};
