// Provider, custom-provider, preset, balance, and test bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type {
  CustomProvider,
  CustomProvidersView,
  ProviderAccount,
  ProviderActivationOptions,
  ProviderActivationResult,
  ProviderInfo,
  ProviderPreset,
  ProviderTestResult,
} from "./types/provider";

export async function providerPresets(): Promise<ProviderPreset[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ProviderPreset[] | null>("ProviderPresets"));
}

export async function customProvidersList(): Promise<CustomProvidersView> {
  if (!hasBackend()) return { list: [], active: "" };
  try {
    const res = await callBinding<CustomProvidersView | null>(
      "CustomProvidersList",
    );
    return { list: asArray(res?.list), active: res?.active ?? "" };
  } catch {
    return { list: [], active: "" };
  }
}

export async function customProvidersSave(
  list: CustomProvider[],
): Promise<CustomProvidersView> {
  const res = await callBinding<CustomProvidersView>(
    "CustomProvidersSave",
    list,
  );
  return { list: asArray(res.list), active: res.active };
}

/**
 * Probe /models and activate a custom provider. The structured result may be
 * confirmation_required (manual model, short-lived token) or blocked; callers
 * must handle all outcomes and never assume activation succeeded.
 */
export async function customProviderActivate(
  id: string,
  options: ProviderActivationOptions = {},
): Promise<ProviderActivationResult> {
  return callBinding<ProviderActivationResult>("CustomProviderActivate", id, options);
}

/** Extract the masked provider from an activated result or throw its error. */
export function requireActivatedProvider(
  result: ProviderActivationResult,
): CustomProvider {
  if (result.outcome === "activated") return result.provider;
  throw new Error(result.error || `Provider activation ${result.outcome}`);
}

export async function customProviderDeactivate(): Promise<void> {
  return callBinding<void>("CustomProviderDeactivate");
}

/** Daftar model dari endpoint SATU provider custom (key tersimpan). */
export async function customProviderModels(id: string): Promise<string[]> {
  return asArray(await callBinding<string[] | null>("CustomProviderModels", id));
}

export async function providerGet(): Promise<ProviderInfo | null> {
  if (!hasBackend()) return null;
  return callBinding<ProviderInfo>("ProviderGet");
}

/**
 * providerActivate mengaktifkan aplikasi dengan Developer API key:
 * key divalidasi ke gateway, model dipilih gateway, key disimpan lokal.
 */
export async function providerActivate(key: string): Promise<ProviderInfo> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<ProviderInfo>("ProviderActivate", key);
}

/** providerBalance mengambil saldo kredit + usage dari /api/me. */
export async function providerBalance(): Promise<ProviderAccount | null> {
  if (!hasBackend()) return null;
  return callBinding<ProviderAccount | null>("ProviderBalance");
}

/**
 * providerModels mengambil daftar model yang ditawarkan gateway untuk key
 * aktif (GET /v1/models) — dipakai UI untuk membangun picker pilihan
 * model, sehingga user bisa memilih model yang sesuai dengan pekerjaannya.
 */
export async function providerModels(): Promise<string[]> {
  if (!hasBackend()) return [];
  return callBinding<string[]>("ProviderModels");
}

/**
 * providerSetModel menyimpan model yang dipilih user. Model harus ada
 * dalam daftar gateway — dipakai sebagai model untuk percakapan baru.
 */
export async function providerSetModel(model: string): Promise<ProviderInfo> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<ProviderInfo>("ProviderSetModel", model);
}

export async function providerTest(): Promise<ProviderTestResult> {
  if (!hasBackend()) return { ok: false, latencyMs: 0, error: "backend not running" };
  return callBinding<ProviderTestResult>("ProviderTest");
}
