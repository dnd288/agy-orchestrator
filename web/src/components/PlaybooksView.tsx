import React, { useState } from "react";
import { BarChart3, PanelLeft, Workflow, X } from "lucide-react";
import type { Playbook } from "../types";
import type { PlaybookGraphMode } from "../lib/playbookGraph";
import { PlaybookEfficiencyPanel } from "./PlaybookEfficiencyPanel";
import { PlaybookFlowCanvas, type CanvasSelection } from "./PlaybookFlowCanvas";
import { PlaybookInspectorSidebar } from "./PlaybookInspectorSidebar";

export const PlaybooksView: React.FC<{
  playbooks: Playbook[];
}> = ({ playbooks }) => {
  const [selectedId, setSelectedId] = useState<string>(playbooks[0]?.id ?? "");
  const [viewTab, setViewTab] = useState<"dag" | "efficiency">("dag");
  const [graphMode, setGraphMode] = useState<PlaybookGraphMode>("workflow");
  const [selection, setSelection] = useState<CanvasSelection | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);

  const selected = playbooks.find((p) => p.id === selectedId) ?? playbooks[0] ?? null;

  const listPanel = (isDrawer: boolean) => (
    <div className="flex flex-col flex-1 min-h-0">
      <div className="px-3 py-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
        <span className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
          Playbooks ({playbooks.length})
        </span>
        {isDrawer ? (
          <button
            type="button"
            aria-label="Close playbooks list"
            onClick={() => setDrawerOpen(false)}
            className="inline-flex items-center justify-center w-8 h-8 rounded-md border border-[var(--border-subtle)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        ) : null}
      </div>
      <div className="flex-1 overflow-y-auto p-2 space-y-1">
        {playbooks.map((pb) => {
          const active = selected?.id === pb.id;
          return (
            <button
              key={pb.id}
              type="button"
              onClick={() => {
                setSelectedId(pb.id);
                setSelection(null);
                setDrawerOpen(false);
              }}
              className={`w-full text-left rounded-md px-2.5 py-2 border transition-colors cursor-pointer ${
                active
                  ? "bg-[var(--bg-elevated)] border-[var(--border-default)] shadow-[var(--elev-raised)]"
                  : "bg-transparent border-transparent hover:bg-[var(--surface-t2)]"
              }`}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="text-[12.5px] font-medium text-[var(--fg-strong)] truncate">{pb.name}</span>
                <span className="px-1.5 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] text-[10px] font-mono text-[var(--fg-muted)] shrink-0">
                  {pb.source || "kit"}
                </span>
              </div>
              <div className="mt-1 text-[11px] font-mono text-[var(--fg-secondary)] truncate">
                {pb.id} · {pb.stages.length} stages · {Object.keys(pb.roles ?? {}).length} roles
              </div>
            </button>
          );
        })}
      </div>
    </div>
  );

  return (
    <div className="flex flex-1 min-w-0 min-h-0 relative">
      <aside className="hidden xl:flex w-[264px] shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] flex-col min-h-0">
        {listPanel(false)}
      </aside>

      {drawerOpen ? (
        <div className="fixed inset-0 z-50 xl:hidden flex">
          <div
            className="fixed inset-0 bg-black/75 backdrop-blur-[2px]"
            onClick={() => setDrawerOpen(false)}
            aria-hidden="true"
          />
          <aside className="relative z-10 w-[min(300px,86vw)] h-full border-r border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-modal)] flex flex-col min-h-0">
            {listPanel(true)}
          </aside>
        </div>
      ) : null}

      {selected ? (
        <div className="flex-1 flex flex-col min-w-0 min-h-0">
          <div className="px-3 sm:px-5 py-3 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2 min-w-0">
                <button
                  type="button"
                  onClick={() => setDrawerOpen(true)}
                  className="xl:hidden inline-flex items-center gap-1.5 px-2.5 min-h-[32px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] font-medium text-[var(--fg-primary)] cursor-pointer shrink-0"
                >
                  <PanelLeft className="w-3.5 h-3.5" />
                  <span className="hidden sm:inline">Playbooks</span>
                </button>
                <Workflow className="w-4 h-4 text-[var(--fg-secondary)] shrink-0 hidden sm:block" />
                <h2 className="text-[14.5px] sm:text-[15px] font-semibold text-[var(--fg-strong)] truncate">
                  {selected.name}
                </h2>
                <span className="px-2 py-0.5 rounded-full border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[10.5px] font-mono text-[var(--fg-secondary)] shrink-0">
                  {selected.workspaceMode}
                </span>
              </div>
              {selected.description ? (
                <p className="mt-1 text-[12px] sm:text-[12.5px] text-[var(--fg-secondary)] max-w-3xl line-clamp-2">
                  {selected.description}
                </p>
              ) : null}
            </div>

            <div className="flex flex-wrap items-center gap-2 self-start sm:self-auto shrink-0">
              <div className="inline-flex items-center gap-0.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] p-0.5">
                <button
                  type="button"
                  onClick={() => setViewTab("dag")}
                  className={`inline-flex items-center gap-1.5 px-2.5 min-h-[28px] rounded text-[11.5px] font-medium cursor-pointer ${
                    viewTab === "dag"
                      ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--shadow-border-subtle)]"
                      : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                  }`}
                >
                  <Workflow className="w-3.5 h-3.5" />
                  DAG &amp; Topology
                </button>
                <button
                  type="button"
                  onClick={() => setViewTab("efficiency")}
                  className={`inline-flex items-center gap-1.5 px-2.5 min-h-[28px] rounded text-[11.5px] font-medium cursor-pointer ${
                    viewTab === "efficiency"
                      ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--shadow-border-subtle)]"
                      : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                  }`}
                >
                  <BarChart3 className="w-3.5 h-3.5" />
                  Efficiency
                </button>
              </div>
              <span className="hidden md:inline-flex px-2.5 py-1 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[11px] font-mono text-[var(--fg-muted)]">
                Launch via agy CLI / ao MCP
              </span>
            </div>
          </div>

          {viewTab === "efficiency" ? (
            <PlaybookEfficiencyPanel playbookId={selected.id} playbookName={selected.name} />
          ) : (
            <div className="flex-1 flex min-w-0 min-h-0 relative">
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
          )}
        </div>
      ) : (
        <div className="flex-1 flex items-center justify-center text-[13px] text-[var(--fg-muted)]">
          No playbooks loaded.
        </div>
      )}
    </div>
  );
};
