import type { Playbook, PlaybookRole, PodConfig, RoleOrchestratorConfig } from "../types";

export interface OrchestratorPreset {
  id: string;
  label: string;
  badge: string;
  description: string;
  model: string;
  planner: string;
  executor: string;
}

export const ORCHESTRATOR_PRESETS: OrchestratorPreset[] = [
  {
    id: "neon-helium",
    label: "Neon High → Helium High",
    badge: "Balanced Default",
    description: "Deep planning on Gemini Neon High + high-speed Gemini Helium execution.",
    model: "gemini-pro-orchestrator-neon",
    planner: "gemini-4-neon-high",
    executor: "gemini-helium-high",
  },
  {
    id: "neon-xhigh",
    label: "Neon XHigh → Helium XHigh",
    badge: "Deep Reasoning",
    description: "Maximum planning depth on Neon XHigh + high-speed Helium XHigh execution.",
    model: "gemini-pro-orchestrator-neon",
    planner: "gemini-4-neon-xhigh",
    executor: "gemini-helium-xhigh",
  },
  {
    id: "opus-sonnet",
    label: "Opus High → Sonnet High",
    badge: "Claude Pair",
    description: "Claude Opus 5.5 plans & reviews while Claude Sonnet 5.5 executes edits.",
    model: "gemini-pro-orchestrator-neon",
    planner: "claude-opus-5-5-high",
    executor: "claude-sonnet-5-5-high",
  },
  {
    id: "carbon-helium",
    label: "Carbon High → Helium High",
    badge: "Fast Balanced",
    description: "Gemini Carbon planning paired with fast Gemini Helium execution.",
    model: "gemini-pro-orchestrator-neon",
    planner: "gemini-4-carbon-high",
    executor: "gemini-helium-high",
  },
];

export const POD_MODES: Array<{
  id: string;
  label: string;
  hint: string;
}> = [
  { id: "single", label: "single", hint: "Single autonomous Pod agent" },
  { id: "subagent", label: "subagent", hint: "Delegate focused tasks via invoke_subagent" },
  { id: "workflow", label: "workflow", hint: "Bounded Python run_workflow fan-out" },
  { id: "swarm", label: "swarm", hint: "Named workers + shared board (branch/share)" },
  { id: "boost", label: "boost (/boost)", hint: "Deep iterative implement → challenge → verify loop" },
  { id: "teamwork", label: "teamwork (/teamwork)", hint: "Multi-milestone autonomous team pinned to worktree" },
];

export function isOrchestratorModel(model?: string): boolean {
  return Boolean((model || "").toLowerCase().includes("orchestrator"));
}

export function isOrchestratorRole(role?: Pick<PlaybookRole, "model" | "orchestrator">): boolean {
  if (!role) return false;
  const o = role.orchestrator;
  return Boolean(o?.enabled || o?.planner?.trim() || o?.executor?.trim() || isOrchestratorModel(role.model));
}

export function effectiveRoleModel(role?: Pick<PlaybookRole, "model" | "orchestrator">): string {
  if (!role) return "gemini-4-neon-high";
  const m = (role.model || "").trim();
  if (!isOrchestratorRole(role)) return m || "gemini-4-neon-high";
  if (isOrchestratorModel(m)) return m;
  if ((role.orchestrator?.planner || "").toLowerCase().includes("carbon") && !(role.orchestrator?.executor || "").trim()) {
    return "gemini-pro-orchestrator";
  }
  return "gemini-pro-orchestrator-neon";
}

export function hasModelEffortSuffix(model?: string): boolean {
  const m = (model || "").trim().toLowerCase();
  return ["-none", "-low", "-medium", "-high", "-xhigh", "-max"].some((s) => m.endsWith(s));
}

