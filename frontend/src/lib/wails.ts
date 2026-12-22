/**
 * lib/wails.ts — satu-satunya titik import Wails di UI.
 * Semua event dan binding diberi tipe eksplisit; komponen tidak
 * boleh meng-import wailsjs secara langsung (PLAN 01 §6).
 *
 * Fallback browser: saat UI dijalankan via `npm run dev` tanpa
 * backend (window.go tidak ada), settings jatuh ke localStorage
 * agar tema tetap bisa didevelop di browser biasa.
 */

type WailsBindings = Record<string, unknown>;

const hasBackend = (): boolean =>
  typeof window !== "undefined" && (window as { go?: WailsBindings }).go !== undefined;

// ============ tipe domain ============

export type Theme = "dark" | "light";

export type SettingsMap = Record<string, string>;

export interface WorkspaceInfo {
  path: string;
  dbSizeBytes: number;
}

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

// ---- tasks (sinkron dengan taskmgr.DTO dan store rows) ----

export type TaskStatus =
  | "pending_confirmation"
  | "queued"
  | "running"
  | "canceling"
  | "paused"
  | "completed"
  | "completed_with_errors"
  | "failed"
  | "canceled";

/** Level risiko hasil klasifikasi pra-eksekusi (PLAN/11 §2.2). */
export type RiskLevel = "low" | "medium" | "high";

/**
 * Gate satu-keputusan: task `pending_confirmation` tidak masuk antrean
 * sampai user approve. `decision` kosong selama masih menunggu.
 */
export interface TaskGate {
  level: RiskLevel;
  reason: string;
  subject: string;
  decision: "" | "approved" | "denied";
}

export interface TaskDTO {
  id: string;
  tool: string;
  toolVersion: string;
  status: TaskStatus;
  failReason?: string;
  conversationId?: string;
  runId?: string;
  /** Effective project association derived by the backend (conversation workspace or Run project). */
  projectId?: string;
  params: Record<string, unknown>;
  workdir: string;
  createdAt: number;
  startedAt?: number;
  finishedAt?: number;
  counters: Record<string, number>;
  done?: number;
  total?: number;
  detection?: string;
  detectionNote?: string;
  detectionRule?: string;
  gateLevel?: RiskLevel;
  gateReason?: string;
  gateSubject?: string;
  gateDecision?: "" | "approved" | "denied";
}

export interface LogRow {
  seq: number;
  ts: number;
  level: string;
  msg: string;
}

export interface ResultRow {
  seq: number;
  target: string;
  port?: number;
  state: string;
  detail?: string;
  extra?: string;
  durMs?: number;
}

export interface EngagementTarget {
  target: string;
  open: number;
  findings: number;
}

/**
 * EngagementSummary adalah agregat seluruh task dalam satu percakapan.
 * Dihitung di backend dari baris hasil (bukan counter per task), jadi
 * target yang dipindai dua kali tidak menggandakan angka.
 */
export interface EngagementSummary {
  tasks: number;
  failed: number;
  running: number;
  targets: number;
  openPorts: number;
  rows: number;
  findings: number;
  severity: Record<string, number>;
  topTargets: EngagementTarget[];
  firstAt: number;
  lastAt: number;
}

export interface ArtifactInfo {
  id: string;
  taskId: string;
  name: string;
  path: string;
  kind: string;
  sizeBytes: number;
  entries?: number;
  createdAt: number;
}

// ---- events (kontrak PLAN/01 §5) ----

export interface TaskCreatedEvent extends TaskDTO {}

export interface TaskStatusEvent {
  taskId: string;
  status: TaskStatus;
  failReason?: string;
}

/** Keputusan confirmation gate (PLAN/11 §2.2). */
export interface TaskGateDecisionEvent {
  taskId: string;
  decision: "approved" | "denied";
  reason?: string;
}

export interface TaskProgressEvent {
  taskId: string;
  done: number;
  total: number;
  counters: Record<string, number>;
}

export interface TaskCountersEvent {
  taskId: string;
  counters: Record<string, number>;
}

export interface TaskLogEvent {
  taskId: string;
  lines: LogRow[];
}

/**
 * TaskResultsEvent membawa baris hasil yang baru di-flush saat task masih
 * berjalan. Ini feed live, bukan sumber kebenaran: isinya ekor batch
 * terbaru, dan pembaca yang butuh seluruh hasil tetap query TaskResultsPage.
 */
export interface TaskResultsEvent {
  taskId: string;
  rows: ResultRow[];
}

export interface WorkspaceRecoveredEvent {
  taskIds: string[];
}

// ---- tools ----

export interface ToolParam {
  name: string;
  type: "string" | "int" | "bool" | "enum" | "hostlist" | "url" | "file" | "json";
  required: boolean;
  default?: unknown;
  description?: string;
  enum?: string[];
  min?: number;
  max?: number;
  /** Fragmen JSON Schema untuk param `json` (bentuk array/objek). */
  schema?: Record<string, unknown>;
}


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

export interface ToolInfo {
  name: string;
  version: string;
  category: string;
  kind: "scanner" | "utility";
  description: string;
  params: ToolParam[];
  maxTargets: number;
  mitreId?: string;
  mitreName?: string;
  /** Kolom ATT&CK, diturunkan backend dari mitreId. */
  tactic?: string;
  /** Urutan kolom ATT&CK; -1 bila tekniknya tidak dikenal. */
  tacticRank: number;
  /** Kelas offensive (ADR 0001): panggilan ditolak gateway sampai proyek memuat program scope. */
  offensive?: boolean;
  /** External binary requirements; an entry may contain alternatives "a|b". */
  binaries?: string[];
  /** Manifest metadata: tool needs elevated privileges on the target platform. */
  requiresPrivilege?: boolean;
  /** Registry risk classification (info|low|medium|high). */
  riskLevel?: string;
  /** Registry primary input class (network|file|none). */
  inputKind?: string;
  /** Result states permitted for task:<id> chaining. */
  chainStates?: string[];
  /** Registry scope policy: out-of-scope targets are omitted per target. */
  scopeOmit?: boolean;
}

export interface BinaryAlternative {
  name: string;
  found: boolean;
}

export interface BinaryRequirement {
  requirement: string;
  alternatives: BinaryAlternative[];
  satisfied: boolean;
}

/** Backend-computed availability for one registered tool's binary requirements. */
export interface ToolAvailabilityInfo {
  name: string;
  available: boolean;
  binaries?: string[];
  missing?: string[];
  requirements?: BinaryRequirement[];
  requiresPrivilege: boolean;
}

/** Agent Run projection (Phase 0 contract; no runtime wiring yet). */
export type RunStatus =
  | "planning"
  | "executing"
  | "waiting_approval"
  | "pausing"
  | "paused"
  | "canceling"
  | "completed"
  | "capped"
  | "failed"
  | "canceled";

export interface AgentRun {
  id: string;
  conversationId?: string;
  projectId?: string;
  trigger: string;
  parentRunId?: string;
  initiatingMessageId?: string;
  playbookId?: string;
  resumedTaskId?: string;
  status: RunStatus;
  pendingGateCount: number;
  errorKind?: string;
  outcomeJson?: string;
  createdAt: number;
  startedAt?: number;
  finishedAt?: number;
}

export interface RunFilter {
  projectId?: string;
  status?: RunStatus | "";
  trigger?: string;
  query?: string;
  limit?: number;
}

export interface RunSummary extends AgentRun {
  projectName?: string;
  conversationTitle?: string;
  taskCount: number;
  activeTaskCount: number;
  agentCount: number;
  activeAgentCount: number;
}

export interface RunEvent {
  id: number;
  runId: string;
  kind: string;
  label: string;
  taskId?: string;
  agentId?: string;
  createdAt: number;
  detailJson?: string;
}

