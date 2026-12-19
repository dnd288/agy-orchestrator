import React, { useState } from "react";
import { Check, Copy, Cpu } from "lucide-react";
import type { ExecutionAttempt, PodTicket } from "../types";
import { copyToClipboard } from "../lib/clipboard";
import { formatDurationMs, formatTokens, statusDotClass, statusLabel } from "../lib/format";
import { formatOrchestratorPair } from "../lib/orchestratorPresets";
import { LiveStdoutBox } from "./LiveStdoutBox";
import { RuntimeModelBadge } from "./IdentityBadges";

export const WorkerCard: React.FC<{
  ticket: PodTicket;
  attempts: ExecutionAttempt[];
  liveStdout?: string;
}> = ({ ticket, attempts, liveStdout }) => {
  const [copied, setCopied] = useState(false);

  const matchingAttempts = attempts.filter(
    (a) =>
      (ticket.stageExecId && a.stageExecId === ticket.stageExecId) ||
      (ticket.agyConversationId && a.agyConversationId === ticket.agyConversationId)
  );
  const latest = matchingAttempts[matchingAttempts.length - 1];
  const totalIn = matchingAttempts.reduce((acc, a) => acc + (a.inputTokens || 0), 0);
  const totalOut = matchingAttempts.reduce((acc, a) => acc + (a.outputTokens || 0), 0);
  const totalDur = matchingAttempts.reduce((acc, a) => acc + (a.durationMs || 0), 0);
  const totalCost = matchingAttempts.reduce((acc, a) => acc + (a.costUsd || 0), 0);
  const stdoutText = liveStdout || latest?.rawOutputText || "";
  const isRunning = ticket.status === "RUNNING";

  const copyConv = async () => {
    if (!ticket.agyConversationId) return;
    if (await copyToClipboard(ticket.agyConversationId)) {
      setCopied(true);
      setTimeout(() => setCopied(false), 1400);
    }
  };

  return (
    <div className="wm-gov-card">
      <div className="px-3.5 py-2.5 border-b border-[var(--border-subtle)] flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 min-w-0">
          <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(ticket.status)}`} />
          <Cpu className="w-3.5 h-3.5 text-[var(--fg-secondary)] shrink-0" />
          <span className="text-[12.5px] font-semibold text-[var(--fg-strong)]">
            Pod · {ticket.stageId}
          </span>
          <span className="text-[11px] font-mono text-[var(--fg-muted)]">
            @{ticket.roleId} · {ticket.mode} · {ticket.workspace}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <RuntimeModelBadge harness="agy" model={ticket.model} />
          <span className="px-2 py-0.5 rounded-full border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[10px] font-mono text-[var(--fg-secondary)]">
            {statusLabel(ticket.status)}
          </span>
        </div>
      </div>

      <div className="p-3.5 space-y-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-[11px] font-mono text-[var(--fg-secondary)] wm-tabular">
          {ticket.agyConversationId ? (
            <button
              type="button"
              onClick={copyConv}
              className="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-inset)] hover:text-[var(--fg-strong)] cursor-pointer"
              title={ticket.agyConversationId}
            >
              <span>conv:{ticket.agyConversationId.slice(0, 8)}</span>
              {copied ? <Check className="w-3 h-3 text-[var(--status-pass)]" /> : <Copy className="w-3 h-3" />}
            </button>
          ) : null}
          {ticket.orchestrator && (ticket.orchestrator.enabled || ticket.orchestrator.planner || ticket.orchestrator.executor) ? (
            <span className="px-1.5 py-0.5 rounded border border-[var(--border-subtle)] bg-[var(--model-orchestrator-bg)] text-[var(--model-orchestrator-fg)]">
              {formatOrchestratorPair(ticket.orchestrator)}
            </span>
          ) : null}
          {ticket.teamworkIntegrity ? (
            <span>integrity:{ticket.teamworkIntegrity}</span>
          ) : null}
          {ticket.childConvIds && ticket.childConvIds.length > 0 ? (
            <span>children:{ticket.childConvIds.length}</span>
          ) : null}
          {ticket.workerRoles && ticket.workerRoles.length > 0 ? (
            <span>workers:{ticket.workerRoles.join(",")}</span>
          ) : null}
          {totalDur > 0 ? <span>dur:{formatDurationMs(totalDur)}</span> : null}
          {totalIn > 0 || totalOut > 0 ? (
            <span>
              tok:{formatTokens(totalIn)}/{formatTokens(totalOut)}
            </span>
          ) : null}
          {totalCost > 0 ? <span>${totalCost.toFixed(4)}</span> : null}
        </div>

        {latest?.errorMessage ? (
          <div className="text-[11.5px] font-mono text-[var(--status-fail-fg)] break-words">{latest.errorMessage}</div>
        ) : null}

        {stdoutText ? (
          <LiveStdoutBox
            title={`agy stdout (${ticket.roleId})`}
            content={stdoutText}
            live={isRunning}
            defaultOpen={false}
          />
        ) : null}
      </div>
    </div>
  );
};
