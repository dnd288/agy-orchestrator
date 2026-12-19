import type { Playbook, PlaybookRole, PlaybookStage, PodGuardrails, RoleOrchestratorConfig, WatchConfig, WatchCursor } from "../types";
import { isOrchestratorRole } from "./orchestratorPresets";

export type PlaybookGraphMode = "workflow" | "roles";

export interface PlaybookGraphNodeData extends Record<string, unknown> {
  mode: PlaybookGraphMode;
  stageId?: string;
  kind?: string;
  title: string;
  roleId?: string;
  roleLabel?: string;
  mention?: string;
  archetype?: string;
  model?: string;
  effort?: string;
  orchestrator?: RoleOrchestratorConfig;
  podMode?: string;
  teamworkIntegrity?: string;
  workspace?: string;
  workerRoles?: string[];
  guardrailBadges: string[];
  readOnly?: boolean;
  skillsCount?: number;
  producesArtifact?: string;
  watch?: WatchConfig;
  watchCursor?: WatchCursor;
  onTriggerWatch?: (stageId: string) => void;
}

export interface PlaybookGraphNode {
  id: string;
  type: "stageNode" | "roleNode" | "watchNode";
  position: { x: number; y: number };
  data: PlaybookGraphNodeData;
}

export interface PlaybookGraphEdge {
  id: string;
  source: string;
  target: string;
  label?: string;
  animated?: boolean;
  variant?: "normal" | "pass" | "fail" | "loop" | "collab";
  style?: Record<string, string | number>;
  labelStyle?: Record<string, string | number>;
  labelBgStyle?: Record<string, string | number>;
}

export interface PlaybookGraphResult {
  mode: PlaybookGraphMode;
  nodes: PlaybookGraphNode[];
  edges: PlaybookGraphEdge[];
}

export const NODE_WIDTH = 248;
export const NODE_HEIGHT = 128;
const COL_GAP = 84;
const ROW_GAP = 42;
const MARGIN_X = 32;
const MARGIN_Y = 32;

export function extractGuardrailBadges(
  guardrails?: PodGuardrails,
  role?: PlaybookRole,
  stageKind?: string,
  podMode?: string
): string[] {
  const badges: string[] = [];
  const push = (tag: string) => {
    if (!badges.includes(tag) && badges.length < 4) {
      badges.push(tag);
    }
  };
  if (guardrails?.readOnly || role?.readOnly || stageKind === "watch") {
    push("RO");
  }
  if (stageKind === "watch") {
    push("0-tok");
  }
  if (podMode === "boost") {
    push("Boost");
  } else if (podMode === "teamwork") {
    push("Teamwork");
  } else if (isOrchestratorRole(role)) {
    push("Orch");
  }
  if (
    (guardrails?.allowedPaths && guardrails.allowedPaths.length > 0) ||
    (guardrails?.protectedPaths && guardrails.protectedPaths.length > 0)
  ) {
    push("Scoped");
  }
  if (
    (guardrails?.maxTokens ?? 0) > 0 ||
    (guardrails?.maxCostUsd ?? 0) > 0 ||
    (guardrails?.timeoutSec ?? 0) > 0 ||
    (guardrails?.maxTurns ?? 0) > 0
  ) {
    push("Budget");
  }
  if ((guardrails?.verifyCommands && guardrails.verifyCommands.length > 0) || stageKind === "command_gate") {
    push("Verify");
  }
  return badges;
}

function resolveStageRoleId(stage: PlaybookStage): string | undefined {
  return stage.role || stage.reviewerRole || stage.authorRole || stage.leadRole || undefined;
}

function stageDisplayTitle(stage: PlaybookStage, role?: PlaybookRole): string {
  if (stage.title && stage.title.trim() !== "") return stage.title.trim();
  if (role?.label) return `${role.label} · ${stage.id}`;
  return stage.id;
}

