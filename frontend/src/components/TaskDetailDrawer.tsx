import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  CopyIcon,
  DownloadIcon,
  FolderIcon,
  ListIcon,
  ShieldIcon,
  TerminalIcon,
  UsersIcon,
  XIcon,
} from "./icons";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import { ElapsedTimer } from "./ElapsedTimer";
import {
  agentCancel,
  taskApprove,
  taskArtifacts,
  taskCancel,
  taskDeny,
  taskGet,
  taskLogAfter,
  taskLogTail,
  taskResults,
  taskExportReport,
  taskSetDetection,
  artifactHex,
  artifactPreview,
  devRunTool,
  workspaceOpen,
  type AgentInfo,
  type ArtifactInfo,
  type HexDump,
  type LogRow,
  type ResultRow,
  type TaskDTO,
} from "../lib/wails";
import { useAgentStore } from "../stores/agentStore";
import { appendLiveLogs, resetLiveLogs, useTaskStore } from "../stores/taskStore";

type Tab = "overview" | "results" | "logs" | "files" | "detection" | "workers";

const LOG_TAIL = 300;

export interface TaskDetailDrawerProps {
  taskId: string;
  onClose: () => void;
}

export function TaskDetailDrawer({ taskId, onClose }: TaskDetailDrawerProps) {
  const [tab, setTab] = useState<Tab>("overview");
  const [runNote, setRunNote] = useState<string | null>(null);
  const [dbTask, setDbTask] = useState<TaskDTO | null>(null);
  const liveTask = useTaskStore((s) => s.tasks[taskId]);
  const task = liveTask ?? dbTask;
  const active = task ? ["queued", "running", "canceling"].includes(task.status) : false;

  useEffect(() => {
    let cancelled = false;
    taskGet(taskId).then((t) => {
      if (!cancelled) setDbTask(t);
    });
    return () => {
      cancelled = true;
    };
  }, [taskId]);

  const [closing, setClosing] = useState(false);

  const handleClose = useCallback(() => {
    if (closing) return;
    setClosing(true);
    setTimeout(() => {
      onClose();
    }, 180);
  }, [closing, onClose]);

  // Escape menutup drawer (PLAN/05 §6).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") handleClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [handleClose]);

  if (!task) {
    return (
      <div className={`drawer-overlay ${closing ? "is-closing" : ""}`} onClick={handleClose}>
        <aside className={`drawer task-drawer ${closing ? "is-closing" : ""}`} onClick={(e) => e.stopPropagation()} aria-label="Task detail">
          <div className="drawer-head">
            <span className="section-label">Loading…</span>
            <button className="icon-btn" onClick={handleClose} aria-label="Close">
              <XIcon />
            </button>
          </div>
        </aside>
      </div>
    );
  }

  const agentsMap = useAgentStore((s) => s.agents);
  const convAgents = useMemo(() => {
    if (!task?.conversationId) return [];
    return Object.values(agentsMap).filter((a) => a.conversationId === task.conversationId);
  }, [agentsMap, task?.conversationId]);

  const tabsList = useMemo(() => {
    const list: [Tab, string, typeof ListIcon][] = [
      ["overview", "Overview", ListIcon],
      ["results", "Results", ListIcon],
      ["logs", "Logs", TerminalIcon],
      ["files", "Files", FolderIcon],
      ["detection", "Detection", ShieldIcon],
    ];
    if (convAgents.length > 0) {
      list.push(["workers", `Workers (${convAgents.length})`, UsersIcon]);
    }
    return list;
  }, [convAgents.length]);

  return (
    <div className={`drawer-overlay ${closing ? "is-closing" : ""}`} onClick={handleClose}>
      <aside className={`drawer task-drawer ${closing ? "is-closing" : ""}`} onClick={(e) => e.stopPropagation()} aria-label={`Task detail ${task.tool}`}>
        <div className="drawer-head">
          <div className="drawer-title">
            <span className="drawer-name">{toolDisplayName(task.tool)}</span>
            <ElapsedTimer
              startedAt={task.startedAt}
              finishedAt={task.finishedAt}
              createdAt={task.createdAt}
              active={active}
            />
            <span className={statusPillClass(task.status)}>
              <span className="pill-dot" />
              {statusLabel(task.status)}
              {task.status === "completed_with_errors" && task.counters?.["errors"]
                ? ` (${task.counters["errors"]} error${task.counters["errors"] > 1 ? "s" : ""})`
                : ""}
              {task.status === "failed" && task.failReason ? ` (${task.failReason})` : ""}
            </span>
          </div>
          <div className="drawer-actions">
            {!active && (
              <button
                className="btn btn--ghost"
                title="Run this tool again with the same parameters"
                onClick={() => {
                  devRunTool(task.tool, task.params)
                    .then((r) =>
                      setRunNote(
                        r.status === "ok"
                          ? `Re-run submitted: ${r.taskId}`
                          : `${r.status}: ${r.error ?? "rejected"}`,
                      ),
                    )
                    .catch((err) => setRunNote(String(err)));
                }}
              >
                Run again
              </button>
            )}
            {runNote && <span className="text-muted settings-note">{runNote}</span>}
            {active && (
              <button
                className="btn btn--danger"
                disabled={task.status === "canceling"}
                onClick={() => taskCancel(task.id).catch(() => undefined)}
              >
                {task.status === "canceling" ? "Canceling…" : "Cancel"}
              </button>
            )}
            <button className="icon-btn" onClick={handleClose} aria-label="Close">
              <XIcon />
            </button>
          </div>
        </div>

        <div className="drawer-tabs" role="tablist">
          {tabsList.map(([id, label, Icon]) => (
            <button
              key={id}
              role="tab"
              aria-selected={tab === id}
              className={`drawer-tab ${tab === id ? "drawer-tab--active" : ""}`}
              onClick={() => setTab(id)}
            >
              <Icon size={13} />
              {label}
            </button>
          ))}
        </div>

        <div className="drawer-body">
          {tab === "overview" && (
            <OverviewTab
              task={task}
              onApprove={() => {
                useTaskStore.getState().applyGateDecision({ taskId: task.id, decision: "approved" });
                taskApprove(task.id)
                  .then(() => taskGet(task.id).then((t) => t && setDbTask(t)))
                  .catch(() => undefined);
              }}
              onDeny={() => {
                useTaskStore.getState().applyGateDecision({ taskId: task.id, decision: "denied", reason: "denied_by_user" });
                taskDeny(task.id, "denied_by_user")
                  .then(() => taskGet(task.id).then((t) => t && setDbTask(t)))
                  .catch(() => undefined);
              }}
            />
          )}
          {tab === "results" && <ResultsTab taskId={taskId} />}
          {tab === "logs" && <LogsTab taskId={taskId} active={active} />}
          {tab === "files" && <FilesTab taskId={taskId} />}
          {tab === "detection" && (
            <DetectionTab task={task} onSaved={() => taskGet(taskId).then((t) => t && setDbTask(t))} />
          )}
          {tab === "workers" && <WorkersTab conversationId={task.conversationId} />}
        </div>
      </aside>
    </div>
  );
}

