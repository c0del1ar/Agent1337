import { Component, lazy, memo, Suspense, useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  ArrowDownIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CompassIcon,
  CopyIcon,
  GlobeIcon,
  HexagonIcon,
  PlayIcon,
  PlugIcon,
  RadioIcon,
  RotateCcwIcon,
} from "./icons";
import {
  taskApprove,
  taskDeny,
  taskGet,
  taskLogTail,
  type ChatMessageRow,
  type ToolCallRecord,
  type ToolResultRecord,
} from "../lib/wails";
import { useChatStore, type ChatError } from "../stores/chatStore";
import { resetLiveLogs, useTaskStore } from "../stores/taskStore";
import { StepIndicator } from "./StepIndicator";
import { mcpElicitRespond, parseElicitFields, type MCPElicitEvent } from "../lib/wails";
import { askUserRespond, type AskUserEvent } from "../lib/wails";
import { toolDisplayName } from "./TaskCard";
import { ElapsedTimer } from "./ElapsedTimer";
import { Agent1337Logo } from "./Agent1337Logo";
import { ChatErrorCard, ERROR_KIND_TITLES } from "./ChatErrorCard";
import { MessageNavRail, type MessageNavItem } from "./MessageNavRail";
import { InvocationLine, ToolInvocationBlock } from "./ToolInvocation";
import { buildInvocation } from "../lib/toolInvocation";

/**
 * Baris log yang diminta saat foldout dibuka untuk task dari riwayat.
 * Sama dengan tail yang dipakai drawer task; cukup untuk melihat akhir
 * eksekusi tanpa menarik seluruh log.
 */
const LOG_TAIL_LINES = 300;

/**
 * Baris log yang dirender di foldout. Terminal-nya bertinggi tetap dan
 * bisa digulir, tapi merender ribuan baris DOM untuk satu tool row membuat
 * percakapan panjang tersendat — yang terlihat hanya bagian akhirnya.
 */
const LOG_RENDER_MAX = 200;

interface QuickPreset {
  label: string;
  prompt: string;
}

interface QuickAction {
  icon: typeof RadioIcon;
  tag: string;
  title: string;
  sub: string;
  prompt: string;
  presets: QuickPreset[];
}

const QUICK_ACTIONS: QuickAction[] = [
  {
    icon: RadioIcon,
    tag: "L3 Network",
    title: "Host Discovery",
    sub: "Discover live hosts via TCP ping / ARP probe",
    prompt: "Discover live hosts in the 127.0.0.1/32 subnet using TCP ping",
    presets: [
      { label: "127.0.0.1/32", prompt: "Discover live hosts in 127.0.0.1/32 using TCP ping" },
      { label: "192.168.1.0/24", prompt: "Discover live hosts in the 192.168.1.0/24 subnet" },
      { label: "Active Subnet", prompt: "Discover live hosts across my currently active subnet" },
    ],
  },
  {
    icon: PlugIcon,
    tag: "L4 Services",
    title: "Port Scan",
    sub: "Scan TCP ports and fingerprint active services",
    prompt: "Check open TCP ports on my targets",
    presets: [
      { label: "Top 20 Ports", prompt: "Perform a fast port scan of the top 20 ports on my targets" },
      { label: "Web: 80,443,8080", prompt: "Scan ports 80, 443, 8080, 8443 on my targets" },
      { label: "Full Range", prompt: "Run a full TCP port scan (1-65535) with service detection" },
    ],
  },
  {
    icon: CompassIcon,
    tag: "L7 DNS",
    title: "Subdomain Enumeration",
    sub: "Enumerate DNS records and discover web targets",
    prompt: "Enumerate subdomains for a domain",
    presets: [
      { label: "Active Domain", prompt: "Enumerate all subdomains and DNS records for my target domain" },
      { label: "Brute Force", prompt: "Run DNS brute-forcing with the standard wordlist" },
      { label: "Reverse Lookup", prompt: "Perform reverse DNS lookups on discovered IP addresses" },
    ],
  },
  {
    icon: GlobeIcon,
    tag: "Scope & Policy",
    title: "Workspace Scope",
    sub: "Inspect allowed targets, boundaries & workspace data",
    prompt: "Show me the workspace info and the active scan scope",
    presets: [
      { label: "View Policy", prompt: "Show active scan scope and boundary restrictions" },
      { label: "Audit Log", prompt: "Summarize recent tool executions and audit trail" },
      { label: "System Health", prompt: "Display local workspace status and active MCP servers" },
    ],
  },
];

function HeroStatus() {
  const providerStatus = useChatStore((s) => s.providerStatus);
  const runningTasks = useTaskStore(
    (s) =>
      Object.values(s.tasks).filter(
        (t) => t.status === "running" || t.status === "queued"
      ).length
  );

  const gatewayLabel = providerStatus
    ? providerStatus.ok
      ? `Gateway ${providerStatus.latencyMs ?? 0}ms`
      : "Gateway offline"
    : "Gateway standby";

  const dotClass = providerStatus
    ? providerStatus.ok
      ? "is-ok"
      : "is-error"
    : "is-idle";

  return (
    <div className="hero-status" aria-label="Runtime posture">
      <span className="hero-status-item">
        <span className={`hero-status-dot ${dotClass}`} />
        {gatewayLabel}
      </span>
      <span className="hero-status-sep" />
      <span className="hero-status-item">Scope enforced</span>
      <span className="hero-status-sep" />
      <span className="hero-status-item">
        {runningTasks > 0
          ? `${runningTasks} task${runningTasks > 1 ? "s" : ""} running`
          : "Audit trail ready"}
      </span>
    </div>
  );
}

function EmptyState() {
  const setComposerText = useChatStore((s) => s.setComposerText);

  const applyPrompt = (text: string) => {
    setComposerText(text);
    const input =
      document.getElementById("chat-composer-input") ??
      document.querySelector<HTMLTextAreaElement>(".composer-input");
    input?.focus();
  };

  return (
    <div className="empty-state">
      <div className="empty-logo-box">
        <Agent1337Logo size={34} />
      </div>
      <span className="empty-badge">AGENT1337 Autonomous SecOps</span>
      <h1 className="empty-title">What would you like to assess?</h1>
      <p className="empty-subtitle">
        Choose an offensive reconnaissance workflow below or describe your security objective in the composer.
      </p>
      <HeroStatus />

      <div className="quick-grid" role="group" aria-label="Quick reconnaissance workflows">
        {QUICK_ACTIONS.map((a) => (
          <div
            key={a.title}
            className="quick-tile"
            onClick={() => applyPrompt(a.prompt)}
            role="button"
            tabIndex={0}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                applyPrompt(a.prompt);
              }
            }}
          >
            <div className="quick-tile-header">
              <div className="quick-icon-box">
                <a.icon size={18} />
              </div>
              <span className="quick-tag">{a.tag}</span>
            </div>

            <div className="quick-tile-body">
              <div className="quick-title">{a.title}</div>
              <div className="quick-sub">{a.sub}</div>
            </div>

            <div className="quick-presets" aria-label={`${a.title} parameter presets`}>
              {a.presets.map((p) => (
                <button
                  key={p.label}
                  type="button"
                  className="quick-preset-chip"
                  onClick={(e) => {
                    e.stopPropagation();
                    applyPrompt(p.prompt);
                  }}
                  title={`Use preset: ${p.label}`}
                >
                  {p.label}
                </button>
              ))}
            </div>
          </div>
        ))}
      </div>

      <div className="empty-hints" aria-hidden="true">
        <span><kbd className="mono">/</kbd> Command Palette</span>
        <span><kbd className="mono">@</kbd> Mention Files</span>
        <span><kbd className="mono">Tab</kbd> Jump to Composer</span>
      </div>

      <p className="empty-note">
        Tools execute locally under strict scope containment. Chat instructions and task summaries are routed through your configured LLM gateway.
      </p>
    </div>
  );
}

