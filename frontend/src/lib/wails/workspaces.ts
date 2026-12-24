// Project workspace registry and workspace info/open bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { WorkspaceEntry, WorkspaceInfo } from "./types/workspace";

export async function getWorkspaceInfo(): Promise<WorkspaceInfo | null> {
  if (!hasBackend()) return null;
  try {
    return await callBinding<WorkspaceInfo>("WorkspaceInfo");
  } catch {
    return null;
  }
}

export async function workspaceOpen(path: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("WorkspaceOpen", path);
}

/**
 * Proyek multi-workspace: daftar folder tempat bukti file (Results,
 * Attachments) percakapan terikat proyek ditulis. Add membuka dialog
 * pilih folder; Remove melepas dari registri TANPA menghapus folder.
 */
export async function workspaceList(): Promise<WorkspaceEntry[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<WorkspaceEntry[]>("WorkspaceList"));
  } catch {
    return [];
  }
}

export async function workspaceAdd(): Promise<WorkspaceEntry | null> {
  return callBinding<WorkspaceEntry | null>("WorkspaceAdd");
}

/** Create a managed project below <workspace>/Projects (filesystem + registry only). */
export async function workspaceCreate(name: string): Promise<WorkspaceEntry | null> {
  if (!hasBackend()) return null;
  return callBinding<WorkspaceEntry | null>("WorkspaceCreate", name);
}

export async function workspaceRemove(id: string): Promise<void> {
  return callBinding<void>("WorkspaceRemove", id);
}

/** Buka folder root proyek di file manager OS (ID divalidasi backend). */
export async function workspaceOpenRoot(id: string): Promise<void> {
  return callBinding<void>("WorkspaceOpenRoot", id);
}
