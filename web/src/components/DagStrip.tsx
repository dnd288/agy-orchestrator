import React from "react";
import { ArrowRight } from "lucide-react";
import type { Playbook, StageExecution } from "../types";
import { statusDotClass } from "../lib/format";

export const DagStrip: React.FC<{
  playbook?: Playbook;
  executions: StageExecution[];
  activeStageId?: string;
}> = ({ playbook, executions, activeStageId }) => {
  const execByStage = new Map<string, StageExecution>();
  for (const ex of executions) {
    execByStage.set(ex.stageId, ex);
  }

  const items =
    playbook && playbook.stages.length > 0
      ? playbook.stages.map((st) => {
          const ex = execByStage.get(st.id);
          return {
            id: st.id,
            label: st.title || st.id,
            sub: st.pod?.mode || st.kind,
            status: ex?.status || (activeStageId === st.id ? "RUNNING" : "PENDING"),
          };
        })
      : executions.map((ex) => ({
          id: ex.stageId,
          label: ex.stageId,
          sub: ex.stageKind,
          status: ex.status,
        }));

  if (items.length === 0) return null;

  return (
    <div className="px-4 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] overflow-x-auto">
      <div className="flex items-center gap-1.5 min-w-max">
        {items.map((item, idx) => {
          const isActive = item.id === activeStageId || item.status === "RUNNING";
          return (
            <React.Fragment key={item.id}>
              {idx > 0 ? <ArrowRight className="w-3 h-3 text-[var(--fg-tertiary)] shrink-0" /> : null}
              <div
                className={`inline-flex items-center gap-2 px-2.5 py-1 rounded-md border text-[11.5px] ${
                  isActive
                    ? "border-[var(--border-strong)] bg-[var(--bg-elevated)] text-[var(--fg-strong)]"
                    : "border-[var(--border-subtle)] bg-[var(--bg-default)] text-[var(--fg-secondary)]"
                }`}
              >
                <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(item.status)}`} />
                <span className="font-medium truncate max-w-[140px]">{item.label}</span>
                <span className="text-[10px] font-mono text-[var(--fg-tertiary)]">{item.sub}</span>
              </div>
            </React.Fragment>
          );
        })}
      </div>
    </div>
  );
};