export function ZCodeToolRow({
  call,
  result,
  onOpenTask,
  isPipeline,
  stepIndex,
  isLastStep,
}: {
  call: ToolCallRecord;
  result?: ToolResultRecord;
  onOpenTask?: ((id: string) => void) | null;
  isPipeline?: boolean;
  stepIndex?: number;
  isLastStep?: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const [copiedInfo, setCopiedInfo] = useState(false);

  const taskId = result?.taskId;
  const task = useTaskStore((s) => (taskId ? s.tasks[taskId] : undefined));
  const liveLogs = useTaskStore((s) => (taskId ? s.liveLogs[taskId] : undefined));
  const activity = useTaskStore((s) => (taskId ? s.activity[taskId] : undefined));

  // If taskId exists but task is not in store, fetch it
  useEffect(() => {
    if (taskId && !task) {
      taskGet(taskId)
        .then((t) => {
          if (t) useTaskStore.getState().applyCreated(t);
        })
        .catch(() => undefined);
    }
  }, [taskId, task]);

  const logs = useMemo(() => {
    // liveLogs diisi event task:log, jadi hanya ada selama task berjalan di
    // sesi ini. Untuk task yang dibaca ulang dari riwayat, buffer kosong —
    // tail-nya diambil dari DB saat foldout dibuka (lihat efek di bawah).
    if (liveLogs && liveLogs.length > 0) {
      return liveLogs;
    }
    return activity ?? [];
  }, [liveLogs, activity]);

  // Muat tail log dari DB saat foldout pertama kali dibuka.
  //
  // Tanpa ini, tool row dari riwayat selalu tampil "completed without
  // additional stdout" padahal task-nya menulis ratusan baris: event
  // task:log hanya mengisi buffer selama proses berjalan, dan baris DB
  // tidak pernah dibaca oleh komponen ini. Drawer task sudah memuat tail
  // dengan cara yang sama; di sini fetch-nya ditunda sampai user benar-benar
  // membuka foldout supaya percakapan panjang tidak memicu N query.
  const [logsLoading, setLogsLoading] = useState(false);

  useEffect(() => {
    if (!expanded || !taskId) return;
    // Buffer live sudah otoritatif kalau ada isinya: menimpanya dengan tail
    // DB bisa menghapus baris yang lebih baru dari waktu fetch.
    const current = useTaskStore.getState().liveLogs[taskId];
    if (current && current.length > 0) return;
    // Tanpa penanda ini, foldout sempat menampilkan "completed without
    // additional stdout" sebelum baris DB tiba — pesan yang salah, bukan
    // sekadar kosong.
    setLogsLoading(true);
    taskLogTail(taskId, LOG_TAIL_LINES)
      .then((lines) => {
        if (lines.length === 0) return;
        // Sumber lain (event live) bisa mengisi buffer selama fetch
        // berlangsung; jangan menimpanya.
        const now = useTaskStore.getState().liveLogs[taskId];
        if (now && now.length > 0) return;
        resetLiveLogs(taskId, lines);
      })
      .catch(() => undefined)
      .finally(() => setLogsLoading(false));
  }, [expanded, taskId]);

  // Terminal di foldout punya tinggi tetap dan scroll sendiri; tampilkan
  // ekor yang muat di layar, bukan seluruh buffer 2000 baris.
  const visibleLogs = logs.length > LOG_RENDER_MAX ? logs.slice(-LOG_RENDER_MAX) : logs;

  const isError =
    result?.status === "error" ||
    result?.status === "failed" ||
    result?.status === "rejected" ||
    task?.status === "failed" ||
    task?.status === "canceled" ||
    task?.gateDecision === "denied";

  const isDone =
    !isError &&
    (result?.status === "completed" ||
      result?.status === "ok" ||
      task?.status === "completed" ||
      task?.status === "completed_with_errors");

  // An active gate is ONLY pending when neither approved nor denied and not already terminated/running
  const isGate =
    !isDone &&
    !isError &&
    (result?.status === "pending_confirmation" || task?.status === "pending_confirmation") &&
    task?.gateDecision !== "approved" &&
    task?.gateDecision !== "denied" &&
    task?.status !== "running" &&
    task?.status !== "queued";

  const isRunning =
    !isDone &&
    !isError &&
    !isGate &&
    (result?.status === "running" ||
      result?.status === "queued" ||
      task?.status === "running" ||
      task?.status === "queued" ||
      task?.gateDecision === "approved" ||
      !result);

  const invocation = useMemo(
    () => buildInvocation(call.name, call.args),
    [call.name, call.args],
  );
  const isBackgroundTask = Boolean(taskId);

  const handleAllow = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      if (!taskId) return;
      useTaskStore.getState().applyGateDecision({ taskId, decision: "approved" });
      taskApprove(taskId).catch(() => undefined);
    },
    [taskId]
  );

  const handleDeny = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      if (!taskId) return;
      useTaskStore.getState().applyGateDecision({ taskId, decision: "denied", reason: "denied_by_user" });
      taskDeny(taskId, "denied_by_user").catch(() => undefined);
    },
    [taskId]
  );

  const handleCopyInfo = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      const payload: Record<string, unknown> = {
        tool: call.name,
        status: result?.status ?? task?.status ?? "unknown",
      };
      if (taskId) payload.taskId = taskId;
      if (call.args) payload.args = call.args;
      if (result?.error || task?.failReason) payload.error = result?.error || task?.failReason;
      if (task?.done !== undefined) payload.done = task.done;
      if (task?.total !== undefined) payload.total = task.total;
      if (task?.counters && Object.keys(task.counters).length > 0) payload.counters = task.counters;

      navigator.clipboard?.writeText(JSON.stringify(payload, null, 2)).then(() => {
        setCopiedInfo(true);
        setTimeout(() => setCopiedInfo(false), 2000);
      });
    },
    [call, result, task, taskId]
  );

  return (
    <div
      className={`zcode-tool ${
        isError ? "zcode-tool--error" : isDone ? "zcode-tool--done" : "zcode-tool--running"
      } ${expanded ? "is-expanded" : ""} ${isPipeline ? "zcode-tool--pipeline" : ""}`}
      data-testid="zcode-tool-row"
    >
      {isPipeline && typeof stepIndex === "number" && (
        <span
          className={`zcode-pipeline-step-badge mono ${
            isError ? "badge--error" : isDone ? "badge--done" : "badge--running"
          }`}
          title={`Step ${stepIndex}: ${toolDisplayName(call.name)}`}
        >
          {stepIndex}
        </span>
      )}
      <div
        className="zcode-tool-header"
        onClick={() => setExpanded((prev) => !prev)}
        role="button"
        tabIndex={0}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            setExpanded((prev) => !prev);
          }
        }}
        aria-expanded={expanded}
        aria-label={`${toolDisplayName(call.name)} details`}
      >
        <div className="zcode-tool-main">
          <button
            type="button"
            className={`zcode-tool-chevron ${expanded ? "is-expanded" : ""}`}
            onClick={(e) => {
              e.stopPropagation();
              setExpanded((prev) => !prev);
            }}
            aria-label={expanded ? "Collapse details" : "Expand details"}
            title={expanded ? "Collapse details" : "Expand output & arguments"}
          >
            {expanded ? <ChevronDownIcon size={13} /> : <ChevronRightIcon size={13} />}
          </button>
          <span className="zcode-tool-icon">
            {isRunning ? (
              <span className="zcode-spin">⟳</span>
            ) : isError ? (
              <span className="text-error">✗</span>
            ) : isGate ? (
              <span className="text-warn">⚠</span>
            ) : (
              <span className="text-ok">✓</span>
            )}
          </span>
          <span
            className={`zcode-badge ${
              isBackgroundTask ? "zcode-badge--task" : "zcode-badge--tool"
            }`}
            title={
              isBackgroundTask
                ? "Background Task (runs independently, tracks output/logs)"
                : "Inline Tool Execution"
            }
          >
            {isBackgroundTask ? "Task" : "Tool"}
          </span>
          <span className="zcode-tool-name">{toolDisplayName(call.name)}</span>
          <InvocationLine invocation={invocation} />
        </div>
        <div className="zcode-tool-actions" onClick={(e) => e.stopPropagation()}>
          {isBackgroundTask && (
            <ElapsedTimer
              startedAt={task?.startedAt}
              finishedAt={task?.finishedAt}
              createdAt={task?.createdAt}
              active={isRunning}
              compact
            />
          )}
          <span
            className={`zcode-status-tag ${
              isError ? "tag--error" : isDone ? "tag--ok" : isGate ? "tag--warn" : "tag--info"
            }`}
          >
            {isGate
              ? "Needs approval"
              : task?.gateDecision === "denied" || task?.status === "canceled"
              ? "Denied by user"
              : isError
              ? task?.failReason || result?.error || "failed"
              : isDone
              ? task?.status === "completed_with_errors"
                ? "done (errors)"
                : "completed"
              : task?.gateDecision === "approved" && (task?.status === "queued" || !task?.status)
              ? "Approved · Queued"
              : task?.status === "running" || (!result && isRunning)
              ? "running…"
              : task?.status || (result?.status && result.status !== "pending_confirmation" ? result.status : "running…")}
          </span>
          {isGate && taskId && (
            <div className="zcode-gate-btns">
              <button
                type="button"
                className="btn btn--primary zcode-btn-sm"
                onClick={handleAllow}
              >
                Allow
              </button>
              <button
                type="button"
                className="btn btn--danger zcode-btn-sm"
                onClick={handleDeny}
              >
                Deny
              </button>
            </div>
          )}
          {taskId && onOpenTask && (
            <button
              type="button"
              className="zcode-tool-open-btn"
              onClick={() => onOpenTask(taskId)}
              title="Inspect background task details"
              aria-label={`Open ${call.name} task details`}
            >
              Task details ↗
            </button>
          )}
        </div>
      </div>

      {typeof task?.done === "number" &&
        typeof task?.total === "number" &&
        task.total > 0 &&
        (isRunning || isDone) && (
          <div className="zcode-tool-progress" aria-hidden="true">
            <span
              className="zcode-tool-progress-fill"
              style={{ transform: `scaleX(${Math.min(1, task.done / task.total)})` }}
            />
          </div>
        )}

      {expanded && (
        <div
          className="zcode-tool-foldout"
          onClick={(e) => e.stopPropagation()}
          role="region"
          aria-label={`${call.name} details`}
        >
          {(isError || result?.error || task?.failReason) && (
            <ChatErrorCard
              title={call.name ? `${toolDisplayName(call.name)} Execution Failed` : "Tool Execution Failed"}
              message={result?.error || task?.failReason || "Tool execution failed"}
              className="zcode-tool-error-card zcode-foldout-error"
            />
          )}

          {call.args && Object.keys(call.args).length > 0 && (
            <ToolInvocationBlock invocation={invocation} args={call.args} />
          )}

          {task && (
            <div className="zcode-foldout-metrics">
              <div className="zcode-metric-item">
                <span className="zcode-metric-label">status</span>
                <span className="mono zcode-metric-val">{task.status}</span>
              </div>
              <div className="zcode-metric-item">
                <span className="zcode-metric-label">{isRunning ? "elapsed" : "duration"}</span>
                <span className="mono zcode-metric-val">
                  <ElapsedTimer
                    startedAt={task.startedAt}
                    finishedAt={task.finishedAt}
                    createdAt={task.createdAt}
                    active={isRunning}
                  />
                </span>
              </div>
              {typeof task.done === "number" && typeof task.total === "number" && task.total > 0 && (
                <div className="zcode-metric-item">
                  <span className="zcode-metric-label">progress</span>
                  <span className="mono zcode-metric-val">
                    {task.done} / {task.total} ({Math.round((task.done / task.total) * 100)}%)
                  </span>
                </div>
              )}
              {task.startedAt ? (
                <div className="zcode-metric-item">
                  <span className="zcode-metric-label">started</span>
                  <span className="mono zcode-metric-val">
                    {new Date(
                      task.startedAt > 1e11 ? task.startedAt : task.startedAt * 1000
                    ).toLocaleTimeString()}
                  </span>
                </div>
              ) : null}
              {task.counters && Object.keys(task.counters).length > 0 && (
                <div className="zcode-metric-counters">
                  {Object.entries(task.counters).map(([key, val]) => (
                    <span key={key} className="zcode-counter-badge mono">
                      <span className="zcode-counter-key">{key}</span>{" "}
                      <span className="zcode-counter-val">{val}</span>
                    </span>
                  ))}
                </div>
              )}
            </div>
          )}

          <div className="zcode-foldout-section">
            <div className="zcode-foldout-section-title">
              <span>Live Output</span>
              {logs.length > 0 && (
                <span className="zcode-foldout-count">
                  {logs.length > visibleLogs.length
                    ? `last ${visibleLogs.length} of ${logs.length}`
                    : `${logs.length} lines`}
                </span>
              )}
            </div>
            {visibleLogs.length > 0 ? (
              <div className="zcode-foldout-terminal mono">
                {visibleLogs.map((l) => (
                  <div key={l.seq} className={`zcode-terminal-line zcode-log--${l.level}`}>
                    <span className="zcode-term-ts">
                      {new Date(
                        l.ts > 1e11 ? l.ts : l.ts * 1000
                      ).toLocaleTimeString()}
                    </span>
                    <span className="zcode-term-level">{l.level.toUpperCase()}</span>
                    <span className="zcode-term-msg">{l.msg}</span>
                  </div>
                ))}
              </div>
            ) : (
              <div className="zcode-foldout-empty mono">
                {logsLoading
                  ? "Loading output…"
                  : isRunning
                  ? "Waiting for output logs…"
                  : isDone
                  ? "Completed without additional stdout."
                  : "No output logs recorded."}
              </div>
            )}
          </div>

          <div className="zcode-foldout-footer">
            {taskId && onOpenTask && (
              <button
                type="button"
                className="btn btn--secondary zcode-foldout-action-btn"
                onClick={() => onOpenTask(taskId)}
                title="Inspect full details, artifacts, and complete log stream in drawer"
                aria-label="Open task in drawer"
              >
                Open in drawer ↗
              </button>
            )}
            <button
              type="button"
              className={`btn btn--ghost zcode-foldout-action-btn ${copiedInfo ? "is-copied" : ""}`}
              onClick={handleCopyInfo}
              title="Copy tool execution info to clipboard"
              aria-label="Copy tool execution info"
            >
              {copiedInfo ? (
                <>
                  <CheckIcon size={12} className="text-ok" />
                  <span>Copied!</span>
                </>
              ) : (
                <>
                  <CopyIcon size={12} />
                  <span>Copy info</span>
                </>
              )}
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

interface MessageErrorBoundaryProps {
  children: ReactNode;
}

interface MessageErrorBoundaryState {
  hasError: boolean;
}

class MessageErrorBoundary extends Component<MessageErrorBoundaryProps, MessageErrorBoundaryState> {
  constructor(props: MessageErrorBoundaryProps) {
    super(props);
    this.state = { hasError: false };
  }

  static getDerivedStateFromError() {
    return { hasError: true };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    console.error("Message render failure:", error, info);
  }

  render() {
    if (this.state.hasError) {
      return (
        <div className="zcode-msg zcode-msg--error">
          <div className="banner banner--error">
            Unable to display message content.
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}

/**
 * MarkdownBody memuat parser markdown (react-markdown + remark, chunk
 * terbesar di bundle) saat jawaban pertama dirender. Fallback-nya teks apa
 * adanya: chunk disajikan dari aset lokal, jadi jedanya praktis tidak
 * terlihat, dan kalau pun terlihat isi jawaban tetap terbaca.
 */
const MarkdownBody = lazy(() =>
  import("./MarkdownBody").then((m) => ({ default: m.MarkdownBody })),
);

/** PlainTextBody — fallback sebelum chunk markdown siap. */
function PlainTextBody({ text }: { text: string }) {
  return <div style={{ whiteSpace: "pre-wrap" }}>{text}</div>;
}

/**
 * Batas teks live yang dirender. Reasoning model bisa puluhan ribu
 * karakter, dan div `pre-wrap` sebesar itu di-layout ulang setiap frame —
 * biaya yang tumbuh seiring panjang pikirannya. Blok live memang hanya
 * jendela ekor (yang sedang dipikirkan sekarang); teks lengkap ada di
 * riwayat setelah giliran selesai.
 */
const LIVE_THOUGHT_TAIL = 4000;

/**
 * LiveThoughtBody — teks thought yang sedang mengalir (chat:thought).
 * Terpisah dari MessageView supaya auto-scroll pin-to-bottom berdiri
 * sendiri dan tidak memicu render ulang seluruh daftar pesan.
 */
function LiveThoughtBody({ text }: { text: string }) {
  const bodyRef = useRef<HTMLDivElement>(null);
  const pinnedRef = useRef(true);

  const shown = useMemo(() => {
    if (text.length <= LIVE_THOUGHT_TAIL) return { tail: text, elided: false };
    // Potong di batas baris supaya tidak memotong kata di tengah.
    const cut = text.slice(text.length - LIVE_THOUGHT_TAIL);
    const nl = cut.indexOf("\n");
    return { tail: nl >= 0 && nl < 200 ? cut.slice(nl + 1) : cut, elided: true };
  }, [text]);

  useEffect(() => {
    const el = bodyRef.current;
    if (!el || !pinnedRef.current) return;
    el.scrollTop = el.scrollHeight;
  }, [shown.tail]);

  const onScroll = useCallback(() => {
    const el = bodyRef.current;
    if (!el) return;
    pinnedRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
  }, []);

  return (
    <div className="zcode-thoughts-body mono zcode-thoughts-body--live" ref={bodyRef} onScroll={onScroll}>
      {shown.elided && (
        <span className="zcode-thoughts-elided">… earlier reasoning elided while streaming …{"\n"}</span>
      )}
      {shown.tail}
    </div>
  );
}

/**
 * LiveTurn — blok jawaban yang sedang mengalir.
 *
 * Langganan turnSegments/turnThoughts/turnTools/turnRetrying sengaja
 * diletakkan DI SINI, bukan di ChatArea. streamBatch menulis state itu tiap
 * frame (~60x/detik); selama langganannya ada di ChatArea, setiap frame
 * merender ulang seluruh daftar pesan beserta error boundary-nya. Dipindah
 * ke leaf yang di-memo, per frame hanya blok live ini yang dirender.
 */
const LiveTurn = memo(function LiveTurn({
  showThinking,
  onActivity,
}: {
  showThinking: boolean;
  onActivity: () => void;
}) {
  const turnSegments = useChatStore((s) => s.turnSegments);
  const turnThoughts = useChatStore((s) => s.turnThoughts);
  const turnTools = useChatStore((s) => s.turnTools);
  const turnRetrying = useChatStore((s) => s.turnRetrying);
  const finalizing = useChatStore((s) => s.finalizing);
  const openTask = useChatStore((s) => s.onOpenTask);

  // Scroll dikerjakan lewat callback imperatif supaya ChatArea tidak perlu
  // berlangganan state stream hanya demi menjaga pin-to-bottom.
  useEffect(() => {
    onActivity();
  }, [turnSegments, turnThoughts, onActivity]);

  return (
    <div className="zcode-msg zcode-msg--assistant">
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          Agent1337
        </span>
      </div>
      {showThinking && turnThoughts && (
        <div className="zcode-thinking">
          <LiveThoughtBody text={turnThoughts} />
        </div>
      )}
      {/* Timeline live terjalin: teks dan tool row bergantian
          persis urutan kejadian — status tool mengikuti event
          chat:tool dan taskStore (task ber-gate tampil dengan
          tombol approve/deny di tempat). */}
      {turnSegments.map((seg, i) =>
        seg.kind === "text" ? (
          <div className="zcode-msg-body md" key={`live-text-${i}`}>
            {seg.text}
          </div>
        ) : (
          <ZCodeToolRow
            key={`live-tool-${i}`}
            call={{ id: `live-${i}`, name: seg.tool, args: seg.args }}
            result={{
              id: `live-${i}`,
              status: seg.status ?? "running",
              taskId: seg.taskId,
            }}
            onOpenTask={openTask}
          />
        ),
      )}
      {/* Giliran sudah selesai tapi riwayat DB belum tiba: teks di atas
          adalah jawaban final, jadi indikator kerja justru salah. */}
      {!finalizing && (
        <div className="zcode-thinking">
          <div className="zcode-thinking-row">
            <span className="zcode-thinking-spin" />
            <span className="zcode-thinking-label">
              {turnRetrying
                ? `Connection lost — retrying (${turnRetrying.attempt}/${turnRetrying.max})…`
                : turnTools.length > 0
                ? `Running ${toolDisplayName(turnTools[turnTools.length - 1].tool)}…`
                : // Tanpa aliran thought, label "& Reasoning" akan
                  // menjanjikan sesuatu yang sengaja tidak ditampilkan.
                  showThinking && !turnThoughts
                ? "Thinking & Reasoning"
                : "Thinking"}
            </span>
            <span className="zcode-thinking-dots" aria-label="Working">
              <span className="dot" />
              <span className="dot" />
              <span className="dot" />
            </span>
          </div>
        </div>
      )}
    </div>
  );
});

/**
 * Kunci render satu baris pesan. Dipakai juga sebagai kunci anchor rail
 * riwayat, jadi bentuknya harus stabil antar-render (id DB bila ada,
 * kombinasi role/waktu/indeks untuk baris optimis).
 */
function messageKey(m: ChatMessageRow, idx: number): string {
  return m.id || `msg-${m.role}-${m.createdAt || idx}-${idx}`;
}

/**
 * MessageView di-memo: pesan yang sudah selesai tidak boleh ikut render
 * ulang tiap fragmen stream. Tanpa memo, setiap delta merender ulang
 * SELURUH riwayat — termasuk ReactMarkdown untuk tiap jawaban lama — dan
 * biaya itu tumbuh linear terhadap panjang percakapan.
 */
const MessageView = memo(function MessageView({
  m,
  showThinking,
}: {
  m: ChatMessageRow;
  showThinking: boolean;
}) {
  const openTask = useChatStore((s) => s.onOpenTask);
  const [copiedMsg, setCopiedMsg] = useState(false);
  const [thoughtsOpen, setThoughtsOpen] = useState(false);

  const toolPairs = useMemo(() => {
    const calls = Array.isArray(m.toolCalls) ? m.toolCalls : [];
    const results = Array.isArray(m.toolResults) ? m.toolResults : [];
    const pairs = calls.map((call) => {
      const res = results.find((r) => r && r.id === call?.id);
      return { call: call || { id: "unknown", name: "tool" }, result: res };
    });
    for (const res of results) {
      if (res && !calls.some((c) => c && c.id === res.id)) {
        pairs.push({ call: { id: res.id || "res", name: "task" }, result: res });
      }
    }
    return pairs;
  }, [m.toolCalls, m.toolResults]);

  /**
   * Timeline terjalin (chatflow ala agent modern): teks narasi model,
   * baris tool, teks lagi — persis urutan keputusan model. Teks antar
   * langkah dibaca dari leadText yang dipersist backend pada call
   * pertama tiap iterasi; jawaban final adalah segmen teks terakhir.
   */
  const timeline = useMemo(() => {
    const segs: Array<
      | { kind: "text"; text: string }
      | { kind: "tool"; call: ToolCallRecord; result?: ToolResultRecord }
    > = [];
    let lastLead: string | undefined;
    for (const { call, result } of toolPairs) {
      if (call.leadText && call.leadText !== lastLead) {
        segs.push({ kind: "text", text: call.leadText });
        lastLead = call.leadText;
      }
      segs.push({ kind: "tool", call, result });
    }
    // Content = jawaban final; kalau turn berhenti kena iteration cap,
    // backend menyimpan teks iterasi terakhir di content SEKALIGUS
    // sebagai leadText call terakhir — render salah satu saja.
    if (m.content && m.content !== lastLead) {
      segs.push({ kind: "text", text: m.content });
    }
    return segs;
  }, [toolPairs, m.content]);

  const fullText = useMemo(
    () =>
      timeline
        .filter((s) => s.kind === "text")
        .map((s) => (s.kind === "text" ? s.text : ""))
        .join("\n\n") || m.content,
    [timeline, m.content],
  );

  const handleCopyMessage = useCallback((e?: React.MouseEvent) => {
    e?.stopPropagation();
    if (!fullText) return;
    navigator.clipboard?.writeText(fullText).then(() => {
      setCopiedMsg(true);
      setTimeout(() => setCopiedMsg(false), 2000);
    });
  }, [fullText]);

  const timeStr = useMemo(() => {
    if (!m.createdAt) return "";
    const ms = m.createdAt < 1e11 ? m.createdAt * 1000 : m.createdAt;
    return new Date(ms).toLocaleTimeString([], {
      hour: "2-digit",
      minute: "2-digit",
    });
  }, [m.createdAt]);

  if (m.role === "system_error") {
    return (
      <div
        className="zcode-msg zcode-msg--error"
        data-message-content={m.content}
        data-message-role="error"
      >
        <ChatErrorCard message={m.content} />
      </div>
    );
  }

  const isUser = m.role === "user";

  if (isUser) {
    return (
      <div
        className="zcode-msg zcode-msg--user"
        data-message-content={m.content}
        data-message-role="user"
      >
        <div className="zcode-user-bubble">
          <div className="zcode-user-text">{m.content}</div>
          <div className="zcode-msg-footer">
            {timeStr && <span className="zcode-msg-time mono">{timeStr}</span>}
            {m.content && (
              <button
                type="button"
                className={`zcode-copy-btn ${copiedMsg ? "is-copied" : ""}`}
                onClick={handleCopyMessage}
                title="Copy message"
                aria-label="Copy user message"
              >
                {copiedMsg ? (
                  <>
                    <CheckIcon size={12} className="text-ok" />
                    <span>Copied!</span>
                  </>
                ) : (
                  <>
                    <CopyIcon size={12} />
                    <span>Copy</span>
                  </>
                )}
              </button>
            )}
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      className="zcode-msg zcode-msg--assistant"
      data-message-content={m.content}
      data-message-role="assistant"
    >
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          Agent1337
        </span>
        <div className="zcode-assistant-actions">
          {timeStr && <span className="zcode-msg-time mono">{timeStr}</span>}
          {fullText && (
            <button
              type="button"
              className={`zcode-copy-btn ${copiedMsg ? "is-copied" : ""}`}
              onClick={handleCopyMessage}
              title="Copy response (Markdown)"
              aria-label="Copy assistant response"
            >
              {copiedMsg ? (
                <>
                  <CheckIcon size={12} className="text-ok" />
                  <span>Copied response!</span>
                </>
              ) : (
                <>
                  <CopyIcon size={12} />
                  <span>Copy response</span>
                </>
              )}
            </button>
          )}
        </div>
      </div>

      {showThinking && m.reasoning && (
        <div className="zcode-thoughts">
          <button
            type="button"
            className="zcode-thoughts-head"
            onClick={() => setThoughtsOpen((v) => !v)}
            aria-expanded={thoughtsOpen}
          >
            {thoughtsOpen ? <ChevronDownIcon size={12} /> : <ChevronRightIcon size={12} />}
            <span className="zcode-thoughts-label">Thought process</span>
            <span className="zcode-thoughts-meta mono">{m.reasoning.length} chars</span>
          </button>
          {thoughtsOpen && (
            <div className="zcode-thoughts-body mono">{m.reasoning}</div>
          )}
        </div>
      )}

      {timeline.map((seg, idx) =>
        seg.kind === "text" ? (
          <div className="zcode-msg-body md" key={`seg-text-${idx}`}>
            <Suspense fallback={<PlainTextBody text={seg.text} />}>
              <MarkdownBody text={seg.text} />
            </Suspense>
          </div>
        ) : (
          <ZCodeToolRow
            key={seg.call.id || `seg-tool-${idx}`}
            call={seg.call}
            result={seg.result}
            onOpenTask={openTask}
          />
        ),
      )}
    </div>
  );
});

/**
 * ElicitForm — form pertanyaan server MCP di tengah call. Call server
 * MEMBLOKIR sampai user menjawab; Accept mengirim content form,
 * Decline menolak (server melihat action=decline). Schema form hanya
 * properti top-level per spesifikasi — string/number/bool/enum.
 */
function ElicitForm({ e }: { e: MCPElicitEvent }) {
  const fields = useMemo(() => parseElicitFields(e.schema), [e.schema]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const respond = async (action: "accept" | "decline") => {
    setBusy(true);
    setErr(null);
    try {
      const content: Record<string, unknown> = {};
      if (action === "accept") {
        for (const f of fields) {
          if (values[f.name] !== undefined && values[f.name] !== "") {
            content[f.name] = f.type === "number" ? Number(values[f.name]) : values[f.name];
          } else if (f.type === "boolean") {
            content[f.name] = values[f.name] === "true";
          }
        }
      }
      await mcpElicitRespond(e.id, action, content);
    } catch (rerr) {
      setErr(String(rerr).replace(/^Error:\s*/, ""));
      setBusy(false);
      return;
    }
  };

  return (
    <div
      className="zcode-msg zcode-msg--assistant elicit-form"
      data-testid="elicit-form"
    >
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          {e.server}
        </span>
        {e.tool && <span className="mono elicit-tool">{e.tool} needs input</span>}
      </div>
      <div className="zcode-msg-body md">{e.message}</div>
      {fields.length > 0 && (
        <div className="elicit-fields">
          {fields.map((f) => (
            <label key={f.name} className="elicit-field">
              <span className="mono elicit-label">
                {f.name}
                {f.required ? " *" : ""}
                {f.description ? <span className="text-muted"> — {f.description}</span> : null}
              </span>
              {f.type === "enum" && f.enum ? (
                <select
                  className="input mono elicit-input"
                  value={values[f.name] ?? ""}
                  onChange={(ev) => setValues((v) => ({ ...v, [f.name]: ev.target.value }))}
                >
                  <option value="">—</option>
                  {f.enum.map((opt) => (
                    <option key={opt} value={opt}>{opt}</option>
                  ))}
                </select>
              ) : f.type === "boolean" ? (
                <select
                  className="input mono elicit-input"
                  value={values[f.name] ?? ""}
                  onChange={(ev) => setValues((v) => ({ ...v, [f.name]: ev.target.value }))}
                >
                  <option value="">—</option>
                  <option value="true">true</option>
                  <option value="false">false</option>
                </select>
              ) : (
                <input
                  className="input mono elicit-input"
                  type={f.type === "number" ? "number" : "text"}
                  value={values[f.name] ?? ""}
                  onChange={(ev) => setValues((v) => ({ ...v, [f.name]: ev.target.value }))}
                />
              )}
            </label>
          ))}
        </div>
      )}
      <div className="settings-actions elicit-actions">
        <button className="btn btn--primary" onClick={() => respond("accept")} disabled={busy}>
          {busy ? "Sending…" : "Submit"}
        </button>
        <button className="btn btn--ghost" onClick={() => respond("decline")} disabled={busy}>
          Decline
        </button>
        {err && <span className="text-error elicit-err">{err}</span>}
      </div>
    </div>
  );
}

/**
 * AskUserCard — pertanyaan `ask_user` dari model. Giliran MEMBLOKIR
 * sampai user menjawab, jadi kartu ini adalah satu-satunya jalan maju:
 * pilih satu/beberapa opsi, atau ketik jawaban bebas. Dismiss = jawab
 * "declined" — model diberi tahu untuk lanjut dengan asumsinya sendiri.
 */
function AskUserCard({ e }: { e: AskUserEvent }) {
  const [selected, setSelected] = useState<string[]>([]);
  const [freeText, setFreeText] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  const toggle = (label: string) => {
    setSelected((cur) => {
      if (e.multiSelect) {
        return cur.includes(label) ? cur.filter((x) => x !== label) : [...cur, label];
      }
      return cur.includes(label) ? [] : [label];
    });
  };

  const submit = async (declined: boolean) => {
    setBusy(true);
    setErr(null);
    try {
      const answers = declined ? [] : [...selected];
      const free = freeText.trim();
      if (!declined && free) answers.push(free);
      await askUserRespond(e.id, answers, declined);
    } catch (rerr) {
      setErr(String(rerr).replace(/^Error:\s*/, ""));
      setBusy(false);
    }
  };

  return (
    <div
      className="zcode-msg zcode-msg--assistant elicit-form ask-user"
      data-testid="ask-user-card"
    >
      <div className="zcode-assistant-head">
        <span className="zcode-assistant-badge">
          <HexagonIcon size={14} className="logo-mark" />
          Agent1337
        </span>
        <span className="mono elicit-tool">{e.header}</span>
      </div>
      <div className="zcode-msg-body md">{e.question}</div>
      <div className="ask-options">
        {e.options.map((o) => {
          const active = selected.includes(o.label);
          return (
            <button
              key={o.label}
              type="button"
              className={`ask-option${active ? " ask-option--selected" : ""}`}
              onClick={() => toggle(o.label)}
              disabled={busy}
              aria-pressed={active}
            >
              <span className="ask-option-label">
                {active ? <CheckIcon size={12} /> : null}
                {o.label}
              </span>
              {o.description ? (
                <span className="ask-option-desc">{o.description}</span>
              ) : null}
              {o.preview ? <pre className="ask-option-preview">{o.preview}</pre> : null}
            </button>
          );
        })}
      </div>
      <label className="elicit-field">
        <span className="mono elicit-label">Or type your own answer</span>
        <input
          className="input mono elicit-input"
          type="text"
          value={freeText}
          onChange={(ev) => setFreeText(ev.target.value)}
          disabled={busy}
        />
      </label>
      <div className="settings-actions elicit-actions">
        <button
          className="btn btn--primary"
          onClick={() => void submit(false)}
          disabled={busy || (selected.length === 0 && !freeText.trim())}
        >
          {busy ? "Sending…" : "Answer"}
        </button>
        <button className="btn btn--ghost" onClick={() => void submit(true)} disabled={busy}>
          Dismiss
        </button>
        {err && <span className="text-error elicit-err">{err}</span>}
      </div>
    </div>
  );
}

export interface ChatAreaProps {
  busy: boolean;
  onRetry: (text: string) => void;
  onContinue: () => void;
  /**
   * Tampilkan blok "Thought process" (live dan di riwayat). Dimatikan lewat
   * Settings: reasoning model yang mengalir terus adalah beban render
   * terbesar saat giliran berjalan.
   */
  showThinking?: boolean;
}

/**
 * ChatErrorPanel — SATU kartu error untuk seluruh kegagalan yang terlihat
 * user. Sebelumnya kegagalan yang sama muncul dua kali dengan judul
 * berbeda (kartu "Message Delivery Failed" dari sendError, banner
 * "Network / Connection Error" dari turnFailed, plus baris system_error
 * hasil persist). Judul diambil dari klasifikasi backend, aksi lanjutan
 * dari `canContinue`.
 */
function ChatErrorPanel({
  error,
  onDismiss,
  onContinue,
  onRetry,
  hasUserMessage,
}: {
  error: ChatError;
  onDismiss: () => void;
  onContinue: () => void;
  onRetry: (text: string) => void;
  hasUserMessage: boolean;
}) {
  const title = ERROR_KIND_TITLES[error.kind ?? "unknown"] ?? ERROR_KIND_TITLES.unknown;
  // Giliran yang putus mid-work sudah menyimpan partial work: Continue
  // melanjutkan dari titik terakhir. Kegagalan sebelum giliran berjalan
  // (kirim/muat gagal) tidak punya titik lanjut — tawarkan kirim ulang.
  const extraActions = error.canContinue ? (
    <button
      type="button"
      className="chat-error-btn chat-error-btn--retry"
      onClick={onContinue}
      title="Continue where it stopped"
      aria-label="Continue where it stopped"
    >
      <PlayIcon size={12} />
      <span>Continue</span>
    </button>
  ) : hasUserMessage ? (
    <button
      type="button"
      className="chat-error-btn chat-error-btn--retry"
      onClick={() => {
        const lastUser = [...useChatStore.getState().messages].reverse().find((m) => m.role === "user");
        if (lastUser) onRetry(lastUser.content);
      }}
      title="Retry last message"
      aria-label="Retry last message"
    >
      <RotateCcwIcon size={12} />
      <span>Retry</span>
    </button>
  ) : undefined;

  return (
    <div className="chat-error-dock">
      <ChatErrorCard title={title} message={error.message} extraActions={extraActions} onDismiss={onDismiss} />
    </div>
  );
}

export function ChatArea({ busy, onRetry, onContinue, showThinking = true }: ChatAreaProps) {
  const activeConvId = useChatStore((s) => s.activeConvId);
  const loadingConv = useChatStore((s) => s.loadingConv);
  const messages = useChatStore((s) => s.messages);
  const streaming = useChatStore((s) => s.streaming);
  const finalizing = useChatStore((s) => s.finalizing);
  const chatError = useChatStore((s) => s.chatError);
  const dismissChatError = useChatStore((s) => s.dismissChatError);
  const turnCapped = useChatStore((s) => s.turnCapped);
  const turnAwaitingGate = useChatStore((s) => s.turnAwaitingGate);
  const elicitations = useChatStore((s) => s.elicitations);
  const asks = useChatStore((s) => s.asks);
  const bottomRef = useRef<HTMLDivElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const prevConvIdRef = useRef<string | null>(activeConvId);
  const prevMsgCountRef = useRef<number>(messages.length);
  // Kunci pesan → elemen di timeline, untuk lompatan dari rail riwayat.
  const anchorsRef = useRef(new Map<string, HTMLElement>());

  const [isPinned, setIsPinned] = useState(true);
  const [hasNewMessages, setHasNewMessages] = useState(false);
  const isPinnedRef = useRef(true);

  // Monitor user scroll position: pin when within 80px of bottom, unpin when scrolled up
  const handleScroll = useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;
    const distanceFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight;
    const pinned = distanceFromBottom <= 80;
    isPinnedRef.current = pinned;
    setIsPinned(pinned);
    if (pinned) {
      setHasNewMessages(false);
    }
  }, []);

  // When changing conversation, reset pinning state and immediately jump to bottom
  useEffect(() => {
    if (prevConvIdRef.current !== activeConvId) {
      prevConvIdRef.current = activeConvId;
      isPinnedRef.current = true;
      setIsPinned(true);
      setHasNewMessages(false);
      prevMsgCountRef.current = messages.length;
      if (scrollRef.current) {
        scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
      }
    }
  }, [activeConvId, messages.length]);

  // When messages or live stream content arrives:
  // If user is pinned to bottom: smoothly maintain bottom scroll
  // If user scrolled up to read earlier messages: NEVER hijack scroll, flag hasNewMessages
  //
  // Teks live TIDAK menambah messages (baris DB baru ditulis saat
  // chat:done), jadi LiveTurn melapor lewat onActivity tiap fragmen
  // terkumpul. Callback-nya imperatif: tidak ada state yang ditulis di sini,
  // sehingga langganan state stream tetap terkunci di leaf LiveTurn.
  const followStream = useCallback(() => {
    if (isPinnedRef.current) {
      const el = scrollRef.current;
      if (el) el.scrollTop = el.scrollHeight;
    } else {
      setHasNewMessages(true);
    }
  }, []);

  useEffect(() => {
    if (prevConvIdRef.current !== activeConvId) return;

    if (isPinnedRef.current) {
      if (scrollRef.current) {
        scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
      }
    } else {
      if (messages.length > prevMsgCountRef.current || streaming) {
        setHasNewMessages(true);
      }
    }
    prevMsgCountRef.current = messages.length;
  }, [activeConvId, messages, streaming]);

  const scrollToBottom = useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;
    // behavior:"smooth" in scrollTo options ignores CSS scroll-behavior, so
    // reduced motion must be checked here (DESIGN/UI.md §2).
    const reduceMotion =
      typeof window !== "undefined" &&
      window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    el.scrollTo({ top: el.scrollHeight, behavior: reduceMotion ? "auto" : "smooth" });
    isPinnedRef.current = true;
    setIsPinned(true);
    setHasNewMessages(false);
  }, []);

  // Satu tanda per pesan user di rail riwayat. Teksnya dirapatkan supaya
  // tooltip tetap satu baris walau pesannya multi-baris.
  const navItems = useMemo<MessageNavItem[]>(
    () =>
      messages
        .map((m, idx) => ({ m, key: messageKey(m, idx) }))
        .filter(({ m }) => m && m.role === "user")
        .map(({ m, key }) => ({ key, text: (m.content || "").trim().replace(/\s+/g, " ") })),
    [messages],
  );

  // Panel sticky dirender di SEMUA jalur (percakapan kosong, memuat,
  // normal) supaya satu kegagalan tidak berpindah tempat atau hilang.
  const stickyError = chatError ? (
    <ChatErrorPanel
      error={chatError}
      onDismiss={dismissChatError}
      onContinue={onContinue}
      onRetry={onRetry}
      hasUserMessage={messages.some((m) => m.role === "user")}
    />
  ) : null;

  if (loadingConv) {
    return (
      <div className="chat-area-wrapper">
        <div className="chat-scroll" ref={scrollRef} key="loading">
          <div className="chat-inner">
            <div className="zcode-loading-convo">
              <span className="zcode-spin">⟳</span>
              <span>Loading conversation…</span>
            </div>
          </div>
        </div>
        {stickyError}
      </div>
    );
  }

  // Giliran yang sudah berjalan tanpa satu pun pesan tersimpan (mis.
  // Continue pada percakapan yang baru dikompaksi) tetap butuh timeline
  // live — bukan layar kosong. finalizing juga: jawaban sudah dialirkan
  // tapi baris DB-nya belum tiba.
  if (messages.length === 0 && !busy && !streaming && !finalizing) {
    return (
      <div className="chat-area-wrapper">
        <div className="chat-scroll" ref={scrollRef} key={activeConvId || "empty"}>
          <div className="chat-inner">
            <StepIndicator />
            <EmptyState />
          </div>
        </div>
        {stickyError}
      </div>
    );
  }

  return (
    <div className="chat-area-wrapper">
      <div className="chat-scroll-region">
        <div
          id="chat-messages-scroll"
          className="chat-scroll"
          role="log"
          // Saat streaming, aria-live membuat screen reader (dan accessibility
          // tree browser) memproses ulang seluruh pane untuk tiap fragmen.
          // Announcement dikembalikan begitu giliran selesai — pesan final
          // tetap terbaca, tapi token-token antar tidak.
          aria-live={streaming ? "off" : "polite"}
          tabIndex={0}
          aria-label="Chat messages history"
          ref={scrollRef}
          onScroll={handleScroll}
          key={activeConvId || "active"}
        >
          <div className="chat-inner">
            {messages
              .filter(Boolean)
              // Baris system_error yang SAMA dengan error aktif tidak
              // dirender lagi di timeline: panel sticky sudah
              // menampilkannya. Baris error lama (giliran sebelumnya)
              // tetap tampil sebagai riwayat.
              .filter((m) => !(m.role === "system_error" && chatError && m.content === chatError.message))
              .map((m, idx) => {
                const key = messageKey(m, idx);
                return (
                  // Anchor rail riwayat: pembungkus ini satu-satunya
                  // penanda posisi pesan di DOM. Dibersihkan saat elemen
                  // dilepas supaya peta tidak menahan node mati.
                  <div
                    key={key}
                    data-nav-anchor={key}
                    ref={(el) => {
                      if (el) anchorsRef.current.set(key, el);
                      else anchorsRef.current.delete(key);
                    }}
                  >
                    <MessageErrorBoundary>
                      <MessageView m={m} showThinking={showThinking} />
                    </MessageErrorBoundary>
                  </div>
                );
              })}
            {/* finalizing = giliran sudah selesai, riwayat DB belum tiba:
                timeline live tetap tampil (tanpa spinner) sampai baris
                final menggantikannya dalam satu update. */}
            {(streaming || finalizing) && <LiveTurn showThinking={showThinking} onActivity={followStream} />}
            {elicitations.map((e) => (
              <MessageErrorBoundary key={e.id}>
                <ElicitForm e={e} />
              </MessageErrorBoundary>
            ))}
            {asks.map((e) => (
              <MessageErrorBoundary key={e.id}>
                <AskUserCard e={e} />
              </MessageErrorBoundary>
            ))}
            {turnCapped && !streaming && (
              <div className="banner banner--info" role="status">
                The agent hit the iteration cap and stopped mid-task. Its partial
                work is kept in this conversation.
                <button className="btn btn--ghost" onClick={onContinue}>
                  Continue
                </button>
              </div>
            )}
            {turnAwaitingGate && !streaming && (
              <div className="banner banner--info" role="status">
                The agent is waiting for your approval — use Allow / Deny on the
                tool row above, or open the approval inbox (Ctrl+G). It resumes
                automatically once you decide.
              </div>
            )}
            <div ref={bottomRef} />
          </div>
        </div>

        {/* Rail di-remount per percakapan: .chat-scroll punya key
            activeConvId dan ikut dilepas saat ganti percakapan, sedangkan
            effect rail hanya bergantung pada `visible`. Tanpa key, listener
            scroll dan ResizeObserver tetap menempel ke node lama yang sudah
            tidak di DOM — tanda aktif berhenti mengikuti scroll. */}
        <MessageNavRail
          key={activeConvId || "active"}
          items={navItems}
          scrollRef={scrollRef}
          anchors={anchorsRef}
        />

        {!isPinned && (
          <button
            type="button"
            className={`chat-scroll-bottom-btn ${hasNewMessages ? "chat-scroll-bottom-btn--unread" : ""}`}
            onClick={scrollToBottom}
            title="Scroll to bottom"
            aria-label="Scroll to latest messages"
          >
            <ArrowDownIcon size={14} />
            <span>{hasNewMessages ? "New messages ↓" : "Scroll to bottom"}</span>
          </button>
        )}
      </div>

      {stickyError}
    </div>
  );
}
