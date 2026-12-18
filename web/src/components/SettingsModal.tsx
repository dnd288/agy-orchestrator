import React, { useEffect, useState } from "react";
import { Check, Copy, RefreshCw, Upload, X } from "lucide-react";
import type { AgyModelInfo, SettingsPayload } from "../types";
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
    <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
      <div className="w-full max-w-3xl max-h-[88vh] rounded-xl border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-modal)] flex flex-col overflow-hidden">
        <div className="px-5 py-3.5 border-b border-[var(--border-subtle)] flex items-center justify-between">
          <div className="flex items-center gap-4">
            <h2 className="text-[14.5px] font-semibold text-[var(--fg-strong)]">Settings &amp; Host Runtime</h2>
            <div className="flex items-center gap-1 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-default)] p-0.5">
              <button
                type="button"
                onClick={() => setTab("agy")}
                className={`px-2.5 py-1 rounded text-[11.5px] cursor-pointer ${
                  tab === "agy" ? "bg-[var(--bg-surface-active)] text-[var(--fg-strong)]" : "text-[var(--fg-secondary)]"
                }`}
              >
                Antigravity &amp; Setup
              </button>
              <button
                type="button"
                onClick={() => setTab("keys")}
                className={`px-2.5 py-1 rounded text-[11.5px] cursor-pointer ${
                  tab === "keys" ? "bg-[var(--bg-surface-active)] text-[var(--fg-strong)]" : "text-[var(--fg-secondary)]"
                }`}
              >
                Optional Turbo API Keys
              </button>
            </div>
          </div>

          <button
            type="button"
            onClick={onClose}
            className="p-1 rounded hover:bg-[var(--bg-surface-hover)] text-[var(--fg-tertiary)] hover:text-[var(--fg-primary)] cursor-pointer"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-5 space-y-5 text-[12.5px]">
          {statusMsg ? (
            <div className="px-3 py-2 rounded border border-[var(--border-default)] bg-[var(--bg-elevated)] font-mono text-[11.5px] text-[var(--fg-primary)]">
              {statusMsg}
            </div>
          ) : null}

          {tab === "agy" && settings ? (
            <>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-default)] p-3.5 space-y-2">
                  <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
                    Antigravity CLI Status
                  </div>
                  <div className="space-y-1 font-mono text-[11.5px]">
                    <div className="flex justify-between">
                      <span className="text-[var(--fg-tertiary)]">Binary / Auth</span>
                      <span className={settings.agy.ready ? "text-[var(--status-pass)]" : "text-[var(--status-fail)]"}>
                        {settings.agy.ready ? "READY" : settings.agy.reason}
                      </span>
                    </div>
                    <div className="flex justify-between">
                      <span className="text-[var(--fg-tertiary)]">MCP Configured</span>
                      <span>{settings.agy.mcpConfigured ? "yes" : "no"}</span>
                    </div>
                    <div className="flex justify-between">
                      <span className="text-[var(--fg-tertiary)]">ao-builder Installed</span>
                      <span>{settings.agy.builderInstalled ? "yes" : "no"}</span>
                    </div>
                    <div className="flex justify-between">
                      <span className="text-[var(--fg-tertiary)]">Shared CLI Server</span>
                      <span>{settings.agy.sharedServerAlive ? "alive" : "cold"}</span>
                    </div>
                  </div>
                </div>

                <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-default)] p-3.5 space-y-2">
                  <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
                    Control Plane &amp; MCP
                  </div>
                  <div className="space-y-1.5 font-mono text-[11.5px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-[var(--fg-tertiary)]">MCP URL</span>
                      <button
                        type="button"
                        onClick={handleCopyMcp}
                        className="inline-flex items-center gap-1 text-[var(--fg-primary)] hover:underline cursor-pointer"
                      >
                        <span>{settings.mcpUrl}</span>
                        {copiedMcp ? <Check className="w-3 h-3 text-[var(--status-pass)]" /> : <Copy className="w-3 h-3" />}
                      </button>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-tertiary)]">System 1 Gate</span>
                      <span className="text-[var(--fg-primary)]">{settings.system1Backend}</span>
                    </div>
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-tertiary)]">System 2 Superv.</span>
                      <span className="text-[var(--fg-primary)]">{settings.system2Backend}</span>
                    </div>
                    <div className="pt-1">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={handleReload}
                        className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] text-[11px] cursor-pointer"
                      >
                        <RefreshCw className="w-3 h-3" />
                        Reload Playbooks &amp; Secrets
                      </button>
                    </div>
                  </div>
                </div>
              </div>

              <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-default)] p-3.5">
                <div className="flex items-center justify-between mb-2">
                  <span className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
                    Available Host agy Models ({models.length})
                  </span>
                  <span className="text-[10.5px] font-mono text-[var(--fg-tertiary)]">
                    {modelsLive ? "live probe" : "fallback catalog"}
                  </span>
                </div>
                <div className="flex flex-wrap gap-1.5 max-h-36 overflow-y-auto">
                  {models.map((m) => (
                    <span
                      key={m.id}
                      className="px-2 py-0.5 rounded border border-[var(--border-subtle)] bg-[var(--bg-surface)] font-mono text-[11px] text-[var(--fg-secondary)]"
                    >
                      {m.id}
                    </span>
                  ))}
                </div>
              </div>

              <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-default)] p-3.5 space-y-2.5">
                <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
                  Import Workmesh Playbook YAML → ao/v1
                </div>
                <textarea
                  rows={4}
                  value={wmYaml}
                  onChange={(e) => setWmYaml(e.target.value)}
                  placeholder="Paste Workmesh playbook YAML here..."
                  className="w-full px-3 py-2 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                />
                <div className="flex flex-wrap items-center gap-2">
                  <input
                    type="text"
                    value={wmRepo}
                    onChange={(e) => setWmRepo(e.target.value)}
                    placeholder="Optional repo path (.ao/playbook.yaml)"
                    className="flex-1 min-w-[200px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                  />
                  <label className="inline-flex items-center gap-1.5 text-[11.5px] text-[var(--fg-secondary)]">
                    <input type="checkbox" checked={wmSave} onChange={(e) => setWmSave(e.target.checked)} />
                    Save to disk
                  </label>
                  <button
                    type="button"
                    disabled={busy || !wmYaml.trim()}
                    onClick={handleImport}
                    className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded bg-[var(--cta-bg)] text-[var(--cta-fg)] hover:bg-[var(--cta-hover)] text-[11.5px] font-medium cursor-pointer disabled:opacity-50"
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
                    <pre className="p-2.5 max-h-40 overflow-auto rounded border border-[var(--border-subtle)] bg-[var(--bg-inset)] font-mono text-[11px] text-[var(--fg-secondary)]">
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
                  className="rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-default)] p-3 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-[12px] font-semibold text-[var(--fg-primary)]">{sec.label}</span>
                      <span className="font-mono text-[10.5px] text-[var(--fg-tertiary)]">{sec.key}</span>
                      {sec.isSet ? (
                        <span className="px-1.5 py-0.5 rounded bg-[var(--status-pass-bg)] text-[var(--status-pass)] font-mono text-[10px]">
                          SET {sec.maskedValue ? `(${sec.maskedValue})` : ""}
                        </span>
                      ) : null}
                    </div>
                    <div className="text-[11.5px] text-[var(--fg-tertiary)] mt-0.5">{sec.hint}</div>
                  </div>

                  <div className="flex items-center gap-1.5 shrink-0">
                    <input
                      type={sec.isSecret ? "password" : "text"}
                      value={secretInputs[sec.key] ?? ""}
                      onChange={(e) => setSecretInputs((prev) => ({ ...prev, [sec.key]: e.target.value }))}
                      placeholder={sec.isSet ? "Replace value..." : "Enter value..."}
                      className="w-44 px-2.5 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                    />
                    <button
                      type="button"
                      disabled={busy || !(secretInputs[sec.key] ?? "").trim()}
                      onClick={() => saveSecret(sec.key)}
                      className="px-2.5 py-1 rounded bg-[var(--cta-bg)] text-[var(--cta-fg)] text-[11px] font-medium cursor-pointer disabled:opacity-50"
                    >
                      Save
                    </button>
                    {sec.isSet ? (
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => clearSecret(sec.key)}
                        className="px-2 py-1 rounded border border-[var(--border-subtle)] text-[var(--fg-tertiary)] hover:text-[var(--status-fail)] text-[11px] cursor-pointer"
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
