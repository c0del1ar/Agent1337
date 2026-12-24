// Domain types for playbooks — re-exported by lib/wails.ts.

import type { BinaryAlternative, ToolAvailabilityInfo, ToolParam } from "./tools";

/**
 * Playbook (PLAN/08 post-MVP): rantai tool tersimpan, dijalankan ulang
 * per proyek lewat gateway yang sama (validasi, gate, audit tetap
 * berlaku). Slot {{N}} di param string diganti "task:<id>" langkah ke-N.
 * Run berjalan async; progres lewat event playbook:step.
 */
export interface PlaybookStep {
  tool: string;
  params?: Record<string, unknown>;
}

export interface Playbook {
  id: string;
  name: string;
  description?: string;
  steps: PlaybookStep[];
  createdAt: number;
}

export interface PlaybookRunView {
  playbookId: string;
  projectId: string;
  convId: string;
  runId: string;
  steps: number;
}

export interface PlaybookStepEvent {
  playbookId: string;
  projectId?: string;
  runId?: string;
  name: string;
  convId: string;
  step: number;
  total: number;
  status: "running" | "done" | "failed" | "waiting" | "paused";
  taskId?: string;
  error?: string;
}

export interface PlaybookInputField {
  step: number;
  tool: string;
  name: string;
  type: ToolParam["type"];
  required: boolean;
  default?: unknown;
  description?: string;
  enum?: string[];
  min?: number;
  max?: number;
  schema?: Record<string, unknown>;
  value: unknown;
  usesSlot?: boolean;
  usesSlotRefs?: number[];
  missing?: boolean;
}

export interface PlaybookStepInspection {
  step: number;
  tool: string;
  description?: string;
  category?: string;
  kind?: string;
  riskLevel?: string;
  inputKind?: string;
  offensive?: boolean;
  requiresPrivilege?: boolean;
  binaries?: string[];
  availability?: ToolAvailabilityInfo;
  params: Record<string, unknown>;
  cleanParams?: Record<string, unknown>;
  fields: PlaybookInputField[];
  validationError?: string;
}

export interface PlaybookDependency {
  name: string;
  kind: string;
  required: boolean;
  satisfied: boolean;
  alternatives?: BinaryAlternative[];
  usedBySteps?: number[];
}

export interface PlaybookInspection {
  id?: string;
  name: string;
  description?: string;
  createdAt?: number;
  steps: PlaybookStepInspection[];
  inputs: PlaybookInputField[];
  dependencies: PlaybookDependency[];
  valid: boolean;
  available: boolean;
  ready: boolean;
  requiresPrivilege?: boolean;
  offensive?: boolean;
  errors: string[];
}