export interface RunEventPayload {
  runId: string;
  event: RunEvent;
}

export interface RunTaskSummary {
  id: string;
  tool: string;
  toolVersion: string;
  status: TaskStatus;
  failReason?: string;
  conversationId?: string;
  runId?: string;
  createdAt: number;
  startedAt?: number;
  finishedAt?: number;
  gateLevel?: RiskLevel;
  gateReason?: string;
  gateSubject?: string;
  gateDecision?: "" | "approved" | "denied";
}

export interface RunGateSummary {
  taskId: string;
  tool: string;
  level?: string;
  reason?: string;
  subject?: string;
  decision?: string;
  status: TaskStatus;
}

export interface RunDetailView {
  run: AgentRun;
  projectName?: string;
  conversationTitle?: string;
  events: RunEvent[];
  tasks: RunTaskSummary[];
  agents: AgentInfo[];
  gates: RunGateSummary[];
  parent?: AgentRun;
  children: AgentRun[];
  taskCount: number;
  activeTaskCount: number;
  agentCount: number;
  activeAgentCount: number;
}

export interface GatewayResult {
  taskId?: string;
  status: "ok" | "pending_confirmation" | "rejected" | "error";
  error?: string;
}

// ---- conversations & chat ----

export interface Conversation {
  id: string;
  title: string;
  createdAt: number;
  updatedAt: number;
  /** Proyek yang percakapan ini ikuti; kosong = percakapan umum. */
  workspaceId?: string;
  /** Sesi Private/Ephemeral: state & artifact dibuang saat ditutup. */
  ephemeral?: boolean;
}

/** Satu proyek (workspace) terdaftar — folder data Results/Attachments. */
export interface WorkspaceEntry {
  id: string;
  name: string;
  path: string;
}

// ---- report history + compare (NEXT-MILESTONE §2) ----

/** Satu report proyek yang pernah diexport. */
export interface ReportListItem {
  id: string;
  projectId: string;
  path: string;
  /** Nama file saja — untuk ditampilkan di sidebar. */
  file: string;
  createdAt: number;
  taskCount: number;
}

export interface ReportCoverage {
  total: number;
  rated: number;
  detected: number;
}

export interface ReportMeta {
  id: string;
  path: string;
  createdAt: number;
  taskCount: number;
}

export interface ReportTaskDelta {
  id: string;
  tool: string;
  status: string;
  detection?: string;
  createdAt?: number;
}

export interface ReportTechnique {
  id: string;
  name?: string;
  detection?: string;
  tasks: number;
  tools?: string[];
}

export interface ReportDetectionTransition {
  technique: string;
  name?: string;
  from: string;
  to: string;
}

export interface ReportCounterDelta {
  key: string;
  from: number;
  to: number;
  delta: number;
}

export interface ReportStateDelta {
  state: string;
  from: number;
  to: number;
  delta: number;
}

/** Hasil perbandingan dua report proyek (snapshot → snapshot). */
export interface ReportComparison {
  from: ReportMeta;
  to: ReportMeta;
  fromCoverage: ReportCoverage;
  toCoverage: ReportCoverage;
  tasksAdded: ReportTaskDelta[] | null;
  tasksRemoved: ReportTaskDelta[] | null;
  techniquesGained: ReportTechnique[] | null;
  techniquesLost: ReportTechnique[] | null;
  transitions: ReportDetectionTransition[] | null;
  counterDeltas: ReportCounterDelta[] | null;
  stateDeltas: ReportStateDelta[] | null;
}

export interface ToolCallRecord {
  id: string;
  name: string;
  args?: Record<string, unknown>;
  /**
   * Teks yang dialirkan model pada iterasi SEBELUM tool call ini
   * (call pertama tiap iterasi saja) — bahan timeline terjalin:
   * teks → tool → teks, bukan blok langkah terpisah.
   */
  leadText?: string;
}

export interface ToolResultRecord {
  id: string;
  status: string;
  taskId?: string;
  error?: string;
}

export interface ChatMessageRow {
  id: string;
  conversationId: string;
  role: "user" | "assistant" | "system_error";
  content: string;
  /** Thinking model (reasoning_content) — tampil sebagai blok "Thoughts". */
  reasoning?: string;
  toolCalls?: ToolCallRecord[];
  toolResults?: ToolResultRecord[];
  attachments?: string[];
  /** Klasifikasi error backend untuk baris system_error. */
  errorKind?: string;
  createdAt: number;
}

export interface ConversationDetail extends Conversation {
  messages: ChatMessageRow[];
}

export interface AttachmentInfo {
  id: string;
  filename: string;
  /** Path asli file/folder (live-reference — tidak disalin ke workspace). */
  path: string;
  sizeBytes: number;
  lineCount: number;
  /**
   * "targets" (daftar host/URL), "sample" (file untuk tool berbasis file,
   * M-A), "image" (vision, PLAN/13 §5 #4 — image part ke model DAN bisa
   * dipakai file tool), atau "folder" (root kerja harness: list_files /
   * read_file / write_file bekerja di bawahnya).
   */
  kind?: "targets" | "sample" | "image" | "folder";
}

/**
 * Kandidat mention "@" (mirror main.MentionInfo). Ref adalah bentuk yang
 * diketik user di chat — persis yang di-resolve gateway.
 */
export interface MentionInfo {
  ref: string;
  kind: string;
  sizeBytes: number;
  dir: boolean;
}

// ---- hex viewer (M-A, PLAN/10 §3 item 4) ----

export interface HexRow {
  offset: number;
  hex: string;
  ascii: string;
}

export interface HexDump {
  path: string;
  filename: string;
  size: number;
  sha256: string;
  offset: number;
  eof: boolean;
  rows: HexRow[];
}

// ---- provider ----

export interface ProviderInfo {
  baseUrl: string;
  model: string;
  hasKey: boolean;
  keyMask?: string;
  /** Key berasal dari env AGENT1337_API_KEY, bukan settings. */
  fromEnv?: boolean;
  /** Daftar model yang ditawarkan gateway — untuk picker pilihan user. */
  models?: string[];
  custom?: boolean;
  customName?: string;
}

export interface ProviderTestResult {
  ok: boolean;
  latencyMs: number;
  error?: string;
}

/** Saldo + usage dari GET /api/me — metering ada di sisi server (PLAN/09). */
export interface ProviderUsage {
  requests?: number;
  creditsUsed?: number;
  tokensIn?: number;
  tokensOut?: number;
}

export interface ProviderAccount {
  id?: string;
  creditBalance?: number;
  usage?: ProviderUsage;
}

// ---- multi-agent (M-3, sinkron dengan store.Agent) ----

export type AgentRole = "orchestrator" | "worker";
export type AgentStatus = "idle" | "running" | "waiting" | "done" | "failed" | "canceled";

export interface AgentInfo {
  id: string;
  conversationId: string;
  runId?: string;
  parentId?: string;
  role: AgentRole;
  objective: string;
  status: AgentStatus;
  createdAt: number;
  finishedAt?: number;
  result?: string;
  failReason?: string;
}

export interface AgentUpdateEvent {
  convId: string;
  agent: AgentInfo;
}

// ---- chat events ----

/**
 * Giliran benar-benar mulai di backend — apa pun pemicunya (composer,
 * Continue, resume gate, antrean). Datang SEBELUM delta pertama, jadi UI
 * bisa menampilkan indikator "thinking" tanpa menunggu token, dan
 * mengosongkan buffer giliran sebelumnya dengan aman.
 */
export interface ChatTurnStartEvent {
  convId: string;
}

export interface ChatDeltaEvent {
  convId: string;
  msgId: string;
  delta: string;
}

