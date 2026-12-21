/**
 * Display-only formatting for the Phase 0 scope contracts. These helpers
 * never evaluate targets or decide authorization; all statuses come from
 * AuthorizedScopeStatus / ScopeEvaluate and programs.Evaluate in Go.
 */
import type { AuthorizedScopeStatus, ScopeTargetStatus } from "./wails";

export type ScopeTone = "ok" | "warn" | "muted";

export interface ScopeStatusView {
  label: string;
  detail: string;
  tone: ScopeTone;
}

export function scopeStatusView(status: AuthorizedScopeStatus | null): ScopeStatusView {
  if (!status) {
    return {
      label: "Checking scope…",
      detail: "Scope status has not been reported by the backend yet.",
      tone: "muted",
    };
  }
  const { definition, enforcement } = status;
  const definitionDetail = definition.loaded
    ? `${definition.included} included · ${definition.excluded} excluded`
    : "No entries configured";
  if (enforcement.active) {
    return {
      label: "Active scope",
      detail: `${definitionDetail}. Scope guard is enforcing targets for this project.`,
      tone: "ok",
    };
  }
  switch (enforcement.reason) {
    case "mode_off":
      return {
        label: "Scope disabled",
        detail: definition.loaded
          ? `${definitionDetail} configured, but enforcement is off (Bug Hunting mode is off).`
          : "Configure Authorized Scope, then enable Bug Hunting mode to enforce it.",
        tone: "muted",
      };
    case "no_scope":
      return {
        label: "No scope configured",
        detail: "Add Authorized Scope entries for this project before enforcing targets.",
        tone: "warn",
      };
    case "no_project":
      return {
        label: "No project selected",
        detail: "Select a project to view its Authorized Scope status.",
        tone: "muted",
      };
    default:
      return { label: "Scope status unknown", detail: "Backend returned an unknown scope state.", tone: "muted" };
  }
}

export function scopeTargetView(status: ScopeTargetStatus): ScopeStatusView {
  switch (status.status) {
    case "in_scope":
      return { label: "In authorized scope", detail: "Backend matched this target against the configured scope.", tone: "ok" };
    case "excluded":
      return { label: "Excluded from authorized scope", detail: "An exclusion entry wins over inclusions.", tone: "warn" };
    case "out_of_scope":
      return { label: "Outside authorized scope", detail: "This target is not in the configured scope.", tone: "warn" };
    case "no_scope":
      return { label: "No scope configured", detail: "Configure Authorized Scope before checking targets.", tone: "muted" };
    default:
      return { label: "Unknown scope status", detail: "Backend returned an unknown target status.", tone: "muted" };
  }
}
