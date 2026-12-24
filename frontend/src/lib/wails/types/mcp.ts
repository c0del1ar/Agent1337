// Domain types for mcp — re-exported by lib/wails.ts.

// ---- MCP (PLAN/12) ----

/**
 * Satu server MCP yang dikonfigurasi user. Bentuknya cerminan
 * internal/mcp.ServerConfig — command + args + env, bukan URL: server
 * MCP di app ini dijalankan sebagai proses lokal milik user.
 */
export interface MCPServer {
  name: string;
  /** "stdio" (default), "http" (streamable-HTTP), atau "sse" (legacy 2024-11-05, mis. Burp). */
  transport?: "stdio" | "http" | "sse";
  command: string;
  args: string[];
  env?: Record<string, string>;
  /** Endpoint server — hanya untuk transport "http"/"sse". */
  url?: string;
  /**
   * Header kredensial (mis. Authorization: Bearer ...) — hanya untuk
   * transport "http"/"sse". Rahasia: tidak pernah masuk audit/model.
   */
  headers?: Record<string, string>;
  enabled: boolean;
  /** ID preset katalog bawaan (kosong = config manual user). */
  preset?: string;
  timeout_s?: number;
  risk?: Record<string, string>;
  allowed_tools?: string[];
}

/**
 * Status hasil probe terakhir. Err terisi kalau server tidak bisa
 * dibaca — config-nya boleh saja sudah benar, jadi UI harus
 * menampilkan ini terpisah dari form, bukan-disablekan save.
 */
export interface MCPServerStatus {
  name: string;
  enabled: boolean;
  tool_count: number;
  error?: string;
}

export interface MCPSettingsView {
  servers: MCPServer[];
  status: MCPServerStatus[];
}

export interface MCPServerTestView {
  tools: string[];
  error?: string;
}

/**
 * Satu preset katalog bawaan (cerminan internal/mcp.Preset). `server`
 * adalah template MCPServer siap pasang — dipasang lewat
 * mcpSettingsSave seperti edit manual, bukan binding khusus.
 */
export interface MCPPreset {
  id: string;
  title: string;
  description: string;
  category: string;
  /** Prasyarat yang tidak bisa dipasang tombol install (app harus jalan, CLI di PATH, dst). */
  requires: string;
  docs?: string;
  server: MCPServer;
}

/** Satu resource yang diekspos server MCP (PLAN/12 slice 6). */
export interface MCPResource {
  server: string;
  uri: string;
  name: string;
  title?: string;
  description?: string;
  mime_type?: string;
  size?: number;
}

/** Satu prompt template milik server MCP. */
export interface MCPPrompt {
  server: string;
  name: string;
  title?: string;
  description?: string;
  arguments?: MCPPromptArg[];
}

export interface MCPPromptArg {
  name: string;
  description?: string;
  required?: boolean;
}

/** Hasil impor config MCP dari tool lain (kandidat + alasan yang dilewati). */
export interface MCPImportResult {
  candidates: MCPServer[];
  skipped?: string[];
}

/** Satu baris editor tool: risiko efektif + asalnya + status allowlist. */
export interface MCPServerToolInfo {
  name: string;
  fullName: string;
  risk: "low" | "medium" | "high" | "info";
  origin?: string;
  allowed: boolean;
}

/** Diagnostik operasional satu server MCP. */
export interface MCPServerDiag {
  name: string;
  transport: string;
  target: string;
  lastError?: string;
  stderr?: string;
  toolCount: number;
  connected: boolean;
}

/** Satu field schema form elicitation (properti top-level saja per spesifikasi). */
export interface ElicitField {
  name: string;
  type: "string" | "number" | "boolean" | "enum" | "other";
  required: boolean;
  description?: string;
  enum?: string[];
}

/** Event mcp:elicit — server MCP bertanya ke user di tengah call. */
export interface MCPElicitEvent {
  id: string;
  server: string;
  tool?: string;
  convId?: string;
  message: string;
  schema?: Record<string, unknown>;
}

/** Status kredensial OAuth satu server remote. */
export interface MCPOAuthStatusEvent {
  connected: boolean;
  expiresAt?: number;
}