/** Fragmen thinking model (reasoning_content/reasoning) selama giliran. */
export interface ChatThoughtEvent {
  convId: string;
  msgId: string;
  delta: string;
}

export interface ChatToolEvent {
  convId: string;
  msgId: string;
  tool: string;
  args?: Record<string, unknown>;
  taskId?: string;
  status?: string;
}

export interface ChatDoneEvent {
  convId: string;
  msgId?: string;
  /** waiting_approval = giliran berakhir dengan task menunggu keputusan gate. */
  reason: "complete" | "error" | "iteration_cap" | "waiting_approval";
  /**
   * Klasifikasi error dari backend (auth|quota|rate_limit|network|
   * interrupted|provider|unknown) — dipakai judul kartu error supaya UI
   * tidak menebak penyebab dari potongan teks pesan.
   */
  kind?: string;
  error?: string;
}

/** Stream putus di tengah: attempt baru meregenerasi dari awal — UI membuang teks in-flight. */
export interface ChatResetEvent {
  convId: string;
  msgId?: string;
}

/** Koneksi provider terputus; loop menunggu backoff sebelum mencoba ulang. */
export interface ChatRetryEvent {
  convId: string;
  msgId?: string;
  attempt: number;
  max: number;
  error?: string;
}

/** Detak kesehatan LLM (PLAN/01 §5) — dikirim tiap panggilan StreamChat. */
export interface ProviderStatusEvent {
  ok: boolean;
  latencyMs: number;
  error?: string;
  /** Waktu event diterima UI (client clock), untuk usia dot. */
  at?: number;
}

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

/**
 * Go nil-slice di-serialisasi menjadi null, bukan []. Semua binding
 * yang mengembalikan array wajib lewat sini (boundary defense).
 */
function asArray<T>(value: T[] | null | undefined): T[] {
  return Array.isArray(value) ? value : [];
}

// ============ bindings ============

async function callBinding<T>(method: string, ...args: unknown[]): Promise<T> {
  const go = (window as { go?: { main?: { App?: WailsBindings } } }).go;
  const fn = go?.main?.App?.[method] as ((...a: unknown[]) => Promise<T>) | undefined;
  if (typeof fn !== "function") {
    throw new Error(`wails: binding ${method} unavailable`);
  }
  return fn(...args);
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

/** Hasil impor config MCP dari tool lain (kandidat + alasan yang dilewati). */
export interface MCPImportResult {
  candidates: MCPServer[];
  skipped?: string[];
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
  return callBinding<MCPImportResult>("MCPImportParse", raw);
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

/** Kirim jawaban form elicitation (accept + content | decline | cancel). */
export async function mcpElicitRespond(
  id: string,
  action: "accept" | "decline" | "cancel",
  content: Record<string, unknown>,
): Promise<boolean> {
  return callBinding<boolean>("MCPElicitRespond", id, action, content);
}

/** Satu pilihan pada pertanyaan ask_user. */
export interface AskOption {
  label: string;
  description?: string;
  /** Teks monospace opsional (potongan kode/konfigurasi/diagram). */
  preview?: string;
}

/** Event chat:ask — model menanyakan satu keputusan; giliran MEMBLOKIR. */
export interface AskUserEvent {
  id: string;
  convId: string;
  question: string;
  header: string;
  options: AskOption[];
  multiSelect: boolean;
}

/** Jawab pertanyaan ask_user. Hanya jawaban pertama yang berlaku. */
export async function askUserRespond(
  id: string,
  answers: string[],
  declined: boolean,
): Promise<void> {
  return callBinding<void>("AskUserRespond", id, answers, declined);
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

/** Status kredensial OAuth satu server remote. */
export interface MCPOAuthStatusEvent {
  connected: boolean;
  expiresAt?: number;
}

/**
 * Alur OAuth penuh untuk server remote: buka browser, tunggu callback
 * localhost, tukar token, simpan, probe ulang. Bisa memakan menit —
 * tombolnya disabled + label "waiting" selama await.
 */
export async function mcpOAuthConnect(server: string): Promise<boolean> {
  return callBinding<boolean>("MCPOAuthConnect", server);
}

export async function mcpOAuthDisconnect(server: string): Promise<boolean> {
  return callBinding<boolean>("MCPOAuthDisconnect", server);
}

export async function mcpServerTools(
  name: string,
): Promise<MCPServerToolInfo[] | null> {
  if (!hasBackend()) return null;
  try {
    return await callBinding<MCPServerToolInfo[]>("MCPServerTools", name);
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

export async function mcpServerRestart(name: string): Promise<boolean> {
  return callBinding<boolean>("MCPServerRestart", name);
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
 * Deny list per-tool (PLAN/13 §5 #6): pola regex nama tool yang dilarang,
 * satu pola per elemen. Backend menolak pola yang tidak bisa dikompilasi —
 * error di sini berarti daftar lama masih berlaku.
 */
export async function toolDenyGet(): Promise<string[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<string[]>("ToolDenyGet"));
  } catch {
    return [];
  }
}

export async function toolDenySet(patterns: string[]): Promise<string[]> {
  return callBinding<string[]>("ToolDenySet", patterns);
}

/** Deny list path (paths.deny): prefix path yang tidak boleh disentuh
 *  tool file (read/write/edit/grep/cwd) — di atas semua mode otonomi. */
export async function pathDenyGet(): Promise<string[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<string[]>("PathDenyGet"));
  } catch {
    return [];
  }
}

export async function pathDenySet(patterns: string[]): Promise<string[]> {
  return callBinding<string[]>("PathDenySet", patterns);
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

export async function getWorkspaceInfo(): Promise<WorkspaceInfo | null> {
  if (!hasBackend()) return null;
  try {
    return await callBinding<WorkspaceInfo>("WorkspaceInfo");
  } catch {
    return null;
  }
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

// ---- tasks & tools bindings ----

export async function taskList(): Promise<TaskDTO[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<TaskDTO[] | null>("TaskList"));
}

export async function taskGet(id: string): Promise<TaskDTO | null> {
  if (!hasBackend()) return null;
  try {
    return await callBinding<TaskDTO>("TaskGet", id);
  } catch {
    return null;
  }
}

export interface ResultQuery {
  state?: string;
  search?: string;
  sortBy?: "target" | "port" | "state" | "dur_ms" | "seq";
  sortDir?: "asc" | "desc";
}

export async function taskResults(
  taskId: string,
  offset: number,
  limit: number,
  query: ResultQuery = {},
): Promise<{ rows: ResultRow[]; total: number }> {
  if (!hasBackend()) return { rows: [], total: 0 };
  const page = await callBinding<{ rows: ResultRow[] | null; total: number }>(
    "TaskResultsPage",
    taskId,
    query.state ?? "",
    query.search ?? "",
    query.sortBy ?? "seq",
    query.sortDir ?? "asc",
    offset,
    limit,
  );
  return { rows: asArray(page?.rows), total: page?.total ?? 0 };
}

/**
 * engagementSummary membaca agregat seluruh task percakapan. Backend
 * menghitungnya dari baris hasil, jadi biayanya sebanding jumlah baris —
 * dipanggil saat sidebar dibuka dan saat task selesai, bukan tiap event.
 */
export async function engagementSummary(
  conversationId: string,
): Promise<EngagementSummary | null> {
  if (!hasBackend() || !conversationId) return null;
  try {
    return await callBinding<EngagementSummary>("EngagementSummary", conversationId);
  } catch {
    // Tile ini pelengkap; kegagalannya tidak boleh mengosongkan sidebar.
    return null;
  }
}

export async function taskLogTail(
  taskId: string,
  limit: number,
): Promise<LogRow[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<LogRow[] | null>("TaskLogTail", taskId, limit));
}

export async function taskLogAfter(
  taskId: string,
  afterSeq: number,
  limit: number,
): Promise<LogRow[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<LogRow[] | null>("TaskLogs", taskId, afterSeq, limit));
}

export async function taskArtifacts(taskId: string): Promise<ArtifactInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ArtifactInfo[] | null>("TaskArtifacts", taskId));
}

