import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Download, ExternalLink, FileCode2, FileText, FolderOpen, Images, RefreshCw } from "lucide-react";
import type { Artifact, DiffResult, WorkspaceReportFile } from "../types";
import { api } from "../lib/api";
import { formatBytes } from "../lib/format";
import { RichText } from "./RichText";

type Selection =
  | { kind: "artifact"; id: string }
  | { kind: "report"; path: string }
  | { kind: "screenshots" };

const MAX_INLINE_TEXT_REPORT_BYTES = 2 * 1024 * 1024;

export const ArtifactDiff: React.FC<{
  roomId: string;
  artifacts: Artifact[];
}> = ({ roomId, artifacts }) => {
  const [selection, setSelection] = useState<Selection | null>(null);
  const [mode, setMode] = useState<"preview" | "diff">("preview");
  const [diff, setDiff] = useState<DiffResult | null>(null);

  const [reports, setReports] = useState<WorkspaceReportFile[]>([]);
  const [reportsLoading, setReportsLoading] = useState(false);
  const [reportsError, setReportsError] = useState<string | null>(null);
  const [showAllRepoReports, setShowAllRepoReports] = useState(false);

  const [reportText, setReportText] = useState<string | null>(null);
  const [reportTextLoading, setReportTextLoading] = useState(false);
  const [reportTextError, setReportTextError] = useState<string | null>(null);

  const fetchReports = useCallback(
    async (signal?: AbortSignal) => {
      setReportsLoading(true);
      setReportsError(null);
      try {
        const res = await api.roomReports(roomId);
        if (!signal?.aborted) {
          setReports(res.reports ?? []);
        }
      } catch (err) {
        if (!signal?.aborted) {
          setReports([]);
          setReportsError(err instanceof Error ? err.message : "Failed to load workspace reports");
        }
      } finally {
        if (!signal?.aborted) {
          setReportsLoading(false);
        }
      }
    },
    [roomId]
  );

  useEffect(() => {
    setSelection(null);
    setShowAllRepoReports(false);
    setMode("preview");
    setDiff(null);
    const controller = new AbortController();
    fetchReports(controller.signal);
    return () => controller.abort();
  }, [roomId, fetchReports]);

  const docReports = useMemo(() => reports.filter((r) => r.kind !== "image"), [reports]);
  const screenshotReports = useMemo(() => reports.filter((r) => r.kind === "image"), [reports]);
  const matchedDocs = useMemo(() => docReports.filter((r) => r.matchedRoom), [docReports]);
  const otherDocsCount = docReports.length - matchedDocs.length;
  const visibleDocs = matchedDocs.length > 0 && !showAllRepoReports ? matchedDocs : docReports;

  const resolved: Selection | null = useMemo(() => {
    if (selection) {
      if (selection.kind === "artifact" && artifacts.some((a) => a.id === selection.id)) {
        return selection;
      }
      if (selection.kind === "report" && docReports.some((r) => r.path === selection.path)) {
        return selection;
      }
      if (selection.kind === "screenshots" && screenshotReports.length > 0) {
        return selection;
      }
    }
    const latestArt = artifacts[artifacts.length - 1];
    if (latestArt) return { kind: "artifact", id: latestArt.id };
    if (matchedDocs[0]) return { kind: "report", path: matchedDocs[0].path };
    if (docReports[0]) return { kind: "report", path: docReports[0].path };
    if (screenshotReports.length > 0) return { kind: "screenshots" };
    return null;
  }, [selection, artifacts, docReports, matchedDocs, screenshotReports]);

  const selectedArtifact =
    resolved?.kind === "artifact" ? artifacts.find((a) => a.id === resolved.id) ?? null : null;
  const selectedReport =
    resolved?.kind === "report" ? docReports.find((r) => r.path === resolved.path) ?? null : null;

  useEffect(() => {
    if (!selectedArtifact || mode !== "diff") return;
    let cancelled = false;
    api
      .diff(roomId, selectedArtifact.artifactKey)
      .then((res) => {
        if (!cancelled) setDiff(res);
      })
      .catch(() => {
        if (!cancelled) setDiff(null);
      });
    return () => {
      cancelled = true;
    };
  }, [roomId, selectedArtifact?.artifactKey, selectedArtifact?.version, mode]);

  useEffect(() => {
    if (!selectedReport || selectedReport.kind === "html" || selectedReport.kind === "image") {
      setReportText(null);
      setReportTextError(null);
      setReportTextLoading(false);
      return;
    }
    if (selectedReport.sizeBytes > MAX_INLINE_TEXT_REPORT_BYTES) {
      setReportText(null);
      setReportTextLoading(false);
      setReportTextError(
        `File exceeds ${formatBytes(MAX_INLINE_TEXT_REPORT_BYTES)} inline preview limit (${formatBytes(selectedReport.sizeBytes)}). Open Full Tab or Download to inspect.`
      );
      return;
    }

    const controller = new AbortController();
    setReportTextLoading(true);
    setReportTextError(null);
    fetch(selectedReport.rawUrl, { signal: controller.signal })
      .then(async (res) => {
        if (!res.ok) throw new Error(`${res.status} ${res.statusText}`);
        const text = await res.text();
        if (controller.signal.aborted) return;
        if (selectedReport.kind === "json") {
          try {
            setReportText(JSON.stringify(JSON.parse(text), null, 2));
            return;
          } catch {
            // show raw text when JSON has trailing content
          }
        }
        setReportText(text);
      })
      .catch((err) => {
        if (!controller.signal.aborted) {
          setReportText(null);
          setReportTextError(err instanceof Error ? err.message : "Failed to load report file");
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) {
          setReportTextLoading(false);
        }
      });

    return () => controller.abort();
  }, [selectedReport]);

  const screenshotGroups = useMemo(() => {
    const groups = new Map<string, WorkspaceReportFile[]>();
    for (const img of screenshotReports) {
      const list = groups.get(img.dir) ?? [];
      list.push(img);
      groups.set(img.dir, list);
    }
    return Array.from(groups.entries());
  }, [screenshotReports]);

  if (!resolved) {
    return (
      <div className="p-8 text-center space-y-2">
        <div className="text-[13px] text-[var(--fg-muted)]">
          {reportsLoading ? "Scanning room artifacts and workspace reports..." : "No artifacts or workspace reports found yet."}
        </div>
        {reportsError ? (
          <div className="text-[11.5px] font-mono text-[var(--status-fail-fg)]">{reportsError}</div>
        ) : null}
        <button
          type="button"
          onClick={() => fetchReports()}
          className="inline-flex items-center gap-1.5 px-3 min-h-[32px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[12px] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] cursor-pointer"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${reportsLoading ? "animate-spin" : ""}`} />
          Rescan Workspace
        </button>
      </div>
    );
  }

  const exportBase = selectedArtifact
    ? `/api/rooms/${encodeURIComponent(roomId)}/artifacts/${encodeURIComponent(selectedArtifact.artifactKey)}/export`
    : "";

  return (
    <div className="flex-1 flex flex-col lg:flex-row min-w-0 min-h-0">
      {/* Desktop Left Rail: Room Artifacts + Workspace Reports */}
      <div className="hidden lg:flex lg:flex-col w-72 shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] overflow-y-auto p-2.5 space-y-4">
        <div className="space-y-1">
          <div className="px-1.5 flex items-center justify-between text-[10.5px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
            <span>Room Artifacts ({artifacts.length})</span>
          </div>
          {artifacts.length === 0 ? (
            <div className="px-2 py-2 text-[11.5px] text-[var(--fg-tertiary)]">None recorded in DB yet</div>
          ) : (
            artifacts.map((art) => {
              const active = resolved.kind === "artifact" && resolved.id === art.id;
              return (
                <button
                  key={art.id}
                  type="button"
                  onClick={() => setSelection({ kind: "artifact", id: art.id })}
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
            })
          )}
        </div>

        <div className="space-y-1.5">
          <div className="px-1.5 flex items-center justify-between gap-2 text-[10.5px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
            <span className="inline-flex items-center gap-1">
              <FolderOpen className="w-3 h-3" />
              Workspace Reports ({docReports.length})
            </span>
            <button
              type="button"
              onClick={() => fetchReports()}
              title="Refresh workspace reports"
              className="p-1 rounded hover:bg-[var(--surface-t2)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer"
            >
              <RefreshCw className={`w-3 h-3 ${reportsLoading ? "animate-spin" : ""}`} />
            </button>
          </div>

          {reportsError ? (
            <div className="px-2 py-1 text-[11px] font-mono text-[var(--status-fail-fg)]">{reportsError}</div>
          ) : null}

          {visibleDocs.length === 0 && screenshotReports.length === 0 ? (
            <div className="px-2 py-1.5 text-[11.5px] text-[var(--fg-tertiary)]">
              No files in docs/reports or .ao/reports
            </div>
          ) : null}

          {visibleDocs.map((rep) => {
            const active = resolved.kind === "report" && resolved.path === rep.path;
            return (
              <button
                key={rep.path}
                type="button"
                onClick={() => setSelection({ kind: "report", path: rep.path })}
                className={`w-full text-left px-2.5 py-2 rounded-md border text-[12px] cursor-pointer ${
                  active
                    ? "border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--elev-raised)]"
                    : "border-transparent hover:bg-[var(--surface-t2)] text-[var(--fg-secondary)]"
                }`}
              >
                <div className="flex items-center justify-between gap-1.5 min-w-0">
                  <span className="font-mono text-[11.5px] truncate">{rep.name}</span>
                  {rep.matchedRoom ? (
                    <span className="px-1.5 py-0.5 rounded bg-[var(--accent-subtle)] text-[9.5px] font-mono text-[var(--accent-bright)] shrink-0">
                      room
                    </span>
                  ) : null}
                </div>
                <div className="mt-0.5 flex items-center gap-1.5 text-[10.5px] font-mono text-[var(--fg-muted)]">
                  <span>{rep.kind}</span>
                  <span>·</span>
                  <span>{formatBytes(rep.sizeBytes)}</span>
                  <span>·</span>
                  <span>{rep.source}</span>
                </div>
              </button>
            );
          })}

          {screenshotReports.length > 0 ? (
            <button
              type="button"
              onClick={() => setSelection({ kind: "screenshots" })}
              className={`w-full text-left px-2.5 py-2 rounded-md border text-[12px] cursor-pointer ${
                resolved.kind === "screenshots"
                  ? "border-[var(--border-default)] bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--elev-raised)]"
                  : "border-transparent hover:bg-[var(--surface-t2)] text-[var(--fg-secondary)]"
              }`}
            >
              <div className="flex items-center gap-1.5 font-mono text-[11.5px]">
                <Images className="w-3.5 h-3.5 text-[var(--accent-hover)] shrink-0" />
                <span>Screenshots ({screenshotReports.length})</span>
              </div>
              <div className="mt-0.5 text-[10.5px] font-mono text-[var(--fg-muted)]">
                {screenshotGroups.length} folder(s)
              </div>
            </button>
          ) : null}

          {matchedDocs.length > 0 && otherDocsCount > 0 ? (
            <button
              type="button"
              onClick={() => setShowAllRepoReports((v) => !v)}
              className="w-full px-2.5 py-1.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[11px] font-mono text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer"
            >
              {showAllRepoReports ? "Hide other repo reports" : `All repo reports (+${otherDocsCount})`}
            </button>
          ) : null}
        </div>
      </div>

      {/* Mobile / Tablet Horizontal Pill Strip */}
      <div className="flex lg:hidden items-center gap-1.5 overflow-x-auto no-scrollbar px-3 py-2 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] shrink-0">
        {artifacts.map((art) => {
          const active = resolved.kind === "artifact" && resolved.id === art.id;
          return (
            <button
              key={art.id}
              type="button"
              onClick={() => setSelection({ kind: "artifact", id: art.id })}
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

        {visibleDocs.map((rep) => {
          const active = resolved.kind === "report" && resolved.path === rep.path;
          return (
            <button
              key={rep.path}
              type="button"
              onClick={() => setSelection({ kind: "report", path: rep.path })}
              className={`px-3 min-h-[32px] rounded-full border font-mono text-[11px] whitespace-nowrap cursor-pointer shrink-0 ${
                active
                  ? "border-[var(--accent-border)] bg-[var(--accent-subtle)] text-[var(--fg-strong)]"
                  : "border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[var(--fg-secondary)]"
              }`}
            >
              {rep.name}
            </button>
          );
        })}

        {screenshotReports.length > 0 ? (
          <button
            type="button"
            onClick={() => setSelection({ kind: "screenshots" })}
            className={`inline-flex items-center gap-1 px-3 min-h-[32px] rounded-full border font-mono text-[11px] whitespace-nowrap cursor-pointer shrink-0 ${
              resolved.kind === "screenshots"
                ? "border-[var(--accent-border)] bg-[var(--accent-subtle)] text-[var(--fg-strong)]"
                : "border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[var(--fg-secondary)]"
            }`}
          >
            <Images className="w-3 h-3" />
            Shots ({screenshotReports.length})
          </button>
        ) : null}

        {matchedDocs.length > 0 && otherDocsCount > 0 ? (
          <button
            type="button"
            onClick={() => setShowAllRepoReports((v) => !v)}
            className="px-2.5 min-h-[32px] rounded-full border border-[var(--border-subtle)] bg-[var(--bg-elevated)] font-mono text-[10.5px] text-[var(--fg-secondary)] whitespace-nowrap cursor-pointer shrink-0"
          >
            {showAllRepoReports ? "Matched only" : `+${otherDocsCount} repo`}
          </button>
        ) : null}
      </div>

      {/* Main Viewer Pane */}
      {selectedArtifact ? (
        <div className="flex-1 flex flex-col min-w-0 min-h-0">
          <div className="px-3 sm:px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col sm:flex-row sm:items-center justify-between gap-2 shrink-0">
            <div className="min-w-0">
              <div className="text-[13px] font-semibold text-[var(--fg-strong)] truncate">
                {selectedArtifact.title || selectedArtifact.artifactKey}
              </div>
              <div className="text-[11px] font-mono text-[var(--fg-muted)] truncate">
                {selectedArtifact.artifactKey} v{selectedArtifact.version}
                {selectedArtifact.changeNote ? ` · ${selectedArtifact.changeNote}` : ""}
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
                href={`${exportBase}?format=md&version=${selectedArtifact.version}`}
                className="inline-flex items-center gap-1 px-2.5 min-h-[32px] rounded-md border border-[var(--border-subtle)] text-[11.5px] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
              >
                <Download className="w-3.5 h-3.5" />
                .md
              </a>
              <a
                href={`${exportBase}?format=html&version=${selectedArtifact.version}`}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 px-2.5 min-h-[32px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)]"
              >
                <ExternalLink className="w-3.5 h-3.5" />
                View Report
              </a>
            </div>
          </div>

          {mode === "preview" && selectedArtifact.format === "html" ? (
            <iframe
              key={`${selectedArtifact.id}-${selectedArtifact.version}`}
              src={`${exportBase}?format=html&version=${selectedArtifact.version}`}
              title={selectedArtifact.title || selectedArtifact.artifactKey}
              className="flex-1 w-full min-h-[420px] border-0 bg-[#111]"
            />
          ) : (
            <div className="flex-1 overflow-y-auto p-3 sm:p-5">
              {mode === "preview" ? (
                <div className="mx-auto max-w-4xl">
                  <RichText content={selectedArtifact.contentMd} />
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
                        {diff.rows.map((row, idx) => {
                          if (row.type === "replace") {
                            return (
                              <React.Fragment key={idx}>
                                <div className="px-3 py-0.5 flex gap-3 whitespace-pre bg-[var(--diff-del-bg)] text-[var(--diff-del-fg)]">
                                  <span className="w-7 text-right text-[var(--fg-muted)] select-none shrink-0">
                                    {row.leftLine > 0 ? row.leftLine : ""}
                                  </span>
                                  <span className="w-7 text-right text-[var(--fg-muted)] select-none shrink-0" />
                                  <span className="w-3 select-none shrink-0">-</span>
                                  <span>{row.leftText}</span>
                                </div>
                                <div className="px-3 py-0.5 flex gap-3 whitespace-pre bg-[var(--diff-add-bg)] text-[var(--diff-add-fg)]">
                                  <span className="w-7 text-right text-[var(--fg-muted)] select-none shrink-0" />
                                  <span className="w-7 text-right text-[var(--fg-muted)] select-none shrink-0">
                                    {row.rightLine > 0 ? row.rightLine : ""}
                                  </span>
                                  <span className="w-3 select-none shrink-0">+</span>
                                  <span>{row.rightText}</span>
                                </div>
                              </React.Fragment>
                            );
                          }
                          const isAdd = row.type === "insert" || row.type === "add";
                          const isDel = row.type === "delete" || row.type === "del";
                          return (
                            <div
                              key={idx}
                              className={`px-3 py-0.5 flex gap-3 whitespace-pre ${
                                isAdd
                                  ? "bg-[var(--diff-add-bg)] text-[var(--diff-add-fg)]"
                                  : isDel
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
                              <span className="w-3 select-none shrink-0">{isAdd ? "+" : isDel ? "-" : " "}</span>
                              <span>{isDel ? row.leftText : row.rightText}</span>
                            </div>
                          );
                        })}
                      </div>
                    </>
                  ) : (
                    <div className="text-[12px] text-[var(--fg-muted)]">Loading diff...</div>
                  )}
                </div>
              )}
            </div>
          )}
        </div>
      ) : selectedReport ? (
        <div className="flex-1 flex flex-col min-w-0 min-h-0">
          <div className="px-3 sm:px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col sm:flex-row sm:items-center justify-between gap-2 shrink-0">
            <div className="min-w-0">
              <div className="flex items-center gap-2 min-w-0">
                <span className="text-[13px] font-semibold text-[var(--fg-strong)] truncate">
                  {selectedReport.name}
                </span>
                <span className="px-1.5 py-0.5 rounded bg-[var(--surface-t2)] border border-[var(--border-subtle)] text-[10px] font-mono text-[var(--fg-secondary)] shrink-0">
                  {selectedReport.source}
                </span>
                <span className="text-[11px] font-mono text-[var(--fg-muted)] shrink-0">
                  {formatBytes(selectedReport.sizeBytes)}
                </span>
              </div>
              <div className="text-[11px] font-mono text-[var(--fg-muted)] truncate">{selectedReport.path}</div>
            </div>

            <div className="flex flex-wrap items-center gap-1.5 shrink-0">
              <a
                href={selectedReport.rawUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 px-2.5 min-h-[32px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)]"
              >
                <ExternalLink className="w-3.5 h-3.5" />
                Open Full Tab
              </a>
              <a
                href={`${selectedReport.rawUrl}?download=1`}
                className="inline-flex items-center gap-1 px-2.5 min-h-[32px] rounded-md border border-[var(--border-subtle)] text-[11.5px] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
              >
                <Download className="w-3.5 h-3.5" />
                Download
              </a>
            </div>
          </div>

          {selectedReport.kind === "html" ? (
            <iframe
              key={selectedReport.path}
              src={selectedReport.rawUrl}
              title={selectedReport.name}
              className="flex-1 w-full min-h-[420px] border-0 bg-[#111]"
            />
          ) : (
            <div className="flex-1 overflow-y-auto p-3 sm:p-5">
              {reportTextLoading ? (
                <div className="text-[12px] font-mono text-[var(--fg-muted)]">Loading report content...</div>
              ) : reportTextError ? (
                <div className="wm-gov-card p-4 space-y-2 text-[12px] font-mono text-[var(--status-warn-fg)]">
                  <div>{reportTextError}</div>
                </div>
              ) : selectedReport.kind === "markdown" ? (
                <div className="mx-auto max-w-4xl">
                  <RichText content={reportText ?? ""} />
                </div>
              ) : (
                <pre className="mx-auto max-w-4xl rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] p-3.5 overflow-x-auto text-[12px] leading-relaxed font-mono text-[var(--fg-prose)]">
                  {reportText ?? ""}
                </pre>
              )}
            </div>
          )}
        </div>
      ) : (
        <div className="flex-1 flex flex-col min-w-0 min-h-0">
          <div className="px-3 sm:px-4 py-2.5 border-b border-[var(--border-subtle)] bg-[var(--bg-surface)] flex items-center justify-between gap-2 shrink-0">
            <div className="flex items-center gap-2 min-w-0">
              <Images className="w-4 h-4 text-[var(--accent-hover)] shrink-0" />
              <span className="text-[13px] font-semibold text-[var(--fg-strong)]">
                Workspace Screenshots ({screenshotReports.length})
              </span>
            </div>
            <button
              type="button"
              onClick={() => fetchReports()}
              className="inline-flex items-center gap-1.5 px-2.5 min-h-[30px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] cursor-pointer"
            >
              <RefreshCw className={`w-3 h-3 ${reportsLoading ? "animate-spin" : ""}`} />
              Refresh
            </button>
          </div>

          <div className="flex-1 overflow-y-auto p-3 sm:p-5 space-y-6">
            {screenshotGroups.map(([dir, imgs]) => (
              <div key={dir} className="space-y-2.5">
                <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">{dir}</div>
                <div className="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-3 gap-3">
                  {imgs.map((img) => (
                    <a
                      key={img.path}
                      href={img.rawUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="wm-gov-card group block hover:border-[var(--border-strong)] transition-colors"
                    >
                      <div className="h-48 bg-[var(--bg-inset)] border-b border-[var(--border-subtle)] flex items-center justify-center overflow-hidden p-1">
                        <img
                          src={img.rawUrl}
                          alt={img.name}
                          loading="lazy"
                          className="max-h-full max-w-full object-contain"
                        />
                      </div>
                      <div className="px-3 py-2 flex items-center justify-between gap-2 text-[11px] font-mono">
                        <span className="text-[var(--fg-primary)] truncate group-hover:text-[var(--fg-strong)]">
                          {img.name}
                        </span>
                        <span className="text-[var(--fg-muted)] shrink-0">{formatBytes(img.sizeBytes)}</span>
                      </div>
                    </a>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
};
