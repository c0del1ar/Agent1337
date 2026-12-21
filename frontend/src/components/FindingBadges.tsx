/** Shared severity/state pill helpers for the Phase 2 investigation views. */
export function severityPillClass(severity?: string): string {
  switch ((severity || "").toLowerCase()) {
    case "critical":
      return "pill--error sev-critical";
    case "high":
      return "pill--warn sev-high";
    case "medium":
      return "pill--warn sev-medium";
    case "low":
      return "pill--info sev-low";
    default:
      return "pill--muted";
  }
}

export function findingStateLabel(state?: string): string {
  switch (state || "draft") {
    case "not_applicable":
      return "N/A";
    default:
      return (state || "draft").replace(/_/g, " ");
  }
}

export function confidenceLabel(confidence?: string): string {
  if (!confidence) return "Unrated";
  return confidence.charAt(0).toUpperCase() + confidence.slice(1);
}