function makeEdge(
  id: string,
  source: string,
  target: string,
  variant: PlaybookGraphEdge["variant"] = "normal",
  label?: string
): PlaybookGraphEdge {
  const strokeMap: Record<NonNullable<PlaybookGraphEdge["variant"]>, string> = {
    normal: "rgba(255, 255, 255, 0.22)",
    pass: "#4ca66b",
    fail: "#df5a5d",
    loop: "#d99b3c",
    collab: "rgba(94, 155, 255, 0.48)",
  };
  const edge: PlaybookGraphEdge = {
    id,
    source,
    target,
    variant,
    animated: variant === "loop",
    style: {
      stroke: strokeMap[variant ?? "normal"],
      strokeWidth: variant === "normal" ? 1.5 : 1.75,
      ...(variant === "fail" || variant === "loop" ? { strokeDasharray: "5 4" } : {}),
    },
  };
  if (label) {
    edge.label = label;
    edge.labelStyle = {
      fill: "#9499a4",
      fontSize: 10.5,
      fontFamily: "var(--font-mono)",
      fontWeight: 500,
    };
    edge.labelBgStyle = {
      fill: "#111215",
      fillOpacity: 0.9,
    };
  }
  return edge;
}

function buildWorkflowGraph(
  playbook: Playbook,
  liveWatchByStage?: Map<string, WatchCursor>,
  onTriggerWatch?: (stageId: string) => void
): PlaybookGraphResult {
  const stages = playbook.stages ?? [];
  const roles = playbook.roles ?? {};
  const byId = new Map<string, PlaybookStage>();
  const indexMap = new Map<string, number>();

  stages.forEach((st, idx) => {
    byId.set(st.id, st);
    indexMap.set(st.id, idx);
  });

  // Compute DAG layer depth safely (cycle-resistant via visited set)
  const depsOf = new Map<string, string[]>();
  stages.forEach((st, idx) => {
    const rawDeps = (st.dependsOn ?? []).filter((d) => byId.has(d) && d !== st.id);
    if (rawDeps.length === 0 && idx > 0) {
      const prev = stages[idx - 1];
      if (prev) {
        depsOf.set(st.id, [prev.id]);
        return;
      }
    }
    depsOf.set(st.id, rawDeps);
  });

  const depthMemo = new Map<string, number>();
  const calcDepth = (id: string, visiting: Set<string>): number => {
    const cached = depthMemo.get(id);
    if (cached !== undefined) return cached;
    if (visiting.has(id)) return 0;
    visiting.add(id);
    const deps = depsOf.get(id) ?? [];
    let d = 0;
    for (const dep of deps) {
      d = Math.max(d, calcDepth(dep, visiting) + 1);
    }
    visiting.delete(id);
    depthMemo.set(id, d);
    return d;
  };

  const columns = new Map<number, PlaybookStage[]>();
  for (const st of stages) {
    const col = calcDepth(st.id, new Set<string>());
    const bucket = columns.get(col) ?? [];
    bucket.push(st);
    columns.set(col, bucket);
  }

  const maxColRows = Math.max(1, ...Array.from(columns.values()).map((c) => c.length));
  const totalCanvasH = maxColRows * NODE_HEIGHT + Math.max(0, maxColRows - 1) * ROW_GAP;

  const nodes: PlaybookGraphNode[] = [];
  const sortedCols = Array.from(columns.keys()).sort((a, b) => a - b);

  for (const col of sortedCols) {
    const colStages = columns.get(col) ?? [];
    const colH = colStages.length * NODE_HEIGHT + Math.max(0, colStages.length - 1) * ROW_GAP;
    const startY = MARGIN_Y + Math.max(0, Math.round((totalCanvasH - colH) / 2));

    colStages.forEach((st, rowIdx) => {
      const roleId = resolveStageRoleId(st);
      const role = roleId ? roles[roleId] : undefined;
      const x = MARGIN_X + col * (NODE_WIDTH + COL_GAP);
      const y = startY + rowIdx * (NODE_HEIGHT + ROW_GAP);

      const isWatch = st.kind === "watch";
      nodes.push({
        id: st.id,
        type: isWatch ? "watchNode" : "stageNode",
        position: { x, y },
        data: {
          mode: "workflow",
          stageId: st.id,
          kind: st.kind,
          title: stageDisplayTitle(st, role),
          roleId,
          roleLabel: role?.label,
          mention: role?.mention,
          archetype: role?.archetype,
          model: role?.model || playbook.orchestrator?.model,
          effort: role?.effort,
          orchestrator: role?.orchestrator,
          podMode: st.pod?.mode || (st.kind === "pod" ? "single" : undefined),
          teamworkIntegrity: st.pod?.teamworkIntegrity,
          workspace: st.pod?.workspace,
          workerRoles: st.pod?.workerRoles || st.allowedWorkers,
          guardrailBadges: extractGuardrailBadges(st.pod?.guardrails, role, st.kind, st.pod?.mode),
          readOnly: Boolean(st.pod?.guardrails?.readOnly || role?.readOnly || isWatch),
          producesArtifact: st.producesArtifact || st.targetArtifact || (isWatch ? `${st.id}_delta` : undefined),
          watch: st.watch,
          watchCursor: liveWatchByStage?.get(st.id),
          onTriggerWatch,
        },
      });
    });
  }

  const edges: PlaybookGraphEdge[] = [];
  const edgeKeys = new Set<string>();
  const addUniqueEdge = (edge: PlaybookGraphEdge) => {
    const key = `${edge.source}->${edge.target}:${edge.variant ?? "normal"}`;
    if (!edgeKeys.has(key) && byId.has(edge.source) && byId.has(edge.target)) {
      edgeKeys.add(key);
      edges.push(edge);
    }
  };

  for (const st of stages) {
    const deps = depsOf.get(st.id) ?? [];
    for (const dep of deps) {
      addUniqueEdge(makeEdge(`e-dep-${dep}-${st.id}`, dep, st.id, "normal", st.when ? "cond" : undefined));
    }
    if (st.watch?.onTrigger && st.watch.onTrigger !== "continue" && byId.has(st.watch.onTrigger)) {
      addUniqueEdge(makeEdge(`e-watch-${st.id}-${st.watch.onTrigger}`, st.id, st.watch.onTrigger, "pass", "trigger"));
    }
    if (st.onPass && st.onPass !== "continue" && byId.has(st.onPass)) {
      addUniqueEdge(makeEdge(`e-pass-${st.id}-${st.onPass}`, st.id, st.onPass, "pass", "pass"));
    }
    if (st.onFail && st.onFail !== "abort" && byId.has(st.onFail)) {
      const targetIdx = indexMap.get(st.onFail) ?? 0;
      const curIdx = indexMap.get(st.id) ?? 0;
      const variant = targetIdx <= curIdx ? "loop" : "fail";
      addUniqueEdge(makeEdge(`e-fail-${st.id}-${st.onFail}`, st.id, st.onFail, variant, variant === "loop" ? "retry" : "fail"));
    }
  }

  return { mode: "workflow", nodes, edges };
}

