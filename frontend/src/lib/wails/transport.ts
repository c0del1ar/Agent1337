// Keep framework globals here so the domain adapters can use the v3
// transport without changing callers or the browser development fallback.
type Bindings = Record<string, unknown>;

interface Runtime {
  EventsOn?: (name: string, callback: (...data: unknown[]) => void) => () => void;
  BrowserOpenURL?: (url: string) => void;
}

function desktopWindow() {
  return typeof window === "undefined"
    ? undefined
    : window as Window & { go?: { main?: { App?: Bindings } }; runtime?: Runtime };
}

export const desktopTransport = {
  hasBackend(): boolean {
    // Partial desktop injection still belongs to the desktop. Otherwise a
    // failed settings write could look successful in browser localStorage.
    const host = desktopWindow();
    return host?.go !== undefined || host?.runtime !== undefined;
  },

  async invoke<T>(method: string, ...args: unknown[]): Promise<T> {
    const fn = desktopWindow()?.go?.main?.App?.[method] as ((...args: unknown[]) => Promise<T>) | undefined;
    if (typeof fn !== "function") {
      throw new Error(`wails: binding ${method} unavailable`);
    }
    return fn(...args);
  },

  subscribe<T>(name: string, receive: (payload: T) => void): () => void {
    const dispose = desktopWindow()?.runtime?.EventsOn?.(name, (payload) => receive(payload as T));
    return typeof dispose === "function" ? dispose : () => undefined;
  },

  openExternalURL(url: string): boolean {
    const runtime = desktopWindow()?.runtime;
    if (!/^https?:\/\//i.test(url) || typeof runtime?.BrowserOpenURL !== "function") {
      return false;
    }
    try {
      new URL(url);
    } catch {
      return false;
    }
    runtime.BrowserOpenURL(url);
    return true;
  },
};
