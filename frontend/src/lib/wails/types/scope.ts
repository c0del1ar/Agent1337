// Domain types for scope — re-exported by lib/wails.ts.

/**
 * Scope program bug bounty satu proyek (issue #21). Guard menolak
 * panggilan tool dengan target di luar scope di semua mode otonomi.
 * Token platform hidup di settings generik
 * (`programs.hackerone.token`), ditulis lewat saveSettings — bukan
 * lewat binding ini.
 */
export interface ScopeEntry {
  id: string;
  kind: string; // domain | wildcard_domain | url | cidr | mobile_app | other
  value: string;
  bounty?: boolean;
  excluded?: boolean;
  maxSeverity?: string;
  instruction?: string;
  source?: string; // synced | manual
}

export interface ScopeChangeItem {
  kind: string;
  value: string;
  field: string; // bounty | excluded | maxSeverity
  from: string;
  to: string;
}

export interface ScopeDelta {
  added?: ScopeEntry[];
  removed?: ScopeEntry[];
  changed?: ScopeChangeItem[];
  at?: number;
}

export interface ScopeConfig {
  guard: boolean;
  /** Tri-state override mode Bug Hunting Platform: inherit | on | off */
  bugHunting?: "inherit" | "on" | "off";
  platform?: string;
  handle?: string;
  name?: string;
  policyUrl?: string;
  syncedAt?: number;
  entries: ScopeEntry[] | null;
  // Watcher (#30)
  watch?: boolean;
  watchIntervalS?: number;
  lastCheckAt?: number;
  lastDelta?: ScopeDelta;
}

/** Posture efektif Bug Hunting Platform untuk satu proyek/percakapan. */
export interface BugHuntingStatus {
  enabled: boolean;
  scopeLoaded: boolean;
  guardActive: boolean;
}

/** Authorized Scope definition (what the project is authorized to test). */
export interface ScopeDefinition {
  configured: boolean;
  loaded: boolean;
  included: number;
  excluded: number;
  platform?: string;
  handle?: string;
  name?: string;
  policyUrl?: string;
  syncedAt?: number;
  bugHuntingMode?: string;
}

/** Scope Enforcement state (whether enforcement is currently active). */
export interface ScopeEnforcement {
  modeEnabled: boolean;
  active: boolean;
  reason: "active" | "mode_off" | "no_scope" | "no_project";
}

export interface AuthorizedScopeStatus {
  projectId: string;
  definition: ScopeDefinition;
  enforcement: ScopeEnforcement;
}

export interface ScopeTargetStatus {
  target: string;
  status: "in_scope" | "excluded" | "out_of_scope" | "no_scope";
  inScope: boolean;
  excluded: boolean;
}

export interface ScopeEvaluateResult {
  projectId: string;
  scopeLoaded: boolean;
  targets: ScopeTargetStatus[];
}

/** Profil sesi per proyek (#28): replay header via param auth_profile. */
export interface AuthProfile {
  alias: string;
  kind: string; // cookie | bearer | header
  name?: string; // kind=header: nama header bebas
  value: string;
}
