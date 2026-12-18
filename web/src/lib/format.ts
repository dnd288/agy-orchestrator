export function formatDurationMs(ms?: number | null): string {
  if (ms === undefined || ms === null || ms < 0) return "—";
  if (ms < 1000) return `${Math.round(ms)}ms`;
  const sec = ms / 1000;
  if (sec < 60) return `${sec.toFixed(sec < 10 ? 1 : 0)}s`;
  const mins = Math.floor(sec / 60);
  const rem = Math.round(sec % 60);
  return `${mins}m ${String(rem).padStart(2, "0")}s`;
}

export function formatTokens(n?: number | null): string {
  if (!n) return "0";
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(1)}k`;
  return String(n);
}

export function formatTimeShort(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

export function statusDotClass(status: string): string {
  switch (status.toUpperCase()) {
    case "RUNNING":
      return "bg-[var(--status-running)] wm-sse-pulse";
    case "WAITING_HITL":
    case "NEEDS_HITL":
    case "MUST_FIX":
    case "RISK":
    case "FALLBACK":
      return "bg-[var(--status-warn)]";
    case "APPROVED":
    case "MERGED":
    case "SUCCEEDED":
    case "COMPLETED":
    case "FIXED":
    case "RESUMED":
    case "OK":
      return "bg-[var(--status-pass)]";
    case "FAILED":
    case "ERROR":
    case "REJECTED":
    case "TIMED_OUT":
    case "HALLUCINATION":
      return "bg-[var(--status-fail)]";
    default:
      return "bg-[var(--fg-tertiary)]";
  }
}

export function statusTextClass(status: string): string {
  switch (status.toUpperCase()) {
    case "RUNNING":
      return "text-[var(--status-running)]";
    case "WAITING_HITL":
      return "text-[var(--status-warn)]";
    case "FAILED":
    case "REJECTED":
      return "text-[var(--status-fail)]";
    case "APPROVED":
    case "MERGED":
    case "COMPLETED":
    case "SUCCEEDED":
      return "text-[var(--fg-secondary)]";
    default:
      return "text-[var(--fg-tertiary)]";
  }
}

export function statusLabel(status: string): string {
  switch (status.toUpperCase()) {
    case "RUNNING":
      return "Running";
    case "WAITING_HITL":
      return "Waiting HITL";
    case "APPROVED":
      return "Approved";
    case "MERGED":
      return "Merged";
    case "SUCCEEDED":
      return "Done";
    case "COMPLETED":
      return "Completed";
    case "FAILED":
      return "Failed";
    case "CANCELLED":
      return "Cancelled";
    case "RESUMED":
      return "Resumed";
    case "REJECTED":
      return "Rejected";
    default:
      return status || "Idle";
  }
}