export async function taskSetDetection(
  taskId: string,
  detection: string,
  note: string,
  rule: string,
): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskSetDetection", taskId, detection, note, rule);
}

export async function taskCancel(taskId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskCancel", taskId);
}

/** taskPause menjeda task berjalan pada checkpoint emitter (PLAN/04 §7). */
export async function taskPause(taskId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskPause", taskId);
}

/** taskResume melanjutkan task paused persis dari titik jeda. */
export async function taskResume(taskId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskResume", taskId);
}

/**
 * taskApprove melepas task berisiko tinggi ke antrean. Salah satu dari dua
 * jalur yang boleh membuat perintah shell berjalan — UI adalah satu-satunya
 * tempat keputusan itu dibuat.
 */
export async function taskApprove(taskId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskApprove", taskId);
}

export async function taskDeny(
  taskId: string,
  reason?: string,
): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("TaskDeny", taskId, reason ?? "");
}

export async function toolList(): Promise<ToolInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ToolInfo[] | null>("ToolList"));
}

/** Read-only binary availability check for one tool (a|b alternatives supported). */
export async function toolAvailability(name: string): Promise<ToolAvailabilityInfo | null> {
  if (!hasBackend()) return null;
  return callBinding<ToolAvailabilityInfo>("ToolAvailability", name);
}

/** Batch availability inventory for every registered tool (read-only metadata). */
export async function toolAvailabilityAll(): Promise<ToolAvailabilityInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ToolAvailabilityInfo[] | null>("ToolAvailabilityAll"));
}

/** Persisted Runs. Empty projectId lists across projects. */
export async function runList(projectId = "", limit = 50): Promise<AgentRun[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<AgentRun[] | null>("RunList", projectId, limit));
}

export async function runGet(id: string): Promise<AgentRun | null> {
  if (!hasBackend()) return null;
  return callBinding<AgentRun>("RunGet", id);
}

/** Project-scoped or global Run inventory with bounded filters. */
export async function runSearch(filter: RunFilter = {}): Promise<RunSummary[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<RunSummary[] | null>("RunSearch", filter));
}

/** Run detail. Pass projectId for project-scoped access; empty = Operations global. */
export async function runDetail(projectId: string, id: string): Promise<RunDetailView | null> {
  if (!hasBackend()) return null;
  try {
    const detail = await callBinding<RunDetailView>("RunDetail", projectId, id);
    if (!detail) return null;
    return {
      ...detail,
      events: asArray(detail.events),
      tasks: asArray(detail.tasks),
      agents: asArray(detail.agents),
      gates: asArray(detail.gates),
      children: asArray(detail.children),
    };
  } catch {
    return null;
  }
}

/** Recent persisted agents for Operations. */
export async function agentListRecent(limit = 100): Promise<AgentInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<AgentInfo[] | null>("AgentListRecent", limit));
}

export async function devRunTool(
  tool: string,
  args: Record<string, unknown>,
): Promise<GatewayResult> {
  if (!hasBackend()) {
    return { status: "error", error: "backend not running (wails dev)" };
  }
  return callBinding<GatewayResult>("DevRunTool", tool, args);
}

/** Re-run a persisted task as a new retry Run linked to its source Run. */
export async function taskRetry(taskId: string): Promise<GatewayResult> {
  if (!hasBackend()) {
    return { status: "error", error: "backend not running (wails dev)" };
  }
  return callBinding<GatewayResult>("TaskRetry", taskId);
}

export async function conversationExportReport(
  convId: string,
): Promise<string> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<string>("ConversationExportReport", convId);
}

export async function taskExportReport(taskId: string): Promise<string> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<string>("TaskExportReport", taskId);
}

export async function artifactPreview(path: string): Promise<string> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<string>("ArtifactPreview", path);
}

export async function attachmentPreview(
  attachmentId: string,
): Promise<string[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<string[] | null>("AttachmentPreview", attachmentId));
}

export async function workspaceOpen(path: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("WorkspaceOpen", path);
}

// ---- conversations & chat bindings ----

export async function conversationCreate(
  workspaceId = "",
): Promise<Conversation> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<Conversation>("ConversationCreate", workspaceId);
}

/** Buat percakapan Private/Ephemeral (state dibersihkan saat ditutup). */
export async function conversationCreatePrivate(
  workspaceId = "",
): Promise<Conversation> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<Conversation>("ConversationCreatePrivate", workspaceId);
}

export async function conversationList(): Promise<Conversation[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<Conversation[] | null>("ConversationList"));
}

export async function conversationGet(
  id: string,
): Promise<ConversationDetail | null> {
  if (!hasBackend()) return null;
  try {
    const detail = await callBinding<ConversationDetail>("ConversationGet", id);
    return detail ? { ...detail, messages: asArray(detail.messages) } : null;
  } catch {
    return null;
  }
}

/** Id percakapan yang isi pesannya cocok query (F29). */
export async function conversationSearch(query: string): Promise<string[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<string[] | null>("ConversationSearch", query));
}

export async function conversationDelete(id: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("ConversationDelete", id);
}

export async function chatSend(
  convId: string,
  text: string,
  attachmentIds: string[],
): Promise<void> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<void>("ChatSend", convId, text, attachmentIds);
}

/**
 * chatContinue melanjutkan giliran yang berhenti karena iteration cap
 * tanpa menambah pesan user (PLAN/02 §8).
 */
export async function chatContinue(convId: string): Promise<void> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<void>("ChatContinue", convId);
}

/** Retry a failed/stopped user turn as a new Run linked to the prior Run. */
export async function chatRetry(
  convId: string,
  text: string,
  attachmentIds: string[] = [],
): Promise<void> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<void>("ChatRetry", convId, text, attachmentIds);
}

// ---- antrean giliran (PLAN/13 §5 #2) ----

/**
 * Satu pesan user yang menunggu giliran. position 0 berarti item
 * dikeluarkan dari antrean — sudah dikirim atau dibatalkan user.
 */
export interface QueuedMessage {
  id: string;
  convId: string;
  text: string;
  position: number;
}

export async function chatQueueList(): Promise<QueuedMessage[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<QueuedMessage[] | null>("ChatQueueList"));
}

export async function chatQueueRemove(id: string): Promise<boolean> {
  if (!hasBackend()) return false;
  return callBinding<boolean>("ChatQueueRemove", id);
}

// ---- agent modes (PLAN/13) ----

export type AgentMode = "plan" | "cautious" | "standard" | "full";

export async function agentModeGet(convId: string): Promise<AgentMode> {
  if (!hasBackend()) return "standard";
  try {
    return (await callBinding<AgentMode>("AgentModeGet", convId)) || "standard";
  } catch {
    return "standard";
  }
}

export async function agentModeSet(convId: string, mode: AgentMode): Promise<AgentMode> {
  if (!hasBackend()) return mode;
  return callBinding<AgentMode>("AgentModeSet", convId, mode);
}

// ---- multi-agent bindings (M-3) ----

export async function agentList(convId: string): Promise<AgentInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<AgentInfo[] | null>("AgentList", convId));
}

export async function agentCancel(agentId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("AgentCancel", agentId);
}

/** Stop membatalkan giliran aktif beserta seluruh worker yang masih hidup. */
export async function chatStop(convId: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("ChatStop", convId);
}

export async function attachmentPick(
  // "auto": satu tombol attach global — backend mendeteksi jenis dari
  // isi file (image → vision, teks → targets, biner → sample).
  kind: "auto" | "targets" | "sample" | "image",
  convId = "",
): Promise<AttachmentInfo | null> {
  if (!hasBackend()) return null;
  return callBinding<AttachmentInfo | null>("AttachmentPick", kind, convId);
}

