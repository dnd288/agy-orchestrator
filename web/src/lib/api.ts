import type {
  AgyModelInfo,
  AgyOrchestratorDefaults,
  ArchetypeSpec,
  BatchDetail,
  BatchRun,
  DiffResult,
  Playbook,
  PlaybookEfficiencyReport,
  Room,
  RoomDetail,
  SettingsPayload,
  SkillEntry,
  TraceAnalysis,
  TraceSpan,
  WorkspaceReportFile,
} from "../types";

async function req<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, {
    headers: { "Content-Type": "application/json", ...(init?.headers ?? {}) },
    ...init,
  });
  const text = await res.text();
  let data: unknown = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    const errObj = data as { error?: string };
    throw new Error(errObj?.error || `${res.status} ${res.statusText}`);
  }
  return data as T;
}

/** Read-only monitoring client: mutations are reserved for agy CLI and ao MCP. */
export const api = {
  health: () =>
    req<{
      status: string;
      dbWritable: boolean;
      playbooksLoaded: number;
      system1Backend: string;
      system2Backend: string;
    }>("/api/health"),
  playbooks: (repoPath?: string) =>
    req<{ playbooks: Playbook[] }>(`/api/playbooks${repoPath ? `?repo_path=${encodeURIComponent(repoPath)}` : ""}`),
  playbookEfficiency: (playbookId: string, limit = 30) =>
    req<PlaybookEfficiencyReport>(
      `/api/playbooks/${encodeURIComponent(playbookId)}/efficiency?limit=${encodeURIComponent(String(limit))}`
    ),
  rooms: () => req<{ rooms: Room[] }>("/api/rooms"),
  getRoom: (id: string) => req<RoomDetail>(`/api/rooms/${encodeURIComponent(id)}`),
  batches: () => req<{ batches: BatchRun[] }>("/api/batches"),
  getBatch: (id: string) => req<BatchDetail>(`/api/batches/${encodeURIComponent(id)}`),
  diff: (roomId: string, artifact?: string) =>
    req<DiffResult>(
      `/api/rooms/${encodeURIComponent(roomId)}/diff${artifact ? `?artifact=${encodeURIComponent(artifact)}` : ""}`
    ),
  roomReports: (roomId: string) =>
    req<{ reports: WorkspaceReportFile[] }>(`/api/rooms/${encodeURIComponent(roomId)}/reports`),
  trace: (roomId: string, runId: string) =>
    req<{ runId: string; spans: TraceSpan[] }>(
      `/api/rooms/${encodeURIComponent(roomId)}/runs/${encodeURIComponent(runId)}/trace`
    ),
  analyzeTrace: (roomId: string, runId: string) =>
    req<TraceAnalysis>(
      `/api/rooms/${encodeURIComponent(roomId)}/runs/${encodeURIComponent(runId)}/trace/analyze`
    ),
  settings: () => req<SettingsPayload>("/api/settings"),
  agyModels: () =>
    req<{
      live: boolean;
      hostOrchestratorDefaults?: AgyOrchestratorDefaults;
      models: AgyModelInfo[];
      archetypes?: Record<string, ArchetypeSpec>;
      skills?: SkillEntry[];
    }>("/api/settings/agy-models"),
};
