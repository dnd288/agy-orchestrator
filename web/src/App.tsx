import React, { useCallback, useEffect, useRef, useState } from "react";
import { Play, Plus, Settings, ShieldAlert, Square, Workflow } from "lucide-react";
import type { Playbook, Room, RoomDetail } from "./types";
import { api } from "./lib/api";
import { statusDotClass, statusLabel } from "./lib/format";
import { ArtifactDiff } from "./components/ArtifactDiff";
import { DagStrip } from "./components/DagStrip";
import { DebateMatrix } from "./components/DebateMatrix";
import { NewChatCanvas } from "./components/NewChatCanvas";
import { PlaybooksView } from "./components/PlaybooksView";
import { RichText } from "./components/RichText";
import { RoomFeed } from "./components/RoomFeed";
import { RoomTree } from "./components/RoomTree";
import { SettingsModal } from "./components/SettingsModal";
import { TraceInspector } from "./components/TraceInspector";

type TopView = "rooms" | "playbooks" | "launchpad";
type RoomTab = "feed" | "artifacts" | "debate" | "trace" | "context";

const SSE_EVENTS = [
  "room.message",
  "room.status",
  "shared_context.updated",
  "attempt.delta",
  "transcript.step",
  "pod.started",
  "guardrail.report",
  "artifact.saved",
  "stage.started",
  "stage.finished",
  "run.completed",
  "run.failed",
  "run.waiting_hitl",
  "hitl.requested",
  "hitl.resolved",
  "hitl.resumed",
] as const;

