import React, { useState } from "react";
import { Check, Copy, Lock, Pencil, Shield, SlidersHorizontal, Trash2, X } from "lucide-react";
import type { Playbook } from "../types";
import { copyToClipboard } from "../lib/clipboard";
import { isOrchestratorRole } from "../lib/orchestratorPresets";
import type { CanvasSelection } from "./PlaybookFlowCanvas";
import { RoleTag, shortModelName } from "./IdentityBadges";

export const PlaybookInspectorSidebar: React.FC<{
  playbook: Playbook;
  selection: CanvasSelection | null;
  onClose: () => void;
  onEditRole?: (roleId: string) => void;
  onEditStage?: (stageId: string) => void;
  onDeleteRole?: (roleId: string) => Promise<void> | void;
}> = ({ playbook, selection, onClose, onEditRole, onEditStage, onDeleteRole }) => {
  const [copied, setCopied] = useState(false);
  const [deleteErr, setDeleteErr] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);

  if (!selection) return null;

  const stage = selection.stageId ? playbook.stages.find((s) => s.id === selection.stageId) : undefined;
  const roleId = selection.roleId || stage?.role || stage?.reviewerRole || stage?.authorRole || stage?.leadRole;
  const role = roleId ? playbook.roles[roleId] : undefined;
  const guardrails = stage?.pod?.guardrails;

  const isReadOnly = Boolean(guardrails?.readOnly || role?.readOnly || stage?.kind === "watch");
  const usesOrch = isOrchestratorRole(role);
  const canEditStage = Boolean(stage && (stage.kind === "pod" || stage.kind === "supervisor") && onEditStage);

  const builderPrompt = [
    `Use ao-builder via ao MCP to update playbook "${playbook.id}"`,
    roleId ? `for role "@${roleId}"` : "",
    stage ? `on stage "${stage.id}" (${stage.kind})` : "",
    `: keep System 0 guardrails strict and update model/allowedPaths/skills as requested.`,
  ]
    .filter(Boolean)
    .join(" ");

  const copyPrompt = async () => {
    if (await copyToClipboard(builderPrompt)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    }
  };

  const handleDeleteRole = async () => {
    if (!roleId || !onDeleteRole) return;
    setDeleteErr(null);
    const refs: string[] = [];
    for (const st of playbook.stages ?? []) {
      if (
        st.role === roleId ||
        st.reviewerRole === roleId ||
        st.authorRole === roleId ||
        st.leadRole === roleId ||
        st.pod?.workerRoles?.includes(roleId) ||
        st.allowedWorkers?.includes(roleId) ||
        st.tasks?.some((t) => t.role === roleId)
      ) {
        refs.push(st.id);
      }
    }
    if (refs.length > 0) {
      setDeleteErr(`Referenced by stage(s): ${refs.join(", ")}`);
      return;
    }
    if (Object.keys(playbook.roles ?? {}).length <= 1) {
      setDeleteErr("Playbook must keep at least 1 role.");
      return;
    }
    setDeleting(true);
    try {
      await onDeleteRole(roleId);
    } catch (err) {
      setDeleteErr(err instanceof Error ? err.message : "Delete failed");
    } finally {
      setDeleting(false);
    }
  };

  return (
    <>
      {/* Backdrop for < xl drawer / bottom sheet */}
      <div
        className="fixed inset-0 z-40 bg-black/65 backdrop-blur-[2px] xl:hidden"
        onClick={onClose}
        aria-hidden="true"
      />

      <aside
        className="
          fixed inset-x-0 bottom-0 z-50 max-h-[78dvh] rounded-t-2xl border-t border-[var(--border-default)]
          md:inset-x-auto md:top-0 md:bottom-0 md:right-0 md:w-[360px] md:max-h-none md:rounded-none md:border-t-0 md:border-l
          xl:static xl:z-auto xl:w-[340px] xl:shrink-0
          bg-[var(--bg-surface)] shadow-[var(--shadow-modal)] xl:shadow-none flex flex-col min-h-0
        "
      >
        <div className="wm-sheet-handle md:hidden" />

        <div className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
          <div className="min-w-0">
            <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              Inspector &amp; Agent Config
            </div>
            <div className="text-[13.5px] font-semibold text-[var(--fg-strong)] truncate">
              {role?.label || stage?.title || stage?.id || roleId}
            </div>
          </div>
          <button
            type="button"
            aria-label="Close inspector"
            onClick={onClose}
            className="w-8 h-8 inline-flex items-center justify-center rounded-md hover:bg-[var(--bg-surface-hover)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-4 space-y-4 text-[12.5px]">
          {role ? (
            <div className="space-y-2.5">
              <div className="flex flex-wrap items-center gap-2">
                <RoleTag label={role.mention || `@${roleId}`} toneHint={role.archetype || roleId} />
                {role.archetype ? (
                  <span className="px-2 py-0.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-inset)] font-mono text-[11px] text-[var(--fg-secondary)]">
                    {role.archetype}
                  </span>
                ) : null}
              </div>

              <div className="wm-metric-well space-y-1.5 font-mono text-[11.5px]">
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--fg-muted)]">Architecture</span>
                  <span className={usesOrch ? "text-[var(--model-orchestrator-fg)] font-semibold" : "text-[var(--fg-primary)]"}>
                    {usesOrch ? "Dual-Model Orchestrator" : "Single Model"}
                  </span>
                </div>
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--fg-muted)]">Model</span>
                  <span className="text-[var(--fg-strong)] truncate">{shortModelName(role.model)}</span>
                </div>
                {usesOrch ? (
                  <>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">Planner</span>
                      <span className="text-[var(--fg-primary)] truncate">
                        {role.orchestrator?.planner || "host default"}
                      </span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">Executor</span>
                      <span className="text-[var(--fg-primary)] truncate">
                        {role.orchestrator?.executor || "host default"}
                      </span>
                    </div>
                  </>
                ) : (
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Effort</span>
                    <span className="text-[var(--fg-primary)]">{role.effort || "default"}</span>
                  </div>
                )}
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--fg-muted)]">Permission</span>
                  <span className={isReadOnly ? "text-[var(--status-warn-fg)] inline-flex items-center gap-1" : "text-[var(--fg-primary)]"}>
                    {isReadOnly ? <Lock className="w-3 h-3" /> : null}
                    {isReadOnly ? "Read-Only (--sandbox)" : "Scoped Write"}
                  </span>
                </div>
              </div>

              {deleteErr ? (
                <div className="px-2.5 py-1.5 rounded border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] font-mono text-[11px] text-[var(--status-fail-fg)]">
                  {deleteErr}
                </div>
              ) : null}

              {role.skills && role.skills.length > 0 ? (
                <div>
                  <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)] mb-1.5">
                    Attached Skills
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {role.skills.map((sk) => (
                      <span
                        key={sk}
                        className="px-2 py-0.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-elevated)] font-mono text-[11px] text-[var(--fg-secondary)]"
                      >
                        {sk}
                      </span>
                    ))}
                  </div>
                </div>
              ) : null}

              {role.canWriteArtifacts && role.canWriteArtifacts.length > 0 ? (
                <div>
                  <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)] mb-1">
                    Can Write Artifacts
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {role.canWriteArtifacts.map((a) => (
                      <code key={a} className="px-1.5 py-0.5 rounded bg-[var(--bg-inset)] font-mono text-[11px] text-[var(--fg-secondary)]">
                        {a}
                      </code>
                    ))}
                  </div>
                </div>
              ) : null}

              {role.soul ? (
                <div>
                  <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)] mb-1">
                    SOUL Prompt Preview
                  </div>
                  <pre className="p-2.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[11.5px] font-mono text-[var(--fg-secondary)] whitespace-pre-wrap max-h-48 overflow-y-auto">
                    {role.soul}
                  </pre>
                </div>
              ) : null}
            </div>
          ) : null}

          {stage ? (
            <div className={`space-y-2.5 ${role ? "pt-2 border-t border-[var(--border-subtle)]" : ""}`}>
              <div className="flex items-center gap-1.5 text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                <Shield className="w-3.5 h-3.5" />
                Stage &amp; System 0 Guardrails
              </div>
              <div className="wm-metric-well space-y-1.5 font-mono text-[11.5px]">
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--fg-muted)]">Stage ID</span>
                  <span className="text-[var(--fg-strong)]">{stage.id}</span>
                </div>
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--fg-muted)]">Kind / Pod</span>
                  <span className="text-[var(--fg-primary)]">
                    {stage.kind}
                    {stage.pod?.mode ? ` (${stage.pod.mode})` : ""}
                  </span>
                </div>
                {stage.pod?.workspace ? (
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Workspace</span>
                    <span className="text-[var(--fg-primary)]">{stage.pod.workspace}</span>
                  </div>
                ) : null}
                {stage.pod?.mode === "teamwork" ? (
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Integrity</span>
                    <span className="text-[var(--accent-bright)]">
                      {stage.pod.teamworkIntegrity || "development"}
                    </span>
                  </div>
                ) : null}
                {stage.cmd ? (
                  <div>
                    <span className="text-[var(--fg-muted)]">Command: </span>
                    <code className="text-[var(--fg-primary)] break-all">{stage.cmd}</code>
                  </div>
                ) : null}
              </div>

              {stage.kind === "watch" && stage.watch ? (
                <div className="wm-metric-well space-y-1.5 font-mono text-[11px]">
                  <div className="text-[var(--status-watch)] font-semibold">System 0 Watch (0 tokens)</div>
                  <div>
                    <span className="text-[var(--fg-muted)]">Command: </span>
                    <code className="text-[var(--fg-primary)] break-all">{stage.watch.command}</code>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Schedule</span>
                    <span className="text-[var(--fg-primary)]">
                      {stage.watch.interval || "30s"} · max {stage.watch.maxPolls || 480} · ttl {stage.watch.timeout || "4h"}
                    </span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--fg-muted)]">Mode / Timeout</span>
                    <span className="text-[var(--fg-primary)]">
                      {stage.watch.mode || "once"} / {stage.watch.onTimeout || "suspend"}
                    </span>
                  </div>
                  {stage.watch.itemKeyPath ? (
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">Item Key Path</span>
                      <span className="text-[var(--fg-primary)]">{stage.watch.itemKeyPath}</span>
                    </div>
                  ) : null}
                  {stage.watch.triggerWhen ? (
                    <div>
                      <span className="text-[var(--fg-muted)]">Trigger When: </span>
                      <code className="text-[var(--fg-primary)] break-all">{stage.watch.triggerWhen}</code>
                    </div>
                  ) : null}
                </div>
              ) : null}

              {guardrails ? (
                <div className="wm-metric-well space-y-2 font-mono text-[11px]">
                  {guardrails.allowedPaths && guardrails.allowedPaths.length > 0 ? (
                    <div>
                      <div className="text-[var(--fg-muted)] mb-0.5">Allowed Paths</div>
                      <div className="text-[var(--fg-primary)] break-all">{guardrails.allowedPaths.join(", ")}</div>
                    </div>
                  ) : null}
                  {guardrails.protectedPaths && guardrails.protectedPaths.length > 0 ? (
                    <div>
                      <div className="text-[var(--status-warn-fg)] mb-0.5">Protected Paths</div>
                      <div className="text-[var(--fg-primary)] break-all">{guardrails.protectedPaths.join(", ")}</div>
                    </div>
                  ) : null}
                  {guardrails.verifyCommands && guardrails.verifyCommands.length > 0 ? (
                    <div>
                      <div className="text-[var(--fg-muted)] mb-0.5">Zero-Trust Verify</div>
                      {guardrails.verifyCommands.map((c, i) => (
                        <div key={i} className="text-[var(--fg-secondary)] break-all">
                          $ {c}
                        </div>
                      ))}
                    </div>
                  ) : null}
                  <div className="text-[var(--fg-muted)]">
                    Budget: {guardrails.timeoutSec ? `${guardrails.timeoutSec}s ` : ""}
                    {guardrails.maxTokens ? `${guardrails.maxTokens} tok ` : ""}
                    {guardrails.maxCostUsd ? `$${guardrails.maxCostUsd}` : ""}
                  </div>
                </div>
              ) : null}
            </div>
          ) : null}
        </div>

        <div className="p-3 border-t border-[var(--border-subtle)] bg-[var(--bg-inset)] space-y-2 pb-[max(12px,env(safe-area-inset-bottom))]">
          {(role && roleId && onEditRole) || canEditStage ? (
            <div className="flex flex-wrap gap-2">
              {role && roleId && onEditRole ? (
                <button
                  type="button"
                  onClick={() => onEditRole(roleId)}
                  className="flex-1 inline-flex items-center justify-center gap-1.5 px-3 min-h-[38px] rounded-md bg-[var(--accent)] text-[var(--accent-on)] hover:bg-[var(--accent-hover)] text-[12px] font-medium cursor-pointer"
                >
                  <Pencil className="w-3.5 h-3.5" />
                  Edit Agent
                </button>
              ) : null}
              {canEditStage && stage ? (
                <button
                  type="button"
                  onClick={() => onEditStage?.(stage.id)}
                  className="flex-1 inline-flex items-center justify-center gap-1.5 px-3 min-h-[38px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-strong)] hover:bg-[var(--bg-surface-hover)] text-[12px] font-medium cursor-pointer"
                >
                  <SlidersHorizontal className="w-3.5 h-3.5" />
                  Edit Stage
                </button>
              ) : null}
              {role && roleId && onDeleteRole && !stage ? (
                <button
                  type="button"
                  disabled={deleting}
                  onClick={handleDeleteRole}
                  title="Delete unused agent role"
                  className="inline-flex items-center justify-center px-2.5 min-h-[38px] rounded-md border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--fg-secondary)] hover:text-[var(--status-fail-fg)] cursor-pointer disabled:opacity-50"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              ) : null}
            </div>
          ) : null}

          <button
            type="button"
            onClick={copyPrompt}
            className="w-full inline-flex items-center justify-center gap-1.5 px-3 min-h-[36px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] text-[12px] font-medium cursor-pointer"
          >
            {copied ? <Check className="w-3.5 h-3.5 text-[var(--status-pass)]" /> : <Copy className="w-3.5 h-3.5" />}
            {copied ? "Copied ao-builder Prompt" : "Copy ao-builder Edit Prompt"}
          </button>
        </div>
      </aside>
    </>
  );
};
