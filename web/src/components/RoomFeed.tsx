import React, { useMemo, useState } from "react";
import { CheckCheck, Send, Zap } from "lucide-react";
import type { RoomDetail } from "../types";
import { api } from "../lib/api";
import { formatTimeShort } from "../lib/format";
import { GuardrailCard } from "./GuardrailCard";
import { HitlAutoResolvedPanel } from "./HitlAutoResolvedPanel";
import { getInitials, getRoleTone, RoleTag, RuntimeModelBadge } from "./IdentityBadges";
import { RichText } from "./RichText";
import { WatchStatusCard } from "./WatchStatusCard";
import { WorkerCard } from "./WorkerCard";

type FeedItem =
  | { kind: "message"; sortTs: number; seq: number; id: string; data: RoomDetail["messages"][number] }
  | { kind: "guardrail"; sortTs: number; seq: number; id: string; data: RoomDetail["guardrailReports"][number] }
  | { kind: "pod"; sortTs: number; seq: number; id: string; data: RoomDetail["podTickets"][number] };

export const RoomFeed: React.FC<{
  detail: RoomDetail;
  liveStdoutByPod: Record<string, string>;
  onRefresh: () => void;
}> = ({ detail, liveStdoutByPod, onRefresh }) => {
  const [composer, setComposer] = useState("");
  const [steerNotice, setSteerNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const latestRun = detail.runs[detail.runs.length - 1];
  const isRunning = latestRun?.status === "RUNNING";
  const pendingCheckpoints = detail.hitlCheckpoints.filter(
    (cp) => cp.status === "WAITING_HITL" || cp.status === "PENDING"
  );

  const actorMap = useMemo(() => {
    const map = new Map<string, RoomDetail["actors"][number]>();
    for (const a of detail.actors) {
      map.set(a.id, a);
    }
    return map;
  }, [detail.actors]);

  const timeline = useMemo(() => {
    const items: FeedItem[] = [];
    let seq = 0;

    for (const m of detail.messages) {
      items.push({
        kind: "message",
        sortTs: new Date(m.createdAt).getTime() || 0,
        seq: seq++,
        id: `msg-${m.id}`,
        data: m,
      });
    }
    for (const gr of detail.guardrailReports) {
      items.push({
        kind: "guardrail",
        sortTs: new Date(gr.createdAt).getTime() || 0,
        seq: seq++,
        id: `gr-${gr.id}`,
        data: gr,
      });
    }
    for (const pt of detail.podTickets) {
      items.push({
        kind: "pod",
        sortTs: new Date(pt.createdAt).getTime() || 0,
        seq: seq++,
        id: `pod-${pt.id}`,
        data: pt,
      });
    }

    items.sort((a, b) => (a.sortTs !== b.sortTs ? a.sortTs - b.sortTs : a.seq - b.seq));
    return items;
  }, [detail.messages, detail.guardrailReports, detail.podTickets]);

  const sendMessageOrSteer = async (e: React.FormEvent) => {
    e.preventDefault();
    const text = composer.trim();
    if (!text) return;
    setBusy(true);
    setSteerNotice(null);
    try {
      if (isRunning) {
        const res = await api.steerRoom(detail.room.id, text);
        setSteerNotice(
          res.deliveredLiveStdin
            ? "Delivered live via agy stream-json stdin"
            : "Queued in steer inbox for next turn"
        );
      } else {
        await api.postMessage(detail.room.id, text);
      }
      setComposer("");
      onRefresh();
    } catch (err) {
      setSteerNotice(err instanceof Error ? err.message : "Failed to send");
    } finally {
      setBusy(false);
    }
  };

  const approveAndMaybeMerge = async (merge: boolean) => {
    setBusy(true);
    setSteerNotice(null);
    try {
      const res = await api.approveRoom(detail.room.id, composer.trim() || undefined, merge);
      setSteerNotice(res.mergeSha ? `Merged into branch (${res.mergeSha.slice(0, 7)})` : "Room approved");
      onRefresh();
    } catch (err) {
      setSteerNotice(err instanceof Error ? err.message : "Approval failed");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <div className="flex-1 overflow-y-auto px-3 sm:px-6 py-4">
        <div className="mx-auto max-w-[var(--wm-thread-max-w)] space-y-3.5">
          {(detail.watchCursors ?? []).map((wc) => (
            <WatchStatusCard key={`${wc.runId}-${wc.stageId}`} roomId={detail.room.id} cursor={wc} onTriggered={onRefresh} />
          ))}

          <HitlAutoResolvedPanel
            roomId={detail.room.id}
            pendingCheckpoints={pendingCheckpoints}
            resolutions={detail.hitlResolutions ?? []}
            onRefresh={onRefresh}
          />

          {timeline.length === 0 ? (
            <div className="py-16 text-center text-[13px] text-[var(--fg-muted)]">
              Waiting for run events...
            </div>
          ) : (
            timeline.map((item) => {
              if (item.kind === "guardrail") {
                return <GuardrailCard key={item.id} report={item.data} />;
              }
              if (item.kind === "pod") {
                return (
                  <WorkerCard
                    key={item.id}
                    ticket={item.data}
                    attempts={detail.attempts}
                    liveStdout={liveStdoutByPod[item.data.id]}
                  />
                );
              }

              const msg = item.data;
              const actor = actorMap.get(msg.actorId);
              const displayName = msg.actorName || actor?.displayName || msg.actorSlug || msg.actorId;
              const roleTone = getRoleTone(msg.actorKind || msg.actorSlug || msg.authorBadge);
              const isHuman = roleTone === "human";

              return (
                <div
                  key={item.id}
                  data-role-tone={roleTone}
                  className={`wm-editorial-msg ${isHuman ? "is-human-card" : ""}`}
                >
                  <div className="wm-msg-gutter">
                    <div className="wm-msg-avatar">{getInitials(displayName)}</div>
                    {!isHuman ? <div className="wm-msg-spine" /> : null}
                  </div>

                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center justify-between gap-2 mb-1">
                      <div className="flex flex-wrap items-center gap-1.5 min-w-0">
                        <span className="text-[13px] font-semibold text-[var(--fg-strong)]">{displayName}</span>
                        {msg.authorBadge ? <RoleTag label={msg.authorBadge} toneHint={msg.actorSlug || msg.authorBadge} /> : null}
                        {msg.createdVia ? <RuntimeModelBadge harness={msg.createdVia} /> : null}
                      </div>
                      <span className="text-[11px] font-mono text-[var(--fg-muted)] shrink-0">
                        {formatTimeShort(msg.createdAt)}
                      </span>
                    </div>

                    <RichText content={msg.summaryMd} />
                  </div>
                </div>
              );
            })
          )}
        </div>
      </div>

      {/* Bottom Live Steer / Note Composer */}
      <div className="border-t border-[var(--border-default)] bg-[var(--bg-surface)] px-3 sm:px-6 py-2.5 sm:py-3 shrink-0">
        <div className="mx-auto max-w-[var(--wm-thread-max-w)] space-y-1.5">
          {steerNotice ? (
            <div className="text-[11.5px] font-mono text-[var(--fg-secondary)]">{steerNotice}</div>
          ) : null}
          <form onSubmit={sendMessageOrSteer} className="flex flex-col sm:flex-row items-stretch sm:items-center gap-2">
            <input
              type="text"
              value={composer}
              onChange={(e) => setComposer(e.target.value)}
              disabled={busy}
              placeholder={
                isRunning
                  ? "Live steer active agy Pod via stdin stream-json..."
                  : "Post note or context update to room..."
              }
              className="flex-1 min-w-0 min-h-[42px] sm:min-h-[38px] px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[13px] text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)]"
            />
            <div className="flex items-center gap-2 shrink-0">
              <button
                type="submit"
                disabled={busy || !composer.trim()}
                className="flex-1 sm:flex-initial inline-flex items-center justify-center gap-1.5 px-3.5 min-h-[42px] sm:min-h-[38px] rounded-md bg-[var(--cta-bg)] text-[var(--cta-fg)] hover:bg-[var(--cta-hover)] text-[12.5px] font-medium cursor-pointer disabled:opacity-50"
              >
                {isRunning ? <Zap className="w-3.5 h-3.5" /> : <Send className="w-3.5 h-3.5" />}
                {isRunning ? "Live Steer" : "Send"}
              </button>

              {detail.room.status !== "APPROVED" && detail.room.status !== "MERGED" ? (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => approveAndMaybeMerge(detail.room.workspaceMode === "git_worktree")}
                  className="flex-1 sm:flex-initial inline-flex items-center justify-center gap-1.5 px-3 min-h-[42px] sm:min-h-[38px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] text-[12px] font-medium cursor-pointer disabled:opacity-50"
                >
                  <CheckCheck className="w-3.5 h-3.5 text-[var(--status-pass)]" />
                  {detail.room.workspaceMode === "git_worktree" ? "Approve & Merge" : "Approve"}
                </button>
              ) : null}
            </div>
          </form>
        </div>
      </div>
    </div>
  );
};
