import React, { useEffect, useState } from "react";
import { Check, Copy, X } from "lucide-react";
import type { AgyModelInfo, AgyOrchestratorDefaults, SettingsPayload } from "../types";
import { api } from "../lib/api";
import { copyToClipboard } from "../lib/clipboard";
import { AoLogo } from "./AoLogo";

export const SettingsModal: React.FC<{
  open: boolean;
  onClose: () => void;
}> = ({ open, onClose }) => {
  const [settings, setSettings] = useState<SettingsPayload | null>(null);
  const [models, setModels] = useState<AgyModelInfo[]>([]);
  const [orchDefaults, setOrchDefaults] = useState<AgyOrchestratorDefaults | null>(null);
  const [modelsLive, setModelsLive] = useState(false);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [copiedMcp, setCopiedMcp] = useState(false);

  useEffect(() => {
    if (!open) return;
    let active = true;
    setStatusMsg(null);
    Promise.all([api.settings(), api.agyModels()])
      .then(([s, m]) => {
        if (!active) return;
        setSettings(s);
        setModels(m.models ?? []);
        setOrchDefaults(m.hostOrchestratorDefaults ?? null);
        setModelsLive(Boolean(m.live));
      })
      .catch((err) => {
        if (active) setStatusMsg(err instanceof Error ? err.message : "Failed to load runtime status");
      });
    return () => {
      active = false;
    };
  }, [open]);

  if (!open) return null;

  const handleCopyMcp = async () => {
    if (!settings?.mcpUrl) return;
    if (await copyToClipboard(settings.mcpUrl)) {
      setCopiedMcp(true);
      setTimeout(() => setCopiedMcp(false), 1400);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-black/75 backdrop-blur-[2px] flex items-center justify-center p-0 sm:p-4">
      <div className="w-full h-[100dvh] sm:h-auto sm:max-w-3xl sm:max-h-[88vh] rounded-none sm:rounded-xl border-0 sm:border sm:border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-modal)] flex flex-col overflow-hidden">
        <div className="px-4 sm:px-5 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5 min-w-0">
            <AoLogo className="h-4 w-auto shrink-0" />
            <h2 className="text-[14.5px] font-semibold text-[var(--fg-strong)] truncate">
              Host Runtime &amp; Status
            </h2>
            <span className="px-2 py-0.5 rounded-full border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[10.5px] font-mono text-[var(--fg-secondary)] shrink-0">
              Read-Only
            </span>
          </div>

          <button
            type="button"
            aria-label="Close runtime status"
            onClick={onClose}
            className="w-9 h-9 inline-flex items-center justify-center rounded-md hover:bg-[var(--bg-surface-hover)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer shrink-0"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-4 sm:p-5 space-y-4 text-[12.5px] pb-[max(16px,env(safe-area-inset-bottom))]">
          {statusMsg ? (
            <div className="px-3 py-2 rounded-md border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] font-mono text-[11.5px] text-[var(--status-fail-fg)]">
              {statusMsg}
            </div>
          ) : null}

          {settings ? (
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
                    <div className="flex justify-between gap-2">
                      <span className="text-[var(--fg-muted)]">AO Home / Port</span>
                      <span className="text-[var(--fg-primary)] truncate">
                        {settings.aoHome} · :{settings.port}
                      </span>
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

              <div className="wm-metric-well p-3.5 space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                    Configured Integration Keys (Read-Only)
                  </span>
                  <span className="text-[10.5px] font-mono text-[var(--fg-muted)]">
                    Manage via host secrets.env / ao CLI
                  </span>
                </div>
                <div className="divide-y divide-[var(--border-subtle)]">
                  {settings.secrets.map((sec) => (
                    <div key={sec.key} className="py-2 first:pt-0 last:pb-0 flex items-center justify-between gap-3">
                      <div className="min-w-0">
                        <div className="font-mono text-[11.5px] text-[var(--fg-strong)] truncate">{sec.label}</div>
                        <div className="font-mono text-[10.5px] text-[var(--fg-muted)] truncate">{sec.key}</div>
                      </div>
                      {sec.isSet ? (
                        <span className="px-2 py-0.5 rounded bg-[var(--status-pass-bg)] text-[var(--status-pass)] font-mono text-[10.5px] shrink-0">
                          SET {sec.maskedValue ? `(${sec.maskedValue})` : ""}
                        </span>
                      ) : (
                        <span className="px-2 py-0.5 rounded bg-[var(--bg-surface)] border border-[var(--border-subtle)] text-[var(--fg-muted)] font-mono text-[10.5px] shrink-0">
                          unset
                        </span>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            </>
          ) : (
            <div className="py-8 text-center text-[12px] font-mono text-[var(--fg-muted)]">
              Loading host runtime status...
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
