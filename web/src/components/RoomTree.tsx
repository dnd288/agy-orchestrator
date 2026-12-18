import React from "react";
import { FolderGit2, Plus, Trash2 } from "lucide-react";
import type { Room } from "../types";
import { formatTimeShort, statusDotClass, statusLabel } from "../lib/format";

export const RoomTree: React.FC<{
  rooms: Room[];
  selectedRoomId: string | null;
  onSelect: (id: string) => void;
  onDelete: (id: string) => void;
  onNewRoom: () => void;
}> = ({ rooms, selectedRoomId, onSelect, onDelete, onNewRoom }) => {
  const sorted = [...rooms].sort((a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime());

  return (
    <aside className="w-[264px] shrink-0 border-r border-[var(--border-subtle)] bg-[var(--bg-surface)] flex flex-col min-h-0">
      <div className="px-3 py-2.5 border-b border-[var(--border-subtle)] flex items-center justify-between">
        <span className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-tertiary)]">
          Rooms ({sorted.length})
        </span>
        <button
          type="button"
          onClick={onNewRoom}
          className="inline-flex items-center gap-1 px-2 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-elevated)] text-[11.5px] text-[var(--fg-primary)] hover:bg-[var(--bg-surface-hover)] cursor-pointer"
        >
          <Plus className="w-3 h-3" />
          New Run
        </button>
      </div>

      <div className="flex-1 overflow-y-auto p-1.5 space-y-0.5">
        {sorted.length === 0 ? (
          <div className="px-3 py-6 text-center text-[12px] text-[var(--fg-tertiary)]">
            No rooms yet. Launch a playbook to start a controlled run.
          </div>
        ) : (
          sorted.map((rm) => {
            const active = rm.id === selectedRoomId;
            return (
              <div
                key={rm.id}
                onClick={() => onSelect(rm.id)}
                className={`group relative rounded-md px-2.5 py-2 cursor-pointer transition-colors border ${
                  active
                    ? "bg-[var(--bg-surface-active)] border-[var(--border-default)]"
                    : "bg-transparent border-transparent hover:bg-[var(--bg-surface-hover)]"
                }`}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${statusDotClass(rm.status)}`} />
                    <span className="text-[12.5px] font-medium text-[var(--fg-primary)] truncate">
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
                    className="opacity-0 group-hover:opacity-100 p-1 rounded hover:bg-[var(--bg-inset)] text-[var(--fg-tertiary)] hover:text-[var(--status-fail)] transition-opacity cursor-pointer"
                  >
                    <Trash2 className="w-3 h-3" />
                  </button>
                </div>

                <div className="mt-1 flex items-center justify-between gap-2 text-[11px] font-mono text-[var(--fg-tertiary)]">
                  <span className="truncate">{rm.playbookId}</span>
                  <span className="shrink-0">{formatTimeShort(rm.updatedAt)}</span>
                </div>

                <div className="mt-1 flex items-center gap-2 text-[10.5px] font-mono text-[var(--fg-muted)]">
                  <span>{statusLabel(rm.status)}</span>
                  <span>·</span>
                  <span className="inline-flex items-center gap-1 truncate">
                    <FolderGit2 className="w-3 h-3" />
                    {rm.workspaceMode}
                  </span>
                </div>
              </div>
            );
          })
        )}
      </div>
    </aside>
  );
};
