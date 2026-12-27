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
  verification?: string | null,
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
  switch (verification) {
    case "auth_failed":
      return {
        label: "Auth failed",
        detail: "Provider key rejected — update the API key in Settings → API & Provider",
        tone: "error",
      };
    case "connection_failed":
      return {
        label: "Connection failed",
        detail: "Provider endpoint unreachable — check Base URL and connectivity in Settings",
        tone: "error",
      };
    case "redirect_blocked":
      return {
        label: "Redirect blocked",
        detail: "Provider redirected a request — use the final Base URL directly in Settings",
        tone: "error",
      };
    case "timeout":
      return {
        label: "Timed out",
        detail: "Provider check timed out — check endpoint connectivity and retry",
        tone: "error",
      };
    case "model_unavailable":
      return {
        label: "Model unavailable",
        detail: "Selected model is not offered by the active provider — choose another model",
        tone: "error",
      };
    case "verification_unavailable":
      return {
        label: "Verification unavailable",
        detail: "Endpoint discovery is unavailable or invalid — review the endpoint and manual model",
        tone: "warn",
      };
    case "configuration_error":
      return {
        label: "Configuration error",
        detail: "Saved provider configuration is invalid — repair or deactivate it in Settings → API & Provider",
        tone: "error",
      };
    case "active_unverified":
      return {
        label: "Active · not verified",
        detail: "Manual model activation — endpoint has not been verified",
        tone: "warn",
      };
    case "not_checked":
      return {
        label: "Configured · not checked",
        detail: "Provider configured — run Test endpoint in Settings to verify the endpoint",
        tone: "idle",
      };
    case "endpoint_verified":
      return {
        label: "Endpoint verified",
        detail: "Endpoint verified via /models — no runtime heartbeat yet",
        tone: "ok",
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
