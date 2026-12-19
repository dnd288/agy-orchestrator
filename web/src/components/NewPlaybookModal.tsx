import React, { useState } from "react";
import { Plus, Workflow, X } from "lucide-react";
import type { Playbook } from "../types";
import { api } from "../lib/api";

type BlueprintID = "orchestrator-factory" | "boost-solver" | "teamwork-studio" | "clone";

function buildBlueprintPlaybook(
  blueprint: BlueprintID,
  id: string,
  name: string,
  description: string,
  workspaceMode: string,
  cloneSource?: Playbook
): Playbook {
  if (blueprint === "clone" && cloneSource) {
    return {
      ...cloneSource,
      apiVersion: "ao/v1",
      id,
      name,
      description: description || cloneSource.description,
      workspaceMode,
      source: undefined,
      projectPath: undefined,
    };
  }

  if (blueprint === "boost-solver") {
    return {
      apiVersion: "ao/v1",
      id,
      name,
      description: description || "Dual-Model Orchestrator running /boost with Cross-Model review.",
      workspaceMode,
      orchestrator: { enabled: true, model: "gemini-helium-low" },
      sharedContext: { enabled: true },
      roles: {
        intake: {
          archetype: "intake-auditor",
          label: "Intake Auditor",
          mention: "@intake",
          model: "gemini-4-carbon-high",
          readOnly: true,
          skills: ["ao-pod-discipline"],
          canWriteArtifacts: ["acceptance_contract"],
        },
        solver: {
          archetype: "scoped-builder",
          label: "Boost Solver (Orchestrator)",
          mention: "@solver",
          model: "gemini-pro-orchestrator-neon",
          orchestrator: {
            enabled: true,
            planner: "gemini-4-neon-xhigh",
            executor: "gemini-helium-high",
          },
          skills: ["ao-pod-discipline"],
          canWriteArtifacts: ["boost_dossier"],
        },
        reviewer: {
          archetype: "neutral-reviewer",
          label: "Claude Reviewer",
          mention: "@reviewer",
          model: "claude-opus-5-5-high",
          readOnly: true,
          skills: ["ao-pod-discipline", "ao-adversarial-review"],
        },
      },
      stages: [
        {
          id: "intake_contract",
          kind: "pod",
          title: "1. Read-Only Intake Contract",
          role: "intake",
          producesArtifact: "acceptance_contract",
          pod: { mode: "single", workspace: "inherit", guardrails: { readOnly: true, timeoutSec: 300 } },
          prompt: "Inspect {{room.worktree_path}} (read-only) and define AC-01..AC-05.",
        },
        {
          id: "boost_solve",
          kind: "pod",
          title: "2. /boost Deep Solver",
          dependsOn: ["intake_contract"],
          role: "solver",
          producesArtifact: "boost_dossier",
          pod: {
            mode: "boost",
            workspace: "inherit",
            guardrails: { allowedPaths: ["**"], timeoutSec: 1200, maxTurns: 10 },
          },
          prompt: "Solve {{room.title}} cleanly inside {{room.worktree_path}} and persist boost_dossier.",
        },
        {
          id: "cross_model_review",
          kind: "review_loop",
          title: "3. Cross-Model Review",
          dependsOn: ["boost_solve"],
          maxLoops: 2,
          reviewerRole: "reviewer",
          authorRole: "solver",
          targetArtifact: "boost_dossier",
        },
        {
          id: "hitl_approve",
          kind: "hitl_gate",
          title: "4. Human Approval",
          dependsOn: ["cross_model_review"],
          requiresExplicitApprovalFor: ["local_merge"],
        },
      ],
    };
  }

  if (blueprint === "teamwork-studio") {
    return {
      apiVersion: "ao/v1",
      id,
      name,
      description: description || "Autonomous /teamwork studio pinned inside Pod worktree with Orchestrator lead.",
      workspaceMode,
      orchestrator: { enabled: true, model: "gemini-helium-low" },
      sharedContext: { enabled: true },
      roles: {
        lead: {
          archetype: "pod-coordinator",
          label: "Teamwork Lead (Orchestrator)",
          mention: "@lead",
          model: "gemini-pro-orchestrator-neon",
          orchestrator: {
            enabled: true,
            planner: "gemini-4-neon-high",
            executor: "gemini-helium-high",
          },
          skills: ["ao-pod-discipline"],
          canWriteArtifacts: ["teamwork_dossier"],
        },
        verifier: {
          archetype: "final-verifier",
          label: "Final Verifier (Claude)",
          mention: "@verifier",
          model: "claude-sonnet-5-5-high",
          readOnly: true,
          skills: ["ao-pod-discipline", "ao-delivery-report"],
          canWriteArtifacts: ["final_delivery_report"],
        },
      },
      stages: [
        {
          id: "teamwork_exec",
          kind: "pod",
          title: "1. Autonomous /teamwork Milestone",
          role: "lead",
          producesArtifact: "teamwork_dossier",
          pod: {
            mode: "teamwork",
            workspace: "inherit",
            teamworkIntegrity: "development",
            guardrails: { allowedPaths: ["**"], timeoutSec: 1500, maxTurns: 12 },
          },
          prompt: "Deliver {{room.title}} autonomously inside {{room.worktree_path}} and publish teamwork_dossier.",
        },
        {
          id: "final_verify",
          kind: "pod",
          title: "2. Independent Verifier",
          dependsOn: ["teamwork_exec"],
          role: "verifier",
          producesArtifact: "final_delivery_report",
          pod: { mode: "single", workspace: "inherit", guardrails: { readOnly: true, timeoutSec: 420 } },
          prompt: "Verify HEAD against objective checks and publish final_delivery_report.",
        },
        {
          id: "hitl_approve",
          kind: "hitl_gate",
          title: "3. Human Approval",
          dependsOn: ["final_verify"],
          requiresExplicitApprovalFor: ["local_merge"],
        },
      ],
    };
  }

  return {
    apiVersion: "ao/v1",
    id,
    name,
    description: description || "Dual-Model Orchestrator coordinator + scoped builder + Cross-Model Claude reviewer.",
    workspaceMode,
    orchestrator: { enabled: true, model: "gemini-4-hydrogen-low" },
    sharedContext: { enabled: true },
    roles: {
      coordinator: {
        archetype: "pod-coordinator",
        label: "Pod Coordinator (Orchestrator)",
        mention: "@coordinator",
        model: "gemini-pro-orchestrator-neon",
        orchestrator: {
          enabled: true,
          planner: "gemini-4-neon-high",
          executor: "gemini-helium-high",
        },
        skills: ["ao-pod-discipline", "ao-workflow-orchestration"],
        canWriteArtifacts: ["implementation_dossier"],
      },
      builder: {
        archetype: "scoped-builder",
        label: "Scoped Builder",
        mention: "@builder",
        model: "gemini-4-neon-high",
        effort: "high",
        skills: ["ao-pod-discipline"],
      },
      reviewer: {
        archetype: "neutral-reviewer",
        label: "Neutral Reviewer (Claude)",
        mention: "@reviewer",
        model: "claude-sonnet-5-5-high",
        readOnly: true,
        skills: ["ao-pod-discipline", "ao-adversarial-review"],
      },
    },
    stages: [
      {
        id: "build_feature",
        kind: "pod",
        title: "1. Workflow Build Pod",
        role: "coordinator",
        producesArtifact: "implementation_dossier",
        pod: {
          mode: "workflow",
          workspace: "share",
          workerRoles: ["builder"],
          guardrails: { allowedPaths: ["**"], timeoutSec: 900, maxTurns: 8 },
        },
        prompt: "Implement {{room.title}} in {{room.worktree_path}} and write implementation_dossier.",
      },
      {
        id: "cross_model_review",
        kind: "review_loop",
        title: "2. Cross-Model Review",
        dependsOn: ["build_feature"],
        maxLoops: 2,
        reviewerRole: "reviewer",
        authorRole: "builder",
        targetArtifact: "implementation_dossier",
      },
      {
        id: "hitl_approve",
        kind: "hitl_gate",
        title: "3. Human Approval",
        dependsOn: ["cross_model_review"],
        requiresExplicitApprovalFor: ["local_merge"],
      },
    ],
  };
}

