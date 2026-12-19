import React from "react";
import { ChevronRight, Radio } from "lucide-react";
import type { Playbook, StageExecution, WatchCursor } from "../types";
import { statusDotClass } from "../lib/format";

export const DagStrip: React.FC<{
  playbook?: Playbook;
  executions: StageExecution[];
  activeStageId?: string;
  watchCursors?: WatchCursor[];
}> = ({ playbook, executions, activeStageId, watchCursors }) => {
  const execByStage = new Map<string, StageExecution>();
  for (const ex of executions) {
    execByStage.set(ex.stageId, ex);
  }
  const watchByStage = new Map<string, WatchCursor>();
  for (const wc of watchCursors ?? []) {
    watchByStage.set(wc.stageId, wc);
  }

  const items =
    playbook && playbook.stages.length > 0
      ? playbook.stages.map((st) => {
          const ex = execByStage.get(st.id);
          const wc = watchByStage.get(st.id);
          const status = wc?.status === "WATCHING" ? "WATCHING" : ex?.status || (activeStageId === st.id ? "RUNNING" : "PENDING");
          const sub = wc?.status === "WATCHING" ? `#${wc.pollCount} · 0 tok` : st.pod?.mode || st.kind;
          return {
            id: st.id,
            label: st.title || st.id,
            sub,
            status,
          };
        })
      : executions.map((ex) => {
          const wc = watchByStage.get(ex.stageId);
          return {
            id: ex.stageId,
            label: ex.stageId,
            sub: wc?.status === "WATCHING" ? `#${wc.pollCount} · 0 tok` : ex.stageKind,
            status: wc?.status === "WATCHING" ? "WATCHING" : ex.status,
          };
        });

  if (items.length === 0) return null;

  const activeWatch = (watchCursors ?? []).find((w) => w.status === "WATCHING");

  return (
    <div className="px-3 sm:px-5 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-inset)] flex flex-wrap items-center justify-between gap-2">
      <div className="flex-1 min-w-0 overflow-x-auto no-scrollbar">
        <div className="flex items-center gap-1.5 min-w-max">
          {items.map((item, idx) => {
            const isWatching = item.status === "WATCHING";
            const isActive = item.id === activeStageId || item.status === "RUNNING" || isWatching;
            const isPassed = item.status === "SUCCEEDED" || item.status === "COMPLETED";
            const isWarn = item.status === "WAITING_HITL";
            const isFail = item.status === "FAILED";
            return (
              <React.Fragment key={item.id}>
                {idx > 0 ? <ChevronRight className="w-3 h-3 text-[var(--fg-tertiary)] shrink-0" /> : null}
                <div
                  className={`inline-flex items-center gap-1.5 h-6.5 px-2.5 rounded-md border text-[11.5px] ${
                    isWatching
                      ? "border-[var(--status-watch-border)] bg-[var(--status-watch-bg)] text-[var(--fg-strong)]"
                      : isWarn
                        ? "border-[var(--status-warn-border)] bg-[var(--status-warn-bg)] text-[var(--status-warn-fg)]"
                        : isFail
                          ? "border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] text-[var(--status-fail-fg)]"
                          : isActive
                            ? "border-[var(--border-strong)] bg-[var(--bg-elevated)] text-[var(--fg-strong)]"
                            : isPassed
                              ? "border-[var(--status-pass-border)] bg-[var(--surface-t1)] text-[var(--fg-prose)]"
                              : "border-[var(--border-subtle)] bg-[var(--surface-t1)] text-[var(--fg-secondary)]"
                  }`}
                >
                  <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(item.status)}`} />
                  <span className="font-medium truncate max-w-[132px]">{item.label}</span>
                  <span className="text-[10px] font-mono text-[var(--fg-muted)] wm-tabular">{item.sub}</span>
                </div>
              </React.Fragment>
            );
          })}
        </div>
      </div>

      {activeWatch ? (
        <span className="inline-flex items-center gap-1.5 h-6.5 px-2.5 rounded-full border border-[var(--status-watch-border)] bg-[var(--status-watch-bg)] text-[10.5px] font-mono text-[var(--status-watch)] shrink-0 wm-tabular">
          <Radio className="w-3 h-3 wm-sse-pulse" />
          WATCHING · #{activeWatch.pollCount}/{activeWatch.maxPolls || "∞"} · 0 tok
        </span>
      ) : null}
    </div>
  );
};