function classifyRoleTier(roleId: string, role: PlaybookRole, stages: PlaybookStage[]): 0 | 1 | 2 {
  const arch = (role.archetype || "").toLowerCase();
  const idLower = roleId.toLowerCase();
  if (
    arch.includes("reviewer") ||
    arch.includes("verifier") ||
    idLower.includes("review") ||
    idLower.includes("verif") ||
    stages.some((s) => s.reviewerRole === roleId)
  ) {
    return 2;
  }
  if (
    arch.includes("intake") ||
    arch.includes("coordinator") ||
    idLower.includes("intake") ||
    idLower.includes("lead") ||
    idLower.includes("coord") ||
    idLower.includes("pm") ||
    stages.some((s) => s.leadRole === roleId || (s.pod?.workerRoles && s.pod.workerRoles.length > 0 && s.role === roleId))
  ) {
    return 0;
  }
  return 1;
}

function buildRolesGraph(playbook: Playbook): PlaybookGraphResult {
  const roles = playbook.roles ?? {};
  const stages = playbook.stages ?? [];
  const roleEntries = Object.entries(roles);

  const buckets: [Array<[string, PlaybookRole]>, Array<[string, PlaybookRole]>, Array<[string, PlaybookRole]>] = [
    [],
    [],
    [],
  ];

  for (const entry of roleEntries) {
    const tier = classifyRoleTier(entry[0], entry[1], stages);
    buckets[tier].push(entry);
  }

  const nonEmptyCols = buckets.filter((b) => b.length > 0);
  const maxRows = Math.max(1, ...nonEmptyCols.map((b) => b.length));
  const totalH = maxRows * NODE_HEIGHT + Math.max(0, maxRows - 1) * ROW_GAP;

  // Map role -> merged guardrail badges from referencing stages
  const roleGuardrails = new Map<string, string[]>();
  for (const st of stages) {
    const rid = resolveStageRoleId(st);
    if (!rid) continue;
    const role = roles[rid];
    const badges = extractGuardrailBadges(st.pod?.guardrails, role, st.kind, st.pod?.mode);
    const prev = roleGuardrails.get(rid) ?? [];
    for (const b of badges) {
      if (!prev.includes(b) && prev.length < 4) prev.push(b);
    }
    roleGuardrails.set(rid, prev);
  }

  const nodes: PlaybookGraphNode[] = [];
  let visualCol = 0;
  for (const colEntries of buckets) {
    if (colEntries.length === 0) continue;
    const colH = colEntries.length * NODE_HEIGHT + Math.max(0, colEntries.length - 1) * ROW_GAP;
    const startY = MARGIN_Y + Math.max(0, Math.round((totalH - colH) / 2));

    colEntries.forEach(([roleId, role], rowIdx) => {
      const badges = roleGuardrails.get(roleId) ?? (role.readOnly ? ["RO"] : []);
      nodes.push({
        id: `role:${roleId}`,
        type: "roleNode",
        position: {
          x: MARGIN_X + visualCol * (NODE_WIDTH + COL_GAP),
          y: startY + rowIdx * (NODE_HEIGHT + ROW_GAP),
        },
        data: {
          mode: "roles",
          roleId,
          title: role.label || roleId,
          roleLabel: role.label || roleId,
          mention: role.mention,
          archetype: role.archetype,
          model: role.model,
          effort: role.effort,
          orchestrator: role.orchestrator,
          readOnly: Boolean(role.readOnly),
          skillsCount: role.skills?.length ?? 0,
          guardrailBadges: badges,
        },
      });
    });
    visualCol++;
  }

  const edges: PlaybookGraphEdge[] = [];
  const edgeKeys = new Set<string>();
  const addRoleEdge = (fromRole: string | undefined, toRole: string | undefined, label: string, variant: PlaybookGraphEdge["variant"]) => {
    if (!fromRole || !toRole || fromRole === toRole || !roles[fromRole] || !roles[toRole]) return;
    const source = `role:${fromRole}`;
    const target = `role:${toRole}`;
    const key = `${source}->${target}:${label}`;
    if (edgeKeys.has(key)) return;
    edgeKeys.add(key);
    edges.push(makeEdge(`e-role-${edgeKeys.size}`, source, target, variant, label));
  };

  const stageById = new Map<string, PlaybookStage>();
  stages.forEach((s) => stageById.set(s.id, s));

  stages.forEach((st, idx) => {
    const curRole = resolveStageRoleId(st);
    const deps = st.dependsOn && st.dependsOn.length > 0 ? st.dependsOn : idx > 0 && stages[idx - 1] ? [stages[idx - 1]!.id] : [];
    for (const depId of deps) {
      const depStage = stageById.get(depId);
      if (depStage) {
        addRoleEdge(resolveStageRoleId(depStage), curRole, "handoff", "normal");
      }
    }
    if (st.pod?.workerRoles && st.role) {
      for (const w of st.pod.workerRoles) {
        addRoleEdge(st.role, w, st.pod.mode || "pod", "collab");
      }
    }
    if (st.kind === "supervisor" && st.leadRole && st.allowedWorkers) {
      for (const w of st.allowedWorkers) {
        addRoleEdge(st.leadRole, w, "supervises", "collab");
      }
    }
    if (st.kind === "review_loop" && st.authorRole && st.reviewerRole) {
      addRoleEdge(st.authorRole, st.reviewerRole, "reviews", "loop");
      addRoleEdge(st.reviewerRole, st.authorRole, "critique", "fail");
    }
  });

  return { mode: "roles", nodes, edges };
}

export function buildPlaybookFlowGraph(
  playbook: Playbook,
  mode: PlaybookGraphMode,
  liveWatchByStage?: Map<string, WatchCursor>,
  onTriggerWatch?: (stageId: string) => void
): PlaybookGraphResult {
  if (mode === "roles") {
    return buildRolesGraph(playbook);
  }
  return buildWorkflowGraph(playbook, liveWatchByStage, onTriggerWatch);
}
