import React, { useMemo } from "react";
import {
  Background,
  Controls,
  Handle,
  MiniMap,
  Position,
  ReactFlow,
  type Edge,
  type Node,
  type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import { Bot, Cpu, GitBranch, Lock, PauseCircle, ShieldCheck, Terminal } from "lucide-react";
import type { Playbook } from "../types";
import {
  buildPlaybookFlowGraph,
  NODE_HEIGHT,
  NODE_WIDTH,
  type PlaybookGraphMode,
  type PlaybookGraphNodeData,
} from "../lib/playbookGraph";
import { shortModelName } from "./IdentityBadges";

function stageKindIcon(kind?: string) {
  switch (kind) {
    case "command_gate":
      return <Terminal className="w-3.5 h-3.5 text-[var(--fg-secondary)]" />;
    case "decision_gate":
      return <GitBranch className="w-3.5 h-3.5 text-[var(--status-running)]" />;
    case "hitl_gate":
      return <PauseCircle className="w-3.5 h-3.5 text-[var(--status-warn)]" />;
    case "review_loop":
      return <ShieldCheck className="w-3.5 h-3.5 text-[var(--status-warn)]" />;
    case "supervisor":
      return <Bot className="w-3.5 h-3.5 text-[var(--accent-hover)]" />;
    default:
      return <Cpu className="w-3.5 h-3.5 text-[var(--fg-secondary)]" />;
  }
}

function kindShortLabel(kind?: string, podMode?: string): string {
  if (kind === "pod") return `POD · ${podMode || "single"}`;
  if (!kind) return "POD";
  return kind.replace("_", " ").toUpperCase();
}

const StageNode: React.FC<NodeProps<Node<PlaybookGraphNodeData>>> = ({ data, selected }) => {
  return (
    <div
      style={{ width: NODE_WIDTH, minHeight: NODE_HEIGHT }}
      className={`wm-flow-node rounded-lg border bg-[var(--bg-surface)] px-3 py-2.5 flex flex-col justify-between ${
        selected
          ? "border-[var(--accent)] shadow-[0_0_0_1px_var(--accent)] bg-[var(--bg-elevated)]"
          : "border-[var(--border-default)] hover:border-[var(--border-strong)]"
      }`}
    >
      <Handle type="target" position={Position.Left} />
      <Handle type="source" position={Position.Right} />

      <div>
        <div className="flex items-center justify-between gap-2">
          <span className="inline-flex items-center gap-1.5 text-[10px] font-mono tracking-wider text-[var(--fg-tertiary)] uppercase">
            {stageKindIcon(data.kind)}
            {kindShortLabel(data.kind, data.podMode)}
          </span>
          {data.workspace ? (
            <span className="text-[10px] font-mono text-[var(--fg-tertiary)]">{data.workspace}</span>
          ) : null}
        </div>

        <div className="mt-1 text-[13px] font-semibold text-[var(--fg-strong)] leading-snug truncate">
          {data.title}
        </div>

        <div className="mt-1 text-[11px] font-mono text-[var(--fg-secondary)] truncate">
          {data.roleId ? `@${data.roleId}` : data.stageId}
          {data.model ? ` · ${shortModelName(data.model)}` : ""}
          {data.effort ? ` (${data.effort})` : ""}
        </div>
      </div>

      <div className="mt-2 pt-1.5 border-t border-[var(--border-subtle)] flex items-center justify-between gap-1.5">
        <div className="flex flex-wrap gap-1">
          {(data.guardrailBadges ?? []).slice(0, 4).map((b) => (
            <span
              key={b}
              className={`px-1.5 py-0.5 rounded text-[9.5px] font-mono border ${
                b === "RO"
                  ? "border-[var(--status-warn-border)] text-[var(--status-warn)] bg-[var(--status-warn-bg)]"
                  : "border-[var(--border-subtle)] text-[var(--fg-secondary)] bg-[var(--bg-inset)]"
              }`}
            >
              {b}
            </span>
          ))}
        </div>
        {data.producesArtifact ? (
          <span className="text-[9.5px] font-mono text-[var(--fg-tertiary)] truncate max-w-[90px]">
            → {data.producesArtifact}
          </span>
        ) : null}
      </div>
    </div>
  );
};

const RoleNode: React.FC<NodeProps<Node<PlaybookGraphNodeData>>> = ({ data, selected }) => {
  return (
    <div
      style={{ width: NODE_WIDTH, minHeight: NODE_HEIGHT }}
      className={`wm-flow-node rounded-lg border bg-[var(--bg-surface)] px-3 py-2.5 flex flex-col justify-between ${
        selected
          ? "border-[var(--accent)] shadow-[0_0_0_1px_var(--accent)] bg-[var(--bg-elevated)]"
          : "border-[var(--border-default)] hover:border-[var(--border-strong)]"
      }`}
    >
      <Handle type="target" position={Position.Left} />
      <Handle type="source" position={Position.Right} />

      <div>
        <div className="flex items-center justify-between gap-2">
          <span className="text-[10px] font-mono text-[var(--fg-tertiary)] truncate">
            {data.archetype || "custom role"}
          </span>
          {data.readOnly ? (
            <span className="inline-flex items-center gap-0.5 text-[10px] font-mono text-[var(--status-warn)]">
              <Lock className="w-2.5 h-2.5" /> RO
            </span>
          ) : null}
        </div>

        <div className="mt-1 text-[13px] font-semibold text-[var(--fg-strong)] truncate">{data.title}</div>

        <div className="mt-1 text-[11px] font-mono text-[var(--fg-secondary)] truncate">
          {data.mention || `@${data.roleId}`} · {shortModelName(data.model)}
          {data.effort ? ` (${data.effort})` : ""}
        </div>
      </div>

      <div className="mt-2 pt-1.5 border-t border-[var(--border-subtle)] flex items-center justify-between gap-1.5">
        <div className="flex flex-wrap gap-1">
          {(data.guardrailBadges ?? []).slice(0, 4).map((b) => (
            <span
              key={b}
              className="px-1.5 py-0.5 rounded text-[9.5px] font-mono border border-[var(--border-subtle)] text-[var(--fg-secondary)] bg-[var(--bg-inset)]"
            >
              {b}
            </span>
          ))}
        </div>
        {(data.skillsCount ?? 0) > 0 ? (
          <span className="text-[10px] font-mono text-[var(--fg-tertiary)]">{data.skillsCount} skills</span>
        ) : null}
      </div>
    </div>
  );
};

const nodeTypes = {
  stageNode: StageNode,
  roleNode: RoleNode,
};

export interface CanvasSelection {
  stageId?: string;
  roleId?: string;
}

export const PlaybookFlowCanvas: React.FC<{
  playbook: Playbook;
  mode: PlaybookGraphMode;
  onModeChange: (mode: PlaybookGraphMode) => void;
  selection: CanvasSelection | null;
  onSelect: (sel: CanvasSelection | null) => void;
}> = ({ playbook, mode, onModeChange, selection, onSelect }) => {
  const graph = useMemo(() => buildPlaybookFlowGraph(playbook, mode), [playbook, mode]);

  const rfNodes = useMemo<Node<PlaybookGraphNodeData>[]>(
    () =>
      graph.nodes.map((n) => ({
        id: n.id,
        type: n.type,
        position: n.position,
        data: n.data,
        selected:
          (selection?.stageId && n.data.stageId === selection.stageId) ||
          (!selection?.stageId && Boolean(selection?.roleId) && n.data.roleId === selection?.roleId),
      })),
    [graph.nodes, selection]
  );

  const rfEdges = useMemo<Edge[]>(
    () =>
      graph.edges.map((e) => ({
        id: e.id,
        source: e.source,
        target: e.target,
        label: e.label,
        animated: e.animated,
        style: e.style as React.CSSProperties,
        labelStyle: e.labelStyle as React.CSSProperties,
        labelBgStyle: e.labelBgStyle as React.CSSProperties,
      })),
    [graph.edges]
  );

  return (
    <div className="wm-flow-canvas relative flex-1 min-h-0 h-full">
      <div className="absolute top-3 left-3 z-10 flex items-center gap-1 rounded-md border border-[var(--border-default)] bg-[var(--bg-surface)] p-0.5 shadow-[var(--shadow-popover)]">
        <button
          type="button"
          onClick={() => onModeChange("workflow")}
          className={`px-2.5 py-1 rounded text-[11.5px] font-medium cursor-pointer ${
            mode === "workflow"
              ? "bg-[var(--bg-surface-active)] text-[var(--fg-strong)]"
              : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
          }`}
        >
          Workflow DAG
        </button>
        <button
          type="button"
          onClick={() => onModeChange("roles")}
          className={`px-2.5 py-1 rounded text-[11.5px] font-medium cursor-pointer ${
            mode === "roles"
              ? "bg-[var(--bg-surface-active)] text-[var(--fg-strong)]"
              : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
          }`}
        >
          Role Topology
        </button>
      </div>

      <ReactFlow
        nodes={rfNodes}
        edges={rfEdges}
        nodeTypes={nodeTypes}
        fitView
        fitViewOptions={{ padding: 0.24 }}
        nodesDraggable={false}
        nodesConnectable={false}
        onNodeClick={(_evt, node) => {
          onSelect({
            stageId: node.data.stageId,
            roleId: node.data.roleId,
          });
        }}
        onPaneClick={() => onSelect(null)}
        proOptions={{ hideAttribution: true }}
      >
        <Background color="rgba(255,255,255,0.06)" gap={20} size={1} />
        <Controls showInteractive={false} />
        <MiniMap
          pannable
          zoomable
          nodeColor={() => "#1e2026"}
          maskColor="rgba(11, 12, 14, 0.72)"
        />
      </ReactFlow>
    </div>
  );
};
