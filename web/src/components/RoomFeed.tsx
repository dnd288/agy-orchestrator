import React, { useMemo } from "react";
import type { RoomDetail } from "../types";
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
}> = ({ detail, liveStdoutByPod }) => {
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

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <div className="flex-1 overflow-y-auto px-3 sm:px-6 py-4">
        <div className="mx-auto max-w-[var(--wm-thread-max-w)] space-y-3.5">
          {(detail.watchCursors ?? []).map((wc) => (
            <WatchStatusCard key={`${wc.runId}-${wc.stageId}`} cursor={wc} />
          ))}

          <HitlAutoResolvedPanel
            pendingCheckpoints={pendingCheckpoints}
            resolutions={detail.hitlResolutions ?? []}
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
    </div>
  );
};
