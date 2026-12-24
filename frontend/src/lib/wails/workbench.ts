// Contextual Workbench read-only bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { LogRow, ResultRow } from "./types/tasks";
import type {
  WorkbenchArtifact,
  WorkbenchFileList,
  WorkbenchFilePreview,
  WorkbenchTaskContext,
  WorkbenchTaskSummary,
} from "./types/workbench";

export async function workbenchFiles(projectId: string, path = ""): Promise<WorkbenchFileList> {
  if (!hasBackend()) return { projectId, path, entries: [] };
  const res = await callBinding<WorkbenchFileList>("WorkbenchFiles", projectId, path);
  return res ? { ...res, entries: asArray(res.entries) } : { projectId, path, entries: [] };
}

export async function workbenchFilePreview(projectId: string, path: string): Promise<WorkbenchFilePreview> {
  if (!hasBackend()) throw new Error("backend not running");
  const res = await callBinding<WorkbenchFilePreview>("WorkbenchFilePreview", projectId, path);
  return res ? { ...res, hex: asArray(res.hex) } : res;
}

export async function workbenchTasks(projectId: string, limit = 100): Promise<WorkbenchTaskSummary[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<WorkbenchTaskSummary[] | null>("WorkbenchTasks", projectId, limit));
}

export async function workbenchTask(projectId: string, taskId: string): Promise<WorkbenchTaskContext> {
  return callBinding<WorkbenchTaskContext>("WorkbenchTask", projectId, taskId);
}

export async function workbenchTaskLogs(projectId: string, taskId: string, limit = 300): Promise<LogRow[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<LogRow[] | null>("WorkbenchTaskLogs", projectId, taskId, limit));
}

export async function workbenchTaskResults(
  projectId: string,
  taskId: string,
  state = "",
  search = "",
  sortBy = "seq",
  sortDir = "asc",
  offset = 0,
  limit = 100,
): Promise<{ rows: ResultRow[]; total: number }> {
  if (!hasBackend()) return { rows: [], total: 0 };
  const page = await callBinding<{ rows: ResultRow[] | null; total: number }>(
    "WorkbenchTaskResults", projectId, taskId, state, search, sortBy, sortDir, offset, limit,
  );
  return { rows: asArray(page?.rows), total: page?.total ?? 0 };
}

export async function workbenchTaskArtifacts(projectId: string, taskId: string): Promise<WorkbenchArtifact[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<WorkbenchArtifact[] | null>("WorkbenchTaskArtifacts", projectId, taskId));
}

export async function workbenchArtifacts(projectId: string, limit = 200): Promise<WorkbenchArtifact[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<WorkbenchArtifact[] | null>("WorkbenchArtifacts", projectId, limit));
}

export async function workbenchArtifactPreview(projectId: string, artifactId: string): Promise<WorkbenchFilePreview> {
  if (!hasBackend()) throw new Error("backend not running");
  const res = await callBinding<WorkbenchFilePreview>("WorkbenchArtifactPreview", projectId, artifactId);
  return res ? { ...res, hex: asArray(res.hex) } : res;
}
