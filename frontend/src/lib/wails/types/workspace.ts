// Domain types for workspace — re-exported by lib/wails.ts.

export interface WorkspaceInfo {
  path: string;
  dbSizeBytes: number;
}

/** Satu proyek (workspace) terdaftar — folder data Results/Attachments. */
export interface WorkspaceEntry {
  id: string;
  name: string;
  path: string;
}
