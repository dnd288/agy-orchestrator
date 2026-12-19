import React, { useEffect, useState } from "react";
import { PanelLeft, Play, Plus, Trash2, UserPlus, Workflow, X } from "lucide-react";
import type {
  AgyModelInfo,
  AgyOrchestratorDefaults,
  ArchetypeSpec,
  Playbook,
  SkillEntry,
} from "../types";
import { api } from "../lib/api";
import type { PlaybookGraphMode } from "../lib/playbookGraph";
import { AgentEditorModal, type AgentEditorTarget } from "./AgentEditorModal";
import { NewPlaybookModal } from "./NewPlaybookModal";
import { PlaybookFlowCanvas, type CanvasSelection } from "./PlaybookFlowCanvas";
import { PlaybookInspectorSidebar } from "./PlaybookInspectorSidebar";

export const PlaybooksView: React.FC<{
  playbooks: Playbook[];
  onRunPlaybook: (playbookId: string) => void;
  onPlaybooksChanged?: () => void;
}> = ({ playbooks, onRunPlaybook, onPlaybooksChanged }) => {
  const [selectedId, setSelectedId] = useState<string>(playbooks[0]?.id ?? "");
  const [graphMode, setGraphMode] = useState<PlaybookGraphMode>("workflow");
  const [selection, setSelection] = useState<CanvasSelection | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);

  const [models, setModels] = useState<AgyModelInfo[]>([]);
  const [orchDefaults, setOrchDefaults] = useState<AgyOrchestratorDefaults | null>(null);
  const [archetypes, setArchetypes] = useState<Record<string, ArchetypeSpec>>({});
  const [skills, setSkills] = useState<SkillEntry[]>([]);
  const [editorTarget, setEditorTarget] = useState<AgentEditorTarget | null>(null);
  const [newPlaybookOpen, setNewPlaybookOpen] = useState(false);

  useEffect(() => {
    let active = true;
    api
      .agyModels()
      .then((res) => {
        if (!active) return;
        setModels(res.models ?? []);
        setOrchDefaults(res.hostOrchestratorDefaults ?? null);
        setArchetypes(res.archetypes ?? {});
        setSkills(res.skills ?? []);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);

  const selected = playbooks.find((p) => p.id === selectedId) ?? playbooks[0] ?? null;

  const handleDeletePlaybook = async (pbId: string) => {
    try {
      await api.deletePlaybook(pbId);
      setSelection(null);
      onPlaybooksChanged?.();
    } catch {
      // ignore if embedded
    }
  };

  const handleDeleteRole = async (roleId: string) => {
    if (!selected) return;
    const nextRoles = { ...(selected.roles ?? {}) };
    delete nextRoles[roleId];
    const nextPlaybook: Playbook = {
      ...selected,
      roles: nextRoles,
    };
    const res = await api.savePlaybook({
      playbook: nextPlaybook,
      repoPath: selected.projectPath || undefined,
      syncAgents: Boolean(selected.projectPath),
    });
    setSelection(null);
    setSelectedId(res.playbook.id);
    onPlaybooksChanged?.();
  };

  const listPanel = (isDrawer: boolean) => (
    <div className="flex flex-col flex-1 min-h-0">
      <div className="px-3 py-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
        <span className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
          Playbooks ({playbooks.length})
        </span>
        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => {
              setDrawerOpen(false);
              setNewPlaybookOpen(true);
            }}
            className="inline-flex items-center gap-1 px-2 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-elevated)] hover:bg-[var(--bg-surface-hover)] text-[11px] font-medium text-[var(--fg-primary)] cursor-pointer"
          >
            <Plus className="w-3 h-3" />
            New
          </button>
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
                <div className="flex items-center gap-1 shrink-0">
                  <span className="px-1.5 py-0.5 rounded bg-[var(--bg-inset)] border border-[var(--border-subtle)] text-[10px] font-mono text-[var(--fg-muted)]">
                    {pb.source || "kit"}
                  </span>
                  {pb.source === "global" ? (
                    <span
                      role="button"
                      tabIndex={0}
                      title="Delete global playbook override"
                      onClick={(e) => {
                        e.stopPropagation();
                        handleDeletePlaybook(pb.id);
                      }}
                      onKeyDown={(e) => {
                        if (e.key === "Enter") {
                          e.stopPropagation();
                          handleDeletePlaybook(pb.id);
                        }
                      }}
                      className="p-0.5 rounded text-[var(--fg-muted)] hover:text-[var(--status-fail-fg)]"
                    >
                      <Trash2 className="w-3 h-3" />
                    </span>
                  ) : null}
                </div>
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

            <div className="flex flex-wrap sm:flex-nowrap items-center gap-2 shrink-0 w-full sm:w-auto">
              <button
                type="button"
                onClick={() => setEditorTarget({ mode: "create_agent" })}
                className="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 px-3 min-h-[36px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] text-[12px] font-medium cursor-pointer"
              >
                <UserPlus className="w-3.5 h-3.5" />
                New Agent
              </button>
              <button
                type="button"
                onClick={() => onRunPlaybook(selected.id)}
                className="flex-1 sm:flex-none inline-flex items-center justify-center gap-1.5 px-3.5 min-h-[36px] rounded-md bg-[var(--accent)] text-[var(--accent-on)] hover:bg-[var(--accent-hover)] text-[12.5px] font-medium cursor-pointer"
              >
                <Play className="w-3.5 h-3.5" />
                Run This Playbook
              </button>
            </div>
          </div>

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
              onEditRole={(roleId) => setEditorTarget({ mode: "edit_agent", roleId })}
              onEditStage={(stageId) => setEditorTarget({ mode: "edit_stage", stageId })}
              onDeleteRole={handleDeleteRole}
            />
          </div>
        </div>
      ) : (
        <div className="flex-1 flex items-center justify-center text-[13px] text-[var(--fg-muted)]">
          No playbooks loaded.
        </div>
      )}

      {selected && editorTarget ? (
        <AgentEditorModal
          key={`${selected.id}:${editorTarget.mode}:${"roleId" in editorTarget ? editorTarget.roleId : "stageId" in editorTarget ? editorTarget.stageId : "new"}`}
          open
          playbook={selected}
          target={editorTarget}
          models={models}
          hostOrchDefaults={orchDefaults}
          archetypes={archetypes}
          skills={skills}
          onClose={() => setEditorTarget(null)}
          onSaved={(updated, sel) => {
            setSelectedId(updated.id);
            if (sel) setSelection(sel);
            onPlaybooksChanged?.();
          }}
        />
      ) : null}

      <NewPlaybookModal
        open={newPlaybookOpen}
        existingPlaybooks={playbooks}
        onClose={() => setNewPlaybookOpen(false)}
        onCreated={(created) => {
          setSelectedId(created.id);
          setSelection(null);
          onPlaybooksChanged?.();
        }}
      />
    </div>
  );
};
