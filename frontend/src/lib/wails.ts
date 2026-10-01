/**
 * lib/wails.ts — satu-satunya titik import Wails di UI.
 * Semua event dan binding diberi tipe eksplisit; komponen tidak
 * boleh meng-import wailsjs secara langsung (PLAN 01 §6).
 *
 * Fallback browser: saat UI dijalankan via `npm run dev` tanpa
 * backend (window.go tidak ada), settings jatuh ke localStorage
 * agar tema tetap bisa didevelop di browser biasa.
 */

type WailsBindings = Record<string, unknown>;

const hasBackend = (): boolean =>
  typeof window !== "undefined" && (window as { go?: WailsBindings }).go !== undefined;

// ============ tipe domain ============

export type Theme = "dark" | "light";

export type SettingsMap = Record<string, string>;

export interface WorkspaceInfo {
  path: string;
  dbSizeBytes: number;
}

// Nilai settings selalu string JSON — parse sekali di sini.
export function parseSetting(raw: string | undefined): string | undefined {
  if (raw === undefined) return undefined;
  try {
    const v = JSON.parse(raw);
    return typeof v === "string" ? v : String(v);
  } catch {
    return raw;
  }
}

function encodeSetting(value: string): string {
  return JSON.stringify(value);
}

// ============ bindings ============

async function callBinding<T>(method: string, ...args: unknown[]): Promise<T> {
  const go = (window as { go?: { main?: { App?: WailsBindings } } }).go;
  const fn = go?.main?.App?.[method] as ((...a: unknown[]) => Promise<T>) | undefined;
  if (typeof fn !== "function") {
    throw new Error(`wails: binding ${method} unavailable`);
  }
  return fn(...args);
}

// Fallback localStorage (dev browser saja).
const LS_KEY = "agent1337.settings";

function localSettings(): SettingsMap {
  try {
    return JSON.parse(localStorage.getItem(LS_KEY) ?? "{}") as SettingsMap;
  } catch {
    return {};
  }
}

function saveLocalSettings(map: SettingsMap): void {
  localStorage.setItem(LS_KEY, JSON.stringify(map));
}

export async function getSettings(): Promise<SettingsMap> {
  if (!hasBackend()) return localSettings();
  return callBinding<SettingsMap>("SettingsGet");
}

export async function saveSettings(patch: SettingsMap): Promise<SettingsMap> {
  const encoded = Object.fromEntries(
    Object.entries(patch).map(([k, v]) => [k, encodeSetting(v)]),
  );
  if (!hasBackend()) {
    const merged = { ...localSettings(), ...encoded };
    saveLocalSettings(merged);
    return merged;
  }
  return callBinding<SettingsMap>("SettingsSave", encoded);
}

export async function getWorkspaceInfo(): Promise<WorkspaceInfo | null> {
  if (!hasBackend()) return null;
  try {
    return await callBinding<WorkspaceInfo>("WorkspaceInfo");
  } catch {
    return null;
  }
}

// ============ events ============
// Kontrak event: <domain>:<action> (PLAN 01 §5). Phase 0 belum ada
// event backend; tipe didefinisikan di sini agar komponen Phase 1+
// tinggal memakai. Wajib EventsOff saat unmount.

type EventCallback<T> = (payload: T) => void;

interface EventAPI {
  EventsOn: (name: string, cb: (...data: unknown[]) => void) => void;
  EventsOff: (name: string) => void;
}

function eventAPI(): EventAPI | null {
  return (window as { runtime?: EventAPI }).runtime ?? null;
}

/** Subscribe event Wails dengan tipe; mengembalikan fungsi unsubscribe. */
export function onEvent<T>(name: string, cb: EventCallback<T>): () => void {
  const api = eventAPI();
  if (!api) return () => undefined;
  api.EventsOn(name, (payload) => cb(payload as T));
  return () => api.EventsOff(name);
}