function fmtTime(unix: number): string {
  if (!unix) return "—";
  return new Date(unix * 1000).toLocaleString();
}

function OverviewTab({
  task,
  onApprove,
  onDeny,
}: {
  task: TaskDTO;
  onApprove?: () => void;
  onDeny?: () => void;
}) {
  return (
    <div className="drawer-section">
      {(task.status === "pending_confirmation" || task.gateReason || task.gateLevel || task.gateDecision) && (
        <div className="drawer-gate-card">
          <div className="section-label">Risk &amp; Gate Confirmation</div>
          <div className="task-gate" role="alertdialog" aria-label="Risk gate status">
            <div className="task-gate-head">
              <span className="pill pill--warn">{task.gateLevel || "high"} risk</span>
              <span className="task-gate-reason">{task.gateReason || "User approval required"}</span>
            </div>
            {task.gateSubject && (
              <div className="task-gate-subject mono text-xs" style={{ marginTop: 6 }}>
                Target/Command: {task.gateSubject}
              </div>
            )}
            {task.status === "pending_confirmation" && !task.gateDecision ? (
              <div className="task-gate-actions" style={{ marginTop: 10 }}>
                <button
                  className="btn btn--primary"
                  onClick={onApprove}
                  aria-label="Run anyway unconfined"
                >
                  Run anyway (unconfined)
                </button>
                <button
                  className="btn btn--danger"
                  onClick={onDeny}
                  aria-label="Deny and cancel task"
                >
                  Deny &amp; Cancel task
                </button>
              </div>
            ) : task.gateDecision ? (
              <div className="task-gate-resolved" style={{ marginTop: 8 }}>
                <span className={task.gateDecision === "approved" ? "pill pill--ok" : "pill pill--error"}>
                  {task.gateDecision === "approved" ? "✓ Gate approved by user" : "✗ Gate denied by user"}
                </span>
                {task.gateDecision === "denied" && task.failReason && (
                  <span className="text-muted text-xs mono">({task.failReason})</span>
                )}
              </div>
            ) : null}
          </div>
        </div>
      )}

      <div className="kv" style={{ marginTop: 8 }}>
        <span className="kv-key">Tool</span>
        <span className="kv-val mono">
          {task.tool} <span className="text-muted">v{task.toolVersion}</span>
        </span>
      </div>
      <div className="kv">
        <span className="kv-key">Created</span>
        <span className="kv-val">{fmtTime(task.createdAt)}</span>
      </div>
      <div className="kv">
        <span className="kv-key">Started</span>
        <span className="kv-val">{fmtTime(task.startedAt ?? 0)}</span>
      </div>
      <div className="kv">
        <span className="kv-key">Finished</span>
        <span className="kv-val">{fmtTime(task.finishedAt ?? 0)}</span>
      </div>
      <div className="kv">
        <span className="kv-key">Workdir</span>
        <span className="kv-val mono">{task.workdir}</span>
      </div>

      <div className="section-label" style={{ marginTop: 16 }}>
        Counters
      </div>
      <div className="counter-grid">
        {Object.entries(task.counters ?? {}).map(([k, v]) => (
          <div key={k} className="counter-tile">
            <span className="counter-tile-num mono">{v.toLocaleString()}</span>
            <span className="counter-tile-label">{k.replace(/_/g, " ")}</span>
          </div>
        ))}
      </div>

      <div className="section-label" style={{ marginTop: 16 }}>
        Parameters
      </div>
      <pre className="param-json mono">{JSON.stringify(task.params ?? {}, null, 2)}</pre>
    </div>
  );
}

