// Domain types for provider — re-exported by lib/wails.ts.

// ---- provider ----

export interface ProviderInfo {
  protocol?: "anthropic";
  baseUrl: string;
  model: string;
  hasKey: boolean;
  keyMask?: string;
  /** Key berasal dari env AGENT1337_API_KEY, bukan settings. */
  fromEnv?: boolean;
  /** Daftar model yang ditawarkan gateway — untuk picker pilihan user. */
  models?: string[];
  imageInput?: "supported" | "unsupported";
  /** Levels explicitly advertised for the selected model. Null means unreported. */
  reasoningEfforts?: string[] | null;
  custom?: boolean;
  customName?: string;
  /** Session-only verification evidence for the active route. */
  verification?: string;
}

export interface ProviderTestResult {
  ok: boolean;
  latencyMs: number;
  error?: string;
  failureKind?: string;
  httpStatus?: number;
  verification?: string;
}

export type ProviderFailureKind =
  | "auth_failed"
  | "connection_failed"
  | "model_unavailable"
  | "not_configured"
  | "verification_unavailable"
  | "timeout"
  | "save_failed"
  | "redirect_blocked"
  | "configuration_error"
  | "provider_error";

export interface ProviderActivationOptions {
  confirmationToken?: string;
}

export interface ProviderActivationResult {
  outcome: "activated" | "confirmation_required" | "blocked";
  provider: CustomProvider;
  model: string;
  verified: boolean;
  verification: string;
  failureKind?: ProviderFailureKind | string;
  error?: string;
  confirmationToken?: string;
  models?: string[];
}

/** Saldo + usage dari GET /api/me — metering ada di sisi server (PLAN/09). */
export interface ProviderUsage {
  requests?: number;
  creditsUsed?: number;
  tokensIn?: number;
  tokensOut?: number;
}

export interface ProviderAccount {
  id?: string;
  creditBalance?: number;
  usage?: ProviderUsage;
}

/** Detak kesehatan LLM (PLAN/01 §5) — dikirim tiap panggilan StreamChat. */
export interface ProviderStatusEvent {
  ok: boolean;
  latencyMs: number;
  error?: string;
  /** Waktu event diterima UI (client clock), untuk usia dot. */
  at?: number;
}

// ---- custom providers ----

/** An omitted protocol preserves the original OpenAI-compatible route. */
export interface CustomProvider {
  protocol?: "anthropic";
  id: string;
  name: string;
  baseUrl: string;
  apiKey: string; // boleh kosong (server lokal)
  model?: string;
  /** Request-only: explicitly clear the stored key when switching endpoints. */
  clearApiKey?: boolean;
}

/** Preset endpoint populer — satu klik mengisi form tambah. */
export interface ProviderPreset {
  id: string;
  name: string;
  baseUrl: string;
  docs?: string;
  defaultModel?: string;
  description?: string;
  keyOptional?: boolean;
}

/** Intake issue for a malformed/invalid persisted custom-provider entry. */
export interface CustomProviderIssue {
  index: number;
  id?: string;
  name?: string;
  baseUrl?: string;
  model?: string;
  error: string;
}

/** Daftar provider custom + id yang aktif ("" = Developer API). */
export interface CustomProvidersView {
  list: CustomProvider[] | null;
  active: string;
  revision?: string;
  issues?: CustomProviderIssue[];
  activeError?: string;
}

export interface CustomProvidersSaveRequest {
  providers: CustomProvider[];
  expectedRevision: string;
  dropInvalid?: boolean;
}
