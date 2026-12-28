// MCP server configuration, OAuth, resources, and prompts bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { AttachmentInfo } from "./types/attachments";
import type {
  ElicitField,
  MCPImportResult,
  MCPOAuthStatusEvent,
  MCPPreset,
  MCPPrompt,
  MCPResource,
  MCPServer,
  MCPServerDiag,
  MCPServerTestView,
  MCPServerToolInfo,
  MCPSettingsView,
} from "./types/mcp";

/**
 * Daftar server MCP + statusnya. Satu panggilan: UI tidak boleh
 * menyusun ulang status dari cache frontend sendiri, karena probe
 * terjadi di backend saat config disimpan atau saat startup.
 *
 * servers/status dinormalkan dengan asArray: slice Go yang kosong
 * tiba sebagai JSON null, dan satu .map() di atas null membunuh
 * seluruh panel Settings MCP (bug panel kosong sebelum ada server).
 */
export async function mcpSettings(): Promise<MCPSettingsView | null> {
  if (!hasBackend()) return null;
  try {
    const view = await callBinding<MCPSettingsView>("MCPSettings");
    if (!view) return null;
    return {
      servers: asArray(view.servers),
      status: asArray(view.status),
    };
  } catch {
    return null;
  }
}

/**
 * Simpan daftar server MCP. Error di sini berarti config ditolak
 * (nama duplikat, nama bentrok dengan tool bawaan, command kosong);
 * server yang tidak bisa.connect TIDAK jadi error — itu muncul lewat
 * MCPSettingsView.status.
 */
export async function mcpSettingsSave(
  servers: MCPServer[],
): Promise<MCPSettingsView | null> {
  if (!hasBackend()) return null;
  const view = await callBinding<MCPSettingsView>("MCPSettingsSave", servers);
  if (!view) return null;
  // Normalisasi sama seperti mcpSettings — lihat catatan di sana.
  return { servers: asArray(view.servers), status: asArray(view.status) };
}

/** Uji satu server: handshake + tools/list, lalu sesi ditutup lagi. */
export async function mcpServerTest(
  name: string,
): Promise<MCPServerTestView | null> {
  if (!hasBackend()) return null;
  return callBinding<MCPServerTestView>("MCPServerTest", name);
}

/**
 * Katalog preset MCP bawaan (Burp Suite, Semgrep, Playwright, ...).
 * Stateless — tidak menyentuh config. Pemasangan: tambahkan
 * `preset.server` ke draf server lalu simpan lewat mcpSettingsSave.
 *
 * Error TIDAK ditelan di sini (beda dari wrapper read-only lain):
 * kalau binding tidak ada — binary app lebih tua dari UI — panel harus
 * bilang itu ke user, bukan menyembunyikan seluruh section diam-diam.
 */
export async function mcpPresets(): Promise<MCPPreset[]> {
  if (!hasBackend()) return [];
  return callBinding<MCPPreset[]>("MCPPresets");
}

/**
 * Parse JSON config MCP dari tool lain (Claude Desktop, .mcp.json,
 * ekspor aplikasi ini) menjadi kandidat server. Tidak menyimpan —
 * frontend menampilkannya, user review, simpan lewat mcpSettingsSave.
 */
export async function mcpImportParse(raw: string): Promise<MCPImportResult | null> {
  if (!hasBackend()) return null;
  const result = await callBinding<MCPImportResult>("MCPImportParse", raw);
  return result && { ...result, candidates: asArray(result.candidates), skipped: asArray(result.skipped) };
}

/** Kirim jawaban form elicitation (accept + content | decline | cancel). */
export async function mcpElicitRespond(
  id: string,
  action: "accept" | "decline" | "cancel",
  content: Record<string, unknown>,
): Promise<boolean> {
  return callBinding<boolean>("MCPElicitRespond", id, action, content);
}

/** Parse properti top-level schema elicitation menjadi field form. */
export function parseElicitFields(
  schema?: Record<string, unknown>,
): ElicitField[] {
  const props = (schema?.properties ?? {}) as Record<string, Record<string, unknown>>;
  const required = new Set((schema?.required as string[] | undefined) ?? []);
  return Object.entries(props).map(([name, p]) => {
    const enumVals = Array.isArray(p.enum) ? (p.enum as string[]) : undefined;
    const type: ElicitField["type"] = enumVals
      ? "enum"
      : p.type === "string"
      ? "string"
      : p.type === "number" || p.type === "integer"
      ? "number"
      : p.type === "boolean"
      ? "boolean"
      : "other";
    return {
      name,
      type,
      required: required.has(name),
      description: typeof p.description === "string" ? p.description : undefined,
      enum: enumVals,
    };
  });
}

/**
 * Alur OAuth penuh untuk server remote: buka browser, tunggu callback
 * localhost, tukar token, simpan, probe ulang. Bisa memakan menit —
 * tombolnya disabled + label "waiting" selama await.
 */
export async function mcpOAuthConnect(server: string): Promise<void> {
  return callBinding<void>("MCPOAuthConnect", server);
}

export async function mcpOAuthDisconnect(server: string): Promise<void> {
  return callBinding<void>("MCPOAuthDisconnect", server);
}

export async function mcpServerTools(
  name: string,
): Promise<MCPServerToolInfo[] | null> {
  if (!hasBackend()) return null;
  try {
    return asArray(await callBinding<MCPServerToolInfo[] | null>("MCPServerTools", name));
  } catch {
    return null;
  }
}

export async function mcpServerDiag(
  name: string,
): Promise<MCPServerDiag | null> {
  if (!hasBackend()) return null;
  try {
    return await callBinding<MCPServerDiag>("MCPServerDiag", name);
  } catch {
    return null;
  }
}

export async function mcpServerRestart(name: string): Promise<void> {
  return callBinding<void>("MCPServerRestart", name);
}

export async function mcpOAuthStatus(
  server: string,
): Promise<MCPOAuthStatusEvent | null> {
  if (!hasBackend()) return null;
  try {
    return await callBinding<MCPOAuthStatusEvent>("MCPOAuthStatus", server);
  } catch {
    return null;
  }
}

/**
 * Resource & prompt MCP (PLAN/12 slice 6). Daftar berasal dari cache
 * sesi yang hidup — tidak men-spawn server. ResourceRead menyimpan isi
 * sebagai attachment workspace (jalur konteks biasa) dan mengembalikan
 * AttachmentInfo-nya; PromptGet merender template menjadi teks.
 */
export async function mcpResources(): Promise<MCPResource[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<MCPResource[]>("MCPResources"));
  } catch {
    return [];
  }
}

export async function mcpPrompts(): Promise<MCPPrompt[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<MCPPrompt[]>("MCPPrompts"));
  } catch {
    return [];
  }
}

export async function mcpResourceRead(
  server: string,
  uri: string,
): Promise<AttachmentInfo | null> {
  return callBinding<AttachmentInfo | null>("MCPResourceRead", server, uri);
}

export async function mcpPromptGet(
  server: string,
  name: string,
  args: Record<string, string>,
): Promise<string> {
  return callBinding<string>("MCPPromptGet", server, name, args);
}
