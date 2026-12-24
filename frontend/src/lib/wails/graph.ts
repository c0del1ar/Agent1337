// Project asset graph and coverage ledger bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { Asset, AssetDetailView, CoverageEntry } from "./types/graph";

export async function assetDetail(projectId: string, assetId: string): Promise<AssetDetailView> {
  return callBinding<AssetDetailView>("AssetDetail", projectId, assetId);
}

export async function assetsList(projectId: string): Promise<Asset[]> {
  if (!hasBackend() || !projectId) return [];
  try {
    return asArray(await callBinding<Asset[] | null>("AssetsList", projectId));
  } catch {
    return [];
  }
}

export async function assetCounts(projectId: string): Promise<Record<string, number>> {
  if (!hasBackend() || !projectId) return {};
  try {
    return (await callBinding<Record<string, number> | null>("AssetCounts", projectId)) ?? {};
  } catch {
    return {};
  }
}

export async function coverageList(projectId: string): Promise<CoverageEntry[]> {
  if (!hasBackend() || !projectId) return [];
  try {
    return asArray(await callBinding<CoverageEntry[] | null>("CoverageList", projectId));
  } catch {
    return [];
  }
}

export async function coverageCounts(projectId: string): Promise<Record<string, number>> {
  if (!hasBackend() || !projectId) return {};
  try {
    return (await callBinding<Record<string, number> | null>("CoverageCounts", projectId)) ?? {};
  } catch {
    return {};
  }
}