export const App: React.FC = () => {
  const [view, setView] = useState<TopView>("rooms");
  const [roomTab, setRoomTab] = useState<RoomTab>("feed");
  const [playbooks, setPlaybooks] = useState<Playbook[]>([]);
  const [rooms, setRooms] = useState<Room[]>([]);
  const [selectedRoomId, setSelectedRoomId] = useState<string | null>(null);
  const [roomDetail, setRoomDetail] = useState<RoomDetail | null>(null);
  const [liveStdoutByPod, setLiveStdoutByPod] = useState<Record<string, string>>({});
  const [launchpadPlaybookId, setLaunchpadPlaybookId] = useState<string | undefined>(undefined);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [healthInfo, setHealthInfo] = useState<{
    status: string;
    system1Backend: string;
    system2Backend: string;
    playbooksLoaded: number;
  } | null>(null);
  const refreshTimerRef = useRef<number | null>(null);

  const loadBootstrap = useCallback(async () => {
    try {
      const [h, pbs, rms] = await Promise.all([api.health(), api.playbooks(), api.rooms()]);
      setHealthInfo(h);
      setPlaybooks(pbs.playbooks ?? []);
      const list = rms.rooms ?? [];
      setRooms(list);
      setSelectedRoomId((prev) => {
        if (prev && list.some((r) => r.id === prev)) return prev;
        return list[0]?.id ?? null;
      });
    } catch {
      // Initial transient error handled softly
    }
  }, []);

  const loadRoomDetail = useCallback(async (id: string) => {
    try {
      const d = await api.getRoom(id);
      setRoomDetail(d);
    } catch {
      setRoomDetail(null);
    }
  }, []);

  useEffect(() => {
    loadBootstrap();
  }, [loadBootstrap]);

  useEffect(() => {
    if (!selectedRoomId) {
      setRoomDetail(null);
      return;
    }
    setLiveStdoutByPod({});
    loadRoomDetail(selectedRoomId);
  }, [selectedRoomId, loadRoomDetail]);

  useEffect(() => {
    if (!selectedRoomId) return;
    const es = new EventSource(`/api/rooms/${encodeURIComponent(selectedRoomId)}/stream`);

    const scheduleRefresh = (alsoRooms: boolean) => {
      if (refreshTimerRef.current !== null) {
        window.clearTimeout(refreshTimerRef.current);
      }
      refreshTimerRef.current = window.setTimeout(() => {
        loadRoomDetail(selectedRoomId);
        if (alsoRooms) {
          api.rooms().then((r) => setRooms(r.rooms ?? [])).catch(() => {});
        }
      }, 150);
    };

    for (const evType of SSE_EVENTS) {
      es.addEventListener(evType, (rawEvent) => {
        if (evType === "attempt.delta") {
          try {
            const parsed = JSON.parse((rawEvent as MessageEvent).data) as {
              payload?: { podId?: string; delta?: string };
            };
            const podId = parsed.payload?.podId;
            const delta = parsed.payload?.delta;
            if (podId && delta) {
              setLiveStdoutByPod((prev) => ({
                ...prev,
                [podId]: (prev[podId] ?? "") + delta,
              }));
            }
          } catch {
            // ignore malformed delta
          }
          return;
        }
        const statusChanged =
          evType === "room.status" ||
          evType === "run.completed" ||
          evType === "run.failed" ||
          evType === "run.waiting_hitl" ||
          evType === "hitl.resumed";
        scheduleRefresh(statusChanged);
      });
    }

    return () => {
      es.close();
      if (refreshTimerRef.current !== null) {
        window.clearTimeout(refreshTimerRef.current);
        refreshTimerRef.current = null;
      }
    };
  }, [selectedRoomId, loadRoomDetail]);

  const handleDeleteRoom = async (id: string) => {
    try {
      await api.deleteRoom(id);
      const next = rooms.filter((r) => r.id !== id);
      setRooms(next);
      if (selectedRoomId === id) {
        setSelectedRoomId(next[0]?.id ?? null);
      }
    } catch {
      // ignore
    }
  };

  const activePlaybook = roomDetail
    ? playbooks.find((p) => p.id === roomDetail.room.playbookId)
    : undefined;
  const latestRun = roomDetail?.runs[roomDetail.runs.length - 1];
  const guardrailBlocks = roomDetail?.guardrailReports.filter((g) => !g.passed).length ?? 0;

  return (
    <div className="h-screen w-screen overflow-hidden flex flex-col bg-[var(--bg-default)] text-[var(--fg-primary)]">
      {/* Top Bar */}
      <header className="h-[48px] shrink-0 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-4 flex items-center justify-between gap-4">
        <div className="flex items-center gap-5">
          <div className="flex items-center gap-2">
            <span className="w-5 h-5 rounded bg-[var(--bg-elevated)] border border-[var(--border-default)] flex items-center justify-center font-mono text-[11px] font-semibold text-[var(--fg-strong)]">
              ao
            </span>
            <span className="text-[13px] font-semibold tracking-tight text-[var(--fg-strong)]">
              agy-orchestrator
            </span>
          </div>

          <nav className="flex items-center gap-1">
            {(
              [
                { id: "rooms", label: "Rooms" },
                { id: "playbooks", label: "Playbooks", icon: Workflow },
                { id: "launchpad", label: "Launchpad", icon: Plus },
              ] as const
            ).map((item) => {
              const active = view === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setView(item.id)}
                  className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-md text-[12.5px] font-medium transition-colors cursor-pointer ${
                    active
                      ? "bg-[var(--bg-surface-active)] text-[var(--fg-strong)]"
                      : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)]"
                  }`}
                >
                  {item.label}
                </button>
              );
            })}
          </nav>
        </div>

        <div className="flex items-center gap-3">
          {healthInfo ? (
            <div className="hidden md:flex items-center gap-2 px-2.5 py-1 rounded border border-[var(--border-subtle)] bg-[var(--bg-default)] text-[11px] font-mono text-[var(--fg-secondary)]">
              <span className={`w-1.5 h-1.5 rounded-full ${healthInfo.status === "ok" ? "bg-[var(--status-pass)]" : "bg-[var(--status-warn)]"}`} />
              <span>Sys1:{healthInfo.system1Backend}</span>
              <span>·</span>
              <span>{playbooks.length} playbooks</span>
            </div>
          ) : null}

          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-elevated)] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)] text-[12px] cursor-pointer"
          >
            <Settings className="w-3.5 h-3.5" />
            Settings
          </button>
        </div>
      </header>

      {/* Main Content */}
      <main className="flex-1 flex min-h-0 overflow-hidden">
        {view === "playbooks" ? (
          <PlaybooksView
            playbooks={playbooks}
            onRunPlaybook={(pbId) => {
              setLaunchpadPlaybookId(pbId);
              setView("launchpad");
            }}
          />
        ) : view === "launchpad" ? (
          <NewChatCanvas
            playbooks={playbooks}
            initialPlaybookId={launchpadPlaybookId}
            onCreated={(newRoomId) => {
              setLaunchpadPlaybookId(undefined);
              loadBootstrap();
              setSelectedRoomId(newRoomId);
              setRoomTab("feed");
              setView("rooms");
            }}
          />
        ) : (
          <div className="flex-1 flex min-h-0">
            <RoomTree
              rooms={rooms}
              selectedRoomId={selectedRoomId}
              onSelect={(id) => setSelectedRoomId(id)}
              onDelete={handleDeleteRoom}
              onNewRoom={() => setView("launchpad")}
            />

            {roomDetail ? (
              <div className="flex-1 flex flex-col min-w-0 min-h-0">
                {/* Room Header */}
                <div className="px-4 sm:px-5 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-wrap items-center justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className={`w-2 h-2 rounded-full shrink-0 ${statusDotClass(roomDetail.room.status)}`} />
                      <h1 className="text-[14.5px] font-semibold text-[var(--fg-strong)] truncate">
                        {roomDetail.room.title}
                      </h1>
                      <span className="text-[11px] font-mono text-[var(--fg-tertiary)]">
                        {statusLabel(roomDetail.room.status)}
                      </span>
                    </div>
                    <div className="mt-0.5 text-[11px] font-mono text-[var(--fg-tertiary)] truncate">
                      {roomDetail.room.playbookId} · {roomDetail.room.workspaceMode}
                      {roomDetail.room.branchName ? ` · branch:${roomDetail.room.branchName}` : ""}
                      {guardrailBlocks > 0 ? ` · ${guardrailBlocks} guardrail block(s)` : ""}
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    {latestRun?.status === "RUNNING" ? (
                      <button
                        type="button"
                        onClick={() => api.cancelRun(roomDetail.room.id, latestRun.id).then(() => loadRoomDetail(roomDetail.room.id))}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] text-[var(--status-fail)] text-[11.5px] cursor-pointer"
                      >
                        <Square className="w-3 h-3" />
                        Cancel Run
                      </button>
                    ) : (
                      <button
                        type="button"
                        onClick={() => api.startRun(roomDetail.room.id).then(() => loadRoomDetail(roomDetail.room.id))}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] text-[11.5px] cursor-pointer"
                      >
                        <Play className="w-3 h-3" />
                        Run DAG
                      </button>
                    )}

                    <div className="flex items-center gap-0.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-default)] p-0.5">
                      {(
                        [
                          { id: "feed", label: "Feed" },
                          { id: "artifacts", label: `Artifacts (${roomDetail.artifacts.length})` },
                          { id: "debate", label: `Debate (${roomDetail.debateFindings.length})` },
                          { id: "trace", label: "Trace" },
                          { id: "context", label: "Shared Context" },
                        ] as const
                      ).map((t) => (
                        <button
                          key={t.id}
                          type="button"
                          onClick={() => setRoomTab(t.id)}
                          className={`px-2.5 py-1 rounded text-[11.5px] cursor-pointer ${
                            roomTab === t.id
                              ? "bg-[var(--bg-surface-active)] text-[var(--fg-strong)]"
                              : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                          }`}
                        >
                          {t.label}
                        </button>
                      ))}
                    </div>
                  </div>
                </div>

                {latestRun?.status === "RUNNING" ? (
                  <div className="wm-activity-bar">
                    <div className="wm-activity-fill" />
                  </div>
                ) : null}

                <DagStrip
                  playbook={activePlaybook}
                  executions={roomDetail.executions}
                  activeStageId={latestRun?.currentStageId}
                />

                {roomTab === "feed" ? (
                  <RoomFeed
                    detail={roomDetail}
                    liveStdoutByPod={liveStdoutByPod}
                    onRefresh={() => loadRoomDetail(roomDetail.room.id)}
                  />
                ) : roomTab === "artifacts" ? (
                  <ArtifactDiff roomId={roomDetail.room.id} artifacts={roomDetail.artifacts} />
                ) : roomTab === "debate" ? (
                  <DebateMatrix
                    roomId={roomDetail.room.id}
                    findings={roomDetail.debateFindings}
                    onResolved={() => loadRoomDetail(roomDetail.room.id)}
                  />
                ) : roomTab === "trace" ? (
                  <TraceInspector roomId={roomDetail.room.id} runs={roomDetail.runs} />
                ) : (
                  <div className="flex-1 overflow-y-auto p-6">
                    <div className="mx-auto max-w-[var(--wm-thread-max-w)] space-y-4">
                      <div className="flex items-center justify-between">
                        <h3 className="text-[14px] font-semibold text-[var(--fg-strong)]">
                          @pm Shared Context {roomDetail.sharedContext ? `(v${roomDetail.sharedContext.version})` : ""}
                        </h3>
                        <span className="inline-flex items-center gap-1 text-[11px] font-mono text-[var(--fg-tertiary)]">
                          <ShieldAlert className="w-3.5 h-3.5" />
                          Sanitized neutral_md is passed to isolated Reviewer Pods
                        </span>
                      </div>
                      {roomDetail.sharedContext ? (
                        <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-surface)] p-4">
                          <RichText content={roomDetail.sharedContext.renderedMd} />
                        </div>
                      ) : (
                        <div className="text-[13px] text-[var(--fg-tertiary)]">No shared context snapshot yet.</div>
                      )}
                    </div>
                  </div>
                )}
              </div>
            ) : (
              <NewChatCanvas
                playbooks={playbooks}
                initialPlaybookId={launchpadPlaybookId}
                onCreated={(newRoomId) => {
                  loadBootstrap();
                  setSelectedRoomId(newRoomId);
                  setRoomTab("feed");
                  setView("rooms");
                }}
              />
            )}
          </div>
        )}
      </main>

      <SettingsModal
        open={settingsOpen}
        onClose={() => setSettingsOpen(false)}
        onReloaded={() => loadBootstrap()}
      />
    </div>
  );
};
