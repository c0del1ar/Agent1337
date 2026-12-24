// Domain types for traffic — re-exported by lib/wails.ts.

/** Read-only project traffic contracts (Phase 0). */
export interface TrafficFilter {
  host?: string;
  method?: string;
  search?: string;
  limit?: number;
}

export interface TrafficSummary {
  id: string;
  conversationId?: string;
  source: string;
  method: string;
  url: string;
  host: string;
  scheme?: string;
  respStatus?: number;
  durationMs?: number;
  startedAt: number;
  hasReqBody: boolean;
  hasRespBody: boolean;
  reqBodySha256?: string;
  respBodySha256?: string;
}

export interface TrafficFlowDetail extends TrafficSummary {
  reqHeaders?: string;
  reqBody?: string;
  respHeaders?: string;
  respBody?: string;
}

export interface EvidenceRef {
  ref: string;
  kind: "task" | "attachment" | "traffic" | "unknown";
  id: string;
  found: boolean;
  summary?: string;
  origin?: string;
  timestamp?: number;
  taskId?: string;
  conversationId?: string;
}

export interface AttachmentEvidencePreview {
  attachmentId: string;
  filename: string;
  sizeBytes: number;
  lines: string[];
  truncated: boolean;
}
