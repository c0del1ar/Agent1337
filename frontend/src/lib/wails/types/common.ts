// Domain types for common — re-exported by lib/wails.ts.

export type Theme = "dark" | "light";

export type SettingsMap = Record<string, string>;

export interface DesktopPreferences {
  notifications: boolean;
  closeToTray: boolean;
  startAtLogin: boolean;
}

export interface DesktopStatus {
  available: boolean;
  permission: string;
  platform: string;
  devMode: boolean;
}

export interface GatewayResult {
  taskId?: string;
  status: "ok" | "pending_confirmation" | "rejected" | "error";
  error?: string;
}
