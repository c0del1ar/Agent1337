export type { SettingsTab } from "./categories";

export interface SettingsMessage {
  kind: "ok" | "warn" | "error";
  msg: string;
}
