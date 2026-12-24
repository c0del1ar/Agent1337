// Domain types for tools — re-exported by lib/wails.ts.

// ---- tools ----

export interface ToolParam {
  name: string;
  type: "string" | "int" | "bool" | "enum" | "hostlist" | "url" | "file" | "json";
  required: boolean;
  default?: unknown;
  description?: string;
  enum?: string[];
  min?: number;
  max?: number;
  /** Fragmen JSON Schema untuk param `json` (bentuk array/objek). */
  schema?: Record<string, unknown>;
}

export interface ToolInfo {
  name: string;
  version: string;
  category: string;
  kind: "scanner" | "utility";
  description: string;
  params: ToolParam[];
  maxTargets: number;
  mitreId?: string;
  mitreName?: string;
  /** Kolom ATT&CK, diturunkan backend dari mitreId. */
  tactic?: string;
  /** Urutan kolom ATT&CK; -1 bila tekniknya tidak dikenal. */
  tacticRank: number;
  /** Kelas offensive (ADR 0001): panggilan ditolak gateway sampai proyek memuat program scope. */
  offensive?: boolean;
  /** External binary requirements; an entry may contain alternatives "a|b". */
  binaries?: string[];
  /** Manifest metadata: tool needs elevated privileges on the target platform. */
  requiresPrivilege?: boolean;
  /** Registry risk classification (info|low|medium|high). */
  riskLevel?: string;
  /** Registry primary input class (network|file|none). */
  inputKind?: string;
  /** Result states permitted for task:<id> chaining. */
  chainStates?: string[];
  /** Registry scope policy: out-of-scope targets are omitted per target. */
  scopeOmit?: boolean;
}

export interface BinaryAlternative {
  name: string;
  found: boolean;
}

export interface BinaryRequirement {
  requirement: string;
  alternatives: BinaryAlternative[];
  satisfied: boolean;
}

/** Backend-computed availability for one registered tool's binary requirements. */
export interface ToolAvailabilityInfo {
  name: string;
  available: boolean;
  binaries?: string[];
  missing?: string[];
  requirements?: BinaryRequirement[];
  requiresPrivilege: boolean;
}
