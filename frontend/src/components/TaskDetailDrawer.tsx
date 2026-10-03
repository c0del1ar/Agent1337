import { useCallback, useEffect, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  FolderIcon,
  ListIcon,
  ShieldIcon,
  TerminalIcon,
  XIcon,
} from "./icons";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import {
  taskArtifacts,
  taskCancel,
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
  type ArtifactInfo,
  type HexDump,
  type LogRow,
  type ResultRow,
  type TaskDTO,
} from "../lib/wails";
import { appendLiveLogs, resetLiveLogs, useTaskStore } from "../stores/taskStore";

type Tab = "overview" | "results" | "logs" | "files" | "detection";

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

  // Escape menutup drawer (PLAN/05 §6).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  if (!task) {
    return (
      <div className="drawer-overlay" onClick={onClose}>
        <aside className="drawer" onClick={(e) => e.stopPropagation()} aria-label="Task detail">
          <div className="drawer-head">
            <span className="section-label">Loading…</span>
            <button className="icon-btn" onClick={onClose} aria-label="Close">
              <XIcon />
            </button>
          </div>
        </aside>
      </div>
    );
  }

  return (
    <div className="drawer-overlay" onClick={onClose}>
      <aside className="drawer" onClick={(e) => e.stopPropagation()} aria-label={`Task detail ${task.tool}`}>
        <div className="drawer-head">
          <div className="drawer-title">
            <span className="drawer-name">{toolDisplayName(task.tool)}</span>
            <span className={statusPillClass(task.status)}>
              <span className="pill-dot" />
              {statusLabel(task.status)}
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
            <button className="icon-btn" onClick={onClose} aria-label="Close">
              <XIcon />
            </button>
          </div>
        </div>

        <div className="drawer-tabs" role="tablist">
          {(
            [
              ["overview", "Overview", ListIcon],
              ["results", "Results", ListIcon],
              ["logs", "Logs", TerminalIcon],
              ["files", "Files", FolderIcon],
              ["detection", "Detection", ShieldIcon],
            ] as [Tab, string, typeof ListIcon][]
          ).map(([id, label, Icon]) => (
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
          {tab === "overview" && <OverviewTab task={task} />}
          {tab === "results" && <ResultsTab taskId={taskId} />}
          {tab === "logs" && <LogsTab taskId={taskId} active={active} />}
          {tab === "files" && <FilesTab taskId={taskId} />}
          {tab === "detection" && (
            <DetectionTab task={task} onSaved={() => taskGet(taskId).then((t) => t && setDbTask(t))} />
          )}
        </div>
      </aside>
    </div>
  );
}

function fmtTime(unix: number): string {
  if (!unix) return "—";
  return new Date(unix * 1000).toLocaleString();
}

function OverviewTab({ task }: { task: TaskDTO }) {
  return (
    <div className="drawer-section">
      <div className="kv">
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
  // PENTING (zustand v5): fallback harus referensi konstanta, bukan
  // array baru per snapshot.
  const liveLogs = useTaskStore((s) => s.liveLogs[taskId] ?? EMPTY_LOGS);
  const [follow, setFollow] = useState(true);
  const scrollRef = useRef<HTMLDivElement>(null);
  const startedRef = useRef(false);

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

  // Auto-follow: scroll ke bawah saat log baru masuk.
  useEffect(() => {
    if (follow && scrollRef.current) {
      scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
    }
  }, [liveLogs, follow]);

  const parentRef = useRef<HTMLDivElement>(null);
  const virtualizer = useVirtualizer({
    count: liveLogs.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 20,
    overscan: 20,
  });

  // Auto-follow: scroll ke bawah saat log baru masuk.
  useEffect(() => {
    if (follow && parentRef.current) {
      const el = parentRef.current;
      el.scrollTop = el.scrollHeight;
    }
  }, [liveLogs.length, follow]);

  return (
    <div className="drawer-section drawer-section--log">
      <div className="results-toolbar">
        <label className="check">
          <input
            type="checkbox"
            checked={follow}
            onChange={(e) => setFollow(e.target.checked)}
          />
          Auto-follow
        </label>
        <span className="text-muted">
          {liveLogs.length} lines (virtualized, buffer {LOG_TAIL})
        </span>
      </div>
      <div className="log-view" ref={parentRef}>
        <div style={{ height: virtualizer.getTotalSize(), position: "relative" }}>
          {virtualizer.getVirtualItems().map((vRow) => {
            const l = liveLogs[vRow.index];
            if (!l) return null;
            return (
              <div
                key={l.seq}
                className={`log-line mono task-log--${l.level} log-line--virtual`}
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
          {liveLogs.length === 0 && <div className="text-muted">No log lines yet</div>}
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
