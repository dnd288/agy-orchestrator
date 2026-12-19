import React, { useEffect, useState } from "react";
import { Play, Plus, Radio, ShieldCheck, Trash2 } from "lucide-react";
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
  const [varPairs, setVarPairs] = useState<Array<{ key: string; value: string }>>([]);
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

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!playbookId) return;
    setBusy(true);
    setError(null);
    try {
      const effectiveTitle = title.trim() || `Run · ${selectedPlaybook?.name || playbookId}`;
      const effectiveRepo = repoPath.trim();
      const effectiveMode = effectiveRepo ? workspaceMode : "scratch_ro";
      const vars: Record<string, string> = {};
      for (const pair of varPairs) {
        const k = pair.key.trim();
        if (k) vars[k] = pair.value.trim();
      }
      const res = await api.createRoom({
        playbookId,
        title: effectiveTitle,
        repoPath: effectiveRepo || undefined,
        workspaceMode: effectiveMode,
        prompt: prompt.trim() || undefined,
        autoStart: true,
        vars: Object.keys(vars).length > 0 ? vars : undefined,
      });
      onCreated(res.room.id);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to launch run");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex-1 overflow-y-auto px-3 py-5 sm:p-8">
      <div className="mx-auto max-w-3xl space-y-5 pb-6">
        <div>
          <div className="inline-flex items-center gap-1.5 text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
            <ShieldCheck className="w-3.5 h-3.5 text-[var(--status-pass)]" />
            System 0–1–2 Launchpad
          </div>
          <h1 className="mt-1 text-[19px] sm:text-[22px] font-semibold text-[var(--fg-strong)] tracking-tight">
            Launch Controlled Antigravity Run
          </h1>
          <p className="mt-1 text-[13px] text-[var(--fg-secondary)]">
            Supervise bounded agy Pods with System 0 scope rollbacks, 0-token Watch gates, and context-aware HITL escalation.
          </p>
        </div>

        <form onSubmit={handleSubmit} className="wm-gov-card p-4 sm:p-5 space-y-4">
          <div className="space-y-2">
            <label className="block text-[11.5px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              Playbook
            </label>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
              {playbooks.map((pb) => {
                const selected = pb.id === playbookId;
                const hasWatch = pb.stages.some((s) => s.kind === "watch");
                return (
                  <button
                    key={pb.id}
                    type="button"
                    onClick={() => setPlaybookId(pb.id)}
                    className={`text-left rounded-md p-3 border transition-colors cursor-pointer space-y-1.5 ${
                      selected
                        ? "border-[var(--accent-hover)] bg-[var(--bg-elevated)] shadow-[0_0_0_1px_var(--accent-hover)]"
                        : "border-[var(--border-default)] bg-[var(--surface-t1)] hover:bg-[var(--surface-t2)]"
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[13px] font-semibold text-[var(--fg-strong)] truncate">{pb.name}</span>
                      {hasWatch ? (
                        <span className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border border-[var(--status-watch-border)] bg-[var(--status-watch-bg)] text-[10px] font-mono text-[var(--status-watch)] shrink-0">
                          <Radio className="w-2.5 h-2.5" />
                          Watch
                        </span>
                      ) : null}
                    </div>
                    <div className="text-[11px] font-mono text-[var(--fg-muted)] truncate">
                      {pb.id} · {pb.stages.length} stages · {pb.workspaceMode}
                    </div>
                    {pb.description ? (
                      <div className="text-[11.5px] text-[var(--fg-secondary)] line-clamp-2">{pb.description}</div>
                    ) : null}
                  </button>
                );
              })}
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1.5">Room Title</label>
              <input
                type="text"
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder="e.g. Implement auth rate limiter"
                className="w-full min-h-[42px] px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[13px] text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)]"
              />
            </div>

            <div>
              <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1.5">
                Workspace Isolation
              </label>
              <div className="grid grid-cols-3 gap-1 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] p-1">
                {(
                  [
                    { id: "git_worktree", label: "worktree" },
                    { id: "project_dir", label: "project" },
                    { id: "scratch_ro", label: "scratch" },
                  ] as const
                ).map((ws) => (
                  <button
                    key={ws.id}
                    type="button"
                    onClick={() => setWorkspaceMode(ws.id)}
                    className={`min-h-[34px] rounded text-[11.5px] font-mono cursor-pointer transition-colors ${
                      workspaceMode === ws.id
                        ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--shadow-border-subtle)]"
                        : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                    }`}
                  >
                    {ws.label}
                  </button>
                ))}
              </div>
            </div>
          </div>

          <div>
            <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1.5">
              Target Repository Path <span className="text-[var(--fg-muted)]">(optional for scratch runs)</span>
            </label>
            <input
              type="text"
              value={repoPath}
              onChange={(e) => setRepoPath(e.target.value)}
              placeholder="/home/user/src/my-project"
              className="w-full min-h-[42px] px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[13px] font-mono text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)]"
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
              className="w-full px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[13px] text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)]"
            />
          </div>

          {/* Template Vars (e.g. {{vars.pr_number}}) */}
          <div className="space-y-2">
            <div className="flex items-center justify-between gap-2">
              <label className="text-[11.5px] font-mono text-[var(--fg-secondary)]">
                Template Variables <span className="text-[var(--fg-muted)]">({"{{vars.*}}"})</span>
              </label>
              <button
                type="button"
                onClick={() => setVarPairs((prev) => [...prev, { key: "", value: "" }])}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11px] font-mono text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] cursor-pointer"
              >
                <Plus className="w-3 h-3" />
                Add Var
              </button>
            </div>
            {varPairs.map((pair, idx) => (
              <div key={idx} className="grid grid-cols-1 sm:grid-cols-[1fr_1fr_auto] gap-2 items-center">
                <input
                  type="text"
                  value={pair.key}
                  onChange={(e) =>
                    setVarPairs((prev) => prev.map((p, i) => (i === idx ? { ...p, key: e.target.value } : p)))
                  }
                  placeholder="key (e.g. pr_number)"
                  className="min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
                />
                <input
                  type="text"
                  value={pair.value}
                  onChange={(e) =>
                    setVarPairs((prev) => prev.map((p, i) => (i === idx ? { ...p, value: e.target.value } : p)))
                  }
                  placeholder="value (e.g. 482)"
                  className="min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
                />
                <button
                  type="button"
                  onClick={() => setVarPairs((prev) => prev.filter((_, i) => i !== idx))}
                  className="min-h-[38px] px-2.5 rounded border border-[var(--border-subtle)] text-[var(--fg-muted)] hover:text-[var(--status-fail-fg)] inline-flex items-center justify-center cursor-pointer"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            ))}
          </div>

          {error ? <div className="text-[12px] font-mono text-[var(--status-fail-fg)]">{error}</div> : null}

          <div className="pt-1 flex items-center justify-end">
            <button
              type="submit"
              disabled={busy || !playbookId}
              className="w-full sm:w-auto inline-flex items-center justify-center gap-2 px-4 min-h-[44px] sm:min-h-[38px] rounded-md bg-[var(--accent)] text-[var(--accent-on)] hover:bg-[var(--accent-hover)] text-[13px] font-medium cursor-pointer disabled:opacity-50"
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
