import React, { useCallback, useEffect, useRef, useState } from "react";
import {
  Bot,
  FolderKanban,
  PanelLeft,
  Play,
  Plus,
  Quote,
  RotateCcw,
  Settings,
  ShieldAlert,
  Square,
  Workflow,
  X,
} from "lucide-react";
import type { HITLResolution, Playbook, Room, RoomDetail, WatchCursor } from "./types";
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
  "watch.tick",
  "watch.triggered",
  "watch.timed_out",
  "run.completed",
  "run.failed",
  "run.waiting_hitl",
  "hitl.requested",
  "hitl.resolved",
  "hitl.resumed",
  "hitl.auto_answered",
  "hitl.overridden",
] as const;

export const App: React.FC = () => {
  const [view, setView] = useState<TopView>("rooms");
  const [roomTab, setRoomTab] = useState<RoomTab>("feed");
  const [contextPane, setContextPane] = useState<"full" | "neutral">("full");
  const [roomsDrawerOpen, setRoomsDrawerOpen] = useState(false);
  const [playbooks, setPlaybooks] = useState<Playbook[]>([]);
  const [rooms, setRooms] = useState<Room[]>([]);
  const [selectedRoomId, setSelectedRoomId] = useState<string | null>(null);
  const [roomDetail, setRoomDetail] = useState<RoomDetail | null>(null);
  const [liveStdoutByPod, setLiveStdoutByPod] = useState<Record<string, string>>({});
  const [launchpadPlaybookId, setLaunchpadPlaybookId] = useState<string | undefined>(undefined);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [autoHitlToast, setAutoHitlToast] = useState<HITLResolution | null>(null);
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
    setAutoHitlToast(null);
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
        if (evType === "watch.tick") {
          try {
            const parsed = JSON.parse((rawEvent as MessageEvent).data) as { payload?: WatchCursor };
            const wc = parsed.payload;
            if (wc && wc.stageId) {
              setRoomDetail((prev) => {
                if (!prev) return prev;
                const existing = prev.watchCursors ?? [];
                const idx = existing.findIndex((c) => c.stageId === wc.stageId && c.runId === wc.runId);
                const next =
                  idx >= 0 ? existing.map((c, i) => (i === idx ? wc : c)) : [wc, ...existing];
                return { ...prev, watchCursors: next };
              });
            }
          } catch {
            // ignore malformed watch tick
          }
          return;
        }
        if (evType === "hitl.auto_answered") {
          try {
            const parsed = JSON.parse((rawEvent as MessageEvent).data) as { payload?: HITLResolution };
            if (parsed.payload) {
              setAutoHitlToast(parsed.payload);
            }
          } catch {
            // ignore malformed toast
          }
        }
        const statusChanged =
          evType === "room.status" ||
          evType === "run.completed" ||
          evType === "run.failed" ||
          evType === "run.waiting_hitl" ||
          evType === "hitl.resumed" ||
          evType === "hitl.overridden";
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
    <div className="h-[100dvh] w-screen overflow-hidden flex flex-col bg-[var(--bg-default)] text-[var(--fg-primary)]">
      {/* Top Bar */}
      <header className="h-12 shrink-0 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] px-3 sm:px-4 flex items-center justify-between gap-3 z-30">
        <div className="flex items-center gap-2.5 sm:gap-4 min-w-0">
          {view === "rooms" ? (
            <button
              type="button"
              aria-label="Open rooms drawer"
              onClick={() => setRoomsDrawerOpen(true)}
              className="lg:hidden inline-flex items-center justify-center w-9 h-9 rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] cursor-pointer shrink-0"
            >
              <PanelLeft className="w-4 h-4" />
            </button>
          ) : null}

          <div className="flex items-center gap-2 min-w-0">
            <span className="w-6 h-6 rounded-md bg-[var(--accent-subtle)] border border-[var(--accent-border)] flex items-center justify-center font-mono text-[11px] font-semibold text-[var(--accent-bright)] shrink-0">
              ao
            </span>
            <div className="min-w-0">
              <span className="text-[13px] font-semibold tracking-tight text-[var(--fg-strong)] block truncate">
                agy-orchestrator
              </span>
            </div>
          </div>

          <nav className="hidden md:flex items-center gap-1 ml-1">
            {(
              [
                { id: "rooms", label: "Rooms" },
                { id: "playbooks", label: "Playbooks" },
                { id: "launchpad", label: "Launchpad" },
              ] as const
            ).map((item) => {
              const active = view === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setView(item.id)}
                  className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md text-[12.5px] font-medium transition-colors cursor-pointer ${
                    active
                      ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--shadow-border-subtle)]"
                      : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)] hover:bg-[var(--surface-t2)]"
                  }`}
                >
                  {item.label}
                </button>
              );
            })}
          </nav>
        </div>

        <div className="flex items-center gap-2.5 shrink-0">
          {healthInfo ? (
            <div className="hidden xl:flex items-center gap-2 px-2.5 py-1 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[11px] font-mono text-[var(--fg-secondary)]">
              <span
                className={`w-1.5 h-1.5 rounded-full ${
                  healthInfo.status === "ok" ? "bg-[var(--status-pass)]" : "bg-[var(--status-warn)]"
                }`}
              />
              <span>Sys1:{healthInfo.system1Backend}</span>
              <span className="text-[var(--fg-tertiary)]">·</span>
              <span>{playbooks.length} playbooks</span>
            </div>
          ) : null}

          <button
            type="button"
            onClick={() => setSettingsOpen(true)}
            className="hidden md:inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] hover:bg-[var(--bg-surface-hover)] text-[12px] font-medium cursor-pointer"
          >
            <Settings className="w-3.5 h-3.5" />
            Settings
          </button>
        </div>
      </header>

      {/* Main Content */}
      <main className="flex-1 flex min-h-0 overflow-hidden relative">
        {view === "playbooks" ? (
          <PlaybooksView
            playbooks={playbooks}
            onRunPlaybook={(pbId) => {
              setLaunchpadPlaybookId(pbId);
              setView("launchpad");
            }}
            onPlaybooksChanged={loadBootstrap}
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
          <div className="flex-1 flex min-w-0 min-h-0 relative">
            <RoomTree
              rooms={rooms}
              selectedRoomId={selectedRoomId}
              onSelect={(id) => setSelectedRoomId(id)}
              onDelete={handleDeleteRoom}
              onNewRoom={() => setView("launchpad")}
              mobileOpen={roomsDrawerOpen}
              onCloseMobile={() => setRoomsDrawerOpen(false)}
            />

            {roomDetail ? (
              <div className="flex-1 flex flex-col min-w-0 min-h-0">
                {/* Two-Tier Responsive Room Header */}
                <div className="px-3 sm:px-5 pt-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col gap-2">
                  <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2 min-w-0">
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2 min-w-0">
                        <span className={`w-2 h-2 rounded-full shrink-0 ${statusDotClass(roomDetail.room.status)}`} />
                        <h1 className="text-[14px] sm:text-[15px] font-semibold text-[var(--fg-strong)] truncate">
                          {roomDetail.room.title}
                        </h1>
                        <span className="px-2 py-0.5 rounded-full border border-[var(--border-subtle)] bg-[var(--surface-t2)] text-[10.5px] font-mono text-[var(--fg-secondary)] shrink-0">
                          {statusLabel(roomDetail.room.status)}
                        </span>
                      </div>
                      <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] font-mono text-[var(--fg-muted)]">
                        <span className="px-1.5 py-0.5 rounded bg-[var(--surface-t1)] border border-[var(--border-subtle)] truncate max-w-[180px] sm:max-w-none">
                          {roomDetail.room.playbookId}
                        </span>
                        <span className="px-1.5 py-0.5 rounded bg-[var(--surface-t1)] border border-[var(--border-subtle)]">
                          {roomDetail.room.workspaceMode}
                        </span>
                        {roomDetail.room.branchName ? (
                          <span className="hidden sm:inline-flex px-1.5 py-0.5 rounded bg-[var(--surface-t1)] border border-[var(--border-subtle)] truncate max-w-[200px]">
                            branch:{roomDetail.room.branchName}
                          </span>
                        ) : null}
                        {guardrailBlocks > 0 ? (
                          <span className="px-1.5 py-0.5 rounded bg-[var(--status-fail-bg)] border border-[var(--status-fail-border)] text-[var(--status-fail-fg)]">
                            {guardrailBlocks} guardrail block(s)
                          </span>
                        ) : null}
                      </div>
                    </div>

                    <div className="flex items-center gap-2 shrink-0">
                      {latestRun?.status === "RUNNING" ? (
                        <button
                          type="button"
                          onClick={() =>
                            api.cancelRun(roomDetail.room.id, latestRun.id).then(() => loadRoomDetail(roomDetail.room.id))
                          }
                          className="w-full sm:w-auto inline-flex items-center justify-center gap-1.5 px-3 min-h-[34px] rounded-md border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] text-[var(--status-fail-fg)] text-[12px] font-medium cursor-pointer"
                        >
                          <Square className="w-3 h-3" />
                          Cancel Run
                        </button>
                      ) : (
                        <button
                          type="button"
                          onClick={() => api.startRun(roomDetail.room.id).then(() => loadRoomDetail(roomDetail.room.id))}
                          className="w-full sm:w-auto inline-flex items-center justify-center gap-1.5 px-3 min-h-[34px] rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-on)] text-[12px] font-medium cursor-pointer"
                        >
                          <Play className="w-3 h-3" />
                          Run DAG
                        </button>
                      )}
                    </div>
                  </div>

                  {/* Horizontally Scrollable Tab Bar */}
                  <div className="flex items-center gap-1 overflow-x-auto no-scrollbar -mx-1 px-1">
                    {(
                      [
                        { id: "feed", label: "Feed" },
                        { id: "artifacts", label: `Artifacts (${roomDetail.artifacts.length})` },
                        { id: "debate", label: `Debate (${roomDetail.debateFindings.length})` },
                        { id: "trace", label: "Trace" },
                        { id: "context", label: "Context" },
                      ] as const
                    ).map((t) => {
                      const active = roomTab === t.id;
                      return (
                        <button
                          key={t.id}
                          type="button"
                          onClick={() => setRoomTab(t.id)}
                          className={`px-3 min-h-[36px] text-[12px] font-medium whitespace-nowrap border-b-2 transition-colors cursor-pointer shrink-0 ${
                            active
                              ? "border-[var(--accent-hover)] text-[var(--fg-strong)]"
                              : "border-transparent text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                          }`}
                        >
                          {t.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {latestRun?.status === "RUNNING" ? (
                  <div className="wm-activity-bar shrink-0">
                    <div className="wm-activity-fill" />
                  </div>
                ) : null}

                <DagStrip
                  playbook={activePlaybook}
                  executions={roomDetail.executions}
                  activeStageId={latestRun?.currentStageId}
                  watchCursors={roomDetail.watchCursors}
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
                  <div className="flex-1 overflow-y-auto p-3 sm:p-6">
                    <div className="mx-auto max-w-5xl space-y-4">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div>
                          <h3 className="text-[14px] font-semibold text-[var(--fg-strong)]">
                            @pm Shared Context {roomDetail.sharedContext ? `(v${roomDetail.sharedContext.version})` : ""}
                          </h3>
                          <p className="mt-0.5 inline-flex items-center gap-1.5 text-[11.5px] font-mono text-[var(--fg-muted)]">
                            <ShieldAlert className="w-3.5 h-3.5 shrink-0" />
                            Sanitized neutral_md is passed to isolated Reviewer Pods
                          </p>
                        </div>

                        <div className="flex lg:hidden items-center gap-1 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] p-0.5">
                          <button
                            type="button"
                            onClick={() => setContextPane("full")}
                            className={`px-2.5 py-1 rounded text-[11.5px] font-medium cursor-pointer ${
                              contextPane === "full"
                                ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)]"
                                : "text-[var(--fg-secondary)]"
                            }`}
                          >
                            Full Context
                          </button>
                          <button
                            type="button"
                            onClick={() => setContextPane("neutral")}
                            className={`px-2.5 py-1 rounded text-[11.5px] font-medium cursor-pointer ${
                              contextPane === "neutral"
                                ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)]"
                                : "text-[var(--fg-secondary)]"
                            }`}
                          >
                            Neutral Reviewer
                          </button>
                        </div>
                      </div>

                      {roomDetail.sharedContext ? (
                        <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
                          <div
                            className={`wm-gov-card p-4 ${contextPane === "neutral" ? "hidden lg:block" : ""}`}
                          >
                            <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)] mb-2.5">
                              Rendered Shared Context
                            </div>
                            <RichText content={roomDetail.sharedContext.renderedMd} />
                          </div>
                          <div
                            className={`wm-gov-card p-4 ${contextPane === "full" ? "hidden lg:block" : ""}`}
                          >
                            <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--status-pass)] mb-2.5">
                              Sanitized Neutral Reviewer View
                            </div>
                            <RichText content={roomDetail.sharedContext.neutralMd || roomDetail.sharedContext.renderedMd} />
                          </div>
                        </div>
                      ) : (
                        <div className="wm-gov-card p-6 text-center text-[13px] text-[var(--fg-muted)]">
                          No shared context snapshot yet.
                        </div>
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

      {/* Mobile Bottom Navigation Bar */}
      <nav
        aria-label="Primary mobile navigation"
        className="grid md:hidden grid-cols-4 gap-1 shrink-0 border-t border-[var(--border-default)] bg-[var(--bg-surface)] px-2 pt-1 pb-[max(4px,env(safe-area-inset-bottom))] z-30"
      >
        {(
          [
            { id: "rooms", label: "Rooms", icon: FolderKanban },
            { id: "playbooks", label: "Playbooks", icon: Workflow },
            { id: "launchpad", label: "Launchpad", icon: Plus },
          ] as const
        ).map((item) => {
          const Icon = item.icon;
          const active = view === item.id;
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => {
                if (item.id === "rooms" && view === "rooms") {
                  setRoomsDrawerOpen((v) => !v);
                } else {
                  setView(item.id);
                }
              }}
              className={`min-h-[44px] rounded-md flex flex-col items-center justify-center gap-0.5 text-[11px] font-medium cursor-pointer ${
                active
                  ? "bg-[var(--surface-t2)] text-[var(--fg-strong)]"
                  : "text-[var(--fg-secondary)]"
              }`}
            >
              <Icon className={`w-4 h-4 ${active ? "text-[var(--accent-hover)]" : ""}`} />
              <span>{item.label}</span>
            </button>
          );
        })}
        <button
          type="button"
          onClick={() => setSettingsOpen(true)}
          className={`min-h-[44px] rounded-md flex flex-col items-center justify-center gap-0.5 text-[11px] font-medium cursor-pointer ${
            settingsOpen ? "bg-[var(--surface-t2)] text-[var(--fg-strong)]" : "text-[var(--fg-secondary)]"
          }`}
        >
          <Settings className={`w-4 h-4 ${settingsOpen ? "text-[var(--accent-hover)]" : ""}`} />
          <span>Settings</span>
        </button>
      </nav>

      <SettingsModal
        open={settingsOpen}
        onClose={() => setSettingsOpen(false)}
        onReloaded={() => loadBootstrap()}
      />

      {autoHitlToast ? (
        <div className="fixed top-14 left-3 right-3 sm:left-auto sm:right-4 sm:w-[390px] z-50 rounded-lg border border-[var(--status-pass-border)] bg-[var(--bg-elevated)] p-3.5 shadow-[var(--shadow-popover)]">
          <div className="flex items-start justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <span className="w-6 h-6 rounded-md bg-[var(--status-pass-bg)] text-[var(--status-pass)] inline-flex items-center justify-center shrink-0">
                <Bot className="w-3.5 h-3.5" />
              </span>
              <span className="text-[12.5px] font-semibold text-[var(--fg-strong)] truncate">
                Auto-Answered HITL · {(autoHitlToast.confidence * 100).toFixed(0)}% conf
              </span>
            </div>
            <button
              type="button"
              aria-label="Dismiss toast"
              onClick={() => setAutoHitlToast(null)}
              className="p-1 -m-1 rounded text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
          {autoHitlToast.answer ? (
            <div className="mt-1.5 text-[12px] text-[var(--fg-primary)] line-clamp-2">
              {autoHitlToast.answer}
            </div>
          ) : null}
          {autoHitlToast.evidenceQuote ? (
            <div className="mt-2 wm-evidence-quote flex items-start gap-1.5">
              <Quote className="w-3 h-3 text-[var(--fg-muted)] shrink-0 mt-0.5" />
              <span className="truncate">{autoHitlToast.evidenceQuote}</span>
            </div>
          ) : null}
          <div className="mt-2.5 flex items-center justify-end gap-2">
            <button
              type="button"
              onClick={() => {
                const target = autoHitlToast;
                setAutoHitlToast(null);
                api
                  .overrideHitlResolution(target.roomId, target.id, { pause: true })
                  .then(() => loadRoomDetail(target.roomId))
                  .catch(() => {});
              }}
              className="inline-flex items-center gap-1.5 px-3 min-h-[34px] rounded-md border border-[var(--status-warn-border)] bg-[var(--status-warn-bg)] text-[11.5px] font-medium text-[var(--status-warn-fg)] cursor-pointer"
            >
              <RotateCcw className="w-3 h-3" />
              Override &amp; Pause
            </button>
          </div>
        </div>
      ) : null}
    </div>
  );
};
