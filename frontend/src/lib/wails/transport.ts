type Service = typeof import("../../../bindings/agent1337/app");
type Method = keyof Service;

interface DesktopBackend {
  methods: Partial<Record<Method, unknown>>;
  listen?: (name: string, receive: (payload: unknown) => void) => () => void;
  openURL?: (url: string) => Promise<void>;
}

let backend: DesktopBackend | undefined;

// Check the host before importing the runtime, which signals readiness on load.
export function hasNativeChannel(): boolean {
  const host = window as Window & {
    webkit?: { messageHandlers?: { external?: unknown } };
    chrome?: { webview?: unknown };
  };
  return Boolean(host.webkit?.messageHandlers?.external || host.chrome?.webview);
}

// Install before mounting React. Browser previews intentionally have no backend.
export function installDesktop(next?: DesktopBackend) {
  backend = next;
}

export const desktopTransport = {
  hasBackend(): boolean {
    return backend !== undefined;
  },

  async invoke<T>(method: Method, ...args: unknown[]): Promise<T> {
    const fn = backend?.methods[method];
    if (typeof fn !== "function") throw new Error(`wails: binding ${method} unavailable`);
    return fn(...args);
  },

  subscribe<T>(name: string, receive: (payload: T) => void): () => void {
    return backend?.listen?.(name, payload => receive(payload as T)) ?? (() => undefined);
  },

  openExternalURL(url: string): boolean {
    if (!backend?.openURL || !/^https?:\/\//i.test(url)) return false;
    try {
      new URL(url);
    } catch {
      return false;
    }
    void backend.openURL(url).catch(() => console.warn("Could not open the external link."));
    return true;
  },
};