const RESULT_PAGE = 50;

type SortDir = "asc" | "desc";

function ResultsTab({ taskId }: { taskId: string }) {
  const [rows, setRows] = useState<ResultRow[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(0);
  const [state, setState] = useState("");
  const [search, setSearch] = useState("");
  const [sortBy, setSortBy] = useState<"target" | "port" | "state" | "dur_ms" | "seq">("seq");
  const [sortDir, setSortDir] = useState<SortDir>("asc");

  const load = useCallback(() => {
    taskResults(taskId, page * RESULT_PAGE, RESULT_PAGE, { state, search, sortBy, sortDir })
      .then((r) => {
        setRows(r.rows);
        setTotal(r.total);
      })
      .catch(() => undefined);
  }, [taskId, page, state, search, sortBy, sortDir]);

  useEffect(load, [load]);

  const pages = Math.max(1, Math.ceil(total / RESULT_PAGE));

  return (
    <div className="drawer-section">
      <div className="results-toolbar">
        <input
          className="input mono"
          placeholder="search target…"
          value={search}
          onChange={(e) => {
            setPage(0);
            setSearch(e.target.value);
          }}
          aria-label="Search results"
        />
        <select
          className="select"
          value={state}
          onChange={(e) => {
            setPage(0);
            setState(e.target.value);
          }}
          aria-label="Filter state"
        >
          <option value="">All states</option>
          <option value="live">live</option>
          <option value="open">open</option>
          <option value="responded">responded</option>
          <option value="checked">checked</option>
          <option value="no_response">no_response</option>
          <option value="closed">closed</option>
          <option value="error">error</option>
        </select>
        <span className="text-muted">
          {total.toLocaleString()} rows · page {page + 1}/{pages}
        </span>
        <div className="spacer" />
        <button className="btn btn--ghost" disabled={page === 0} onClick={() => setPage(page - 1)}>
          ‹ Prev
        </button>
        <button
          className="btn btn--ghost"
          disabled={page + 1 >= pages}
          onClick={() => setPage(page + 1)}
        >
          Next ›
        </button>
      </div>
      <table className="result-table mono">
        <thead>
          <tr>
            {(
              [
                ["target", "Target"],
                ["port", "Port"],
                ["state", "State"],
                ["seq", "Detail"],
                ["dur_ms", "ms"],
              ] as const
            ).map(([key, label]) => (
              <th
                key={key}
                className="th-sort"
                onClick={() => {
                  if (sortBy === key) setSortDir(sortDir === "asc" ? "desc" : "asc");
                  else {
                    setSortBy(key as typeof sortBy);
                    setSortDir("asc");
                  }
                  setPage(0);
                }}
              >
                {label}
                {sortBy === key ? (sortDir === "asc" ? " ↑" : " ↓") : ""}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.seq}>
              <td>{r.target}</td>
              <td>{r.port || "—"}</td>
              <td>
                <span className={`state state--${r.state}`}>{r.state}</span>
              </td>
              <td className="result-detail">{r.detail}</td>
              <td>{r.durMs || ""}</td>
            </tr>
          ))}
          {rows.length === 0 && (
            <tr>
              <td colSpan={5} className="text-muted">
                No rows
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}

const EMPTY_LOGS: LogRow[] = [];

function LogsTab({ taskId, active }: { taskId: string; active: boolean }) {
  const liveLogs = useTaskStore((s) => s.liveLogs[taskId] ?? EMPTY_LOGS);
  const [follow, setFollow] = useState(true);
  const [levelFilter, setLevelFilter] = useState<string>("");
  const [search, setSearch] = useState<string>("");
  const [windowLimit, setWindowLimit] = useState<number>(300);
  const [wrapLines, setWrapLines] = useState<boolean>(false);
  const [copied, setCopied] = useState(false);
  const [unreadCount, setUnreadCount] = useState(0);

  const parentRef = useRef<HTMLDivElement>(null);
  const startedRef = useRef(false);
  const prevLenRef = useRef(liveLogs.length);

  // Muat tail sekali saat drawer dibuka pertama kali.
  useEffect(() => {
    if (startedRef.current) return;
    startedRef.current = true;
    taskLogTail(taskId, LOG_TAIL)
      .then((lines) => resetLiveLogs(taskId, lines))
      .catch(() => undefined);
  }, [taskId]);

  // Task aktif: poll DB sebagai jaring pengaman di luar event batching.
  useEffect(() => {
    if (!active) return;
    const t = setInterval(() => {
      const buf = useTaskStore.getState().liveLogs[taskId] ?? [];
      const lastSeq = buf.length > 0 ? buf[buf.length - 1].seq : 0;
      taskLogAfter(taskId, lastSeq, 200)
        .then((lines) => appendLiveLogs(taskId, lines))
        .catch(() => undefined);
    }, 1000);
    return () => clearInterval(t);
  }, [taskId, active]);

  // Handle user manual scroll: pause auto-follow when scrolling up, resume near bottom
  const handleScroll = useCallback(() => {
    const el = parentRef.current;
    if (!el) return;
    const isNearBottom = el.scrollHeight - el.scrollTop - el.clientHeight <= 40;
    if (isNearBottom) {
      if (!follow) {
        setFollow(true);
        setUnreadCount(0);
      }
    } else {
      if (follow) {
        setFollow(false);
      }
    }
  }, [follow]);

  // Track unread lines when auto-follow is paused (PLAN/05 §4.2)
  useEffect(() => {
    if (!follow && liveLogs.length > prevLenRef.current) {
      setUnreadCount((c) => c + (liveLogs.length - prevLenRef.current));
    }
    prevLenRef.current = liveLogs.length;
  }, [liveLogs.length, follow]);

  // Fast-path memoization: zero allocation when no filter applied
  const filteredLogs = useMemo(() => {
    if (!levelFilter && !search.trim()) return liveLogs;
    const q = search.trim().toLowerCase();
    return liveLogs.filter((l) => {
      if (levelFilter && l.level !== levelFilter) return false;
      if (q && !l.msg.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [liveLogs, levelFilter, search]);

  // P3: Window slicing to prevent DOM node explosion during high-frequency scans
  const displayedLogs = useMemo(() => {
    if (windowLimit > 0 && filteredLogs.length > windowLimit) {
      return filteredLogs.slice(-windowLimit);
    }
    return filteredLogs;
  }, [filteredLogs, windowLimit]);

  // Auto-follow: throttled to rAF to avoid layout thrashing under rapid streaming
  useEffect(() => {
    if (!follow || displayedLogs.length === 0) return;
    const rafId = requestAnimationFrame(() => {
      const el = parentRef.current;
      if (el) {
        el.scrollTop = el.scrollHeight;
      }
      setUnreadCount(0);
    });
    return () => cancelAnimationFrame(rafId);
  }, [displayedLogs.length, follow]);

  const virtualizer = useVirtualizer({
    count: displayedLogs.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 24,
    overscan: 20,
  });

  const copyLogs = () => {
    const text = displayedLogs
      .map((l) => `[${new Date(l.ts * 1000).toLocaleTimeString()}] [${l.level}] ${l.msg}`)
      .join("\n");
    navigator.clipboard?.writeText(text).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    });
  };

  const downloadLogs = () => {
    if (liveLogs.length === 0) return;
    const text = liveLogs
      .map((l) => `[${new Date(l.ts * 1000).toISOString()}] [${l.level.toUpperCase()}] ${l.msg}`)
      .join("\n");
    const blob = new Blob([text], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `task-${taskId.slice(0, 8)}-logs.log`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const clearLogsView = () => {
    resetLiveLogs(taskId, []);
    setUnreadCount(0);
  };

  const jumpToBottom = () => {
    setFollow(true);
    setUnreadCount(0);
    requestAnimationFrame(() => {
      if (parentRef.current) {
        parentRef.current.scrollTop = parentRef.current.scrollHeight;
      }
    });
  };

  return (
    <div className="drawer-section drawer-section--log">
      <div className="results-toolbar" style={{ flexWrap: "wrap", gap: 8 }}>
        <label className="check" title="Automatically scroll down as new log events stream in">
          <input
            type="checkbox"
            checked={follow}
            onChange={(e) => {
              setFollow(e.target.checked);
              if (e.target.checked) setUnreadCount(0);
            }}
          />
          Auto-follow
        </label>
        <label className="check" title="Wrap long log messages onto multiple lines">
          <input
            type="checkbox"
            checked={wrapLines}
            onChange={(e) => setWrapLines(e.target.checked)}
          />
          Wrap
        </label>
        <select
          className="select"
          value={levelFilter}
          onChange={(e) => setLevelFilter(e.target.value)}
          aria-label="Filter log level"
        >
          <option value="">All levels</option>
          <option value="info">info</option>
          <option value="warn">warn</option>
          <option value="error">error</option>
          <option value="debug">debug</option>
        </select>
        <select
          className="select"
          value={windowLimit}
          onChange={(e) => setWindowLimit(Number(e.target.value))}
          title="Limit rendered log lines in DOM"
          aria-label="Buffer window limit"
        >
          <option value={300}>Latest 300</option>
          <option value={1000}>Latest 1,000</option>
          <option value={0}>All buffered</option>
        </select>
        <div style={{ position: "relative", display: "inline-flex", alignItems: "center" }}>
          <input
            className="input mono"
            placeholder="filter logs…"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") setSearch("");
            }}
            style={{ maxWidth: 140, paddingRight: search ? 22 : undefined }}
            aria-label="Filter log text"
          />
          {search && (
            <button
              type="button"
              onClick={() => setSearch("")}
              style={{
                position: "absolute",
                right: 4,
                background: "transparent",
                border: "none",
                color: "var(--text-muted)",
                cursor: "pointer",
                padding: "2px 4px",
                fontSize: 12,
                lineHeight: 1,
              }}
              title="Clear search"
              aria-label="Clear log search"
            >
              ×
            </button>
          )}
        </div>
        <div className="spacer" />
        <button
          className="btn btn--ghost"
          onClick={copyLogs}
          title="Copy visible log lines to clipboard"
          aria-label="Copy logs"
          style={{ fontSize: 12 }}
        >
          <CopyIcon size={12} />
          {copied ? "Copied!" : "Copy"}
        </button>
        <button
          className="btn btn--ghost"
          onClick={downloadLogs}
          disabled={liveLogs.length === 0}
          title={`Download full logs (${liveLogs.length} lines)`}
          aria-label="Download logs"
          style={{ fontSize: 12 }}
        >
          <DownloadIcon size={12} />
          Download
        </button>
        <button
          className="btn btn--ghost"
          onClick={clearLogsView}
          title="Clear view buffer"
          aria-label="Clear view"
          style={{ fontSize: 12 }}
        >
          Clear
        </button>
        <span className="text-muted text-xs">
          {displayedLogs.length}
          {displayedLogs.length !== filteredLogs.length ? ` of ${filteredLogs.length}` : ""}
          {filteredLogs.length !== liveLogs.length ? ` / ${liveLogs.length} total` : " lines"}
        </span>
      </div>

      <div style={{ position: "relative", flex: 1, display: "flex", flexDirection: "column", minHeight: 0 }}>
        {unreadCount > 0 && !follow && (
          <button
            className="log-unread-badge"
            onClick={jumpToBottom}
            aria-label={`${unreadCount} new log lines, click to jump to bottom`}
          >
            ↓ {unreadCount} new line{unreadCount === 1 ? "" : "s"}
          </button>
        )}
        <div className="log-view" ref={parentRef} onScroll={handleScroll} tabIndex={0} aria-label="Task live execution log stream">
          <div style={{ height: virtualizer.getTotalSize(), position: "relative" }}>
            {virtualizer.getVirtualItems().map((vRow) => {
              const l = displayedLogs[vRow.index];
              if (!l) return null;
              return (
                <div
                  key={l.seq}
                  ref={wrapLines ? virtualizer.measureElement : undefined}
                  data-index={vRow.index}
                  className={`log-line mono task-log--${l.level} log-line--virtual ${wrapLines ? "is-wrapped" : ""}`}
                  style={{
                    position: "absolute",
                    top: 0,
                    left: 0,
                    width: "100%",
                    transform: `translateY(${vRow.start}px)`,
                  }}
                >
                  <span className="log-ts">{new Date(l.ts * 1000).toLocaleTimeString()}</span>
                  <span className={`log-level log-level--${l.level}`}>{l.level}</span>
                  <span className="log-msg">{l.msg}</span>
                </div>
              );
            })}
            {displayedLogs.length === 0 && <div className="text-muted">No log lines match</div>}
          </div>
        </div>
      </div>
    </div>
  );
}

function DetectionTab({ task, onSaved }: { task: TaskDTO; onSaved: () => void }) {
  const [status, setStatus] = useState(task.detection ?? "");
  const [note, setNote] = useState(task.detectionNote ?? "");
  const [rule, setRule] = useState(task.detectionRule ?? "");
  const [saved, setSaved] = useState<string | null>(null);

  useEffect(() => {
    setStatus(task.detection ?? "");
    setNote(task.detectionNote ?? "");
    setRule(task.detectionRule ?? "");
  }, [task.id, task.detection, task.detectionNote, task.detectionRule]);

  const save = async () => {
    setSaved(null);
    try {
      await taskSetDetection(task.id, status, note, rule);
      setSaved("Saved.");
      onSaved();
    } catch (err) {
      setSaved(String(err));
    }
  };

  return (
    <div className="drawer-section">
      <div className="section-label">Purple team — detection status</div>
      <p className="text-muted settings-note">
        Did the blue team detect this activity? Your rating feeds the ATT&amp;CK
        coverage matrix in the exported report.
      </p>
      <label className="field">
        <span>Detection</span>
        <select className="input" value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="">unrated</option>
          <option value="detected">detected</option>
          <option value="not_detected">not detected</option>
          <option value="unknown">unknown</option>
        </select>
      </label>
      <label className="field">
        <span>Detection rule / alert ID (opsional)</span>
        <input
          className="input mono"
          placeholder="mis. SIEM-RULE-4711, EDR-alert-xyz"
          value={rule}
          onChange={(e) => setRule(e.target.value)}
        />
      </label>
      <label className="field">
        <span>Catatan (opsional)</span>
        <textarea
          className="input"
          rows={3}
          placeholder="mis. terdeteksi oleh rule Sigma, alert di-close sebagai FP"
          value={note}
          onChange={(e) => setNote(e.target.value)}
        />
      </label>
      <div className="settings-actions">
        <button className="btn btn--primary" onClick={save}>
          Save detection
        </button>
        {saved && <span className={saved === "Saved." ? "text-ok" : "text-error"}>{saved}</span>}
      </div>
    </div>
  );
}

function FilesTab({ taskId }: { taskId: string }) {
  const [files, setFiles] = useState<ArtifactInfo[]>([]);
  const [exportMsg, setExportMsg] = useState<string | null>(null);
  const [preview, setPreview] = useState<{ name: string; dataUrl: string } | null>(null);
  const [hex, setHex] = useState<HexDump | null>(null);

  const openPng = async (f: ArtifactInfo) => {
    if (preview?.name === f.name) {
      setPreview(null);
      return;
    }
    try {
      const dataUrl = await artifactPreview(f.path);
      setPreview({ name: f.name, dataUrl });
    } catch {
      setPreview(null);
    }
  };

  // Hex viewer (M-A): buka/tutup dump untuk artifact biner.
  const openHex = async (f: ArtifactInfo) => {
    if (hex?.path === f.path) {
      setHex(null);
      return;
    }
    try {
      const dump = await artifactHex(f.path, 0, 512);
      setHex(dump);
    } catch {
      setHex(null);
    }
  };

  useEffect(() => {
    let cancelled = false;
    taskArtifacts(taskId)
      .then((f) => {
        if (!cancelled) setFiles(f);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [taskId]);

  const fmtSize = (n: number) => {
    if (n < 1024) return `${n} B`;
    if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
    return `${(n / (1024 * 1024)).toFixed(1)} MB`;
  };

  const exportReport = async () => {
    try {
      const path = await taskExportReport(taskId);
      if (path) setExportMsg(`Report exported: ${path}`);
    } catch (err) {
      setExportMsg(String(err));
    }
  };

  return (
    <div className="drawer-section">
      <div className="results-toolbar">
        <button className="btn btn--ghost" onClick={exportReport}>
          Export HTML report
        </button>
        {exportMsg && <span className="text-muted settings-note">{exportMsg}</span>}
      </div>
      {files.map((f) => (
        <div key={f.id} className="file-row-wrap">
          <div className="file-row">
          <FolderIcon size={14} className="file-icon" />
          <div
            className={'file-meta' + (f.name.endsWith(".png") ? " file-clickable" : "")}
            onClick={() => f.name.endsWith(".png") && void openPng(f)}
            title={f.name.endsWith(".png") ? "Klik untuk preview" : undefined}
          >
            <span className="file-name mono">{f.name}</span>
            <span className="file-sub text-muted">
              {f.kind} · {fmtSize(f.sizeBytes)}
              {f.entries && f.kind !== "image"
                ? ` · ${f.entries.toLocaleString()} entries`
                : f.kind === "image" && f.entries
                  ? ` · ${f.entries.toLocaleString()} files`
                  : ""}
            </span>
          </div>
          <button className="btn btn--ghost" onClick={() => workspaceOpen(f.path).catch(() => undefined)}>
            Show in folder
          </button>
          </div>
          {preview?.name === f.name && (
            <img className="png-preview" src={preview.dataUrl} alt={`Preview ${f.name}`} />
          )}
          {f.kind === "binary" && (
            <HexPreview dump={hex && hex.path === f.path ? hex : null} onOpen={() => void openHex(f)} />
          )}
        </div>
      ))}
      {files.length === 0 && (
        <p className="text-muted">No artifacts yet — files appear when the task finishes.</p>
      )}
    </div>
  );
}


// HexPreview — viewer ringan artifact biner (M-A): metadata (size, sha256)
// + dump hex/ascii 512 byte pertama. Read-only.
function HexPreview({ dump, onOpen }: { dump: HexDump | null; onOpen: () => void }) {
  if (!dump) {
    return (
      <button className="btn btn--ghost hex-open" onClick={onOpen}>
        Hex view
      </button>
    );
  }
  return (
    <div className="hex-viewer mono">
      <div className="hex-meta">
        <span>{dump.filename}</span>
        <span>{dump.size.toLocaleString()} bytes</span>
        <span title={dump.sha256}>sha256 {dump.sha256.slice(0, 16)}…</span>
      </div>
      <div className="hex-rows">
        {dump.rows.map((r) => (
          <div key={r.offset} className="hex-row">
            <span className="hex-off">{r.offset.toString(16).padStart(8, "0")}</span>
            <span className="hex-bytes">{r.hex}</span>
            <span className="hex-ascii">{r.ascii}</span>
          </div>
        ))}
        {dump.rows.length === 0 && <p className="text-muted">Empty file.</p>}
      </div>
      <button className="btn btn--ghost" onClick={onOpen}>
        Close
      </button>
    </div>
  );
}

function elapsedSecs(createdAt: number, finishedAt?: number, now?: number): string {
  const end = finishedAt ?? now ?? Math.floor(Date.now() / 1000);
  const secs = Math.max(0, Math.floor(end - createdAt));
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m${secs % 60 ? ` ${secs % 60}s` : ""}`;
  return `${Math.floor(mins / 60)}h${mins % 60}m`;
}

// WorkersTab — multi-agent orchestrator & workers fan-out view (PLAN/06 §6).
// Concurrency made visible (X of Y finished), orchestrator as parent,
// isolated worker failures, and per-worker actions.
function WorkersTab({ conversationId }: { conversationId?: string }) {
  const agents = useAgentStore((s) => s.agents);
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000));
  const [filter, setFilter] = useState<"all" | "active" | "finished" | "failed">("all");

  useEffect(() => {
    const t = setInterval(() => setNow(Math.floor(Date.now() / 1000)), 1000);
    return () => clearInterval(t);
  }, []);

  const convAgents = useMemo(() => {
    if (!conversationId) return [];
    return Object.values(agents)
      .filter((a) => a.conversationId === conversationId)
      .sort((a, b) => a.createdAt - b.createdAt);
  }, [agents, conversationId]);

  const orchestrator = convAgents.find((a) => a.role === "orchestrator" || !a.parentId);
  const workers = convAgents.filter((a) => a.role === "worker" || (orchestrator && a.id !== orchestrator.id));

  const total = workers.length;
  const finished = workers.filter(
    (w) => w.status === "done" || w.status === "failed" || w.status === "canceled",
  ).length;
  const running = workers.filter(
    (w) => w.status === "running" || w.status === "waiting" || w.status === "idle",
  ).length;
  const failed = workers.filter((w) => w.status === "failed").length;

  const filteredWorkers = useMemo(() => {
    switch (filter) {
      case "active":
        return workers.filter((w) => w.status === "running" || w.status === "waiting" || w.status === "idle");
      case "finished":
        return workers.filter((w) => w.status === "done" || w.status === "failed" || w.status === "canceled");
      case "failed":
        return workers.filter((w) => w.status === "failed");
      default:
        return workers;
    }
  }, [workers, filter]);

  if (convAgents.length === 0) {
    return (
      <div className="drawer-section">
        <p className="text-muted">No multi-agent workers recorded for this conversation.</p>
      </div>
    );
  }

  const pct = total > 0 ? Math.round((finished / total) * 100) : 0;

  return (
    <div className="drawer-section drawer-workers">
      <div className="workers-concurrency-card">
        <div className="workers-concurrency-stats">
          <span className="workers-concurrency-title">
            {finished} of {total} worker{total === 1 ? "" : "s"} finished
          </span>
          <span className="mono text-muted text-xs">
            {running} active · {failed} failed
          </span>
        </div>
        <div className="progress-track" style={{ marginTop: 8 }}>
          <div className="progress-fill" style={{ width: `${pct}%` }} />
        </div>
      </div>

      {orchestrator && (
        <div className="orchestrator-card">
          <div className="orchestrator-head">
            <span className="agent-role mono">orchestrator</span>
            <span
              className={`pill ${
                orchestrator.status === "done"
                  ? "pill--ok"
                  : orchestrator.status === "failed"
                  ? "pill--error"
                  : "pill--info"
              }`}
            >
              <span className="pill-dot" />
              {orchestrator.status}
            </span>
            <span className="mono text-muted text-xs" style={{ marginLeft: "auto" }}>
              {elapsedSecs(orchestrator.createdAt, orchestrator.finishedAt, now)}
            </span>
          </div>
          <div className="orchestrator-obj">{orchestrator.objective}</div>
        </div>
      )}

      <div className="workers-toolbar">
        <span className="section-label">Workers ({filteredWorkers.length})</span>
        <div className="spacer" />
        <div className="workers-filter-btns">
          {(["all", "active", "finished", "failed"] as const).map((mode) => (
            <button
              key={mode}
              className={`btn btn--ghost ${filter === mode ? "btn--filter-active" : ""}`}
              onClick={() => setFilter(mode)}
              style={{ fontSize: 11, padding: "2px 8px" }}
            >
              {mode}
            </button>
          ))}
        </div>
      </div>

      <div className="workers-list">
        {filteredWorkers.map((w) => {
          const isTerminal = w.status === "done" || w.status === "failed" || w.status === "canceled";
          return (
            <div key={w.id} className={`worker-item worker-item--${w.status}`}>
              <div className="worker-item-head">
                <span
                  className={`dot-status dot-status--${
                    w.status === "done"
                      ? "completed"
                      : w.status === "failed"
                      ? "failed"
                      : w.status === "canceled"
                      ? "canceled"
                      : "running"
                  }`}
                />
                <span className="agent-role mono">{w.role || "worker"}</span>
                <span
                  className={`pill ${
                    w.status === "done"
                      ? "pill--ok"
                      : w.status === "failed"
                      ? "pill--error"
                      : w.status === "canceled"
                      ? "pill--muted"
                      : "pill--info"
                  }`}
                >
                  {w.status}
                </span>
                <span className="mono text-muted text-xs" style={{ marginLeft: "auto" }}>
                  {elapsedSecs(w.createdAt, w.finishedAt, now)}
                </span>
                {!isTerminal && (
                  <button
                    className="icon-btn"
                    onClick={() => agentCancel(w.id).catch(() => undefined)}
                    title={`Cancel worker ${w.id}`}
                    aria-label={`Cancel worker ${w.id}`}
                    style={{ width: 22, height: 22 }}
                  >
                    <XIcon size={12} />
                  </button>
                )}
              </div>
              <div className="worker-item-obj">{w.objective}</div>
              {w.status === "failed" && w.failReason && (
                <div className="worker-item-error mono text-xs">{w.failReason}</div>
              )}
              {w.result && (
                <div className="worker-item-result mono text-xs">
                  <span className="text-muted">Result: </span>
                  {w.result}
                </div>
              )}
            </div>
          );
        })}
        {filteredWorkers.length === 0 && (
          <p className="text-muted" style={{ padding: "8px 0" }}>
            No workers match filter.
          </p>
        )}
      </div>
    </div>
  );
}

