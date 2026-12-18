import React, { useState } from "react";
import { Check, Copy, Lock, Shield, X } from "lucide-react";
import type { Playbook } from "../types";
import { copyToClipboard } from "../lib/clipboard";
import type { CanvasSelection } from "./PlaybookFlowCanvas";
import { RoleTag, shortModelName } from "./IdentityBadges";

export const PlaybookInspectorSidebar: React.FC<{
  playbook: Playbook;
  selection: CanvasSelection | null;
  onClose: () => void;
}> = ({ playbook, selection, onClose }) => {
  const [copied, setCopied] = useState(false);

  if (!selection) return null;

  const stage = selection.stageId ? playbook.stages.find((s) => s.id === selection.stageId) : undefined;
  const roleId = selection.roleId || stage?.role || stage?.reviewerRole || stage?.authorRole || stage?.leadRole;
  const role = roleId ? playbook.roles[roleId] : undefined;
  const guardrails = stage?.pod?.guardrails;

  const isReadOnly = Boolean(guardrails?.readOnly || role?.readOnly);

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

  return (
    <aside className="w-[340px] shrink-0 border-l border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col min-h-0">
      <div className="px-4 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-2">
        <div className="min-w-0">
          <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
            Inspector (Read-Only)
          </div>
          <div className="text-[13.5px] font-semibold text-[var(--fg-strong)] truncate">
            {role?.label || stage?.title || stage?.id || roleId}
          </div>
        </div>
        <button
          type="button"
          onClick={onClose}
          className="p-1 rounded hover:bg-[var(--bg-surface-hover)] text-[var(--fg-tertiary)] hover:text-[var(--fg-primary)] cursor-pointer"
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

            <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-default)] p-2.5 space-y-1.5 font-mono text-[11.5px]">
              <div className="flex justify-between gap-2">
                <span className="text-[var(--fg-tertiary)]">Model</span>
                <span className="text-[var(--fg-primary)] truncate">{shortModelName(role.model)}</span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-[var(--fg-tertiary)]">Effort</span>
                <span className="text-[var(--fg-primary)]">{role.effort || "default"}</span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-[var(--fg-tertiary)]">Permission</span>
                <span className={isReadOnly ? "text-[var(--status-warn)] inline-flex items-center gap-1" : "text-[var(--fg-primary)]"}>
                  {isReadOnly ? <Lock className="w-3 h-3" /> : null}
                  {isReadOnly ? "Read-Only (--sandbox)" : "Scoped Write"}
                </span>
              </div>
            </div>

            {role.skills && role.skills.length > 0 ? (
              <div>
                <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)] mb-1.5">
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
                <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)] mb-1">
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
                <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)] mb-1">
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
          <div className="space-y-2.5 pt-2 border-t border-[var(--border-subtle)]">
            <div className="flex items-center gap-1.5 text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
              <Shield className="w-3.5 h-3.5" />
              Stage &amp; System 0 Guardrails
            </div>
            <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-default)] p-2.5 space-y-1.5 font-mono text-[11.5px]">
              <div className="flex justify-between gap-2">
                <span className="text-[var(--fg-tertiary)]">Stage ID</span>
                <span className="text-[var(--fg-primary)]">{stage.id}</span>
              </div>
              <div className="flex justify-between gap-2">
                <span className="text-[var(--fg-tertiary)]">Kind / Pod</span>
                <span className="text-[var(--fg-primary)]">
                  {stage.kind}
                  {stage.pod?.mode ? ` (${stage.pod.mode})` : ""}
                </span>
              </div>
              {stage.pod?.workspace ? (
                <div className="flex justify-between gap-2">
                  <span className="text-[var(--fg-tertiary)]">Workspace</span>
                  <span className="text-[var(--fg-primary)]">{stage.pod.workspace}</span>
                </div>
              ) : null}
              {stage.cmd ? (
                <div>
                  <span className="text-[var(--fg-tertiary)]">Command: </span>
                  <code className="text-[var(--fg-primary)]">{stage.cmd}</code>
                </div>
              ) : null}
            </div>

            {guardrails ? (
              <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-default)] p-2.5 space-y-2 font-mono text-[11px]">
                {guardrails.allowedPaths && guardrails.allowedPaths.length > 0 ? (
                  <div>
                    <div className="text-[var(--fg-tertiary)] mb-0.5">Allowed Paths</div>
                    <div className="text-[var(--fg-primary)]">{guardrails.allowedPaths.join(", ")}</div>
                  </div>
                ) : null}
                {guardrails.protectedPaths && guardrails.protectedPaths.length > 0 ? (
                  <div>
                    <div className="text-[var(--status-warn)] mb-0.5">Protected Paths</div>
                    <div className="text-[var(--fg-primary)]">{guardrails.protectedPaths.join(", ")}</div>
                  </div>
                ) : null}
                {guardrails.verifyCommands && guardrails.verifyCommands.length > 0 ? (
                  <div>
                    <div className="text-[var(--fg-tertiary)] mb-0.5">Zero-Trust Verify</div>
                    {guardrails.verifyCommands.map((c, i) => (
                      <div key={i} className="text-[var(--fg-secondary)]">
                        $ {c}
                      </div>
                    ))}
                  </div>
                ) : null}
                <div className="text-[var(--fg-tertiary)]">
                  Budget: {guardrails.timeoutSec ? `${guardrails.timeoutSec}s ` : ""}
                  {guardrails.maxTokens ? `${guardrails.maxTokens} tok ` : ""}
                  {guardrails.maxCostUsd ? `$${guardrails.maxCostUsd}` : ""}
                </div>
              </div>
            ) : null}
          </div>
        ) : null}
      </div>

      <div className="p-3 border-t border-[var(--border-subtle)] bg-[var(--bg-default)]">
        <button
          type="button"
          onClick={copyPrompt}
          className="w-full inline-flex items-center justify-center gap-1.5 px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] text-[12px] font-medium cursor-pointer"
        >
          {copied ? <Check className="w-3.5 h-3.5 text-[var(--status-pass)]" /> : <Copy className="w-3.5 h-3.5" />}
          {copied ? "Copied ao-builder Prompt" : "Copy ao-builder Edit Prompt"}
        </button>
      </div>
    </aside>
  );
};
