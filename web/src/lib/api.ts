import type {
  AgyModelInfo,
  DiffResult,
  Playbook,
  Room,
  RoomDetail,
  Run,
  SettingsPayload,
  TraceAnalysis,
  TraceSpan,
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

export const api = {
  health: () => req<{ status: string; dbWritable: boolean; playbooksLoaded: number; system1Backend: string; system2Backend: string }>("/api/health"),
  playbooks: (repoPath?: string) =>
    req<{ playbooks: Playbook[] }>(`/api/playbooks${repoPath ? `?repo_path=${encodeURIComponent(repoPath)}` : ""}`),
  rooms: () => req<{ rooms: Room[] }>("/api/rooms"),
  createRoom: (payload: {
    playbookId: string;
    title: string;
    repoPath?: string;
    workspaceMode?: string;
    prompt?: string;
    autoStart?: boolean;
  }) => req<{ room: Room; run?: Run }>("/api/rooms", { method: "POST", body: JSON.stringify(payload) }),
  getRoom: (id: string) => req<RoomDetail>(`/api/rooms/${encodeURIComponent(id)}`),
  deleteRoom: (id: string) => req<{ deleted: string }>(`/api/rooms/${encodeURIComponent(id)}`, { method: "DELETE" }),
  startRun: (roomId: string, prompt?: string) =>
    req<{ run: Run }>(`/api/rooms/${encodeURIComponent(roomId)}/runs`, { method: "POST", body: JSON.stringify({ prompt }) }),
  cancelRun: (roomId: string, runId: string) =>
    req<{ cancelled: boolean }>(`/api/rooms/${encodeURIComponent(roomId)}/runs/${encodeURIComponent(runId)}/cancel`, { method: "POST" }),
  steerRoom: (roomId: string, note: string) =>
    req<{ deliveredLiveStdin: boolean; queuedForPoll: boolean }>(`/api/rooms/${encodeURIComponent(roomId)}/steer`, {
      method: "POST",
      body: JSON.stringify({ note }),
    }),
  postMessage: (roomId: string, text: string) =>
    req(`/api/rooms/${encodeURIComponent(roomId)}/messages`, { method: "POST", body: JSON.stringify({ text }) }),
  resolveCheckpoint: (roomId: string, payload: { checkpointId: string; decision: string; note?: string; rejected?: boolean }) =>
    req(`/api/rooms/${encodeURIComponent(roomId)}/decisions`, { method: "POST", body: JSON.stringify(payload) }),
  resolveFinding: (roomId: string, payload: { findingId: string; verdict: string; chosenOption?: string; note?: string }) =>
    req(`/api/rooms/${encodeURIComponent(roomId)}/decisions`, { method: "POST", body: JSON.stringify(payload) }),
  approveRoom: (roomId: string, note?: string, merge?: boolean) =>
    req<{ approved: boolean; mergeSha?: string }>(`/api/rooms/${encodeURIComponent(roomId)}/approve`, {
      method: "POST",
      body: JSON.stringify({ note, merge }),
    }),
  diff: (roomId: string, artifact?: string) =>
    req<DiffResult>(`/api/rooms/${encodeURIComponent(roomId)}/diff${artifact ? `?artifact=${encodeURIComponent(artifact)}` : ""}`),
  trace: (roomId: string, runId: string) =>
    req<{ runId: string; spans: TraceSpan[] }>(`/api/rooms/${encodeURIComponent(roomId)}/runs/${encodeURIComponent(runId)}/trace`),
  analyzeTrace: (roomId: string, runId: string) =>
    req<TraceAnalysis>(`/api/rooms/${encodeURIComponent(roomId)}/runs/${encodeURIComponent(runId)}/trace/analyze`),
  settings: () => req<SettingsPayload>("/api/settings"),
  agyModels: () => req<{ live: boolean; models: AgyModelInfo[] }>("/api/settings/agy-models"),
  saveSecrets: (updates: Record<string, string>, clearKeys: string[]) =>
    req<SettingsPayload & { saved: boolean }>("/api/settings/secrets", {
      method: "PUT",
      body: JSON.stringify({ updates, clearKeys }),
    }),
  reloadSettings: () => req<{ reloaded: boolean; playbooksLoaded: number }>("/api/settings/reload", { method: "POST" }),
  importWorkmesh: (yaml: string, repoPath?: string, save = true) =>
    req<{ playbook: Playbook; yaml: string; notes: string[]; savedPath?: string }>("/api/settings/import-workmesh", {
      method: "POST",
      body: JSON.stringify({ yaml, repoPath, save }),
    }),
};
