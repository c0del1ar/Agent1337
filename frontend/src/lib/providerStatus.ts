import type { ProviderStatusEvent } from "./wails";

export interface ProviderStatusView {
  label: string;
  detail: string;
  tone: "ok" | "error" | "warn" | "idle";
}

/**
 * Satu kosakata status provider untuk StatusBar, EmptyState, TaskSidebar,
 * dan ModelFlyout (F22): unconfigured ≠ offline ≠ ready.
 */
export function providerStatusView(
  status: ProviderStatusEvent | null | undefined,
  configured: boolean | null | undefined,
): ProviderStatusView {
  if (configured === false) {
    return {
      label: "Not configured",
      detail: "No API key configured — open Settings → API & Provider",
      tone: "warn",
    };
  }
  if (status?.ok) {
    const ms = status.latencyMs ?? 0;
    return { label: `${ms}ms`, detail: `Provider OK · ${ms}ms`, tone: "ok" };
  }
  if (status && !status.ok) {
    return {
      label: "Offline",
      detail: `Provider error: ${status.error ?? "unknown"}`,
      tone: "error",
    };
  }
  if (configured) {
    return {
      label: "Ready",
      detail: "Provider configured — no heartbeat yet",
      tone: "idle",
    };
  }
  return {
    label: "Status unknown",
    detail: "Provider status unknown",
    tone: "idle",
  };
}
