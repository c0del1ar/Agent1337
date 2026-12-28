import type { ProviderInfo, ProviderStatusEvent } from "./wails";
import { providerFailureGuidance } from "./providerErrors";

export interface ProviderStatusView {
  label: string;
  detail: string;
  tone: "ok" | "error" | "warn" | "idle";
}

export function providerStatusView(
  status: ProviderStatusEvent | null | undefined,
  configured: boolean | null | undefined,
  verification?: string | null,
): ProviderStatusView {
  if (verification === "configuration_error") {
    return {
      label: "Configuration error",
      detail: "Repair or deactivate the invalid route in Settings → AI Runtime.",
      tone: "error",
    };
  }
  if (configured === false || verification === "not_configured") {
    return { label: "Not configured", detail: "Choose a provider in Settings → AI Runtime.", tone: "warn" };
  }
  const failure = providerFailureGuidance(verification);
  if (failure) {
    return {
      label: verification === "verification_unavailable" ? "Verification unavailable" : failure.title,
      detail: failure.recovery,
      tone: verification === "verification_unavailable" ? "warn" : "error",
    };
  }
  if (verification === "active_unverified") {
    return {
      label: "Active · not verified",
      detail: "Manual model activation. The endpoint could not be verified. Chat may fail.",
      tone: "warn",
    };
  }
  // A chat heartbeat is separate evidence. It cannot clear a failed probe.
  if (status && !status.ok) {
    return {
      label: "Last turn failed",
      detail: "Review the active connection in Settings → AI Runtime.",
      tone: "error",
    };
  }
  if (status?.ok && status.latencyMs != null) {
    return {
      label: status.latencyMs + "ms",
      detail: "Last provider request succeeded in " + status.latencyMs + " ms.",
      tone: "ok",
    };
  }
  if (verification === "endpoint_verified") {
    return {
      label: "Endpoint verified",
      detail: "Model list checked this session. Chat and billing were not tested.",
      tone: "ok",
    };
  }
  if (configured) {
    return {
      label: "Active · not checked",
      detail: "Test the endpoint to check this session’s model list.",
      tone: "idle",
    };
  }
  return { label: "Status unknown", detail: "Provider status unavailable.", tone: "idle" };
}

export function connectionStatus(info?: ProviderInfo | null, active = true): ProviderStatusView {
  if (!active) return { label: "Inactive", detail: "New turns use another connection.", tone: "idle" };
  const configured = info && Boolean(info.custom || info.hasKey);
  const status = providerStatusView(null, configured, info?.verification);
  if (!configured || status.label.startsWith("Active") || info?.verification === "configuration_error")
    return status;
  return { ...status, label: "Active · " + status.label };
}
