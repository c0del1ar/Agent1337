// Domain types for workbench — re-exported by lib/wails.ts.

import type { HexRow } from "./artifacts";

// ---- Contextual Workbench (project-scoped, read-only, bounded) ----

export interface WorkbenchFileEntry {
  name: string;
  path: string;
  isDir: boolean;
  sizeBytes: number;
  modTime: number;
}

export interface WorkbenchFileList {
  projectId: string;
  path: string;
  entries: WorkbenchFileEntry[];
  truncated?: boolean;
}

export interface WorkbenchFilePreview {
  projectId: string;
  path: string;
  name: string;
  sizeBytes: number;
  modTime: number;
  kind: "text" | "image" | "binary";
  content?: string;
  dataUrl?: string;
  hex?: HexRow[];
  truncated?: boolean;
  message?: string;
}

export interface WorkbenchTaskSummary {
  id: string;
  tool: string;
  status: string;
  runId?: string;
  conversationId?: string;
  createdAt: number;
  startedAt?: number;
  finishedAt?: number;
  failReason?: string;
}

export interface WorkbenchTaskContext extends WorkbenchTaskSummary {
  projectId: string;
  params?: Record<string, unknown>;
  counters?: Record<string, number>;
}

export interface WorkbenchArtifact {
  id: string;
  taskId: string;
  name: string;
  path?: string;
  kind: string;
  sizeBytes: number;
  entries?: number;
  createdAt: number;
  projectId: string;
  tool?: string;
  taskStatus?: string;
  runId?: string;
  conversationId?: string;
  readable: boolean;
  unavailable?: string;
}
