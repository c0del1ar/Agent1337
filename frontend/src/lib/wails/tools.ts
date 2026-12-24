// Tool catalog, availability, and dev-mode execution bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { GatewayResult } from "./types/common";
import type { ToolAvailabilityInfo, ToolInfo } from "./types/tools";

export async function toolList(): Promise<ToolInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ToolInfo[] | null>("ToolList"));
}

/** Read-only binary availability check for one tool (a|b alternatives supported). */
export async function toolAvailability(name: string): Promise<ToolAvailabilityInfo | null> {
  if (!hasBackend()) return null;
  return callBinding<ToolAvailabilityInfo>("ToolAvailability", name);
}

/** Batch availability inventory for every registered tool (read-only metadata). */
export async function toolAvailabilityAll(): Promise<ToolAvailabilityInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ToolAvailabilityInfo[] | null>("ToolAvailabilityAll"));
}

export async function devRunTool(
  tool: string,
  args: Record<string, unknown>,
): Promise<GatewayResult> {
  if (!hasBackend()) {
    return { status: "error", error: "backend not running (wails dev)" };
  }
  return callBinding<GatewayResult>("DevRunTool", tool, args);
}
