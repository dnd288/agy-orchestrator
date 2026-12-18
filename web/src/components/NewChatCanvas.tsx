import React, { useEffect, useState } from "react";
import { Play, ShieldCheck } from "lucide-react";
import type { Playbook } from "../types";
import { api } from "../lib/api";

export const NewChatCanvas: React.FC<{
  playbooks: Playbook[];
  initialPlaybookId?: string;
  onCreated: (roomId: string) => void;
}> = ({ playbooks, initialPlaybookId, onCreated }) => {
  const [playbookId, setPlaybookId] = useState<string>(initialPlaybookId || playbooks[0]?.id || "");
  const [title, setTitle] = useState("");
  const [repoPath, setRepoPath] = useState("");
  const [workspaceMode, setWorkspaceMode] = useState<string>("git_worktree");
  const [prompt, setPrompt] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (initialPlaybookId) {
      setPlaybookId(initialPlaybookId);
    } else if (!playbookId && playbooks[0]) {
      setPlaybookId(playbooks[0].id);
    }
  }, [initialPlaybookId, playbooks, playbookId]);

  const selectedPlaybook = playbooks.find((p) => p.id === playbookId) ?? playbooks[0];

  useEffect(() => {
    if (!repoPath.trim() && workspaceMode === "git_worktree") {
      // Keep choice explicit but allow scratch_ro automatically if repo empty at submit time
    }
  }, [repoPath, workspaceMode]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!playbookId) return;
    setBusy(true);
    setError(null);
    try {
      const effectiveTitle = title.trim() || `Run · ${selectedPlaybook?.name || playbookId}`;
      const effectiveRepo = repoPath.trim();
      const effectiveMode = effectiveRepo ? workspaceMode : "scratch_ro";
      const res = await api.createRoom({
        playbookId,
        title: effectiveTitle,
        repoPath: effectiveRepo || undefined,
        workspaceMode: effectiveMode,
        prompt: prompt.trim() || undefined,
        autoStart: true,
      });
      onCreated(res.room.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to launch run");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex-1 overflow-y-auto p-6 sm:p-10">
      <div className="mx-auto max-w-2xl space-y-6">
        <div>
          <div className="inline-flex items-center gap-1.5 text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
            <ShieldCheck className="w-3.5 h-3.5 text-[var(--status-pass)]" />
            System 0–1–2 Launchpad
          </div>
          <h1 className="mt-1 text-[20px] font-semibold text-[var(--fg-strong)] tracking-tight">
            Launch Controlled Antigravity Run
          </h1>
          <p className="mt-1 text-[13px] text-[var(--fg-secondary)]">
            Supervise bounded agy Pods with System 0 scope rollbacks, isolated cross-model review, and zero-trust verification.
          </p>
        </div>

        <form onSubmit={handleSubmit} className="rounded-lg border border-[var(--border-default)] bg-[var(--bg-surface)] p-5 space-y-4">
          <div>
            <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1.5">Playbook</label>
            <select
              value={playbookId}
              onChange={(e) => setPlaybookId(e.target.value)}
              className="w-full px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-default)] text-[13px] text-[var(--fg-primary)]"
            >
              {playbooks.map((pb) => (
                <option key={pb.id} value={pb.id}>
                  {pb.name} ({pb.id} · {pb.stages.length} stages)
                </option>
              ))}
            </select>
            {selectedPlaybook?.description ? (
              <p className="mt-1.5 text-[12px] text-[var(--fg-tertiary)]">{selectedPlaybook.description}</p>
            ) : null}
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1.5">Room Title</label>
              <input
                type="text"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder="e.g. Implement auth rate limiter"
                className="w-full px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-default)] text-[13px] text-[var(--fg-primary)] placeholder:text-[var(--fg-tertiary)]"
              />
            </div>

            <div>
              <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1.5">
                Workspace Isolation
              </label>
              <select
                value={workspaceMode}
                onChange={(e) => setWorkspaceMode(e.target.value)}
                className="w-full px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-default)] text-[13px] text-[var(--fg-primary)]"
              >
                <option value="git_worktree">git_worktree (Isolated branch + rollback)</option>
                <option value="project_dir">project_dir (Direct repo + scope guard)</option>
                <option value="scratch_ro">scratch_ro (No repo needed)</option>
              </select>
            </div>
          </div>

          <div>
            <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1.5">
              Target Repository Path <span className="text-[var(--fg-tertiary)]">(optional for scratch runs)</span>
            </label>
            <input
              type="text"
              value={repoPath}
              onChange={(e) => setRepoPath(e.target.value)}
              placeholder="/home/user/src/my-project"
              className="w-full px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-default)] text-[13px] font-mono text-[var(--fg-primary)] placeholder:text-[var(--fg-tertiary)]"
            />
          </div>

          <div>
            <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1.5">
              Task Goal / Prompt
            </label>
            <textarea
              rows={4}
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              placeholder="Describe the objective, acceptance criteria, and any constraints..."
              className="w-full px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-default)] text-[13px] text-[var(--fg-primary)] placeholder:text-[var(--fg-tertiary)]"
            />
          </div>

          {error ? <div className="text-[12px] font-mono text-[var(--status-fail)]">{error}</div> : null}

          <div className="pt-1 flex items-center justify-end gap-2">
            <button
              type="submit"
              disabled={busy || !playbookId}
              className="inline-flex items-center gap-2 px-4 py-2 rounded-md bg-[var(--cta-bg)] text-[var(--cta-fg)] hover:bg-[var(--cta-hover)] text-[13px] font-medium cursor-pointer disabled:opacity-50"
            >
              <Play className="w-3.5 h-3.5" />
              {busy ? "Launching..." : "Launch Controlled Run"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
};