/** Lampirkan folder kerja (CTF challenge / proyek) — file harness
 *  (list_files/read_file/write_file) bekerja di dalamnya, tanpa salinan. */
export async function attachmentPickFolder(
  convId = "",
): Promise<AttachmentInfo | null> {
  if (!hasBackend()) return null;
  return callBinding<AttachmentInfo | null>("AttachmentPickFolder", convId);
}

/**
 * Kandidat mention "@" untuk composer: attachment staged (yang sedang
 * dipegang composer) + seluruh attachment percakapan — himpunan tertutup
 * yang sama dengan yang di-resolve gateway. root kosong = level atas;
 * root "chal" / "chal/src" = isi folder (lazy, satu level).
 */
export async function conversationMentions(
  convId: string,
  root = "",
  stagedIds: string[] = [],
): Promise<MentionInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<MentionInfo[] | null>("ConversationMentions", convId, root, stagedIds));
}

/**
 * Proyek multi-workspace: daftar folder tempat bukti file (Results,
 * Attachments) percakapan terikat proyek ditulis. Add membuka dialog
 * pilih folder; Remove melepas dari registri TANPA menghapus folder.
 */
export async function workspaceList(): Promise<WorkspaceEntry[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<WorkspaceEntry[]>("WorkspaceList"));
  } catch {
    return [];
  }
}

export async function workspaceAdd(): Promise<WorkspaceEntry | null> {
  return callBinding<WorkspaceEntry | null>("WorkspaceAdd");
}

/** Create a managed project below <workspace>/Projects (filesystem + registry only). */
export async function workspaceCreate(name: string): Promise<WorkspaceEntry | null> {
  if (!hasBackend()) return null;
  return callBinding<WorkspaceEntry | null>("WorkspaceCreate", name);
}

export async function workspaceRemove(id: string): Promise<void> {
  return callBinding<void>("WorkspaceRemove", id);
}

/** Buka folder root proyek di file manager OS (ID divalidasi backend). */
export async function workspaceOpenRoot(id: string): Promise<void> {
  return callBinding<void>("WorkspaceOpenRoot", id);
}

/**
 * Scope program bug bounty satu proyek (issue #21). Guard menolak
 * panggilan tool dengan target di luar scope di semua mode otonomi.
 * Token platform hidup di settings generik
 * (`programs.hackerone.token`), ditulis lewat saveSettings — bukan
 * lewat binding ini.
 */
export interface ScopeEntry {
  id: string;
  kind: string; // domain | wildcard_domain | url | cidr | mobile_app | other
  value: string;
  bounty?: boolean;
  excluded?: boolean;
  maxSeverity?: string;
  instruction?: string;
  source?: string; // synced | manual
}

export interface ScopeChangeItem {
  kind: string;
  value: string;
  field: string; // bounty | excluded | maxSeverity
  from: string;
  to: string;
}

export interface ScopeDelta {
  added?: ScopeEntry[];
  removed?: ScopeEntry[];
  changed?: ScopeChangeItem[];
  at?: number;
}

export interface ScopeConfig {
  guard: boolean;
  /** Tri-state override mode Bug Hunting Platform: inherit | on | off */
  bugHunting?: "inherit" | "on" | "off";
  platform?: string;
  handle?: string;
  name?: string;
  policyUrl?: string;
  syncedAt?: number;
  entries: ScopeEntry[] | null;
  // Watcher (#30)
  watch?: boolean;
  watchIntervalS?: number;
  lastCheckAt?: number;
  lastDelta?: ScopeDelta;
}

export async function scopeGet(projectId: string): Promise<ScopeConfig> {
  return callBinding<ScopeConfig>("ScopeGet", projectId);
}

/** Simpan scope (guard, meta program, entri manual). */
export async function scopeSave(
  projectId: string,
  cfg: ScopeConfig,
): Promise<ScopeConfig> {
  return callBinding<ScopeConfig>("ScopeSave", projectId, cfg);
}

/**
 * Tarik structured scopes program dari Hacker One (API resmi) dan
 * gabungkan: entri synced lama diganti, entri manual dipertahankan,
 * guard tidak disentuh. Persisten segera di sisi backend.
 */
export async function scopeSyncHackerOne(
  projectId: string,
  handle: string,
): Promise<ScopeConfig> {
  return callBinding<ScopeConfig>("ScopeSyncHackerOne", projectId, handle);
}

/** Key settings token Hacker One (global, satu akun). */
export const SETTING_H1_TOKEN = "programs.hackerone.token";
export const SETTING_BUG_HUNTING = "bugbounty.enabled";
export const SETTING_COMPUTER_ENABLED = "computer.enabled";

/** Posture efektif Bug Hunting Platform untuk satu proyek/percakapan. */
export interface BugHuntingStatus {
  enabled: boolean;
  scopeLoaded: boolean;
  guardActive: boolean;
}

/** Posture efektif dari backend (projectId kosong = percakapan umum). */
export async function bugHuntingStatus(projectId = ""): Promise<BugHuntingStatus> {
  if (!hasBackend()) return { enabled: false, scopeLoaded: false, guardActive: false };
  return callBinding<BugHuntingStatus>("BugHuntingStatus", projectId);
}

/** Authorized Scope definition (what the project is authorized to test). */
export interface ScopeDefinition {
  configured: boolean;
  loaded: boolean;
  included: number;
  excluded: number;
  platform?: string;
  handle?: string;
  name?: string;
  policyUrl?: string;
  syncedAt?: number;
  bugHuntingMode?: string;
}

/** Scope Enforcement state (whether enforcement is currently active). */
export interface ScopeEnforcement {
  modeEnabled: boolean;
  active: boolean;
  reason: "active" | "mode_off" | "no_scope" | "no_project";
}

export interface AuthorizedScopeStatus {
  projectId: string;
  definition: ScopeDefinition;
  enforcement: ScopeEnforcement;
}

export interface ScopeTargetStatus {
  target: string;
  status: "in_scope" | "excluded" | "out_of_scope" | "no_scope";
  inScope: boolean;
  excluded: boolean;
}

export interface ScopeEvaluateResult {
  projectId: string;
  scopeLoaded: boolean;
  targets: ScopeTargetStatus[];
}

/** Backend projection: scope definition separate from enforcement state. */
export async function authorizedScopeStatus(projectId = ""): Promise<AuthorizedScopeStatus> {
  if (!hasBackend()) {
    return {
      projectId,
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    };
  }
  return callBinding<AuthorizedScopeStatus>("AuthorizedScopeStatus", projectId);
}

/** Backend-evaluated target status via programs.Evaluate (never frontend authority). */
export async function scopeEvaluate(
  projectId: string,
  targets: string[],
): Promise<ScopeEvaluateResult> {
  if (!hasBackend()) {
    return {
      projectId,
      scopeLoaded: false,
      targets: targets.map((target) => ({
        target,
        status: "no_scope",
        inScope: false,
        excluded: false,
      })),
    };
  }
  return callBinding<ScopeEvaluateResult>("ScopeEvaluate", projectId, targets);
}

/** Read-only project traffic contracts (Phase 0). */
export interface TrafficFilter {
  host?: string;
  method?: string;
  search?: string;
  limit?: number;
}

export interface TrafficSummary {
  id: string;
  conversationId?: string;
  source: string;
  method: string;
  url: string;
  host: string;
  scheme?: string;
  respStatus?: number;
  durationMs?: number;
  startedAt: number;
  hasReqBody: boolean;
  hasRespBody: boolean;
  reqBodySha256?: string;
  respBodySha256?: string;
}

