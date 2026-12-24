// Domain types for browser — re-exported by lib/wails.ts.

// ============ browser sessions (ADR 0004/0005) ============
// Sesi Chromium/Firefox profil persisten + login platform bug bounty.
// Aksi USER di panel Settings; tool browser_* di sisi agent hanya
// mengoperasikan sesi hasil login itu. Keluarga browser: chromium
// (CDP/go-rod) dan firefox (WebDriver BiDi) — dideteksi dari browser
// terpasang di mesin user.

export type BrowserFamily = "chromium" | "firefox";

export interface BrowserPlatform {
  id: string;
  name: string;
  baseUrl: string;
  loginUrl: string;
  probeUrl: string;
}

export interface DetectedBrowser {
  name: string;
  path: string;
  family: BrowserFamily;
  active: boolean;
}

export interface BrowserPlatformStatus {
  platform: BrowserPlatform;
  status: "logged_in" | "logged_out" | "unknown";
  detail?: string;
}

export interface BrowserStatusAll {
  profileRoot: string;
  /** Browser yang dipakai sesi agent (path) — bisa proyeksi auto saat belum berjalan. */
  active?: string;
  family?: BrowserFamily;
  headless: boolean;
  running: boolean;
  detected: DetectedBrowser[];
  platforms: BrowserPlatformStatus[];
}
