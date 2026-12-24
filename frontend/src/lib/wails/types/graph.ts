// Domain types for graph — re-exported by lib/wails.ts.

import type { Finding } from "./findings";
import type { EvidenceRef } from "./traffic";

/** Aset proyek dari graf persisten (P1 core-gaps). */
export interface Asset {
  id: string;
  projectId: string;
  kind: string; // host|ip|url|domain|service|tech|other
  value: string;
  host?: string;
  ip?: string;
  service?: string;
  tech?: string;
  firstSeen: number;
  lastSeen: number;
  metaJson?: string;
}

export interface AssetObservation {
  id: string;
  projectId: string;
  assetId: string;
  taskId?: string;
  conversationId?: string;
  sourceTool?: string;
  observedAt: number;
  detail?: string;
}

export interface AssetEdgeView {
  relation: string;
  direction: "outgoing" | "incoming";
  asset: Asset;
}

export interface AssetFindingView {
  finding: Finding;
  evidence: EvidenceRef[];
}

export interface AssetDetailView {
  asset: Asset;
  relatedFindings: AssetFindingView[];
  coverage: CoverageEntry[];
  observations: AssetObservation[];
  edges: AssetEdgeView[];
}

/** Satu baris ledger coverage proyek (aset × teknik). */
export interface CoverageEntry {
  id: string;
  projectId: string;
  asset: string;
  technique: string;
  status: string; // tested|finding|skipped|planned
  note?: string;
  sourceTool?: string;
  taskId?: string;
  createdAt: number;
  updatedAt: number;
}
