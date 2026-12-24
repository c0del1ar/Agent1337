// Shared Wails invocation and browser-backend plumbing.

type WailsBindings = Record<string, unknown>;

export const hasBackend = (): boolean =>
  typeof window !== "undefined" && (window as { go?: WailsBindings }).go !== undefined;

/**
 * Go nil-slice di-serialisasi menjadi null, bukan []. Semua binding
 * yang mengembalikan array wajib lewat sini (boundary defense).
 */
export function asArray<T>(value: T[] | null | undefined): T[] {
  return Array.isArray(value) ? value : [];
}

// ============ bindings ============

export async function callBinding<T>(method: string, ...args: unknown[]): Promise<T> {
  const go = (window as { go?: { main?: { App?: WailsBindings } } }).go;
  const fn = go?.main?.App?.[method] as ((...a: unknown[]) => Promise<T>) | undefined;
  if (typeof fn !== "function") {
    throw new Error(`wails: binding ${method} unavailable`);
  }
  return fn(...args);
}
