import React from "react";

export type RoleTone = "human" | "lead" | "reviewer" | "pm" | "specialist" | "system";

export function getRoleTone(kindOrSlug?: string): RoleTone {
  const s = (kindOrSlug || "").toLowerCase();
  if (s.includes("human") || s.includes("owner")) return "human";
  if (s.includes("lead") || s.includes("coord") || s.includes("intake") || s.includes("supervis")) return "lead";
  if (s.includes("review") || s.includes("verif") || s.includes("audit")) return "reviewer";
  if (s === "pm" || s.includes("shared_context") || s.includes("curator")) return "pm";
  if (s.includes("sys") || s.includes("guardrail") || s.includes("gate") || s.includes("ao")) return "system";
  return "specialist";
}

export function getInitials(name?: string): string {
  const cleaned = (name || "AO").replace(/[^a-zA-Z0-9\s_-]/g, "").trim();
  if (!cleaned) return "AO";
  const parts = cleaned.split(/[\s_-]+/).filter(Boolean);
  if (parts.length >= 2) {
    return `${parts[0]!.charAt(0)}${parts[1]!.charAt(0)}`.toUpperCase();
  }
  return cleaned.slice(0, 2).toUpperCase();
}

export function getModelFamily(model?: string): string {
  const m = (model || "").toLowerCase();
  if (m.includes("orchestrator")) return "orchestrator";
  if (m.includes("claude")) return "claude";
  if (m.includes("gemini") || m.includes("neon") || m.includes("carbon") || m.includes("hydrogen") || m.includes("helium")) return "gemini";
  if (m.includes("deepseek")) return "deepseek";
  if (m.includes("glm")) return "glm";
  if (m.includes("human")) return "human";
  return "neutral";
}

export function shortModelName(model?: string): string {
  if (!model) return "agy default";
  return model
    .replace(/^models\//, "")
    .replace(/^gemini-pro-orchestrator-neon$/, "orchestrator-neon")
    .replace(/^gemini-pro-orchestrator$/, "orchestrator-carbon");
}

export const RoleTag: React.FC<{
  label: string;
  toneHint?: string;
}> = ({ label, toneHint }) => {
  const tone = getRoleTone(toneHint || label);
  return (
    <span className="wm-role-tag" data-role-tone={tone}>
      {label}
    </span>
  );
};

export const RuntimeModelBadge: React.FC<{
  harness?: string;
  model?: string;
}> = ({ harness = "agy", model }) => {
  const family = getModelFamily(model);
  return (
    <span className="wm-runtime-badge">
      <span className="wm-runtime-harness">
        <span className="wm-runtime-harness-dot" data-harness={harness.toLowerCase()} />
        {harness}
      </span>
      {model ? (
        <span className="wm-runtime-model" data-model-family={family}>
          {shortModelName(model)}
        </span>
      ) : null}
    </span>
  );
};
