// App-managed browser session bindings.

import { callBinding } from "./core";
import type { BrowserPlatform, BrowserStatusAll } from "./types/browser";

export async function browserStatus(): Promise<BrowserStatusAll> {
  return callBinding<BrowserStatusAll>("BrowserStatus");
}

export async function browserLoginStart(platformId: string): Promise<BrowserPlatform> {
  return callBinding<BrowserPlatform>("BrowserLoginStart", platformId);
}

export async function browserLoginDone(platformId: string): Promise<void> {
  return callBinding<void>("BrowserLoginDone", platformId);
}

export async function browserLogout(platformId: string): Promise<void> {
  return callBinding<void>("BrowserLogout", platformId);
}
