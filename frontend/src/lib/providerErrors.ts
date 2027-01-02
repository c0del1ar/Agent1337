// Structured provider failure guidance. Backend results carry stable
// failureKind values; UI copy stays consistent across Settings, ModelFlyout,
// and Library Integrations.

import { DesktopError } from "./wails/error";
import type { ProviderFailureKind } from "./wails";

export interface ProviderFailureGuidance {
  title: string;
  recovery: string;
}

const GUIDANCE: Record<string, ProviderFailureGuidance> = {
  auth_failed: {
    title: "Authentication failed",
    recovery: "Check the API key for this provider, enter a valid replacement, and try again.",
  },
  connection_failed: {
    title: "Connection failed",
    recovery: "Check the provider Base URL and that the endpoint is reachable, then try again.",
  },
  model_unavailable: {
    title: "Model unavailable",
    recovery: "Choose a model that the endpoint offers, or enter a valid manual model name.",
  },
  not_configured: {
    title: "Not configured",
    recovery: "Activate the Agent1337 Developer API with an API key or select a custom provider.",
  },
  verification_unavailable: {
    title: "Endpoint verification unavailable",
    recovery:
      "The endpoint does not support /models discovery or returned an invalid response. Review the endpoint, then explicitly confirm manual activation if offered.",
  },
  timeout: {
    title: "Request timed out",
    recovery: "The provider did not respond in time. Check the endpoint and network, then retry.",
  },
  save_failed: {
    title: "Save failed",
    recovery:
      "The change was not saved and the previous configuration is intact. Review the fields and retry.",
  },
  redirect_blocked: {
    title: "Redirect blocked",
    recovery:
      "The endpoint redirected the request. Redirects are blocked to protect credentials — use the final provider Base URL directly.",
  },
  configuration_error: {
    title: "Provider configuration error",
    recovery: "Review or repair the saved provider configuration in Settings → AI Runtime.",
  },
  provider_error: {
    title: "Provider rejected the request",
    recovery: "Review the provider account, quota/rate limits, and endpoint configuration, then retry.",
  },
};

export function providerFailureGuidance(kind?: string | null): ProviderFailureGuidance | null {
  if (!kind) return null;
  return Object.hasOwn(GUIDANCE, kind) ? GUIDANCE[kind] : null;
}

export function providerErrorText(
  kind: string | null | undefined,
  _detail: string | null | undefined,
): string {
  const guide = providerFailureGuidance(kind);
  return guide
    ? `${guide.title} — ${guide.recovery}`
    : "Provider operation failed. Review AI Runtime and retry.";
}

// Never display Wails rejections directly. They can include endpoint or storage details.
export function providerReadError(error: unknown): string {
  if (error instanceof DesktopError && providerFailureGuidance(error.code)) return providerErrorText(error.code, null);
  if (/db locked|database is locked/i.test(String(error))) return "Storage is busy. Retry in a moment.";
  if (/active custom provider|invalid configuration/i.test(String(error)))
    return "Review the invalid route in AI Runtime.";
  return "Check workspace access and retry.";
}

// Only local validation guards with fixed text may be shown verbatim.
export class ProviderGuardError extends Error {}

export function providerChangeError(error: unknown): string {
  if (error instanceof DesktopError && providerFailureGuidance(error.code)) return providerErrorText(error.code, null);
  if (error instanceof ProviderGuardError) return error.message;
  const text = String(error);
  if (/catalog changed|revision|stale|no longer in the loaded catalog/i.test(text))
    return "The provider catalog changed since it was loaded. Reload and review the changes before saving.";
  if (/confirmation|expired token/i.test(text))
    return "Activation confirmation expired or changed. Check the endpoint and start activation again.";
  if (/in progress/i.test(text)) return "Another provider change is in progress. Wait and retry.";
  if (/malformed|invalid configuration|base URL|credential.*endpoint/i.test(text))
    return providerErrorText("configuration_error", null);
  return (
    classifiedProbeFailure(text) ?? "Could not save the provider change. Check workspace storage and retry."
  );
}

export type { ProviderFailureKind };

// Wails rejects discovery calls with a string. This classification is
// display-only. Activation eligibility always comes from the backend.
function classifiedProbeFailure(text: string): string | null {
  if (/authenticat|401|403|API key|bad key/i.test(text)) return providerErrorText("auth_failed", null);
  if (/redirect/i.test(text)) return providerErrorText("redirect_blocked", null);
  if (/timeout|timed out|deadline/i.test(text)) return providerErrorText("timeout", null);
  if (/model unavailable|not offered|choose a model/i.test(text))
    return providerErrorText("model_unavailable", null);
  if (/404|405|501|unsupported|verification unavailable/i.test(text))
    return providerErrorText("verification_unavailable", null);
  if (/connection|unreachable|dial tcp/i.test(text)) return providerErrorText("connection_failed", null);
  return null;
}

export function discoveryFailure(error: unknown): string {
  if (error instanceof DesktopError && providerFailureGuidance(error.code)) return providerErrorText(error.code, null);
  return classifiedProbeFailure(String(error)) ?? providerErrorText("connection_failed", null);
}
