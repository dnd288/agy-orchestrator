import React, { useEffect, useState } from "react";
import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import { Radio, Zap } from "lucide-react";
import type { PlaybookGraphNodeData } from "../lib/playbookGraph";
import { NODE_HEIGHT, NODE_WIDTH } from "../lib/playbookGraph";

function secondsUntil(iso?: string): number {
  if (!iso) return 0;
  const target = new Date(iso).getTime();
  if (Number.isNaN(target)) return 0;
  return Math.max(0, Math.ceil((target - Date.now()) / 1000));
}

export const WatchNode: React.FC<NodeProps<Node<PlaybookGraphNodeData>>> = ({ data, selected }) => {
  const cursor = data.watchCursor;
  const isWatching = cursor?.status === "WATCHING";
  const [countdown, setCountdown] = useState<number>(() => secondsUntil(cursor?.nextPollAt));

  useEffect(() => {
    if (!isWatching || !cursor?.nextPollAt) {
      setCountdown(0);
      return;
    }
    setCountdown(secondsUntil(cursor.nextPollAt));
    const id = window.setInterval(() => {
      setCountdown(secondsUntil(cursor.nextPollAt));
    }, 1000);
    return () => window.clearInterval(id);
  }, [isWatching, cursor?.nextPollAt]);

  const watchCfg = data.watch;
  const modeLabel = (watchCfg?.mode || "once").toUpperCase();

  return (
    <div
      style={{ width: NODE_WIDTH, minHeight: NODE_HEIGHT }}
      className={`wm-flow-node rounded-lg border px-3 py-2.5 flex flex-col justify-between shadow-[var(--shadow-card)] bg-[linear-gradient(180deg,var(--status-watch-bg)_0%,var(--bg-surface)_48px)] ${
        selected
          ? "border-[var(--accent-hover)] shadow-[0_0_0_1px_var(--accent-hover)]"
          : "border-[var(--status-watch-border)] hover:border-[var(--status-watch)]"
      }`}
    >
      <Handle type="target" position={Position.Left} />
      <Handle type="source" position={Position.Right} />

      <div>
        <div className="flex items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 text-[10px] font-mono tracking-wider text-[var(--status-watch)] uppercase">
            <Radio className={`w-3.5 h-3.5 ${isWatching ? "wm-sse-pulse" : ""}`} />
            WATCH · {modeLabel}
          </span>
          <span className="px-1.5 py-0.5 rounded border border-[var(--status-watch-border)] bg-[var(--bg-inset)] text-[9.5px] font-mono text-[var(--status-watch)]">
            0 tokens
          </span>
        </div>

        <div className="mt-1 text-[13px] font-semibold text-[var(--fg-strong)] leading-snug truncate">
          {data.title}
        </div>

        <div className="mt-1 text-[11px] font-mono text-[var(--fg-secondary)] truncate">
          {watchCfg?.command || data.stageId}
        </div>
      </div>

      <div className="mt-2 pt-1.5 border-t border-[var(--border-subtle)] flex items-center justify-between gap-1.5">
        {cursor ? (
          <span className="text-[10px] font-mono text-[var(--fg-prose)] truncate wm-tabular">
            {isWatching
              ? `poll #${cursor.pollCount}/${cursor.maxPolls || "∞"} · next ${countdown}s`
              : `${cursor.status} · #${cursor.pollCount} · Δ${cursor.deltaCount}`}
          </span>
        ) : (
          <span className="text-[10px] font-mono text-[var(--fg-muted)] truncate">
            every {watchCfg?.interval || "30s"} · max {watchCfg?.maxPolls || 480}
          </span>
        )}

        {isWatching && data.onTriggerWatch && data.stageId ? (
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              data.onTriggerWatch?.(data.stageId!);
            }}
            className="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-[var(--bg-elevated)] border border-[var(--status-watch-border)] text-[9.5px] font-mono text-[var(--fg-strong)] hover:bg-[var(--bg-surface-hover)] cursor-pointer shrink-0"
          >
            <Zap className="w-2.5 h-2.5 text-[var(--status-watch)]" />
            Trigger Now
          </button>
        ) : (
          <div className="flex flex-wrap gap-1 shrink-0">
            {(data.guardrailBadges ?? []).slice(0, 2).map((b) => (
              <span
                key={b}
                className="px-1.5 py-0.5 rounded text-[9.5px] font-mono border border-[var(--border-subtle)] text-[var(--fg-secondary)] bg-[var(--bg-inset)]"
              >
                {b}
              </span>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