export function shortModelToken(model?: string): string {
  if (!model) return "default";
  return model
    .replace(/^models\//, "")
    .replace(/^gemini-pro-orchestrator-neon$/, "Orch (Neon)")
    .replace(/^gemini-pro-orchestrator$/, "Orch (Carbon)")
    .replace(/^gemini-4-/, "")
    .replace(/^gemini-/, "")
    .replace(/^claude-/, "")
    .replace(/-5-5-/, " ");
}

export function formatOrchestratorPair(orch?: RoleOrchestratorConfig): string {
  if (!orch) return "Host Default";
  const p = orch.planner?.trim() ? shortModelToken(orch.planner.trim()) : "host";
  const e = orch.executor?.trim() ? shortModelToken(orch.executor.trim()) : "host";
  return `${p} → ${e}`;
}

export function detectModelFamily(model?: string): "claude" | "gemini" | "unknown" {
  const m = (model || "").toLowerCase();
  if (m.includes("claude") || m.includes("opus") || m.includes("sonnet")) return "claude";
  if (m.includes("gemini") || m.includes("neon") || m.includes("carbon") || m.includes("hydrogen") || m.includes("helium")) {
    return "gemini";
  }
  return "unknown";
}

export function detectCrossModelWarning(
  playbook: Playbook,
  roleId: string,
  draft: PlaybookRole
): string | null {
  const stages = playbook.stages ?? [];
  const draftFamilies = new Set<string>();
  if (isOrchestratorRole(draft)) {
    const pf = detectModelFamily(draft.orchestrator?.planner || draft.model);
    const ef = detectModelFamily(draft.orchestrator?.executor || draft.model);
    if (pf !== "unknown") draftFamilies.add(pf);
    if (ef !== "unknown") draftFamilies.add(ef);
  } else {
    const f = detectModelFamily(draft.model);
    if (f !== "unknown") draftFamilies.add(f);
  }
  if (draftFamilies.size === 0) return null;

  for (const st of stages) {
    if (st.kind !== "review_loop") continue;
    let peerRoleId: string | undefined;
    if (st.reviewerRole === roleId) peerRoleId = st.authorRole;
    if (st.authorRole === roleId) peerRoleId = st.reviewerRole;
    if (!peerRoleId || peerRoleId === roleId) continue;
    const peer = playbook.roles?.[peerRoleId];
    if (!peer) continue;

    const peerFamilies: string[] = [];
    if (isOrchestratorRole(peer)) {
      peerFamilies.push(detectModelFamily(peer.orchestrator?.planner || peer.model));
      peerFamilies.push(detectModelFamily(peer.orchestrator?.executor || peer.model));
    } else {
      peerFamilies.push(detectModelFamily(peer.model));
    }
    const overlap = peerFamilies.find((pf) => pf !== "unknown" && draftFamilies.has(pf));
    if (overlap) {
      return `Cross-model hygiene notice: stage "${st.id}" pairs @${roleId} with @${peerRoleId} and both touch the ${overlap} family. Consider keeping Reviewer on a distinct model family (e.g., Claude vs Gemini).`;
    }
  }
  return null;
}

export function buildAgyCliPreview(
  role: Pick<PlaybookRole, "model" | "effort" | "orchestrator" | "readOnly">,
  stagePod?: PodConfig
): string {
  const isOrch = isOrchestratorRole(role);
  const model = effectiveRoleModel(role);
  const parts: string[] = ["agy"];

  const promptPrefix =
    stagePod?.mode === "boost"
      ? `"/boost <goal> ..."`
      : stagePod?.mode === "teamwork"
        ? `"/teamwork <goal> ..."`
        : `"<pod prompt>"`;
  parts.push("-p", promptPrefix, "--output-format", "stream-json");
  if (model) {
    parts.push("--model", model);
  }
  const eff = (role.effort || "").trim();
  if (!isOrch && eff && !hasModelEffortSuffix(model)) {
    parts.push("--effort", eff);
  }

  const settings: Record<string, unknown> = {};
  if (isOrch) {
    const o: Record<string, string> = {};
    if (role.orchestrator?.planner?.trim()) o.planner = role.orchestrator.planner.trim();
    if (role.orchestrator?.executor?.trim()) o.executor = role.orchestrator.executor.trim();
    if (Object.keys(o).length > 0) settings.orchestrator = o;
  }
  if (stagePod?.mode === "teamwork") {
    settings.artifactReviewPolicy = "always-proceed";
  }
  if (Object.keys(settings).length > 0) {
    parts.push("--settings", `'${JSON.stringify(settings)}'`);
  }
  if (role.readOnly || stagePod?.guardrails?.readOnly) {
    parts.push("--sandbox");
  }
  parts.push("--dangerously-skip-permissions");
  return parts.join(" ");
}
