// Traffic capture and evidence-resolution bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type {
  AttachmentEvidencePreview,
  EvidenceRef,
  TrafficFilter,
  TrafficFlowDetail,
  TrafficSummary,
} from "./types/traffic";

export async function trafficList(
  projectId: string,
  filter: TrafficFilter = {},
): Promise<TrafficSummary[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<TrafficSummary[] | null>("TrafficList", projectId, filter));
}

export async function trafficGet(projectId: string, flowId: string): Promise<TrafficFlowDetail> {
  return callBinding<TrafficFlowDetail>("TrafficGet", projectId, flowId);
}

export async function evidenceResolve(projectId: string, refs: string[]): Promise<EvidenceRef[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<EvidenceRef[] | null>("EvidenceResolve", projectId, refs));
}

/** Explicit, project-scoped attachment preview (bounded lines). */
export async function evidenceAttachmentPreview(
  projectId: string,
  attachmentId: string,
): Promise<AttachmentEvidencePreview> {
  return callBinding<AttachmentEvidencePreview>(
    "EvidenceAttachmentPreview",
    projectId,
    attachmentId,
  );
}
