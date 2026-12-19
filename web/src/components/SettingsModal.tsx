import React, { useEffect, useState } from "react";
import { Check, Copy, RefreshCw, Upload, X } from "lucide-react";
import type { AgyModelInfo, AgyOrchestratorDefaults, SettingsPayload } from "../types";
import { api } from "../lib/api";
import { copyToClipboard } from "../lib/clipboard";

export const SettingsModal: React.FC<{
  open: boolean;
  onClose: () => void;
  onReloaded: () => void;
}> = ({ open, onClose, onReloaded }) => {
  const [tab, setTab] = useState<"agy" | "keys">("agy");
  const [settings, setSettings] = useState<SettingsPayload | null>(null);
  const [models, setModels] = useState<AgyModelInfo[]>([]);
  const [orchDefaults, setOrchDefaults] = useState<AgyOrchestratorDefaults | null>(null);
  const [modelsLive, setModelsLive] = useState(false);
  const [secretInputs, setSecretInputs] = useState<Record<string, string>>({});
  const [wmYaml, setWmYaml] = useState("");
  const [wmRepo, setWmRepo] = useState("");
  const [wmSave, setWmSave] = useState(true);
  const [importRes, setImportRes] = useState<{ yaml: string; notes: string[]; savedPath?: string } | null>(null);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [copiedMcp, setCopiedMcp] = useState(false);
  const [busy, setBusy] = useState(false);

  const loadAll = async () => {
    try {
      const [s, m] = await Promise.all([api.settings(), api.agyModels()]);
      setSettings(s);
      setModels(m.models ?? []);
      setOrchDefaults(m.hostOrchestratorDefaults ?? null);
      setModelsLive(Boolean(m.live));
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Failed to load settings");
    }
  };

  useEffect(() => {
    if (open) {
      loadAll();
    }
  }, [open]);

  if (!open) return null;

  const handleCopyMcp = async () => {
    if (!settings?.mcpUrl) return;
    if (await copyToClipboard(settings.mcpUrl)) {
      setCopiedMcp(true);
      setTimeout(() => setCopiedMcp(false), 1400);
    }
  };

  const handleReload = async () => {
    setBusy(true);
    setStatusMsg(null);
    try {
      const res = await api.reloadSettings();
      setStatusMsg(`Catalog reloaded (${res.playbooksLoaded} playbooks)`);
      onReloaded();
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Reload failed");
    } finally {
      setBusy(false);
    }
  };

  const handleImport = async () => {
    if (!wmYaml.trim()) return;
    setBusy(true);
    setStatusMsg(null);
    try {
      const res = await api.importWorkmesh(wmYaml, wmRepo.trim() || undefined, wmSave);
      setImportRes({ yaml: res.yaml, notes: res.notes ?? [], savedPath: res.savedPath });
      setStatusMsg(res.savedPath ? `Imported and saved to ${res.savedPath}` : "Converted preview ready");
      if (wmSave) onReloaded();
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Workmesh import failed");
    } finally {
      setBusy(false);
    }
  };

  const saveSecret = async (key: string) => {
    const val = (secretInputs[key] ?? "").trim();
    if (!val) return;
    setBusy(true);
    try {
      const res = await api.saveSecrets({ [key]: val }, []);
      setSettings((prev) =>
        prev
          ? {
              ...prev,
              secrets: res.secrets,
              system1Backend: res.system1Backend,
              system2Backend: res.system2Backend,
            }
          : prev
      );
      setSecretInputs((prev) => ({ ...prev, [key]: "" }));
      setStatusMsg(`Saved ${key}`);
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Save failed");
    } finally {
      setBusy(false);
    }
  };

  const clearSecret = async (key: string) => {
    setBusy(true);
    try {
      const res = await api.saveSecrets({}, [key]);
      setSettings((prev) =>
        prev
          ? {
              ...prev,
              secrets: res.secrets,
              system1Backend: res.system1Backend,
              system2Backend: res.system2Backend,
            }
          : prev
      );
      setStatusMsg(`Cleared ${key}`);
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Clear failed");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-black/75 backdrop-blur-[2px] flex items-center justify-center p-0 sm:p-4">
      <div className="w-full h-[100dvh] sm:h-auto sm:max-w-3xl sm:max-h-[88vh] rounded-none sm:rounded-xl border-0 sm:border sm:border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-modal)] flex flex-col overflow-hidden">
        <div className="px-4 sm:px-5 py-3 border-b border-[var(--border-subtle)] flex items-start sm:items-center justify-between gap-3">
          <div className="flex flex-col sm:flex-row sm:items-center gap-2 sm:gap-4 min-w-0">
            <h2 className="text-[14.5px] font-semibold text-[var(--fg-strong)]">Settings &amp; Host Runtime</h2>
            <div className="inline-flex items-center gap-1 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] p-0.5 self-start">
              <button
                type="button"
                onClick={() => setTab("agy")}
                className={`px-2.5 py-1 rounded text-[11.5px] cursor-pointer ${
                  tab === "agy" ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)]" : "text-[var(--fg-secondary)]"
                }`}
              >
                Antigravity &amp; Setup
              </button>
              <button
                type="button"
                onClick={() => setTab("keys")}
                className={`px-2.5 py-1 rounded text-[11.5px] cursor-pointer ${
                  tab === "keys" ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)]" : "text-[var(--fg-secondary)]"
                }`}
              >
                Turbo API Keys
              </button>
            </div>
          </div>

          <button
            type="button"
            aria-label="Close settings"
            onClick={onClose}
            className="w-9 h-9 inline-flex items-center justify-center rounded-md hover:bg-[var(--bg-surface-hover)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer shrink-0"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-4 sm:p-5 space-y-4 text-[12.5px] pb-[max(16px,env(safe-area-inset-bottom))]">
          {statusMsg ? (
            <div className="px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] font-mono text-[11.5px] text-[var(--fg-primary)]">
              {statusMsg}
            </div>
          ) : null}

          {tab === "agy" && settings ? (
            <>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="wm-metric-well p-3.5 space-y-2">
                  <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                    Antigravity CLI Status
                  </div>
                  <div className="space-y-1.5 font-mono text-[11.5px]">
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">Binary / Auth</span>
                      <span className={settings.agy.ready ? "text-[var(--status-pass)]" : "text-[var(--status-fail-fg)]"}>
                        {settings.agy.ready ? "READY" : settings.agy.reason}
                      </span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">MCP Configured</span>
                      <span>{settings.agy.mcpConfigured ? "yes" : "no"}</span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">ao-builder Installed</span>
                      <span>{settings.agy.builderInstalled ? "yes" : "no"}</span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">Shared CLI Server</span>
                      <span>{settings.agy.sharedServerAlive ? "alive" : "cold"}</span>
                    </div>
                  </div>
                </div>

                <div className="wm-metric-well p-3.5 space-y-2">
                  <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                    Control Plane &amp; MCP
                  </div>
                  <div className="space-y-1.5 font-mono text-[11.5px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[var(--fg-muted)] shrink-0">MCP URL</span>
                      <button
                        type="button"
                        onClick={handleCopyMcp}
                        className="inline-flex items-center gap-1 text-[var(--fg-primary)] hover:underline cursor-pointer truncate"
                      >
                        <span className="truncate">{settings.mcpUrl}</span>
                        {copiedMcp ? <Check className="w-3 h-3 text-[var(--status-pass)] shrink-0" /> : <Copy className="w-3 h-3 shrink-0" />}
                      </button>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">System 1 Gate</span>
                      <span className="text-[var(--fg-primary)] truncate">{settings.system1Backend}</span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">System 2 Superv.</span>
                      <span className="text-[var(--fg-primary)] truncate">{settings.system2Backend}</span>
                    </div>
                    <div className="pt-1">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={handleReload}
                        className="w-full sm:w-auto inline-flex items-center justify-center gap-1.5 px-3 min-h-[34px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] text-[11.5px] cursor-pointer"
                      >
                        <RefreshCw className="w-3 h-3" />
                        Reload Playbooks &amp; Secrets
                      </button>
                    </div>
                  </div>
                </div>
              </div>

              <div className="wm-metric-well p-3.5 space-y-2.5">
                <div className="flex items-center justify-between">
                  <span className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                    Available Host agy Models ({models.length})
                  </span>
                  <span className="text-[10.5px] font-mono text-[var(--fg-muted)]">
                    {modelsLive ? "live probe" : "fallback catalog"}
                  </span>
                </div>
                {orchDefaults && (orchDefaults.model || orchDefaults.planner || orchDefaults.executor) ? (
                  <div className="px-2.5 py-2 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[11px] font-mono flex flex-wrap items-center gap-x-3 gap-y-1">
                    <span className="text-[var(--model-orchestrator-fg)] font-semibold">Host Orchestrator Defaults:</span>
                    {orchDefaults.model ? <span className="text-[var(--fg-primary)]">active={orchDefaults.model}</span> : null}
                    {orchDefaults.planner ? <span className="text-[var(--fg-secondary)]">planner={orchDefaults.planner}</span> : null}
                    {orchDefaults.executor ? <span className="text-[var(--fg-secondary)]">executor={orchDefaults.executor}</span> : null}
                  </div>
                ) : null}
                <div className="flex flex-wrap gap-1.5 max-h-36 overflow-y-auto">
                  {models.map((m) => (
                    <span
                      key={m.id}
                      className={`px-2 py-0.5 rounded border border-[var(--border-subtle)] font-mono text-[11px] ${
                        m.tier === "orchestrator"
                          ? "bg-[var(--model-orchestrator-bg)] text-[var(--model-orchestrator-fg)]"
                          : "bg-[var(--bg-surface)] text-[var(--fg-secondary)]"
                      }`}
                    >
                      {m.id}
                    </span>
                  ))}
                </div>
              </div>

              <div className="wm-metric-well p-3.5 space-y-2.5">
                <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                  Import Workmesh Playbook YAML → ao/v1
                </div>
                <textarea
                  rows={4}
                  value={wmYaml}
                  onChange={(e) => setWmYaml(e.target.value)}
                  placeholder="Paste Workmesh playbook YAML here..."
                  className="w-full px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                />
                <div className="flex flex-col sm:flex-row sm:items-center gap-2">
                  <input
                    type="text"
                    value={wmRepo}
                    onChange={(e) => setWmRepo(e.target.value)}
                    placeholder="Optional repo path (.ao/playbook.yaml)"
                    className="flex-1 min-h-[38px] px-2.5 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                  />
                  <label className="inline-flex items-center gap-1.5 text-[11.5px] text-[var(--fg-secondary)]">
                    <input type="checkbox" checked={wmSave} onChange={(e) => setWmSave(e.target.checked)} />
                    Save to disk
                  </label>
                  <button
                    type="button"
                    disabled={busy || !wmYaml.trim()}
                    onClick={handleImport}
                    className="inline-flex items-center justify-center gap-1.5 px-3 min-h-[38px] rounded-md bg-[var(--accent)] text-[var(--accent-on)] hover:bg-[var(--accent-hover)] text-[11.5px] font-medium cursor-pointer disabled:opacity-50"
                  >
                    <Upload className="w-3.5 h-3.5" />
                    Convert &amp; Import
                  </button>
                </div>

                {importRes ? (
                  <div className="space-y-1.5 pt-2 border-t border-[var(--border-subtle)]">
                    {importRes.notes.map((n, idx) => (
                      <div key={idx} className="text-[11px] font-mono text-[var(--fg-secondary)]">
                        • {n}
                      </div>
                    ))}
                    <pre className="p-2.5 max-h-40 overflow-auto rounded border border-[var(--border-subtle)] bg-[var(--bg-default)] font-mono text-[11px] text-[var(--fg-secondary)]">
                      {importRes.yaml}
                    </pre>
                  </div>
                ) : null}
              </div>
            </>
          ) : null}

          {tab === "keys" && settings ? (
            <div className="space-y-3">
              <p className="text-[12px] text-[var(--fg-secondary)]">
                All Pods, System 1, and System 2 run zero-key by default via your authenticated host <code className="font-mono">agy</code> CLI. Add optional direct API keys here only if you want Turbo fast-path routing for System 1/2 gates or custom OTLP telemetry.
              </p>
              {settings.secrets.map((sec) => (
                <div
                  key={sec.key}
                  className="wm-metric-well p-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5"
                >
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-mono text-[12px] font-semibold text-[var(--fg-strong)]">{sec.label}</span>
                      <span className="font-mono text-[10.5px] text-[var(--fg-muted)]">{sec.key}</span>
                      {sec.isSet ? (
                        <span className="px-1.5 py-0.5 rounded bg-[var(--status-pass-bg)] text-[var(--status-pass)] font-mono text-[10px]">
                          SET {sec.maskedValue ? `(${sec.maskedValue})` : ""}
                        </span>
                      ) : null}
                    </div>
                    <div className="text-[11.5px] text-[var(--fg-muted)] mt-0.5">{sec.hint}</div>
                  </div>

                  <div className="flex items-center gap-1.5 w-full sm:w-auto shrink-0">
                    <input
                      type={sec.isSecret ? "password" : "text"}
                      value={secretInputs[sec.key] ?? ""}
                      onChange={(e) => setSecretInputs((prev) => ({ ...prev, [sec.key]: e.target.value }))}
                      placeholder={sec.isSet ? "Replace value..." : "Enter value..."}
                      className="flex-1 sm:w-44 min-h-[38px] px-2.5 py-1 rounded-md border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                    />
                    <button
                      type="button"
                      disabled={busy || !(secretInputs[sec.key] ?? "").trim()}
                      onClick={() => saveSecret(sec.key)}
                      className="px-3 min-h-[38px] rounded-md bg-[var(--accent)] text-[var(--accent-on)] text-[11.5px] font-medium cursor-pointer disabled:opacity-50"
                    >
                      Save
                    </button>
                    {sec.isSet ? (
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => clearSecret(sec.key)}
                        className="px-2.5 min-h-[38px] rounded-md border border-[var(--border-subtle)] text-[var(--fg-secondary)] hover:text-[var(--status-fail-fg)] text-[11.5px] cursor-pointer"
                      >
                        Clear
                      </button>
                    ) : null}
                  </div>
                </div>
              ))}
            </div>
          ) : null}
        </div>
      </div>
    </div>
  );
};
