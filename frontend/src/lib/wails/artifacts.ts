// Artifact preview and hexdump bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { HexDump } from "./types/artifacts";

export async function artifactPreview(path: string): Promise<string> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<string>("ArtifactPreview", path);
}

/** artifactHex membaca jendela file artifact sebagai hexdump (read-only). */
export async function artifactHex(
  path: string,
  offset: number,
  length: number,
): Promise<HexDump | null> {
  if (!hasBackend()) return null;
  try {
    const dump = await callBinding<HexDump>("ArtifactHex", path, offset, length);
    return dump ? { ...dump, rows: asArray(dump.rows) } : null;
  } catch {
    return null;
  }
}