export interface TrafficFlowDetail extends TrafficSummary {
  reqHeaders?: string;
  reqBody?: string;
  respHeaders?: string;
  respBody?: string;
}

export interface EvidenceRef {
  ref: string;
  kind: "task" | "attachment" | "traffic" | "unknown";
  id: string;
  found: boolean;
  summary?: string;
  origin?: string;
  timestamp?: number;
  taskId?: string;
  conversationId?: string;
}

export interface AttachmentEvidencePreview {
  attachmentId: string;
  filename: string;
  sizeBytes: number;
  lines: string[];
  truncated: boolean;
}

export async function trafficList(
  projectId: string,
  filter: TrafficFilter = {},
): Promise<TrafficSummary[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<TrafficSummary[] | null>("TrafficList", projectId, filter));
}

export async function trafficGet(projectId: string, flowId: string): Promise<TrafficFlowDetail> {
  return callBinding<TrafficFlowDetail>("TrafficGet", projectId, flowId);
}

export async function evidenceResolve(projectId: string, refs: string[]): Promise<EvidenceRef[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<EvidenceRef[] | null>("EvidenceResolve", projectId, refs));
}

/** Explicit, project-scoped attachment preview (bounded lines). */
export async function evidenceAttachmentPreview(
  projectId: string,
  attachmentId: string,
): Promise<AttachmentEvidencePreview> {
  return callBinding<AttachmentEvidencePreview>(
    "EvidenceAttachmentPreview",
    projectId,
    attachmentId,
  );
}

/** Profil sesi per proyek (#28): replay header via param auth_profile. */
export interface AuthProfile {
  alias: string;
  kind: string; // cookie | bearer | header
  name?: string; // kind=header: nama header bebas
  value: string;
}

export async function authProfilesGet(projectId: string): Promise<AuthProfile[]> {
  return asArray(await callBinding<AuthProfile[] | null>("AuthProfilesGet", projectId));
}

export async function authProfilesSave(projectId: string, profiles: AuthProfile[]): Promise<void> {
  return callBinding<void>("AuthProfilesSave", projectId, profiles);
}

/** Satu GET verifikasi: status + apakah sesi ter-echo (nilai tidak kembali). */
export async function authProfileVerify(
  projectId: string,
  alias: string,
  verifyUrl: string,
): Promise<{ status: number; echoed: boolean }> {
  return callBinding<{ status: number; echoed: boolean }>(
    "AuthProfileVerify", projectId, alias, verifyUrl,
  );
}

/**
 * Temuan terstruktur per proyek (issue #22). Dibuat agent dari hasil
 * TERKONFIRMASI (finding_create) atau manual dari UI; diekspor sebagai
 * markdown per template platform.
 */
export interface Finding {
  id: string;
  projectId: string;
  conversationId?: string;
  taskSeq?: number;
  title: string;
  severity: string; // critical|high|medium|low|info
  cvssVector?: string;
  vrtId?: string;
  cwe?: string;
  asset: string;
  assetId?: string;
  /** Explicit additional/affected asset links from the finding_assets junction. */
  affectedAssetIds?: string[];
  platform?: string;
  bodyMd: string;
  remediationMd?: string;
  evidence: string; // JSON array string
  sourceTool?: string;
  /** Confidence is separate from severity; empty = unrated. */
  confidence?: string; // low|medium|high
  // Lifecycle (#23): transisi hanya lewat findingSetState.
  state?: string; // draft|submitted|triaged|resolved|duplicate|not_applicable|informative
  submittedAt?: number;
  platformReportUrl?: string;
  platformReportId?: string;
  bountyAmount?: number;
  currency?: string;
  resolvedAt?: number;
  createdAt: number;
  updatedAt: number;
}

/** Graf transisi sah — sumber kebenaran sama dengan backend. */
export const FINDING_NEXT_STATES: Record<string, string[]> = {
  draft: ["submitted"],
  submitted: ["triaged", "duplicate", "not_applicable", "informative"],
  triaged: ["resolved", "duplicate", "not_applicable", "informative"],
};

export async function findingsList(projectId: string): Promise<Finding[]> {
  return asArray(await callBinding<Finding[] | null>("FindingsList", projectId));
}

/** Simpan temuan (id kosong = baru). Validasi backend: severity/cvss/vrt. */
export async function findingsSave(
  projectId: string,
  f: Finding,
): Promise<Finding> {
  return callBinding<Finding>("FindingsSave", projectId, f);
}

export async function findingsDelete(projectId: string, id: string): Promise<void> {
  return callBinding<void>("FindingsDelete", projectId, id);
}

/** Pindah state temuan sepanjang graf sah (meta laporan + bounty ikut). */
export async function findingSetState(
  projectId: string,
  id: string,
  state: string,
  reportUrl = "",
  reportId = "",
  bounty = 0,
  currency = "",
): Promise<Finding> {
  return callBinding<Finding>("FindingSetState", projectId, id, state, reportUrl, reportId, bounty, currency);
}

/** Render markdown template TANPA menulis file (untuk copy clipboard). */
export async function findingsRender(
  projectId: string,
  id: string,
  template: string,
): Promise<string> {
  return callBinding<string>("FindingsRender", projectId, id, template);
}

/** Ekspor markdown (template: hackerone | bugcrowd | generic) → path file. */
export async function findingsExport(
  projectId: string,
  id: string,
  template: string,
): Promise<string> {
  return callBinding<string>("FindingsExport", projectId, id, template);
}

export interface AffectedAssetView {
  asset: Asset;
  role: "primary" | "affected" | string;
  source?: string;
}

export interface FindingDetailView {
  finding: Finding;
  asset?: Asset;
  assets: AffectedAssetView[];
  evidence: EvidenceRef[];
  events: { findingId: string; fromState: string; toState: string; at: number }[];
  retests: {
    id: string;
    findingId: string;
    projectId: string;
    taskId?: string;
    tool?: string;
    result: string;
    note?: string;
    at: number;
  }[];
}

/** Project-scoped finding detail with asset, evidence metadata, and history. */
export async function findingDetail(projectId: string, id: string): Promise<FindingDetailView> {
  return callBinding<FindingDetailView>("FindingDetail", projectId, id);
}

/** Aset proyek dari graf persisten (P1 core-gaps). */
export interface Asset {
  id: string;
  projectId: string;
  kind: string; // host|ip|url|domain|service|tech|other
  value: string;
  host?: string;
  ip?: string;
  service?: string;
  tech?: string;
  firstSeen: number;
  lastSeen: number;
  metaJson?: string;
}

export interface AssetObservation {
  id: string;
  projectId: string;
  assetId: string;
  taskId?: string;
  conversationId?: string;
  sourceTool?: string;
  observedAt: number;
  detail?: string;
}

export interface AssetEdgeView {
  relation: string;
  direction: "outgoing" | "incoming";
  asset: Asset;
}

export interface AssetFindingView {
  finding: Finding;
  evidence: EvidenceRef[];
}

export interface AssetDetailView {
  asset: Asset;
  relatedFindings: AssetFindingView[];
  coverage: CoverageEntry[];
  observations: AssetObservation[];
  edges: AssetEdgeView[];
}

export async function assetDetail(projectId: string, assetId: string): Promise<AssetDetailView> {
  return callBinding<AssetDetailView>("AssetDetail", projectId, assetId);
}

/** Satu baris ledger coverage proyek (aset × teknik). */
export interface CoverageEntry {
  id: string;
  projectId: string;
  asset: string;
  technique: string;
  status: string; // tested|finding|skipped|planned
  note?: string;
  sourceTool?: string;
  taskId?: string;
  createdAt: number;
  updatedAt: number;
}

