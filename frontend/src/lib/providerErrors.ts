// Structured provider failure guidance. Backend results carry stable
// failureKind values; UI copy stays consistent across Settings, ModelFlyout,
// and Library Integrations.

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
    recovery: "The endpoint does not support /models discovery or returned an invalid response. Review the endpoint, then explicitly confirm manual activation if offered.",
  },
  timeout: {
    title: "Request timed out",
    recovery: "The provider did not respond in time. Check the endpoint and network, then retry.",
  },
  save_failed: {
    title: "Save failed",
    recovery: "The change was not saved and the previous configuration is intact. Review the fields and retry.",
  },
  redirect_blocked: {
    title: "Redirect blocked",
    recovery: "The endpoint redirected the request. Redirects are blocked to protect credentials — use the final provider Base URL directly.",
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
  return GUIDANCE[kind] ?? null;
}

export function providerErrorText(
  kind: string | null | undefined,
  fallback: string | null | undefined,
): string {
  const guide = providerFailureGuidance(kind);
  if (guide) {
    const detail = fallback?.trim();
    return detail && !detail.toLowerCase().includes(guide.title.toLowerCase())
      ? `${guide.title}: ${detail} — ${guide.recovery}`
      : `${guide.title} — ${guide.recovery}`;
  }
  return fallback?.trim() || "Provider operation failed";
}

export type { ProviderFailureKind };

// Wails rejects discovery calls with a string. This classification is
// display-only. Activation eligibility always comes from the backend.
export function discoveryFailure(error: unknown): string {
  const text = String(error);
  if (/authenticat|401|403|check the API key|bad key/i.test(text)) return providerErrorText("auth_failed", null);
  if (/redirect/i.test(text)) return providerErrorText("redirect_blocked", null);
  if (/timeout|timed out|deadline/i.test(text)) return providerErrorText("timeout", null);
  if (/model unavailable|not offered|choose a model/i.test(text)) return providerErrorText("model_unavailable", null);
  if (/404|405|501|unsupported|verification unavailable/i.test(text)) return providerErrorText("verification_unavailable", null);
  return providerErrorText("connection_failed", null);
}
