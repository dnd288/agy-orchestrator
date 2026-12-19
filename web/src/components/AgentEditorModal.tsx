import React, { useEffect, useMemo, useState } from "react";
import { AlertTriangle, Cpu, Layers, Plus, Save, Terminal, Users, X, Zap } from "lucide-react";
import type {
  AgyModelInfo,
  AgyOrchestratorDefaults,
  ArchetypeSpec,
  Playbook,
  PlaybookRole,
  PlaybookStage,
  PodConfig,
  SkillEntry,
} from "../types";
import { api } from "../lib/api";
import {
  buildAgyCliPreview,
  detectCrossModelWarning,
  hasModelEffortSuffix,
  isOrchestratorRole,
  ORCHESTRATOR_PRESETS,
  POD_MODES,
} from "../lib/orchestratorPresets";

export type AgentEditorTarget =
  | { mode: "create_agent" }
  | { mode: "edit_agent"; roleId: string }
  | { mode: "edit_stage"; stageId: string };

const EFFORT_LEVELS = ["", "none", "low", "medium", "high", "xhigh", "max"] as const;

export const AgentEditorModal: React.FC<{
  open: boolean;
  playbook: Playbook;
  target: AgentEditorTarget;
  models: AgyModelInfo[];
  hostOrchDefaults?: AgyOrchestratorDefaults | null;
  archetypes?: Record<string, ArchetypeSpec>;
  skills?: SkillEntry[];
  onClose: () => void;
  onSaved: (updated: Playbook, selection?: { roleId?: string; stageId?: string }) => void;
}> = ({
  open,
  playbook,
  target,
  models,
  hostOrchDefaults,
  archetypes,
  skills,
  onClose,
  onSaved,
}) => {
  const isCreateAgent = target.mode === "create_agent";
  const isEditStage = target.mode === "edit_stage";
  const initialStage: PlaybookStage | undefined =
    target.mode === "edit_stage"
      ? playbook.stages.find((s) => s.id === target.stageId)
      : undefined;

  const initialRoleId =
    target.mode === "edit_agent"
      ? target.roleId
      : target.mode === "edit_stage"
        ? initialStage?.role || initialStage?.leadRole || initialStage?.authorRole || initialStage?.reviewerRole || ""
        : "";

  const existingRole = initialRoleId ? playbook.roles[initialRoleId] : undefined;

  // Agent form fields
  const [roleId, setRoleId] = useState(initialRoleId || "specialist");
  const [roleIdTouched, setRoleIdTouched] = useState(!isCreateAgent);
  const [label, setLabel] = useState(existingRole?.label || (isCreateAgent ? "New Agent" : ""));
  const [mention, setMention] = useState(existingRole?.mention || (isCreateAgent ? "@specialist" : ""));
  const [archetype, setArchetype] = useState(existingRole?.archetype || (isCreateAgent ? "scoped-builder" : ""));
  const [execMode, setExecMode] = useState<"single" | "orchestrator">(
    isCreateAgent ? "orchestrator" : isOrchestratorRole(existingRole) ? "orchestrator" : "single"
  );
  const [singleModel, setSingleModel] = useState(
    !isOrchestratorRole(existingRole) && existingRole?.model ? existingRole.model : "gemini-4-neon-high"
  );
  const [effort, setEffort] = useState(existingRole?.effort || "");
  const [orchModel, setOrchModel] = useState(
    isOrchestratorRole(existingRole) && existingRole?.model?.includes("orchestrator")
      ? existingRole.model
      : "gemini-pro-orchestrator-neon"
  );
  const [plannerModel, setPlannerModel] = useState(
    existingRole?.orchestrator?.planner ?? (isCreateAgent ? "gemini-4-neon-high" : "")
  );
  const [executorModel, setExecutorModel] = useState(
    existingRole?.orchestrator?.executor ?? (isCreateAgent ? "gemini-helium-high" : "")
  );
  const [readOnly, setReadOnly] = useState(Boolean(existingRole?.readOnly));
  const [selectedSkills, setSelectedSkills] = useState<string[]>(
    existingRole?.skills ?? (isCreateAgent ? ["ao-pod-discipline"] : [])
  );
  const [customSkillInput, setCustomSkillInput] = useState("");
  const [artifactsCSV, setArtifactsCSV] = useState((existingRole?.canWriteArtifacts ?? []).join(", "));
  const [soul, setSoul] = useState(existingRole?.soul || "");

  // Stage binding fields
  const [stageBindMode, setStageBindMode] = useState<"none" | "new" | "existing">(
    isEditStage ? "existing" : isCreateAgent ? "none" : "none"
  );
  const [boundStageId, setBoundStageId] = useState(initialStage?.id || "");
  const [newStageId, setNewStageId] = useState("custom_pod");
  const [newStageTitle, setNewStageTitle] = useState("");
  const [podMode, setPodMode] = useState<string>(initialStage?.pod?.mode || "boost");
  const [teamworkIntegrity, setTeamworkIntegrity] = useState<string>(
    initialStage?.pod?.teamworkIntegrity || "development"
  );
  const [podWorkspace, setPodWorkspace] = useState<string>(initialStage?.pod?.workspace || "inherit");
  const [allowedPathsCSV, setAllowedPathsCSV] = useState(
    (initialStage?.pod?.guardrails?.allowedPaths ?? ["**"]).join(", ")
  );
  const [protectedPathsCSV, setProtectedPathsCSV] = useState(
    (initialStage?.pod?.guardrails?.protectedPaths ?? [".env*", "*.pem", "*.key", "secrets*"]).join(", ")
  );
  const [verifyCmdsCSV, setVerifyCmdsCSV] = useState(
    (initialStage?.pod?.guardrails?.verifyCommands ?? []).join(", ")
  );
  const [timeoutSec, setTimeoutSec] = useState<number>(initialStage?.pod?.guardrails?.timeoutSec || 900);
  const [maxTurns, setMaxTurns] = useState<number>(initialStage?.pod?.guardrails?.maxTurns || 8);

  // Save target
  const [saveScope, setSaveScope] = useState<"global" | "project">(
    playbook.projectPath ? "project" : "global"
  );
  const [repoPath, setRepoPath] = useState(playbook.projectPath || "");
  const [syncAgents, setSyncAgents] = useState(true);

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setError(null);
  }, [open]);

  const singleModels = useMemo(
    () => models.filter((m) => m.tier !== "orchestrator" && !m.id.toLowerCase().includes("orchestrator")),
    [models]
  );
  const plannerModels = useMemo(
    () => singleModels.filter((m) => m.supportsPlanner),
    [singleModels]
  );
  const otherPlannerModels = useMemo(
    () => singleModels.filter((m) => !m.supportsPlanner),
    [singleModels]
  );
  const executorModels = useMemo(
    () => singleModels.filter((m) => m.supportsExecutor),
    [singleModels]
  );
  const otherExecutorModels = useMemo(
    () => singleModels.filter((m) => !m.supportsExecutor),
    [singleModels]
  );

  const availableSkills = useMemo(() => {
    const set = new Set<string>();
    for (const sk of skills ?? []) {
      if (sk.name) set.add(sk.name);
    }
    for (const sk of selectedSkills) {
      if (sk) set.add(sk);
    }
    return Array.from(set).sort();
  }, [skills, selectedSkills]);

  const applyArchetype = (archId: string) => {
    setArchetype(archId);
    const spec = archetypes?.[archId];
    if (!spec || !isCreateAgent) return;
    if (spec.commandExecutionPolicy === "sandbox") {
      setReadOnly(true);
      setExecMode("single");
      if (spec.model) setSingleModel(spec.model);
    } else {
      setReadOnly(false);
    }
    if (spec.skills && spec.skills.length > 0) {
      setSelectedSkills(spec.skills);
    }
    if (spec.prompt) {
      setSoul(spec.prompt);
    }
  };

  const draftRole: PlaybookRole = useMemo(() => {
    const artifacts = artifactsCSV
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
    if (execMode === "orchestrator") {
      return {
        archetype: archetype || undefined,
        label: label.trim() || roleId.trim(),
        mention: mention.trim() || `@${roleId.trim()}`,
        model: orchModel || "gemini-pro-orchestrator-neon",
        orchestrator: {
          enabled: true,
          planner: plannerModel.trim() || undefined,
          executor: executorModel.trim() || undefined,
        },
        readOnly,
        skills: selectedSkills,
        canWriteArtifacts: artifacts.length > 0 ? artifacts : undefined,
        soul: soul.trim() || undefined,
      };
    }
    const cleanModel = singleModel.trim() || "gemini-4-neon-high";
    return {
      archetype: archetype || undefined,
      label: label.trim() || roleId.trim(),
      mention: mention.trim() || `@${roleId.trim()}`,
      model: cleanModel,
      effort: !hasModelEffortSuffix(cleanModel) && effort ? effort : undefined,
      readOnly,
      skills: selectedSkills,
      canWriteArtifacts: artifacts.length > 0 ? artifacts : undefined,
      soul: soul.trim() || undefined,
    };
  }, [
    archetype,
    artifactsCSV,
    effort,
    execMode,
    executorModel,
    label,
    mention,
    orchModel,
    plannerModel,
    readOnly,
    roleId,
    selectedSkills,
    singleModel,
    soul,
  ]);

  const previewPodConfig: PodConfig | undefined = useMemo(() => {
    if (isEditStage || stageBindMode !== "none") {
      return {
        mode: podMode,
        workspace: podWorkspace,
        teamworkIntegrity: podMode === "teamwork" ? teamworkIntegrity : undefined,
        guardrails: {
          readOnly,
        },
      };
    }
    return undefined;
  }, [isEditStage, podMode, podWorkspace, readOnly, stageBindMode, teamworkIntegrity]);

  const cliPreview = useMemo(
    () => buildAgyCliPreview(draftRole, previewPodConfig),
    [draftRole, previewPodConfig]
  );

  const crossModelWarning = useMemo(
    () => detectCrossModelWarning(playbook, roleId.trim() || "agent", draftRole),
    [draftRole, playbook, roleId]
  );

  if (!open) return null;

  const toggleSkill = (sk: string) => {
    setSelectedSkills((prev) =>
      prev.includes(sk) ? prev.filter((item) => item !== sk) : [...prev, sk]
    );
  };

  const addCustomSkill = () => {
    const clean = customSkillInput.trim();
    if (!clean) return;
    if (!selectedSkills.includes(clean)) {
      setSelectedSkills((prev) => [...prev, clean]);
    }
    setCustomSkillInput("");
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    const hasEditableRole = !isEditStage || Boolean(initialRoleId);
    const cleanRoleId = roleId
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9_-]/g, "_");
    if (hasEditableRole && !cleanRoleId) {
      setError("Role ID is required (lowercase letters, digits, _ or -).");
      return;
    }
    if (isCreateAgent && playbook.roles[cleanRoleId]) {
      setError(`Role "${cleanRoleId}" already exists in this playbook.`);
      return;
    }
    if (saveScope === "project" && !repoPath.trim()) {
      setError("Repository path is required when saving directly to a project repo.");
      return;
    }

    const updatedRoles = { ...(playbook.roles ?? {}) };
    if (hasEditableRole) {
      updatedRoles[cleanRoleId] = {
        ...draftRole,
        mention: draftRole.mention || `@${cleanRoleId}`,
      };
    }

    let updatedStages: PlaybookStage[] = (playbook.stages ?? []).map((st) => ({
      ...st,
      pod: st.pod
        ? {
            ...st.pod,
            guardrails: st.pod.guardrails ? { ...st.pod.guardrails } : undefined,
          }
        : undefined,
    }));

    let selectedStageId: string | undefined = isEditStage ? initialStage?.id : undefined;

    const splitCSV = (raw: string) =>
      raw
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);

    if (isEditStage && initialStage) {
      updatedStages = updatedStages.map((st) => {
        if (st.id !== initialStage.id) return st;
        const canHavePod = st.kind === "pod" || st.kind === "supervisor";
        if (!canHavePod) return st;
        const prevGuard = st.pod?.guardrails ?? {};
        const nextPod: PodConfig = {
          ...(st.pod ?? {}),
          mode: podMode,
          workspace: podWorkspace,
          teamworkIntegrity: podMode === "teamwork" ? teamworkIntegrity : undefined,
          guardrails: {
            ...prevGuard,
            readOnly,
            allowedPaths: readOnly ? undefined : splitCSV(allowedPathsCSV),
            protectedPaths: splitCSV(protectedPathsCSV),
            verifyCommands: splitCSV(verifyCmdsCSV),
            timeoutSec: Number(timeoutSec) > 0 ? Number(timeoutSec) : 900,
            maxTurns: Number(maxTurns) > 0 ? Number(maxTurns) : 8,
          },
        };
        return {
          ...st,
          pod: nextPod,
        };
      });
    } else if (isCreateAgent && stageBindMode === "new") {
      const cleanStageId = newStageId
        .trim()
        .toLowerCase()
        .replace(/[^a-z0-9_-]/g, "_");
      if (!cleanStageId) {
        setError("New Stage ID is required.");
        return;
      }
      if (updatedStages.some((s) => s.id === cleanStageId)) {
        setError(`Stage ID "${cleanStageId}" already exists.`);
        return;
      }
      const lastStage = updatedStages[updatedStages.length - 1];
      const hitlIdx = updatedStages.findIndex((s) => s.kind === "hitl_gate");
      const insertIdx = hitlIdx >= 0 ? hitlIdx : updatedStages.length;
      const prevDepStage = insertIdx > 0 ? updatedStages[insertIdx - 1] : undefined;

      const createdStage: PlaybookStage = {
        id: cleanStageId,
        kind: "pod",
        title: newStageTitle.trim() || `${draftRole.label} (${podMode})`,
        dependsOn: prevDepStage ? [prevDepStage.id] : undefined,
        role: cleanRoleId,
        producesArtifact: `${cleanStageId}_output`,
        pod: {
          mode: podMode,
          workspace: podWorkspace,
          teamworkIntegrity: podMode === "teamwork" ? teamworkIntegrity : undefined,
          guardrails: {
            readOnly,
            allowedPaths: readOnly ? undefined : splitCSV(allowedPathsCSV),
            protectedPaths: splitCSV(protectedPathsCSV),
            verifyCommands: splitCSV(verifyCmdsCSV),
            timeoutSec: Number(timeoutSec) > 0 ? Number(timeoutSec) : 900,
            maxTurns: Number(maxTurns) > 0 ? Number(maxTurns) : 8,
          },
        },
        prompt: `Execute "${draftRole.label}" task inside {{room.worktree_path}} for "{{room.title}}". Persist findings/output via ao_write_artifact.`,
      };

      updatedStages.splice(insertIdx, 0, createdStage);
      // Keep trailing hitl_gate depending on newly inserted stage if it depended on prevDepStage
      if (hitlIdx >= 0 && lastStage) {
        const hitlStage = updatedStages[insertIdx + 1];
        if (hitlStage && prevDepStage) {
          hitlStage.dependsOn = (hitlStage.dependsOn ?? []).map((d) =>
            d === prevDepStage.id ? cleanStageId : d
          );
          if ((hitlStage.dependsOn ?? []).length === 0) {
            hitlStage.dependsOn = [cleanStageId];
          }
        }
      }
      selectedStageId = cleanStageId;
    } else if (isCreateAgent && stageBindMode === "existing" && boundStageId) {
      updatedStages = updatedStages.map((st) => {
        if (st.id !== boundStageId) return st;
        if (st.kind === "pod") {
          return {
            ...st,
            role: cleanRoleId,
            pod: {
              ...(st.pod ?? {}),
              mode: podMode,
              teamworkIntegrity: podMode === "teamwork" ? teamworkIntegrity : undefined,
            },
          };
        }
        return st;
      });
      selectedStageId = boundStageId;
    }

    const nextPlaybook: Playbook = {
      ...playbook,
      roles: updatedRoles,
      stages: updatedStages,
    };

    setBusy(true);
    try {
      const targetRepo = saveScope === "project" ? repoPath.trim() : undefined;
      const res = await api.savePlaybook({
        playbook: nextPlaybook,
        repoPath: targetRepo,
        syncAgents: targetRepo ? syncAgents : false,
      });
      onSaved(res.playbook, {
        roleId: hasEditableRole ? cleanRoleId : undefined,
        stageId: selectedStageId,
      });
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save playbook");
    } finally {
      setBusy(false);
    }
  };

  const singleHasEffortSuffix = hasModelEffortSuffix(singleModel);
  const canEditStageConfig =
    isEditStage && (!initialStage || initialStage.kind === "pod" || initialStage.kind === "supervisor");

  return (
    <div className="fixed inset-0 z-50 bg-black/75 backdrop-blur-[2px] flex items-end sm:items-center justify-center p-0 sm:p-4">
      <form
        onSubmit={handleSave}
        className="w-full h-[94dvh] sm:h-auto sm:max-w-3xl sm:max-h-[90vh] rounded-t-2xl sm:rounded-xl border-t sm:border border-[var(--border-default)] bg-[var(--bg-surface)] shadow-[var(--shadow-modal)] flex flex-col overflow-hidden"
      >
        <div className="wm-sheet-handle sm:hidden" />

        <div className="px-4 sm:px-5 py-3 border-b border-[var(--border-subtle)] flex items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              {playbook.id}
            </div>
            <h2 className="text-[15px] font-semibold text-[var(--fg-strong)] truncate">
              {isCreateAgent
                ? "Create Agent Role & Orchestrator Profile"
                : isEditStage
                  ? `Configure Stage · ${initialStage?.title || initialStage?.id}`
                  : `Edit Agent · @${initialRoleId}`}
            </h2>
          </div>

          <button
            type="button"
            aria-label="Close agent editor"
            onClick={onClose}
            className="w-9 h-9 inline-flex items-center justify-center rounded-md hover:bg-[var(--bg-surface-hover)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] cursor-pointer shrink-0"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-4 sm:p-5 space-y-5 text-[12.5px]">
          {error ? (
            <div className="px-3 py-2 rounded-md border border-[var(--status-fail-border)] bg-[var(--status-fail-bg)] font-mono text-[11.5px] text-[var(--status-fail-fg)]">
              {error}
            </div>
          ) : null}

          {/* Agent Identity & Model Config */}
          {(!isEditStage || Boolean(initialRoleId)) && (
            <section className="space-y-4">
              <div className="flex items-center gap-2 text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                <Cpu className="w-3.5 h-3.5" />
                Agent Role &amp; Model Routing
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                    Role ID
                  </label>
                  <input
                    type="text"
                    value={roleId}
                    disabled={!isCreateAgent}
                    onChange={(e) => {
                      setRoleIdTouched(true);
                      const v = e.target.value;
                      setRoleId(v);
                      if (isCreateAgent && (!mention || mention === `@${roleId}`)) {
                        setMention(`@${v.replace(/[^a-z0-9_-]/gi, "_").toLowerCase()}`);
                      }
                    }}
                    placeholder="e.g. boost_solver"
                    className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12.5px] text-[var(--fg-primary)] disabled:opacity-60"
                  />
                </div>

                <div>
                  <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                    Display Label &amp; @mention
                  </label>
                  <div className="grid grid-cols-[1fr_110px] gap-2">
                    <input
                      type="text"
                      value={label}
                      onChange={(e) => {
                        const next = e.target.value;
                        setLabel(next);
                        if (isCreateAgent && !roleIdTouched) {
                          const slug = next
                            .toLowerCase()
                            .replace(/[^a-z0-9]+/g, "_")
                            .replace(/^_+|_+$/g, "");
                          if (slug) {
                            setRoleId(slug);
                            setMention(`@${slug}`);
                          }
                        }
                      }}
                      placeholder="Boost Solver"
                      className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] text-[12.5px] text-[var(--fg-primary)]"
                    />
                    <input
                      type="text"
                      value={mention}
                      onChange={(e) => setMention(e.target.value)}
                      placeholder="@solver"
                      className="w-full min-h-[40px] px-2.5 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
                    />
                  </div>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 items-end">
                <div>
                  <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                    Pod Archetype
                  </label>
                  <select
                    value={archetype}
                    onChange={(e) => applyArchetype(e.target.value)}
                    className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
                  >
                    <option value="">Custom (no archetype)</option>
                    {Object.keys(archetypes ?? {}).map((k) => (
                      <option key={k} value={k}>
                        {k}
                      </option>
                    ))}
                  </select>
                </div>

                <div>
                  <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                    Model Architecture
                  </label>
                  <div className="grid grid-cols-2 gap-1 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] p-1">
                    <button
                      type="button"
                      onClick={() => setExecMode("single")}
                      className={`min-h-[32px] px-2 rounded text-[11.5px] font-medium cursor-pointer transition-colors ${
                        execMode === "single"
                          ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)] shadow-[var(--shadow-border-subtle)]"
                          : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                      }`}
                    >
                      Single Model
                    </button>
                    <button
                      type="button"
                      onClick={() => setExecMode("orchestrator")}
                      className={`min-h-[32px] px-2 rounded text-[11.5px] font-medium cursor-pointer transition-colors ${
                        execMode === "orchestrator"
                          ? "bg-[var(--model-orchestrator-bg)] text-[var(--model-orchestrator-fg)] shadow-[0_0_0_1px_rgba(56,189,248,0.35)]"
                          : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                      }`}
                    >
                      Orchestrator (2-Model)
                    </button>
                  </div>
                </div>
              </div>

              {execMode === "orchestrator" ? (
                <div className="wm-metric-well p-3.5 space-y-3.5 border border-[var(--status-watch-border)]">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <div className="text-[12px] font-semibold text-[var(--model-orchestrator-fg)]">
                        Dual-Model Orchestrator (Planner + Executor)
                      </div>
                      <div className="text-[11px] text-[var(--fg-secondary)]">
                        Plans with a frontier model and hands edits &amp; tests to a faster executor automatically via <code className="font-mono">--settings</code>.
                      </div>
                    </div>
                  </div>

                  {/* Quick Presets */}
                  <div className="space-y-1.5">
                    <div className="text-[10.5px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                      Quick Presets
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {ORCHESTRATOR_PRESETS.map((p) => {
                        const active =
                          orchModel === p.model &&
                          plannerModel === p.planner &&
                          executorModel === p.executor;
                        return (
                          <button
                            key={p.id}
                            type="button"
                            onClick={() => {
                              setOrchModel(p.model);
                              setPlannerModel(p.planner);
                              setExecutorModel(p.executor);
                            }}
                            title={p.description}
                            className={`px-2.5 py-1.5 rounded-md border text-[11px] font-mono cursor-pointer transition-colors ${
                              active
                                ? "border-[var(--accent-hover)] bg-[var(--accent-subtle)] text-[var(--fg-strong)]"
                                : "border-[var(--border-default)] bg-[var(--bg-surface)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)]"
                            }`}
                          >
                            {p.label}
                          </button>
                        );
                      })}
                      <button
                        type="button"
                        onClick={() => {
                          setOrchModel("gemini-pro-orchestrator-neon");
                          setPlannerModel("");
                          setExecutorModel("");
                        }}
                        className={`px-2.5 py-1.5 rounded-md border text-[11px] font-mono cursor-pointer transition-colors ${
                          plannerModel === "" && executorModel === ""
                            ? "border-[var(--accent-hover)] bg-[var(--accent-subtle)] text-[var(--fg-strong)]"
                            : "border-[var(--border-default)] bg-[var(--bg-surface)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)]"
                        }`}
                      >
                        Host Default{hostOrchDefaults?.planner ? ` (${hostOrchDefaults.planner})` : ""}
                      </button>
                    </div>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
                    <div>
                      <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">
                        Orchestrator Base
                      </label>
                      <select
                        value={orchModel}
                        onChange={(e) => setOrchModel(e.target.value)}
                        className="w-full min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                      >
                        <option value="gemini-pro-orchestrator-neon">Orchestrator (Neon)</option>
                        <option value="gemini-pro-orchestrator">Orchestrator (Carbon)</option>
                      </select>
                    </div>

                    <div>
                      <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">
                        Planner Model
                      </label>
                      <select
                        value={plannerModel}
                        onChange={(e) => setPlannerModel(e.target.value)}
                        className="w-full min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                      >
                        <option value="">
                          Host Default{hostOrchDefaults?.planner ? ` (${hostOrchDefaults.planner})` : ""}
                        </option>
                        <optgroup label="Recommended Planners">
                          {plannerModels.map((m) => (
                            <option key={m.id} value={m.id}>
                              {m.label || m.id}
                            </option>
                          ))}
                        </optgroup>
                        {otherPlannerModels.length > 0 ? (
                          <optgroup label="Other Models">
                            {otherPlannerModels.map((m) => (
                              <option key={m.id} value={m.id}>
                                {m.label || m.id}
                              </option>
                            ))}
                          </optgroup>
                        ) : null}
                      </select>
                    </div>

                    <div>
                      <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">
                        Executor Model
                      </label>
                      <select
                        value={executorModel}
                        onChange={(e) => setExecutorModel(e.target.value)}
                        className="w-full min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                      >
                        <option value="">
                          Host Default{hostOrchDefaults?.executor ? ` (${hostOrchDefaults.executor})` : ""}
                        </option>
                        <optgroup label="Recommended Executors">
                          {executorModels.map((m) => (
                            <option key={m.id} value={m.id}>
                              {m.label || m.id}
                            </option>
                          ))}
                        </optgroup>
                        {otherExecutorModels.length > 0 ? (
                          <optgroup label="Other Models">
                            {otherExecutorModels.map((m) => (
                              <option key={m.id} value={m.id}>
                                {m.label || m.id}
                              </option>
                            ))}
                          </optgroup>
                        ) : null}
                      </select>
                    </div>
                  </div>

                  <div className="text-[11px] font-mono text-[var(--fg-muted)]">
                    Standalone <code className="text-[var(--fg-secondary)]">--effort</code> is omitted automatically for Orchestrator; thinking depth comes from the Planner &amp; Executor model variants.
                  </div>
                </div>
              ) : (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                  <div>
                    <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                      Model
                    </label>
                    <select
                      value={singleModel}
                      onChange={(e) => setSingleModel(e.target.value)}
                      className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
                    >
                      {!singleModels.some((m) => m.id === singleModel) && singleModel ? (
                        <option value={singleModel}>{singleModel}</option>
                      ) : null}
                      {singleModels.map((m) => (
                        <option key={m.id} value={m.id}>
                          {m.label ? `${m.id} — ${m.label}` : m.id}
                        </option>
                      ))}
                    </select>
                    <p className="mt-1 text-[10.5px] font-mono text-[var(--fg-muted)]">
                      Tip: For small, fast tasks or parallel workers, prefer <span className="text-[var(--fg-secondary)]">gemini-helium-*</span> over <span className="text-[var(--fg-secondary)]">gemini-4-hydrogen-*</span>.
                    </p>
                  </div>

                  <div>
                    <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                      Reasoning Effort
                    </label>
                    <select
                      value={singleHasEffortSuffix ? "" : effort}
                      disabled={singleHasEffortSuffix}
                      onChange={(e) => setEffort(e.target.value)}
                      className="w-full min-h-[40px] px-3 py-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)] disabled:opacity-60"
                    >
                      {EFFORT_LEVELS.map((lv) => (
                        <option key={lv || "default"} value={lv}>
                          {singleHasEffortSuffix
                            ? "Encoded in model suffix"
                            : lv || "model default"}
                        </option>
                      ))}
                    </select>
                  </div>
                </div>
              )}

              {crossModelWarning ? (
                <div className="px-3 py-2 rounded-md border border-[var(--status-warn-border)] bg-[var(--status-warn-bg)] text-[11.5px] text-[var(--status-warn-fg)] flex items-start gap-2">
                  <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5" />
                  <span>{crossModelWarning}</span>
                </div>
              ) : null}

              <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
                <label className="inline-flex items-center gap-2 text-[12px] text-[var(--fg-primary)] cursor-pointer min-h-[36px]">
                  <input
                    type="checkbox"
                    checked={readOnly}
                    onChange={(e) => setReadOnly(e.target.checked)}
                  />
                  <span>Read-Only Role (<code className="font-mono">--sandbox</code>, zero repo writes)</span>
                </label>

                <div className="flex-1 min-w-[200px]">
                  <input
                    type="text"
                    value={artifactsCSV}
                    onChange={(e) => setArtifactsCSV(e.target.value)}
                    placeholder="canWriteArtifacts (comma-separated, e.g. impl_dossier)"
                    className="w-full min-h-[38px] px-2.5 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                  />
                </div>
              </div>

              {/* Skills */}
              <div className="space-y-2">
                <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)]">
                  Attached Skills
                </label>
                <div className="flex flex-wrap gap-1.5">
                  {availableSkills.map((sk) => {
                    const active = selectedSkills.includes(sk);
                    return (
                      <button
                        key={sk}
                        type="button"
                        onClick={() => toggleSkill(sk)}
                        className={`px-2 py-1 rounded border font-mono text-[11px] cursor-pointer transition-colors ${
                          active
                            ? "border-[var(--accent-hover)] bg-[var(--accent-subtle)] text-[var(--fg-strong)]"
                            : "border-[var(--border-subtle)] bg-[var(--bg-inset)] text-[var(--fg-muted)] hover:text-[var(--fg-primary)]"
                        }`}
                      >
                        {active ? "✓ " : ""}{sk}
                      </button>
                    );
                  })}
                </div>
                <div className="flex items-center gap-2">
                  <input
                    type="text"
                    value={customSkillInput}
                    onChange={(e) => setCustomSkillInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        addCustomSkill();
                      }
                    }}
                    placeholder="Add custom skill slug..."
                    className="flex-1 min-h-[36px] px-2.5 py-1 rounded border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                  />
                  <button
                    type="button"
                    onClick={addCustomSkill}
                    className="inline-flex items-center gap-1 px-2.5 min-h-[36px] rounded border border-[var(--border-default)] bg-[var(--bg-elevated)] font-mono text-[11px] text-[var(--fg-primary)] cursor-pointer"
                  >
                    <Plus className="w-3 h-3" /> Add Skill
                  </button>
                </div>
              </div>

              <div>
                <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                  SOUL / System Instructions
                </label>
                <textarea
                  rows={3}
                  value={soul}
                  onChange={(e) => setSoul(e.target.value)}
                  placeholder="Optional custom instructions appended to .agents/agents/<role>/agent.md and Pod contract..."
                  className="w-full px-3 py-2 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                />
              </div>
            </section>
          )}

          {/* Stage Pod Mode / Boost / Teamwork Section */}
          {(isCreateAgent || canEditStageConfig) && (
            <section className="space-y-3 pt-3 border-t border-[var(--border-subtle)]">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
                  <Layers className="w-3.5 h-3.5" />
                  {isEditStage ? "Pod Execution Mode & System 0 Guardrails" : "Stage Binding & Antigravity Orchestrator Mode"}
                </div>
              </div>

              {isCreateAgent ? (
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-1.5 rounded-md border border-[var(--border-default)] bg-[var(--bg-inset)] p-1">
                  {(
                    [
                      { id: "none", label: "Role only (no stage edit)" },
                      { id: "new", label: "+ Append new Pod stage" },
                      { id: "existing", label: "Bind to existing stage" },
                    ] as const
                  ).map((opt) => (
                    <button
                      key={opt.id}
                      type="button"
                      onClick={() => setStageBindMode(opt.id)}
                      className={`min-h-[34px] px-2 rounded text-[11.5px] font-medium cursor-pointer transition-colors ${
                        stageBindMode === opt.id
                          ? "bg-[var(--bg-elevated)] text-[var(--fg-strong)]"
                          : "text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                      }`}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
              ) : null}

              {isCreateAgent && stageBindMode === "existing" ? (
                <div>
                  <label className="block text-[11.5px] font-mono text-[var(--fg-secondary)] mb-1">
                    Target Pod Stage
                  </label>
                  <select
                    value={boundStageId}
                    onChange={(e) => setBoundStageId(e.target.value)}
                    className="w-full min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
                  >
                    <option value="">Select stage...</option>
                    {playbook.stages
                      .filter((s) => s.kind === "pod")
                      .map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.id} ({s.title || s.pod?.mode || "pod"})
                        </option>
                      ))}
                  </select>
                </div>
              ) : null}

              {isCreateAgent && stageBindMode === "new" ? (
                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  <div>
                    <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">New Stage ID</label>
                    <input
                      type="text"
                      value={newStageId}
                      onChange={(e) => setNewStageId(e.target.value)}
                      placeholder="e.g. boost_solve"
                      className="w-full min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-inset)] font-mono text-[12px] text-[var(--fg-primary)]"
                    />
                  </div>
                  <div>
                    <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">Stage Title</label>
                    <input
                      type="text"
                      value={newStageTitle}
                      onChange={(e) => setNewStageTitle(e.target.value)}
                      placeholder="e.g. Boost Deep Solver"
                      className="w-full min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-inset)] text-[12px] text-[var(--fg-primary)]"
                    />
                  </div>
                </div>
              ) : null}

              {(canEditStageConfig || (isCreateAgent && stageBindMode !== "none")) && (
                <div className="wm-metric-well p-3 space-y-3">
                  <div>
                    <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1.5">
                      Pod Execution Mode
                    </label>
                    <div className="grid grid-cols-2 sm:grid-cols-3 gap-1.5">
                      {POD_MODES.map((m) => (
                        <button
                          key={m.id}
                          type="button"
                          onClick={() => setPodMode(m.id)}
                          title={m.hint}
                          className={`px-2.5 py-2 rounded border text-left text-[11px] font-mono cursor-pointer transition-colors ${
                            podMode === m.id
                              ? "border-[var(--accent-hover)] bg-[var(--accent-subtle)] text-[var(--fg-strong)]"
                              : "border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                          }`}
                        >
                          <div className="font-semibold flex items-center gap-1">
                            {m.id === "boost" ? <Zap className="w-3 h-3 text-[var(--status-watch)]" /> : null}
                            {m.id === "teamwork" ? <Users className="w-3 h-3 text-[var(--accent-bright)]" /> : null}
                            <span>{m.label}</span>
                          </div>
                        </button>
                      ))}
                    </div>
                  </div>

                  {podMode === "boost" ? (
                    <div className="px-2.5 py-2 rounded border border-[var(--status-watch-border)] bg-[var(--status-watch-bg)] text-[11.5px] text-[var(--fg-primary)]">
                      Runs <code className="font-mono">/boost</code> headless inside your worktree for iterative implement → challenge → verify rounds under all 4 System 0 Guardrail layers.
                    </div>
                  ) : null}

                  {podMode === "teamwork" ? (
                    <div className="space-y-2 px-2.5 py-2.5 rounded border border-[var(--accent-border)] bg-[var(--accent-subtle)]">
                      <div className="text-[11.5px] text-[var(--fg-primary)]">
                        Runs <code className="font-mono">/teamwork</code> autonomously inside the Pod worktree (<code className="font-mono">artifactReviewPolicy=always-proceed</code>, skips Phase 1 Q&amp;A via <code className="font-mono">SHARED_CONTEXT</code>).
                      </div>
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-[11px] font-mono text-[var(--fg-secondary)]">Integrity Mode:</span>
                        {(["development", "demo", "benchmark"] as const).map((intMode) => (
                          <button
                            key={intMode}
                            type="button"
                            onClick={() => setTeamworkIntegrity(intMode)}
                            className={`px-2 py-1 rounded border font-mono text-[11px] cursor-pointer ${
                              teamworkIntegrity === intMode
                                ? "border-[var(--accent-hover)] bg-[var(--bg-elevated)] text-[var(--fg-strong)]"
                                : "border-[var(--border-subtle)] bg-[var(--bg-surface)] text-[var(--fg-secondary)]"
                            }`}
                          >
                            {intMode}
                          </button>
                        ))}
                      </div>
                    </div>
                  ) : null}

                  {(isEditStage || stageBindMode === "new") && (
                    <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                      <div>
                        <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">Workspace</label>
                        <select
                          value={podWorkspace}
                          onChange={(e) => setPodWorkspace(e.target.value)}
                          className="w-full min-h-[36px] px-2 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                        >
                          <option value="inherit">inherit</option>
                          <option value="share">share</option>
                          <option value="branch">branch</option>
                        </select>
                      </div>
                      <div>
                        <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">Timeout (sec)</label>
                        <input
                          type="number"
                          min={30}
                          value={timeoutSec}
                          onChange={(e) => setTimeoutSec(Number(e.target.value))}
                          className="w-full min-h-[36px] px-2 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                        />
                      </div>
                      <div>
                        <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">Max Turns</label>
                        <input
                          type="number"
                          min={1}
                          max={50}
                          value={maxTurns}
                          onChange={(e) => setMaxTurns(Number(e.target.value))}
                          className="w-full min-h-[36px] px-2 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                        />
                      </div>
                      {!readOnly ? (
                        <div className="sm:col-span-3">
                          <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">
                            Allowed Write Paths (comma-separated)
                          </label>
                          <input
                            type="text"
                            value={allowedPathsCSV}
                            onChange={(e) => setAllowedPathsCSV(e.target.value)}
                            className="w-full min-h-[36px] px-2.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                          />
                        </div>
                      ) : null}
                      <div className="sm:col-span-3">
                        <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">
                          Zero-Trust Verify Commands (comma-separated)
                        </label>
                        <input
                          type="text"
                          value={verifyCmdsCSV}
                          onChange={(e) => setVerifyCmdsCSV(e.target.value)}
                          placeholder="e.g. go test ./..., bun run build"
                          className="w-full min-h-[36px] px-2.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                        />
                      </div>
                      <div className="sm:col-span-3">
                        <label className="block text-[11px] font-mono text-[var(--fg-secondary)] mb-1">
                          Protected Paths (comma-separated)
                        </label>
                        <input
                          type="text"
                          value={protectedPathsCSV}
                          onChange={(e) => setProtectedPathsCSV(e.target.value)}
                          className="w-full min-h-[36px] px-2.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                        />
                      </div>
                    </div>
                  )}
                </div>
              )}
            </section>
          )}

          {/* Live CLI Preview */}
          <section className="space-y-1.5 pt-2 border-t border-[var(--border-subtle)]">
            <div className="flex items-center gap-1.5 text-[10.5px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              <Terminal className="w-3.5 h-3.5" />
              Live agy Invocation Preview
            </div>
            <pre className="p-2.5 rounded-md border border-[var(--border-subtle)] bg-[var(--bg-inset)] font-mono text-[11px] text-[var(--fg-secondary)] overflow-x-auto whitespace-pre-wrap break-all">
              {cliPreview}
            </pre>
          </section>

          {/* Save Destination */}
          <section className="wm-metric-well p-3 space-y-2.5">
            <div className="text-[11px] font-mono uppercase tracking-wider text-[var(--fg-muted)]">
              Save Target
            </div>
            <div className="flex flex-wrap gap-3">
              <label className="inline-flex items-center gap-1.5 text-[12px] text-[var(--fg-primary)] cursor-pointer">
                <input
                  type="radio"
                  name="saveScope"
                  checked={saveScope === "global"}
                  onChange={() => setSaveScope("global")}
                />
                <span>Global Catalog (<code className="font-mono">~/.ao/playbooks/{playbook.id}.yaml</code>)</span>
              </label>
              <label className="inline-flex items-center gap-1.5 text-[12px] text-[var(--fg-primary)] cursor-pointer">
                <input
                  type="radio"
                  name="saveScope"
                  checked={saveScope === "project"}
                  onChange={() => setSaveScope("project")}
                />
                <span>Project Repo (<code className="font-mono">.ao/playbook.yaml</code> + <code className="font-mono">.agents/agents/</code>)</span>
              </label>
            </div>
            {saveScope === "project" ? (
              <div className="flex flex-col sm:flex-row sm:items-center gap-2">
                <input
                  type="text"
                  value={repoPath}
                  onChange={(e) => setRepoPath(e.target.value)}
                  placeholder="/path/to/repo"
                  className="flex-1 min-h-[38px] px-2.5 py-1.5 rounded border border-[var(--border-default)] bg-[var(--bg-surface)] font-mono text-[11.5px] text-[var(--fg-primary)]"
                />
                <label className="inline-flex items-center gap-1.5 text-[11.5px] text-[var(--fg-secondary)] cursor-pointer shrink-0">
                  <input
                    type="checkbox"
                    checked={syncAgents}
                    onChange={(e) => setSyncAgents(e.target.checked)}
                  />
                  <span>Sync <code className="font-mono">.agents/agents/*.md</code></span>
                </label>
              </div>
            ) : null}
          </section>
        </div>

        <div className="px-4 sm:px-5 py-3 border-t border-[var(--border-subtle)] bg-[var(--bg-inset)] flex flex-col-reverse sm:flex-row sm:items-center justify-end gap-2 pb-[max(12px,env(safe-area-inset-bottom))]">
          <button
            type="button"
            onClick={onClose}
            className="w-full sm:w-auto px-4 min-h-[40px] rounded-md border border-[var(--border-default)] bg-[var(--bg-surface)] text-[var(--fg-secondary)] hover:text-[var(--fg-strong)] text-[12.5px] font-medium cursor-pointer"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={busy}
            className="w-full sm:w-auto inline-flex items-center justify-center gap-1.5 px-4 min-h-[40px] rounded-md bg-[var(--accent)] text-[var(--accent-on)] hover:bg-[var(--accent-hover)] text-[12.5px] font-medium cursor-pointer disabled:opacity-50"
          >
            <Save className="w-3.5 h-3.5" />
            {busy ? "Saving..." : "Save & Reload"}
          </button>
        </div>
      </form>
    </div>
  );
};
