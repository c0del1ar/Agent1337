// Settings, deny lists, desktop preferences, and skills bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { DesktopPreferences, DesktopStatus, SettingsMap } from "./types/common";
import type { SkillInfo } from "./types/skills";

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

/**
 * Deny list per-tool (PLAN/13 §5 #6): pola regex nama tool yang dilarang,
 * satu pola per elemen. Backend menolak pola yang tidak bisa dikompilasi —
 * error di sini berarti daftar lama masih berlaku.
 */
export async function toolDenyGet(): Promise<string[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<string[]>("ToolDenyGet"));
}

export async function toolDenySet(patterns: string[]): Promise<string[]> {
  return asArray(await callBinding<string[]>("ToolDenySet", patterns));
}

/** Deny list path (paths.deny): prefix path yang tidak boleh disentuh
 *  tool file (read/write/edit/grep/cwd) — di atas semua mode otonomi. */
export async function pathDenyGet(): Promise<string[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<string[]>("PathDenyGet"));
}

export async function pathDenySet(patterns: string[]): Promise<string[]> {
  return asArray(await callBinding<string[]>("PathDenySet", patterns));
}

export async function desktopGet(): Promise<{ preferences: DesktopPreferences; status: DesktopStatus } | null> {
  if (!hasBackend()) return null;
  return callBinding<{ preferences: DesktopPreferences; status: DesktopStatus }>("DesktopGet");
}

export async function desktopSave(preferences: DesktopPreferences): Promise<DesktopPreferences> {
  if (!hasBackend()) return preferences;
  return callBinding<DesktopPreferences>("DesktopSave", preferences);
}

/** Laporkan fokus/visibilitas jendela ke backend untuk menahan notifikasi OS. */
export async function desktopWindowState(focused: boolean, visible: boolean): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("DesktopWindowState", focused, visible);
}

export interface ChatSkillInfo {
  name: string;
  description: string;
}

export async function chatSkills(conversationId = "", workspaceId = ""): Promise<ChatSkillInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ChatSkillInfo[] | null>("ChatSkills", conversationId, workspaceId));
}

export async function skillsList(): Promise<SkillInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<SkillInfo[] | null>("SkillsList"));
}

export async function skillsToggle(
  name: string,
  enabled: boolean,
): Promise<SkillInfo[]> {
  return asArray(await callBinding<SkillInfo[] | null>("SkillsToggle", name, enabled));
}

/** Buka folder .skills workspace atau folder skill tertentu. */
export async function skillsOpenFolder(path = ""): Promise<void> {
  return callBinding<void>("SkillsOpenFolder", path);
}

export interface DesktopSnapshot {
  recoveredTaskIds: string[];
  asks: import("./types/chat").AskUserEvent[];
  elicitations: import("./types/mcp").MCPElicitEvent[];
}

export async function desktopSnapshot(): Promise<DesktopSnapshot> {
  if (!hasBackend()) return { recoveredTaskIds: [], asks: [], elicitations: [] };
  const snapshot = await callBinding<DesktopSnapshot>("DesktopSnapshot");
  return {
    recoveredTaskIds: asArray(snapshot.recoveredTaskIds),
    asks: asArray(snapshot.asks).map(ask => ({ ...ask, options: asArray(ask.options) })),
    elicitations: asArray(snapshot.elicitations),
  };
}
