import React, { useMemo, useState } from "react";
import { FolderGit2, Plus, Search, Trash2, X } from "lucide-react";
import type { Room } from "../types";
import { formatTimeShort, statusDotClass, statusLabel } from "../lib/format";

export const RoomTree: React.FC<{
  rooms: Room[];
  selectedRoomId: string | null;
  onSelect: (id: string) => void;
  onDelete: (id: string) => void;
  onNewRoom: () => void;
  mobileOpen?: boolean;
  onCloseMobile?: () => void;
}> = ({ rooms, selectedRoomId, onSelect, onDelete, onNewRoom, mobileOpen = false, onCloseMobile }) => {
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<"all" | "active" | "hitl">("all");

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return [...rooms]
      .sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime())
      .filter((rm) => {
        if (filter === "active" && rm.status !== "RUNNING" && rm.status !== "WATCHING") return false;
        if (filter === "hitl" && rm.status !== "WAITING_HITL") return false;
        if (!q) return true;
        return (
          rm.title.toLowerCase().includes(q) ||
          rm.playbookId.toLowerCase().includes(q) ||
          (rm.branchName || "").toLowerCase().includes(q)
        );
      });
  }, [rooms, query, filter]);

  const panelContent = (isDrawer: boolean) => (
    <div className="flex flex-col flex-1 min-h-0">
      <div className="px-3 py-2.5 border-b border-[var(--border-subtle)] space-y-2">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
            Rooms ({rooms.length})
          </span>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={() => {
                onNewRoom();
                onCloseMobile?.();
              }}
              className="inline-flex items-center gap-1 px-2.5 py-1 min-h-[30px] rounded-md border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] cursor-pointer"
            >
              <Plus className="w-3 h-3" />
              New Run
            </button>
            {isDrawer && onCloseMobile ? (
              <button
                type="button"
                aria-label="Close rooms drawer"
                onClick={onCloseMobile}
                className="inline-flex items-center justify-center w-9 h-9 rounded-md border border-[var(--border-subtle)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] hover:bg-[var(--bg-surface-hover)] cursor-pointer"
              >
                <X className="w-4 h-4" />
              </button>
            ) : null}
          </div>
        </div>

        <div className="relative flex items-center">
          <Search className="w-3.5 h-3.5 text-[var(--fg-muted)] absolute left-2.5 pointer-events-none" />
          <input
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Filter rooms..."
            className="w-full h-8 pl-8 pr-2.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[12px] text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)]"
          />
        </div>

        <div className="flex items-center gap-1">
          {(
            [
              { id: "all", label: "All" },
              { id: "active", label: "Active" },
              { id: "hitl", label: "HITL" },
            ] as const
          ).map((f) => (
            <button
              key={f.id}
              type="button"
              onClick={() => setFilter(f.id)}
              className={`px-2.5 h-6 rounded-full text-[11px] font-medium border transition-colors cursor-pointer ${
                filter === f.id
                  ? "bg-[var(--accent-subtle)] border-[var(--accent-border)] text-[var(--fg-strong)]"
                  : "bg-[var(--surface-t1)] border-[var(--border-subtle)] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
              }`}
            >
              {f.label}
            </button>
          ))}
        </div>
      </div>

      <div className="flex-1 overflow-y-auto p-2 space-y-1">
        {filtered.length === 0 ? (
          <div className="px-3 py-8 text-center text-[12px] text-[var(--fg-muted)]">
            {rooms.length === 0
              ? "No rooms yet. Launch a playbook to start a controlled run."
              : "No rooms match the current filter."}
          </div>
        ) : (
          filtered.map((rm) => {
            const active = rm.id === selectedRoomId;
            return (
              <div
                key={rm.id}
                onClick={() => {
                  onSelect(rm.id);
                  onCloseMobile?.();
                }}
                className={`group relative rounded-md px-2.5 py-2 cursor-pointer transition-colors border ${
                  active
                    ? "bg-[var(--bg-elevated)] border-[var(--border-default)] shadow-[var(--elev-raised)]"
                    : "bg-transparent border-transparent hover:bg-[var(--surface-t2)]"
                }`}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-start gap-2 min-w-0">
                    <span className={`w-1.5 h-1.5 rounded-full shrink-0 mt-1.5 ${statusDotClass(rm.status)}`} />
                    <span className="text-[12.5px] font-medium text-[var(--fg-strong)] leading-snug line-clamp-2">
                      {rm.title}
                    </span>
                  </div>
                  <button
                    type="button"
                    title="Delete room"
                    onClick={(e) => {
                      e.stopPropagation();
                      onDelete(rm.id);
                    }}
                    className="opacity-100 lg:opacity-0 lg:group-hover:opacity-100 p-1.5 -m-1 rounded hover:bg-[var(--bg-inset)] text-[var(--fg-muted)] hover:text-[var(--status-fail-fg)] transition-opacity cursor-pointer shrink-0"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>

                <div className="mt-1.5 pl-3.5 flex items-center justify-between gap-2 text-[11px] font-mono text-[var(--fg-secondary)]">
                  <span className="truncate">{rm.playbookId}</span>
                  <span className="shrink-0 text-[var(--fg-muted)]">{formatTimeShort(rm.updatedAt)}</span>
                </div>

                <div className="mt-1 pl-3.5 flex items-center gap-2 text-[10.5px] font-mono text-[var(--fg-muted)]">
                  <span>{statusLabel(rm.status)}</span>
                  <span>·</span>
                  <span className="inline-flex items-center gap-1 truncate">
                    <FolderGit2 className="w-3 h-3 shrink-0" />
                    {rm.workspaceMode}
                  </span>
                </div>
              </div>
            );
          })
        )}
      </div>
    </div>
  );

  return (
    <>
      <aside className="hidden lg:flex w-[264px] shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] flex-col min-h-0">
        {panelContent(false)}
      </aside>

      {mobileOpen ? (
        <div className="fixed inset-0 z-50 lg:hidden flex">
          <div
            className="fixed inset-0 bg-black/75 backdrop-blur-[2px]"
            onClick={onCloseMobile}
            aria-hidden="true"
          />
          <aside className="relative z-10 w-[min(310px,86vw)] max-w-full h-full border-r border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-modal)] flex flex-col min-h-0">
            {panelContent(true)}
          </aside>
        </div>
      ) : null}
    </>
  );
};
