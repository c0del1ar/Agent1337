// Domain types for findings — re-exported by lib/wails.ts.

import type { Asset } from "./graph";
import type { EvidenceRef } from "./traffic";

/**
 * Temuan terstruktur per proyek (issue #22). Dibuat agent dari hasil
 * TERKONFIRMASI (finding_create) atau manual dari UI; diekspor sebagai
 * markdown per template platform.
 */
export interface Finding {
  id: string;
  projectId: string;
  conversationId?: string;
  taskSeq?: number;
  title: string;
  severity: string; // critical|high|medium|low|info
  cvssVector?: string;
  vrtId?: string;
  cwe?: string;
  asset: string;
  assetId?: string;
  /** Explicit additional/affected asset links from the finding_assets junction. */
  affectedAssetIds?: string[];
  platform?: string;
  bodyMd: string;
  remediationMd?: string;
  evidence: string; // JSON array string
  sourceTool?: string;
  /** Confidence is separate from severity; empty = unrated. */
  confidence?: string; // low|medium|high
  // Lifecycle (#23): transisi hanya lewat findingSetState.
  state?: string; // draft|submitted|triaged|resolved|duplicate|not_applicable|informative
  submittedAt?: number;
  platformReportUrl?: string;
  platformReportId?: string;
  bountyAmount?: number;
  currency?: string;
  resolvedAt?: number;
  createdAt: number;
  updatedAt: number;
}

export interface AffectedAssetView {
  asset: Asset;
  role: "primary" | "affected" | string;
  source?: string;
}

export interface FindingDetailView {
  finding: Finding;
  asset?: Asset;
  assets: AffectedAssetView[];
  evidence: EvidenceRef[];
  events: { findingId: string; fromState: string; toState: string; at: number }[];
  retests: {
    id: string;
    findingId: string;
    projectId: string;
    taskId?: string;
    tool?: string;
    result: string;
    note?: string;
    at: number;
  }[];
}