export const NewPlaybookModal: React.FC<{
  open: boolean;
  existingPlaybooks: Playbook[];
  onClose: () => void;
  onCreated: (pb: Playbook) => void;
}> = ({ open, existingPlaybooks, onClose, onCreated }) => {
  const [blueprint, setBlueprint] = useState<BlueprintID>("orchestrator-factory");
  const [cloneSourceId, setCloneSourceId] = useState(existingPlaybooks[0]?.id || "");
  const [id, setId] = useState("custom-orchestrator");
  const [name, setName] = useState("Custom Orchestrator Flow");
  const [description, setDescription] = useState("");
  const [workspaceMode, setWorkspaceMode] = useState("git_worktree");
  const [repoPath, setRepoPath] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!open) return null;

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    const cleanId = id
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9_-]/g, "-");
    if (!cleanId) {
      setError("Playbook ID is required.");
      return;
    }
    const cloneSrc = existingPlaybooks.find((p) => p.id === cloneSourceId);
    const pb = buildBlueprintPlaybook(
      blueprint,
      cleanId,
      name.trim() || cleanId,
      description.trim(),
      workspaceMode,
      cloneSrc
    );

    setBusy(true);
    try {
      const targetRepo = repoPath.trim() || undefined;
      const res = await api.savePlaybook({
        playbook: pb,
        repoPath: targetRepo,
        syncAgents: Boolean(targetRepo),
      });
      onCreated(res.playbook);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Create playbook failed");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-black/75 backdrop-blur-[2px] flex items-end sm:items-center justify-center p-0 sm:p-4">
      <form
        onSubmit={handleCreate}
        className="w-full h-[90dvh] sm:h-auto sm:max-w-2xl sm:max-h-[88vh] rounded-t-2xl sm:rounded-xl border-t sm:border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-modal)] flex flex-col overflow-hidden"
      >
        <div className="wm-sheet-handle sm:hidden" />

        <div className="px-4 sm:px-5 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Workflow className="w-4 h-4 text-[var(--accent-bright)]" />
            <h2 className="text-[15px] font-semibold text-[var(--fg-strong)]">New Playbook Blueprint</h2>
          </div>
          <button
            type="button"
            aria-label="Close modal"
            onClick={onClose}
            className="w-9 h-9 inline-flex items-center justify-center rounded-md hover:bg-[var(--bg-surface-hover)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-4 sm:p-5 space-y-4 text-[12.5px]">
          {error ? (
            <div className="px-3 py-2 rounded-md border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] font-mono text-[11.5px] text-[var(--status-fail-fg)]">
              {error}
            </div>
          ) : null}

          <div className="space-y-1.5">
            <label className="block text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              Starting Template
            </label>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
              {(
                [
                  {
                    id: "orchestrator-factory",
                    title: "Dual-Model Orchestrator Factory",
                    desc: "Orchestrator coordinator + Scoped builder + Claude reviewer",
                  },
                  {
                    id: "boost-solver",
                    title: "/boost Deep Reasoning Solver",
                    desc: "Dual-Model Orchestrator solver running /boost + Claude Opus review",
                  },
                  {
                    id: "teamwork-studio",
                    title: "/teamwork Autonomous Studio",
                    desc: "Autonomous /teamwork pinned to worktree + Claude verifier",
                  },
                  {
                    id: "clone",
                    title: "Clone Existing Playbook",
                    desc: "Duplicate roles, stages, and guardrails from a playbook below",
                  },
                ] as const
              ).map((bp) => (
                <button
                  key={bp.id}
                  type="button"
                  onClick={() => setBlueprint(bp.id)}
                  className={`p-2.5 rounded-md border text-left cursor-pointer transition-colors ${
                    blueprint === bp.id
                      ? "border-[var(--accent-hover)] bg-[var(--bg-elevated)]"
                      : "border-[var(--border-default)] bg-[var(--bg-inset)] hover:bg-[var(--surface-t2)]"
                  }`}
                >
                  <div className="text-[12.5px] font-semibold text-[var(--fg-strong)]">{bp.title}</div>
                  <div className="text-[11px] text-[var(--fg-secondary)] mt-0.5">{bp.desc}</div>
                </button>
              ))}
            </div>
          </div>

          {blueprint === "clone" ? (
            <div>
              <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                Source Playbook
              </label>
              <select
                value={cloneSourceId}
                onChange={(e) => setCloneSourceId(e.target.value)}
                className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
              >
                {existingPlaybooks.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.id} — {p.name}
                  </option>
                ))}
              </select>
            </div>
          ) : null}

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                Playbook ID
              </label>
              <input
                type="text"
                value={id}
                onChange={(e) => setId(e.target.value)}
                placeholder="my-orchestrator-flow"
                className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
              />
            </div>

            <div>
              <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                Workspace Mode
              </label>
              <select
                value={workspaceMode}
                onChange={(e) => setWorkspaceMode(e.target.value)}
                className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
              >
                <option value="git_worktree">git_worktree</option>
                <option value="project_dir">project_dir</option>
                <option value="scratch_ro">scratch_ro</option>
              </select>
            </div>
          </div>

          <div>
            <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
              Display Name
            </label>
            <input
              type="text"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Custom Orchestrator Flow"
              className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[12.5px] text-[var(--fg-primary)]"
            />
          </div>

          <div>
            <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
              Description <span className="text-[var(--fg-muted)]">(optional)</span>
            </label>
            <input
              type="text"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Short summary of goals and guardrails..."
              className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[12.5px] text-[var(--fg-primary)]"
            />
          </div>

          <div>
            <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
              Target Repository Path <span className="text-[var(--fg-muted)]">(optional — blank saves to ~/.ao/playbooks/)</span>
            </label>
            <input
              type="text"
              value={repoPath}
              onChange={(e) => setRepoPath(e.target.value)}
              placeholder="/home/user/src/my-repo"
              className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
            />
          </div>
        </div>

        <div className="px-4 sm:px-5 py-3 border-t border-[var(--border-subtle)] bg-[var(--bg-inset)] flex flex-col-reverse sm:flex-row sm:items-center justify-end gap-2 pb-[max(12px,env(safe-area-inset-bottom))]">
          <button
            type="button"
            onClick={onClose}
            className="w-full sm:w-auto px-4 min-h-[40px] rounded-md border border-[var(--border-default)] bg-[var(--bg-surface)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] text-[12.5px] font-medium cursor-pointer"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={busy}
            className="w-full sm:w-auto inline-flex items-center justify-center gap-1.5 px-4 min-h-[40px] rounded-md bg-[var(--accent)] text-[var(--accent-on)] hover:bg-[var(--accent-hover)] text-[12.5px] font-medium cursor-pointer disabled:opacity-50"
          >
            <Plus className="w-3.5 h-3.5" />
            {busy ? "Creating..." : "Create Playbook"}
          </button>
        </div>
      </form>
    </div>
  );
};