export async function assetsList(projectId: string): Promise<Asset[]> {
  if (!hasBackend() || !projectId) return [];
  try {
    return asArray(await callBinding<Asset[] | null>("AssetsList", projectId));
  } catch {
    return [];
  }
}

export async function assetCounts(projectId: string): Promise<Record<string, number>> {
  if (!hasBackend() || !projectId) return {};
  try {
    return (await callBinding<Record<string, number> | null>("AssetCounts", projectId)) ?? {};
  } catch {
    return {};
  }
}

export async function coverageList(projectId: string): Promise<CoverageEntry[]> {
  if (!hasBackend() || !projectId) return [];
  try {
    return asArray(await callBinding<CoverageEntry[] | null>("CoverageList", projectId));
  } catch {
    return [];
  }
}

export async function coverageCounts(projectId: string): Promise<Record<string, number>> {
  if (!hasBackend() || !projectId) return {};
  try {
    return (await callBinding<Record<string, number> | null>("CoverageCounts", projectId)) ?? {};
  } catch {
    return {};
  }
}

/**
 * Ekspor laporan HTML seluruh proyek (agregat semua percakapan).
 * Hasilnya disimpan di <folder proyek>/Reports/ dan langsung dibuka
 * di browser oleh backend. Mengembalikan path file.
 */
export async function projectExportReport(id: string): Promise<string> {
  return callBinding<string>("ProjectExportReport", id);
}

/** Riwayat report satu proyek, terbaru dulu. */
export async function projectReports(projectId: string): Promise<ReportListItem[]> {
  return callBinding<ReportListItem[]>("ProjectReports", projectId);
}

/**
 * Bandingkan dua report proyek: teknik baru/hilang, transisi deteksi,
 * task baru/hilang, delta counter, dan delta state baris hasil.
 */
export async function projectCompareReports(
  projectId: string,
  fromId: string,
  toId: string,
): Promise<ReportComparison> {
  return callBinding<ReportComparison>("ProjectCompareReports", projectId, fromId, toId);
}

/** Buka file report dari riwayat di aplikasi default. */
export async function projectReportOpen(projectId: string, reportId: string): Promise<void> {
  return callBinding<void>("ProjectReportOpen", projectId, reportId);
}

/**
 * Ekspor IOC proyek sebagai bundle STIX 2.1 JSON (MISP/OpenCTI/CERT).
 * Sumber: artifact iocs.json dari ioc_extract + temuan blocklist_check
 * dan subdomain_takeover. Disimpan di <folder proyek>/Reports/*.stix.json.
 * Error bila proyek belum punya IOC apa pun.
 */
export async function projectExportStix(id: string): Promise<string> {
  return callBinding<string>("ProjectExportStix", id);
}

// ---- Contextual Workbench (project-scoped, read-only, bounded) ----

export interface WorkbenchFileEntry {
  name: string;
  path: string;
  isDir: boolean;
  sizeBytes: number;
  modTime: number;
}

export interface WorkbenchFileList {
  projectId: string;
  path: string;
  entries: WorkbenchFileEntry[];
  truncated?: boolean;
}

export interface WorkbenchFilePreview {
  projectId: string;
  path: string;
  name: string;
  sizeBytes: number;
  modTime: number;
  kind: "text" | "image" | "binary";
  content?: string;
  dataUrl?: string;
  hex?: HexRow[];
  truncated?: boolean;
  message?: string;
}

export interface WorkbenchTaskSummary {
  id: string;
  tool: string;
  status: string;
  runId?: string;
  conversationId?: string;
  createdAt: number;
  startedAt?: number;
  finishedAt?: number;
  failReason?: string;
}

export interface WorkbenchTaskContext extends WorkbenchTaskSummary {
  projectId: string;
  params?: Record<string, unknown>;
  counters?: Record<string, number>;
}

export interface WorkbenchArtifact {
  id: string;
  taskId: string;
  name: string;
  path?: string;
  kind: string;
  sizeBytes: number;
  entries?: number;
  createdAt: number;
  projectId: string;
  tool?: string;
  taskStatus?: string;
  runId?: string;
  conversationId?: string;
  readable: boolean;
  unavailable?: string;
}

export async function workbenchFiles(projectId: string, path = ""): Promise<WorkbenchFileList> {
  if (!hasBackend()) return { projectId, path, entries: [] };
  const res = await callBinding<WorkbenchFileList>("WorkbenchFiles", projectId, path);
  return res ? { ...res, entries: asArray(res.entries) } : { projectId, path, entries: [] };
}

export async function workbenchFilePreview(projectId: string, path: string): Promise<WorkbenchFilePreview> {
  if (!hasBackend()) throw new Error("backend not running");
  const res = await callBinding<WorkbenchFilePreview>("WorkbenchFilePreview", projectId, path);
  return res ? { ...res, hex: asArray(res.hex) } : res;
}

export async function workbenchTasks(projectId: string, limit = 100): Promise<WorkbenchTaskSummary[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<WorkbenchTaskSummary[] | null>("WorkbenchTasks", projectId, limit));
}

export async function workbenchTask(projectId: string, taskId: string): Promise<WorkbenchTaskContext> {
  return callBinding<WorkbenchTaskContext>("WorkbenchTask", projectId, taskId);
}

export async function workbenchTaskLogs(projectId: string, taskId: string, limit = 300): Promise<LogRow[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<LogRow[] | null>("WorkbenchTaskLogs", projectId, taskId, limit));
}

export async function workbenchTaskResults(
  projectId: string,
  taskId: string,
  state = "",
  search = "",
  sortBy = "seq",
  sortDir = "asc",
  offset = 0,
  limit = 100,
): Promise<{ rows: ResultRow[]; total: number }> {
  if (!hasBackend()) return { rows: [], total: 0 };
  const page = await callBinding<{ rows: ResultRow[] | null; total: number }>(
    "WorkbenchTaskResults", projectId, taskId, state, search, sortBy, sortDir, offset, limit,
  );
  return { rows: asArray(page?.rows), total: page?.total ?? 0 };
}

export async function workbenchTaskArtifacts(projectId: string, taskId: string): Promise<WorkbenchArtifact[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<WorkbenchArtifact[] | null>("WorkbenchTaskArtifacts", projectId, taskId));
}

export async function workbenchArtifacts(projectId: string, limit = 200): Promise<WorkbenchArtifact[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<WorkbenchArtifact[] | null>("WorkbenchArtifacts", projectId, limit));
}

export async function workbenchArtifactPreview(projectId: string, artifactId: string): Promise<WorkbenchFilePreview> {
  if (!hasBackend()) throw new Error("backend not running");
  const res = await callBinding<WorkbenchFilePreview>("WorkbenchArtifactPreview", projectId, artifactId);
  return res ? { ...res, hex: asArray(res.hex) } : res;
}

/**
 * Playbook (PLAN/08 post-MVP): rantai tool tersimpan, dijalankan ulang
 * per proyek lewat gateway yang sama (validasi, gate, audit tetap
 * berlaku). Slot {{N}} di param string diganti "task:<id>" langkah ke-N.
 * Run berjalan async; progres lewat event playbook:step.
 */
export interface PlaybookStep {
  tool: string;
  params?: Record<string, unknown>;
}

export interface Playbook {
  id: string;
  name: string;
  description?: string;
  steps: PlaybookStep[];
  createdAt: number;
}

export interface PlaybookRunView {
  playbookId: string;
  projectId: string;
  convId: string;
  runId: string;
  steps: number;
}

export interface PlaybookStepEvent {
  playbookId: string;
  projectId?: string;
  runId?: string;
  name: string;
  convId: string;
  step: number;
  total: number;
  status: "running" | "done" | "failed" | "waiting" | "paused";
  taskId?: string;
  error?: string;
}

