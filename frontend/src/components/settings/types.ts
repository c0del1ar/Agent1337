export type SettingsTab =
  | "basic"
  | "performance"
  | "api"
  | "shell"
  | "mcp"
  | "platforms"
  | "playbooks"
  | "skills"
  | "privacy"
  | "desktop";

export interface SettingsMessage {
  kind: "ok" | "warn" | "error";
  msg: string;
}
