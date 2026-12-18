import React, { useState } from "react";
import { Check, Copy, Cpu } from "lucide-react";
import type { ExecutionAttempt, PodTicket } from "../types";
import { copyToClipboard } from "../lib/clipboard";
import { formatDurationMs, formatTokens, statusDotClass, statusLabel } from "../lib/format";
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
    <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3.5 py-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(ticket.status)}`} />
          <Cpu className="w-3.5 h-3.5 text-[var(--fg-tertiary)] shrink-0" />
          <span className="text-[12.5px] font-medium text-[var(--fg-primary)]">
            Pod · {ticket.stageId}
          </span>
          <span className="text-[11px] font-mono text-[var(--fg-tertiary)]">
            @{ticket.roleId} · {ticket.mode} · {ticket.workspace}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <RuntimeModelBadge harness="agy" model={ticket.model} />
          <span className="text-[11px] font-mono text-[var(--fg-tertiary)]">{statusLabel(ticket.status)}</span>
        </div>
      </div>

      <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] font-mono text-[var(--fg-tertiary)] wm-tabular">
        {ticket.agyConversationId ? (
          <button
            type="button"
            onClick={copyConv}
            className="inline-flex items-center gap-1 hover:text-[var(--fg-primary)] cursor-pointer"
            title={ticket.agyConversationId}
          >
            <span>conv:{ticket.agyConversationId.slice(0, 8)}</span>
            {copied ? <Check className="w-3 h-3 text-[var(--status-pass)]" /> : <Copy className="w-3 h-3" />}
          </button>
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
        <div className="mt-1.5 text-[11.5px] font-mono text-[var(--status-fail)]">{latest.errorMessage}</div>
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
  );
};
