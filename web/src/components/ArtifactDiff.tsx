import React, { useEffect, useState } from "react";
import { Download, FileCode2, FileText } from "lucide-react";
import type { Artifact, DiffResult } from "../types";
import { api } from "../lib/api";
import { RichText } from "./RichText";

export const ArtifactDiff: React.FC<{
  roomId: string;
  artifacts: Artifact[];
}> = ({ roomId, artifacts }) => {
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [mode, setMode] = useState<"preview" | "diff">("preview");
  const [diff, setDiff] = useState<DiffResult | null>(null);

  const selected = artifacts.find((a) => a.id === selectedId) ?? artifacts[artifacts.length - 1] ?? null;

  useEffect(() => {
    if (!selected || mode !== "diff") return;
    let cancelled = false;
    api
      .diff(roomId, selected.artifactKey)
      .then((res) => {
        if (!cancelled) setDiff(res);
      })
      .catch(() => {
        if (!cancelled) setDiff(null);
      });
    return () => {
      cancelled = true;
    };
  }, [roomId, selected?.artifactKey, selected?.version, mode]);

  if (artifacts.length === 0 || !selected) {
    return (
      <div className="p-8 text-center text-[13px] text-[var(--fg-muted)]">
        No artifacts produced yet.
      </div>
    );
  }

  const exportBase = `/api/rooms/${encodeURIComponent(roomId)}/artifacts/${encodeURIComponent(selected.artifactKey)}/export`;

  return (
    <div className="flex-1 flex flex-col lg:flex-row min-w-0 min-h-0">
      {/* Desktop Artifact Rail */}
      <div className="hidden lg:block w-64 shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] overflow-y-auto p-2 space-y-1">
        {artifacts.map((art) => {
          const active = art.id === selected.id;
          return (
            <button
              key={art.id}
              type="button"
              onClick={() => setSelectedId(art.id)}
              className={`w-full text-left px-2.5 py-2 rounded-md border text-[12px] cursor-pointer ${
                active
                  ? "border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--elev-raised)]"
                  : "border-transparent hover:bg-[var(--surface-t2)] text-[var(--fg-secondary)]"
              }`}
            >
              <div className="font-mono text-[11.5px] truncate">{art.artifactKey}</div>
              <div className="text-[10.5px] font-mono text-[var(--fg-muted)]">
                v{art.version} · {art.format}
              </div>
            </button>
          );
        })}
      </div>

      {/* Mobile / Tablet Horizontal Pill Strip */}
      <div className="flex lg:hidden items-center gap-1.5 overflow-x-auto no-scrollbar px-3 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] shrink-0">
        {artifacts.map((art) => {
          const active = art.id === selected.id;
          return (
            <button
              key={art.id}
              type="button"
              onClick={() => setSelectedId(art.id)}
              className={`px-3 min-h-[32px] rounded-full border font-mono text-[11px] whitespace-nowrap cursor-pointer shrink-0 ${
                active
                  ? "border-[var(--accent-border)] bg-[var(--accent-subtle)] text-[var(--fg-strong)]"
                  : "border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[var(--fg-secondary)]"
              }`}
            >
              {art.artifactKey} v{art.version}
            </button>
          );
        })}
      </div>

      <div className="flex-1 flex flex-col min-w-0 min-h-0">
        <div className="px-3 sm:px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col sm:flex-row sm:items-center justify-between gap-2">
          <div className="min-w-0">
            <div className="text-[13px] font-semibold text-[var(--fg-strong)] truncate">{selected.title || selected.artifactKey}</div>
            <div className="text-[11px] font-mono text-[var(--fg-muted)] truncate">
              {selected.artifactKey} v{selected.version}
              {selected.changeNote ? ` · ${selected.changeNote}` : ""}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-1.5 shrink-0">
            <button
              type="button"
              onClick={() => setMode("preview")}
              className={`inline-flex items-center gap-1 px-2.5 min-h-[32px] rounded-md text-[11.5px] border cursor-pointer ${
                mode === "preview"
                  ? "border-[var(--border-strong)] bg-[var(--bg-elevated)] text-[var(--fg-strong)]"
                  : "border-[var(--border-subtle)] text-[var(--fg-secondary)]"
              }`}
            >
              <FileText className="w-3.5 h-3.5" />
              Preview
            </button>
            <button
              type="button"
              onClick={() => setMode("diff")}
              className={`inline-flex items-center gap-1 px-2.5 min-h-[32px] rounded-md text-[11.5px] border cursor-pointer ${
                mode === "diff"
                  ? "border-[var(--border-strong)] bg-[var(--bg-elevated)] text-[var(--fg-strong)]"
                  : "border-[var(--border-subtle)] text-[var(--fg-secondary)]"
              }`}
            >
              <FileCode2 className="w-3.5 h-3.5" />
              Diff
            </button>
            <a
              href={`${exportBase}?format=md&version=${selected.version}`}
              className="inline-flex items-center gap-1 px-2.5 min-h-[32px] rounded-md border border-[var(--border-subtle)] text-[11.5px] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
            >
              <Download className="w-3.5 h-3.5" />
              .md
            </a>
            <a
              href={`${exportBase}?format=html&version=${selected.version}`}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 px-2.5 min-h-[32px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)]"
            >
              <Download className="w-3.5 h-3.5" />
              View Report
            </a>
          </div>
        </div>

        <div className="flex-1 overflow-y-auto p-3 sm:p-5">
          {mode === "preview" ? (
            <div className="mx-auto max-w-[var(--wm-thread-max-w)]">
              <RichText content={selected.contentMd} />
            </div>
          ) : (
            <div className="space-y-3">
              {diff ? (
                <>
                  <div className="flex items-center gap-3 text-[11.5px] font-mono text-[var(--fg-secondary)]">
                    <span>
                      {diff.oldLabel} → {diff.newLabel}
                    </span>
                    <span className="text-[var(--diff-add-fg)]">+{diff.addedCount}</span>
                    <span className="text-[var(--diff-del-fg)]">-{diff.removedCount}</span>
                  </div>
                  <div className="rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] overflow-x-auto font-mono text-[11.5px]">
                    {diff.rows.map((row, idx) => (
                      <div
                        key={idx}
                        className={`px-3 py-0.5 flex gap-3 whitespace-pre ${
                          row.type === "add"
                            ? "bg-[var(--diff-add-bg)] text-[var(--diff-add-fg)]"
                            : row.type === "del"
                              ? "bg-[var(--diff-del-bg)] text-[var(--diff-del-fg)]"
                              : "text-[var(--fg-secondary)]"
                        }`}
                      >
                        <span className="w-7 text-right text-[var(--fg-muted)] select-none shrink-0">
                          {row.leftLine > 0 ? row.leftLine : ""}
                        </span>
                        <span className="w-7 text-right text-[var(--fg-muted)] select-none shrink-0">
                          {row.rightLine > 0 ? row.rightLine : ""}
                        </span>
                        <span className="w-3 select-none shrink-0">
                          {row.type === "add" ? "+" : row.type === "del" ? "-" : " "}
                        </span>
                        <span>{row.type === "del" ? row.leftText : row.rightText}</span>
                      </div>
                    ))}
                  </div>
                </>
              ) : (
                <div className="text-[12px] text-[var(--fg-muted)]">Loading diff...</div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
