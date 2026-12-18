import React, { useState } from "react";
import { Play, Workflow } from "lucide-react";
import type { Playbook } from "../types";
import type { PlaybookGraphMode } from "../lib/playbookGraph";
import { PlaybookFlowCanvas, type CanvasSelection } from "./PlaybookFlowCanvas";
import { PlaybookInspectorSidebar } from "./PlaybookInspectorSidebar";

export const PlaybooksView: React.FC<{
  playbooks: Playbook[];
  onRunPlaybook: (playbookId: string) => void;
}> = ({ playbooks, onRunPlaybook }) => {
  const [selectedId, setSelectedId] = useState<string>(playbooks[0]?.id ?? "");
  const [graphMode, setGraphMode] = useState<PlaybookGraphMode>("workflow");
  const [selection, setSelection] = useState<CanvasSelection | null>(null);

  const selected = playbooks.find((p) => p.id === selectedId) ?? playbooks[0] ?? null;

  return (
    <div className="flex flex-1 min-h-0">
      <aside className="w-[264px] shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col min-h-0">
        <div className="px-3 py-2.5 border-b border-[var(--border-subtle)] text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
          Playbooks ({playbooks.length})
        </div>
        <div className="flex-1 overflow-y-auto p-1.5 space-y-1">
          {playbooks.map((pb) => {
            const active = selected?.id === pb.id;
            return (
              <button
                key={pb.id}
                type="button"
                onClick={() => {
                  setSelectedId(pb.id);
                  setSelection(null);
                }}
                className={`w-full text-left rounded-md px-2.5 py-2 border transition-colors cursor-pointer ${
                  active
                    ? "bg-[var(--bg-surface-active)] border-[var(--border-default)]"
                    : "bg-transparent border-transparent hover:bg-[var(--bg-surface-hover)]"
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[12.5px] font-medium text-[var(--fg-primary)] truncate">{pb.name}</span>
                  <span className="text-[10px] font-mono text-[var(--fg-tertiary)] shrink-0">
                    {pb.source || "kit"}
                  </span>
                </div>
                <div className="mt-1 text-[11px] font-mono text-[var(--fg-tertiary)] truncate">
                  {pb.id} · {pb.stages.length} stages · {Object.keys(pb.roles ?? {}).length} roles
                </div>
              </button>
            );
          })}
        </div>
      </aside>

      {selected ? (
        <div className="flex-1 flex flex-col min-w-0 min-h-0">
          <div className="px-5 py-3 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-wrap items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="flex items-center gap-2">
                <Workflow className="w-4 h-4 text-[var(--fg-secondary)]" />
                <h2 className="text-[15px] font-semibold text-[var(--fg-strong)]">{selected.name}</h2>
                <span className="px-2 py-0.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[10.5px] font-mono text-[var(--fg-secondary)]">
                  {selected.workspaceMode}
                </span>
              </div>
              {selected.description ? (
                <p className="mt-1 text-[12.5px] text-[var(--fg-secondary)] max-w-3xl">{selected.description}</p>
              ) : null}
            </div>

            <button
              type="button"
              onClick={() => onRunPlaybook(selected.id)}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-[var(--cta-bg)] text-[var(--cta-fg)] hover:bg-[var(--cta-hover)] text-[12.5px] font-medium cursor-pointer shrink-0"
            >
              <Play className="w-3.5 h-3.5" />
              Run This Playbook
            </button>
          </div>

          <div className="flex-1 flex min-h-0">
            <PlaybookFlowCanvas
              playbook={selected}
              mode={graphMode}
              onModeChange={setGraphMode}
              selection={selection}
              onSelect={setSelection}
            />
            <PlaybookInspectorSidebar
              playbook={selected}
              selection={selection}
              onClose={() => setSelection(null)}
            />
          </div>
        </div>
      ) : (
        <div className="flex-1 flex items-center justify-center text-[13px] text-[var(--fg-tertiary)]">
          No playbooks loaded.
        </div>
      )}
    </div>
  );
};
