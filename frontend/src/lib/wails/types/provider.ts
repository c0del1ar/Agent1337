// Domain types for provider — re-exported by lib/wails.ts.

// ---- provider ----

export interface ProviderInfo {
  baseUrl: string;
  model: string;
  hasKey: boolean;
  keyMask?: string;
  /** Key berasal dari env AGENT1337_API_KEY, bukan settings. */
  fromEnv?: boolean;
  /** Daftar model yang ditawarkan gateway — untuk picker pilihan user. */
  models?: string[];
  custom?: boolean;
  customName?: string;
}

export interface ProviderTestResult {
  ok: boolean;
  latencyMs: number;
  error?: string;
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

/** Provider custom (BYO endpoint) milik user — OpenAI-compatible. */
export interface CustomProvider {
  id: string;
  name: string;
  baseUrl: string;
  apiKey: string; // boleh kosong (server lokal)
  model?: string;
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

/** Daftar provider custom + id yang aktif ("" = Developer API). */
export interface CustomProvidersView {
  list: CustomProvider[] | null;
  active: string;
}