export interface PlaybookInputField {
  step: number;
  tool: string;
  name: string;
  type: ToolParam["type"];
  required: boolean;
  default?: unknown;
  description?: string;
  enum?: string[];
  min?: number;
  max?: number;
  schema?: Record<string, unknown>;
  value: unknown;
  usesSlot?: boolean;
  usesSlotRefs?: number[];
  missing?: boolean;
}

export interface PlaybookStepInspection {
  step: number;
  tool: string;
  description?: string;
  category?: string;
  kind?: string;
  riskLevel?: string;
  inputKind?: string;
  offensive?: boolean;
  requiresPrivilege?: boolean;
  binaries?: string[];
  availability?: ToolAvailabilityInfo;
  params: Record<string, unknown>;
  cleanParams?: Record<string, unknown>;
  fields: PlaybookInputField[];
  validationError?: string;
}

export interface PlaybookDependency {
  name: string;
  kind: string;
  required: boolean;
  satisfied: boolean;
  alternatives?: BinaryAlternative[];
  usedBySteps?: number[];
}

export interface PlaybookInspection {
  id?: string;
  name: string;
  description?: string;
  createdAt?: number;
  steps: PlaybookStepInspection[];
  inputs: PlaybookInputField[];
  dependencies: PlaybookDependency[];
  valid: boolean;
  available: boolean;
  ready: boolean;
  requiresPrivilege?: boolean;
  offensive?: boolean;
  errors: string[];
}

export async function playbookInspect(id: string): Promise<PlaybookInspection> {
  return callBinding<PlaybookInspection>("PlaybookInspect", id);
}

export async function playbookValidate(pb: Playbook): Promise<PlaybookInspection> {
  return callBinding<PlaybookInspection>("PlaybookValidate", pb);
}

export async function playbookList(): Promise<Playbook[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<Playbook[]>("PlaybookList"));
  } catch {
    return [];
  }
}

export async function playbookSave(pb: Playbook): Promise<Playbook> {
  return callBinding<Playbook>("PlaybookSave", pb);
}

export async function playbookDelete(id: string): Promise<void> {
  return callBinding<void>("PlaybookDelete", id);
}

export async function playbookRun(
  id: string,
  projectId: string,
  convId = "",
): Promise<PlaybookRunView> {
  return callBinding<PlaybookRunView>("PlaybookRun", id, projectId, convId);
}

/** artifactHex membaca jendela file artifact sebagai hexdump (read-only). */
export async function artifactHex(
  path: string,
  offset: number,
  length: number,
): Promise<HexDump | null> {
  if (!hasBackend()) return null;
  try {
    const dump = await callBinding<HexDump>("ArtifactHex", path, offset, length);
    return dump ? { ...dump, rows: asArray(dump.rows) } : null;
  } catch {
    return null;
  }
}

// ---- provider bindings ----

/** Provider custom (BYO endpoint) milik user — OpenAI-compatible. */
export interface CustomProvider {
  id: string;
  name: string;
  baseUrl: string;
  apiKey: string; // boleh kosong (server lokal)
  model?: string;
}

/** Skill (playbook .skills/SKILL.md) + status opt-in/out-nya. */
export interface SkillInfo {
  name: string;
  description: string;
  /** "workspace" atau nama proyek pemilik root skill. */
  source: string;
  path: string;
  enabled: boolean;
  loadCount: number;
}

export async function skillsList(): Promise<SkillInfo[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<SkillInfo[] | null>("SkillsList"));
  } catch {
    return [];
  }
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

/** Preset endpoint populer — satu klik mengisi form tambah. */
export interface ProviderPreset {
  id: string;
  name: string;
  baseUrl: string;
  docs?: string;
  defaultModel?: string;
  description?: string;
  keyOptional?: boolean;
}

export async function providerPresets(): Promise<ProviderPreset[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<ProviderPreset[] | null>("ProviderPresets"));
}

/** Daftar provider custom + id yang aktif ("" = Developer API). */
export interface CustomProvidersView {
  list: CustomProvider[] | null;
  active: string;
}

export async function customProvidersList(): Promise<CustomProvidersView> {
  if (!hasBackend()) return { list: [], active: "" };
  try {
    const res = await callBinding<CustomProvidersView | null>(
      "CustomProvidersList",
    );
    return { list: asArray(res?.list), active: res?.active ?? "" };
  } catch {
    return { list: [], active: "" };
  }
}

export async function customProvidersSave(
  list: CustomProvider[],
): Promise<CustomProvidersView> {
  const res = await callBinding<CustomProvidersView>(
    "CustomProvidersSave",
    list,
  );
  return { list: asArray(res.list), active: res.active };
}

/** Uji endpoint (GET /models) lalu aktifkan. */
export async function customProviderActivate(
  id: string,
): Promise<CustomProvider> {
  return callBinding<CustomProvider>("CustomProviderActivate", id);
}

export async function customProviderDeactivate(): Promise<void> {
  return callBinding<void>("CustomProviderDeactivate");
}

/** Daftar model dari endpoint SATU provider custom (key tersimpan). */
export async function customProviderModels(id: string): Promise<string[]> {
  return asArray(await callBinding<string[] | null>("CustomProviderModels", id));
}

export async function providerGet(): Promise<ProviderInfo | null> {
  if (!hasBackend()) return null;
  return callBinding<ProviderInfo>("ProviderGet");
}

/**
 * providerActivate mengaktifkan aplikasi dengan Developer API key:
 * key divalidasi ke gateway, model dipilih gateway, key disimpan lokal.
 */
export async function providerActivate(key: string): Promise<ProviderInfo> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<ProviderInfo>("ProviderActivate", key);
}

/** providerBalance mengambil saldo kredit + usage dari /api/me. */
export async function providerBalance(): Promise<ProviderAccount | null> {
  if (!hasBackend()) return null;
  return callBinding<ProviderAccount | null>("ProviderBalance");
}

/**
 * providerModels mengambil daftar model yang ditawarkan gateway untuk key
 * aktif (GET /v1/models) — dipakai UI untuk membangun picker pilihan
 * model, sehingga user bisa memilih model yang sesuai dengan pekerjaannya.
 */
export async function providerModels(): Promise<string[]> {
  if (!hasBackend()) return [];
  return callBinding<string[]>("ProviderModels");
}

/**
 * providerSetModel menyimpan model yang dipilih user. Model harus ada
 * dalam daftar gateway — dipakai sebagai model untuk percakapan baru.
 */
export async function providerSetModel(model: string): Promise<ProviderInfo> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<ProviderInfo>("ProviderSetModel", model);
}

export async function providerTest(): Promise<ProviderTestResult> {
  if (!hasBackend()) return { ok: false, latencyMs: 0, error: "backend not running" };
  return callBinding<ProviderTestResult>("ProviderTest");
}

export async function auditExport(): Promise<string> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<string>("AuditExport");
}

// ============ browser sessions (ADR 0002/0003) ============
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

// ============ events ============
// Kontrak event: <domain>:<action> (PLAN 01 §5). Phase 0 belum ada
// event backend; tipe didefinisikan di sini agar komponen Phase 1+
// tinggal memakai. Wajib EventsOff saat unmount.

type EventCallback<T> = (payload: T) => void;

interface EventAPI {
  EventsOn: (name: string, cb: (...data: unknown[]) => void) => void;
  EventsOff: (name: string) => void;
}

function eventAPI(): EventAPI | null {
  return (window as { runtime?: EventAPI }).runtime ?? null;
}

/** Subscribe event Wails dengan tipe; mengembalikan fungsi unsubscribe. */
export function onEvent<T>(name: string, cb: EventCallback<T>): () => void {
  const api = eventAPI();
  if (!api) return () => undefined;
  api.EventsOn(name, (payload) => cb(payload as T));
  return () => api.EventsOff(name);
}
