// Project findings bindings.

import { asArray, callBinding } from "./core";
import type { Finding, FindingDetailView } from "./types/findings";

/** Graf transisi sah — sumber kebenaran sama dengan backend. */
export const FINDING_NEXT_STATES: Record<string, string[]> = {
  draft: ["submitted"],
  submitted: ["triaged", "duplicate", "not_applicable", "informative"],
  triaged: ["resolved", "duplicate", "not_applicable", "informative"],
};

export async function findingsList(projectId: string): Promise<Finding[]> {
  return asArray(await callBinding<Finding[] | null>("FindingsList", projectId));
}

/** Simpan temuan (id kosong = baru). Validasi backend: severity/cvss/vrt. */
export async function findingsSave(
  projectId: string,
  f: Finding,
): Promise<Finding> {
  return callBinding<Finding>("FindingsSave", projectId, { ...f, state: f.state ?? "" });
}

export async function findingsDelete(projectId: string, id: string): Promise<void> {
  return callBinding<void>("FindingsDelete", projectId, id);
}

/** Pindah state temuan sepanjang graf sah (meta laporan + bounty ikut). */
export async function findingSetState(
  projectId: string,
  id: string,
  state: string,
  reportUrl = "",
  reportId = "",
  bounty = 0,
  currency = "",
): Promise<Finding> {
  return callBinding<Finding>("FindingSetState", projectId, id, state, reportUrl, reportId, bounty, currency);
}

/** Render markdown template TANPA menulis file (untuk copy clipboard). */
export async function findingsRender(
  projectId: string,
  id: string,
  template: string,
): Promise<string> {
  return callBinding<string>("FindingsRender", projectId, id, template);
}

/** Ekspor markdown (template: hackerone | bugcrowd | generic) → path file. */
export async function findingsExport(
  projectId: string,
  id: string,
  template: string,
): Promise<string> {
  return callBinding<string>("FindingsExport", projectId, id, template);
}

/** Project-scoped finding detail with asset, evidence metadata, and history. */
export async function findingDetail(projectId: string, id: string): Promise<FindingDetailView> {
  return callBinding<FindingDetailView>("FindingDetail", projectId, id);
}
