import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  findingsList,
  projectReportOpen,
  projectReports,
  workbenchArtifacts,
  workbenchArtifactPreview,
  workbenchFiles,
  workbenchFilePreview,
  workbenchTask,
  workbenchTaskLogs,
  workbenchTaskResults,
  workbenchTasks,
  type Finding,
  type LogRow,
  type ReportListItem,
  type ResultRow,
  type WorkbenchArtifact,
  type WorkbenchFileEntry,
  type WorkbenchFilePreview,
  type WorkbenchTaskContext,
  type WorkbenchTaskSummary,
} from "../lib/wails";
import { errorText } from "../stores/toastStore";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import {
  AlertTriangleIcon,
  ArrowLeftIcon,
  BoxIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  FileTextIcon,
  FolderIcon,
  ImageIcon,
  ListIcon,
  RotateCcwIcon,
  SearchIcon,
  TerminalIcon,
  XIcon,
} from "./icons";

export type WorkbenchSection = "files" | "output" | "artifacts" | "terminal";

export interface WorkbenchOrigin {
  kind: "project" | "task" | "run" | "report" | "finding" | "evidence" | "artifact" | "file";
  label: string;
  taskId?: string;
  runId?: string;
  artifactId?: string;
  findingId?: string;
  filePath?: string;
  reportId?: string;
}

export interface WorkbenchRequest {
  projectId: string;
  projectName: string;
  section: Exclude<WorkbenchSection, "terminal">;
  origin: WorkbenchOrigin;
  nonce?: number;
}

export interface WorkbenchPanelProps {
  request: WorkbenchRequest;
  onClose: () => void;
  onOpenTask: (taskId: string) => void;
  onOpenRun: (runId: string) => void;
  onOpenFinding?: (findingId: string) => void;
  onOpenProjectTab?: (tab: "findings" | "reports") => void;
}

function fmtSize(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

function fmtDate(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

function parentRelPath(path: string): string {
  const cleaned = path.replace(/\\/g, "/").replace(/\/+$/, "");
  const idx = cleaned.lastIndexOf("/");
  return idx > 0 ? cleaned.slice(0, idx) : "";
}

function originKindLabel(kind: WorkbenchOrigin["kind"]): string {
  switch (kind) {
    case "project":
      return "From project";
    case "task":
      return "From task";
    case "run":
      return "From run";
    case "report":
      return "From report";
    case "finding":
      return "From finding";
    case "evidence":
      return "From evidence";
    case "artifact":
      return "From artifact";
    case "file":
      return "From file";
  }
}

function fileKindLabel(name: string): string {
  const dot = name.lastIndexOf(".");
  if (dot <= 0 || dot === name.length - 1) return "file";
  return name.slice(dot + 1).toLowerCase().slice(0, 8);
}

export function FilePreviewView({ preview }: { preview: WorkbenchFilePreview }) {
  return (
    <div className="wb-preview">
      <div className="wb-preview-head">
        <div className="wb-preview-name mono" title={preview.path}>
          {preview.kind === "image" ? <ImageIcon size={13} /> : <FileTextIcon size={13} />}
          <span>{preview.path}</span>
        </div>
        <div className="wb-preview-meta mono text-muted">
          <span>{fileKindLabel(preview.name)}</span>
          <span>{fmtSize(preview.sizeBytes)}</span>
          <span>{preview.kind}</span>
          <span>{fmtDate(preview.modTime)}</span>
        </div>
      </div>
      {preview.kind === "image" && preview.dataUrl && (
        <div className="wb-preview-image-frame">
          <img
            src={preview.dataUrl}
            alt={`Preview of ${preview.name}`}
            className="wb-preview-image"
            decoding="async"
          />
        </div>
      )}
      {preview.kind === "text" && (
        <pre className="wb-preview-text mono">{preview.content ?? ""}</pre>
      )}
      {preview.kind === "binary" && (
        <div className="wb-hex-wrap">
          <div className="hex-viewer wb-hex-viewer">
            <div className="hex-rows">
              {(preview.hex ?? []).map((r) => (
                <div key={r.offset} className="hex-row">
                  <span className="hex-off">{r.offset.toString(16).padStart(8, "0")}</span>
                  <span className="hex-bytes">{r.hex}</span>
                  <span className="hex-ascii">{r.ascii}</span>
                </div>
              ))}
              {(preview.hex ?? []).length === 0 && <p className="text-muted">No bytes available.</p>}
            </div>
          </div>
        </div>
      )}
      {(preview.truncated || preview.message) && (
        <p className="wb-preview-note" role="status">
          {preview.message || "Preview is truncated by the backend bound."}
        </p>
      )}
    </div>
  );
}

interface WorkbenchDirState {
  entries: WorkbenchFileEntry[];
  loading: boolean;
  loaded: boolean;
  error: string;
  truncated: boolean;
}

function FilesPane({
  projectId,
  projectName,
  initialPath,
}: {
  projectId: string;
  projectName: string;
  initialPath?: string;
}) {
  const [tree, setTree] = useState<Record<string, WorkbenchDirState>>({});
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [activeDir, setActiveDir] = useState(() => (initialPath ? parentRelPath(initialPath) : ""));
  const [selectedFile, setSelectedFile] = useState<string | null>(initialPath ?? null);
  const [preview, setPreview] = useState<WorkbenchFilePreview | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState("");
  const aliveRef = useRef(true);
  const previewReq = useRef(0);
  const treeRef = useRef<HTMLUListElement | null>(null);
  const pendingScrollRef = useRef<string | null>(null);
  const selectedFileRef = useRef<string | null>(initialPath ?? null);
  const scrollFrameRef = useRef<number | null>(null);
  const dirTokens = useRef<Record<string, number>>({});
  const dirLoading = useRef<Set<string>>(new Set());
  const dirLoaded = useRef<Set<string>>(new Set());

  const loadDir = useCallback(
    (dir: string, force = false) => {
      if (!aliveRef.current) return;
      if (!force && (dirLoading.current.has(dir) || dirLoaded.current.has(dir))) return;
      const token = (dirTokens.current[dir] ?? 0) + 1;
      dirTokens.current[dir] = token;
      dirLoading.current.add(dir);
      setTree((prev) => ({
        ...prev,
        [dir]: {
          entries: prev[dir]?.entries ?? [],
          loading: true,
          loaded: prev[dir]?.loaded ?? false,
          error: "",
          truncated: prev[dir]?.truncated ?? false,
        },
      }));
      workbenchFiles(projectId, dir)
        .then((res) => {
          if (!aliveRef.current || dirTokens.current[dir] !== token) return;
          dirLoaded.current.add(dir);
          setTree((prev) => ({
            ...prev,
            [dir]: {
              entries: res.entries,
              loading: false,
              loaded: true,
              error: "",
              truncated: !!res.truncated,
            },
          }));
        })
        .catch((err) => {
          if (!aliveRef.current || dirTokens.current[dir] !== token) return;
          setTree((prev) => ({
            ...prev,
            [dir]: {
              entries: [],
              loading: false,
              loaded: false,
              error: errorText(err),
              truncated: false,
            },
          }));
        })
        .finally(() => {
          if (dirTokens.current[dir] === token) dirLoading.current.delete(dir);
        });
    },
    [projectId],
  );

  const openFile = useCallback(
    (filePath: string) => {
      if (!aliveRef.current) return;
      const changed = selectedFileRef.current !== filePath;
      selectedFileRef.current = filePath;
      if (changed) pendingScrollRef.current = filePath;
      setSelectedFile(filePath);
      setActiveDir(parentRelPath(filePath));
      setPreview(null);
      setPreviewError("");
      const req = ++previewReq.current;
      setPreviewLoading(true);
      workbenchFilePreview(projectId, filePath)
        .then((res) => {
          if (aliveRef.current && req === previewReq.current) setPreview(res);
        })
        .catch((err) => {
          if (aliveRef.current && req === previewReq.current) setPreviewError(errorText(err));
        })
        .finally(() => {
          if (aliveRef.current && req === previewReq.current) setPreviewLoading(false);
        });
    },
    [projectId],
  );

  const effectiveTreeViewport = useCallback((container: HTMLElement) => {
    const base = container.getBoundingClientRect();
    let top = base.top;
    let bottom = base.bottom;
    let node = container.parentElement;
    while (node && node !== document.body && node !== document.documentElement) {
      const style = window.getComputedStyle(node);
      const overflowY = style.overflowY || style.overflow;
      if (overflowY === "hidden" || overflowY === "clip" || overflowY === "auto" || overflowY === "scroll") {
        const rect = node.getBoundingClientRect();
        const borderTop = Number.parseFloat(style.borderTopWidth) || 0;
        const borderBottom = Number.parseFloat(style.borderBottomWidth) || 0;
        top = Math.max(top, rect.top + borderTop);
        bottom = Math.min(bottom, rect.bottom - borderBottom);
      }
      node = node.parentElement;
    }
    return { top, bottom, height: Math.max(0, bottom - top) };
  }, []);

  const scrollSelectedIntoView = useCallback(
    (filePath: string) => {
      const container = treeRef.current;
      if (!container) return false;
      const row = Array.from(container.querySelectorAll<HTMLElement>("[data-file-path]")).find(
        (el) => el.dataset.filePath === filePath,
      );
      if (!row) return false;
      const view = effectiveTreeViewport(container);
      if (view.height <= 0) return false;
      const r = row.getBoundingClientRect();
      const edge = 4;
      const rowHeight = r.bottom - r.top;
      let delta = 0;
      if (rowHeight >= view.height - edge * 2) {
        delta = r.top - (view.top + edge);
      } else if (r.top < view.top + edge) {
        delta = r.top - (view.top + edge);
      } else if (r.bottom > view.bottom - edge) {
        delta = r.bottom - (view.bottom - edge);
      }
      if (delta !== 0) {
        container.scrollTop = Math.max(0, container.scrollTop + delta);
      }
      return true;
    },
    [effectiveTreeViewport],
  );

  const scheduleSelectionScroll = useCallback(
    (filePath: string) => {
      if (scrollFrameRef.current !== null) {
        if (typeof window.cancelAnimationFrame === "function") {
          window.cancelAnimationFrame(scrollFrameRef.current);
        } else {
          window.clearTimeout(scrollFrameRef.current);
        }
      }
      const run = () => {
        scrollFrameRef.current = null;
        if (!aliveRef.current || pendingScrollRef.current !== filePath) return;
        if (scrollSelectedIntoView(filePath)) pendingScrollRef.current = null;
      };
      scrollFrameRef.current =
        typeof window.requestAnimationFrame === "function"
          ? window.requestAnimationFrame(run)
          : (window.setTimeout(run, 0) as unknown as number);
    },
    [scrollSelectedIntoView],
  );

  useEffect(() => {
    const target = pendingScrollRef.current;
    if (!target) return;
    scheduleSelectionScroll(target);
  }, [selectedFile, tree, scheduleSelectionScroll]);

  useEffect(() => {
    aliveRef.current = true;
    loadDir("", true);
    if (initialPath) {
      const parts = initialPath.split("/").filter(Boolean);
      const dirs: string[] = [];
      let prefix = "";
      for (const seg of parts.slice(0, -1)) {
        prefix = prefix ? `${prefix}/${seg}` : seg;
        dirs.push(prefix);
      }
      if (dirs.length > 0) {
        setExpanded(new Set(dirs));
        dirs.forEach((dir) => loadDir(dir));
      }
      setActiveDir(parentRelPath(initialPath));
      setSelectedFile(initialPath);
      selectedFileRef.current = initialPath;
      pendingScrollRef.current = initialPath;
      openFile(initialPath);
    }
    return () => {
      aliveRef.current = false;
      previewReq.current++;
      if (scrollFrameRef.current !== null) {
        if (typeof window.cancelAnimationFrame === "function") {
          window.cancelAnimationFrame(scrollFrameRef.current);
        } else {
          window.clearTimeout(scrollFrameRef.current);
        }
      }
    };
    // Only on mount/request identity; later navigation is user action.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const toggleDir = (dirPath: string) => {
    setActiveDir(dirPath);
    const isOpen = expanded.has(dirPath);
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(dirPath)) next.delete(dirPath);
      else next.add(dirPath);
      return next;
    });
    if (!isOpen) loadDir(dirPath);
  };

  const navigateTo = (next: string) => {
    pendingScrollRef.current = null;
    selectedFileRef.current = null;
    setActiveDir(next);
    setSelectedFile(null);
    setPreview(null);
    setPreviewError("");
    previewReq.current++;
    const prefixes = new Set<string>();
    let prefix = "";
    for (const seg of next.split("/").filter(Boolean)) {
      prefix = prefix ? `${prefix}/${seg}` : seg;
      prefixes.add(prefix);
    }
    setExpanded(prefixes);
    prefixes.forEach((dir) => loadDir(dir));
  };

  const refreshTree = () => {
    const dirs = new Set<string>(["", ...expanded]);
    dirs.forEach((dir) => loadDir(dir, true));
  };

  const segments = activeDir ? activeDir.split("/") : [];
  const root = tree[""];

  const renderEntries = (entries: WorkbenchFileEntry[]): ReactNode[] =>
    entries.map((e) => {
      const isExpanded = e.isDir && expanded.has(e.path);
      const child = e.isDir ? tree[e.path] : undefined;
      const isSelected = selectedFile === e.path;
      return (
        <li key={e.path} className="wb-tree-item">
          <button
            type="button"
            className={`wb-file-row wb-tree-row ${e.isDir ? "wb-tree-row--folder" : "wb-tree-row--file"} ${
              isSelected ? "is-selected" : ""
            } ${e.isDir && activeDir === e.path && !selectedFile ? "is-current" : ""}`}
            onClick={() => (e.isDir ? toggleDir(e.path) : openFile(e.path))}
            aria-expanded={e.isDir ? isExpanded : undefined}
            aria-pressed={e.isDir ? undefined : isSelected}
            data-file-path={e.path}
            title={e.path}
          >
            {e.isDir ? (
              <span className="wb-tree-chevron" aria-hidden="true">
                <ChevronRightIcon size={11} />
              </span>
            ) : (
              <span className="wb-tree-spacer" aria-hidden="true" />
            )}
            {e.isDir ? (
              <FolderIcon size={14} />
            ) : /\.png$/i.test(e.name) ? (
              <ImageIcon size={14} />
            ) : (
              <FileTextIcon size={14} />
            )}
            <span className="wb-file-name mono">{e.name}</span>
            <span className="wb-file-meta mono text-muted">
              {e.isDir ? "folder" : `${fileKindLabel(e.name)} · ${fmtSize(e.sizeBytes)}`}
            </span>
          </button>
          {e.isDir && isExpanded && (
            <ul className="wb-tree-children" aria-label={`${e.name} contents`}>
              {!child || (child.loading && !child.loaded) ? (
                <li className="wb-tree-state">Loading folder…</li>
              ) : child.error ? (
                <li className="wb-tree-state wb-tree-state--error">
                  <AlertTriangleIcon size={12} /> {child.error}
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => loadDir(e.path, true)}
                  >
                    Retry
                  </button>
                </li>
              ) : child.entries.length === 0 ? (
                <li className="wb-tree-state">Empty folder</li>
              ) : (
                <>
                  {renderEntries(child.entries)}
                  {child.truncated && (
                    <li className="wb-tree-state">
                      Listing bounded to the first {child.entries.length} entries.
                    </li>
                  )}
                </>
              )}
            </ul>
          )}
        </li>
      );
    });

  return (
    <div className="wb-pane-grid">
      <section className="wb-side-pane" aria-label="Project files">
        <div className="wb-pane-head">
          <div className="wb-breadcrumb" aria-label="Project path">
            <button type="button" className="wb-crumb" onClick={() => navigateTo("")}>
              {projectName}
            </button>
            {segments.map((seg, i) => {
              const prefix = segments.slice(0, i + 1).join("/");
              return (
                <span key={prefix} className="wb-crumb-wrap">
                  <ChevronRightIcon size={11} />
                  <button type="button" className="wb-crumb" onClick={() => navigateTo(prefix)}>
                    {seg}
                  </button>
                </span>
              );
            })}
          </div>
          <button
            type="button"
            className="icon-btn"
            title="Refresh project tree"
            aria-label="Refresh project folder"
            onClick={refreshTree}
          >
            <RotateCcwIcon size={13} />
          </button>
        </div>
        <p className="wb-pane-note">
          Project-managed files only. Paths are project-relative; symlinks, traversal, and internal
          metadata are rejected by the backend.
        </p>
        {(!root || (root.loading && root.entries.length === 0)) && !root?.error && (
          <p className="runs-muted wb-pane-state" role="status">Loading folder…</p>
        )}
        {root?.error && (
          <div className="project-inline-error project-inline-error--action wb-pane-state" role="alert">
            <span className="project-inline-error-text">
              <AlertTriangleIcon size={13} /> {root.error}
            </span>
            <button type="button" className="btn btn--ghost btn--sm" onClick={() => loadDir("", true)}>
              Retry
            </button>
          </div>
        )}
        {root && !root.loading && !root.error && root.entries.length === 0 && (
          <div className="runs-empty wb-pane-state">
            <strong>Empty folder</strong>
            <p>No files or subfolders are present in this project directory.</p>
          </div>
        )}
        {root && root.entries.length > 0 && (
          <ul ref={treeRef} className="wb-tree wb-file-list" aria-label="Project directory entries">
            {renderEntries(root.entries)}
          </ul>
        )}
        {root?.truncated && (
          <p className="wb-preview-note" role="status">
            Directory listing is bounded to the first {root.entries.length} safe entries.
          </p>
        )}
      </section>

      <section className="wb-main-pane" aria-label="File preview">
        {!selectedFile ? (
          <div className="runs-empty">
            <span className="runs-empty-icon" aria-hidden="true"><FolderIcon size={18} /></span>
            <strong>Select a project file</strong>
            <p>Text, PNG images, and bounded binary hex previews open here. Content stays local and is never injected into an LLM context automatically.</p>
          </div>
        ) : previewLoading ? (
          <p className="runs-muted wb-pane-state" role="status">Loading preview…</p>
        ) : previewError ? (
          <div className="project-inline-error wb-pane-state" role="alert">
            <AlertTriangleIcon size={13} /> Preview unavailable for <span className="mono">{selectedFile}</span>:{" "}
            <span className="project-error-detail">{previewError}</span>
          </div>
        ) : preview ? (
          <FilePreviewView preview={preview} />
        ) : (
          <div className="runs-empty">
            <strong>No preview loaded</strong>
            <p>Select the file again to request a bounded backend preview.</p>
          </div>
        )}
      </section>
    </div>
  );
}

function TaskOutputDetail({
  projectId,
  taskId,
  onOpenTask,
  onOpenRun,
}: {
  projectId: string;
  taskId: string;
  onOpenTask: (taskId: string) => void;
  onOpenRun: (runId: string) => void;
}) {
  const [detail, setDetail] = useState<WorkbenchTaskContext | null>(null);
  const [logs, setLogs] = useState<LogRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [view, setView] = useState<"logs" | "results">("logs");
  const [logSearch, setLogSearch] = useState("");
  const [logLevel, setLogLevel] = useState("");
  const [resultState, setResultState] = useState("");
  const [resultSearch, setResultSearch] = useState("");
  const [rows, setRows] = useState<ResultRow[]>([]);
  const [total, setTotal] = useState(0);
  const [resultsLoading, setResultsLoading] = useState(false);
  const [resultsError, setResultsError] = useState("");
  const reqRef = useRef(0);
  const resultReq = useRef(0);

  useEffect(() => {
    const req = ++reqRef.current;
    resultReq.current++;
    setDetail(null);
    setLogs([]);
    setRows([]);
    setTotal(0);
    setError("");
    setResultsError("");
    setLoading(true);
    setResultState("");
    setResultSearch("");
    setLogSearch("");
    setLogLevel("");
    Promise.all([
      workbenchTask(projectId, taskId),
      workbenchTaskLogs(projectId, taskId, 300),
    ])
      .then(([ctx, logRows]) => {
        if (req !== reqRef.current) return;
        setDetail(ctx);
        setLogs(logRows);
      })
      .catch((err) => {
        if (req !== reqRef.current) return;
        setError(errorText(err));
      })
      .finally(() => {
        if (req === reqRef.current) setLoading(false);
      });
    return () => {
      reqRef.current++;
      resultReq.current++;
    };
  }, [projectId, taskId]);

  const loadResults = useCallback(
    async (offset: number, append: boolean) => {
      const req = ++resultReq.current;
      setResultsLoading(true);
      setResultsError("");
      try {
        const page = await workbenchTaskResults(
          projectId,
          taskId,
          resultState,
          resultSearch,
          "seq",
          "asc",
          offset,
          100,
        );
        if (req !== resultReq.current) return;
        setTotal(page.total);
        setRows((prev) => (append ? [...prev, ...page.rows] : page.rows));
      } catch (err) {
        if (req !== resultReq.current) return;
        setResultsError(errorText(err));
        if (!append) {
          setRows([]);
          setTotal(0);
        }
      } finally {
        if (req === resultReq.current) setResultsLoading(false);
      }
    },
    [projectId, resultSearch, resultState, taskId],
  );

  useEffect(() => {
    if (!detail || view !== "results") return;
    const timer = window.setTimeout(() => {
      void loadResults(0, false);
    }, 180);
    return () => {
      window.clearTimeout(timer);
      // Perubahan filter/view membatalkan request yang sudah berjalan; tanpa
      // ini respons lama bisa masuk selama jendela debounce 180 ms.
      resultReq.current++;
    };
  }, [detail, loadResults, view]);

  const levels = useMemo(() => [...new Set(logs.map((l) => l.level))].sort(), [logs]);
  const filteredLogs = useMemo(() => {
    const q = logSearch.trim().toLowerCase();
    return logs.filter((l) => {
      if (logLevel && l.level !== logLevel) return false;
      if (q && !l.msg.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [logLevel, logSearch, logs]);

  if (loading) {
    return <p className="runs-muted wb-pane-state" role="status">Loading task output…</p>;
  }
  if (error || !detail) {
    return (
      <div className="project-inline-error wb-pane-state" role="alert">
        <AlertTriangleIcon size={13} /> Could not load task output: {error || "unavailable"}
      </div>
    );
  }

  return (
    <div className="wb-output-detail">
      <header className="wb-task-head">
        <div className="wb-task-title-block">
          <span className="ops-eyebrow mono">Task output · {detail.id}</span>
          <h4 className="wb-task-title">{toolDisplayName(detail.tool)}</h4>
          <span className={statusPillClass(detail.status as never)}>{statusLabel(detail.status as never)}</span>
        </div>
        <div className="wb-task-actions">
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenTask(detail.id)}>
            Open task
          </button>
          {detail.runId && (
            <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenRun(detail.runId!)}>
              Open run
            </button>
          )}
        </div>
      </header>
      <dl className="wb-task-facts mono">
        <div><dt>Task</dt><dd>{detail.id}</dd></div>
        {detail.runId && <div><dt>Run</dt><dd>{detail.runId}</dd></div>}
        {detail.conversationId && <div><dt>Conversation</dt><dd>{detail.conversationId}</dd></div>}
        <div><dt>Created</dt><dd>{fmtDate(detail.createdAt)}</dd></div>
        {detail.failReason && <div><dt>Failure</dt><dd className="text-error">{detail.failReason}</dd></div>}
      </dl>
      {detail.counters && Object.keys(detail.counters).length > 0 && (
        <div className="wb-counter-row">
          {Object.entries(detail.counters).map(([k, v]) => (
            <span key={k} className="pill pill--muted mono">{k}: {v}</span>
          ))}
        </div>
      )}
      <details className="library-disclosure">
        <summary>Task parameters ({Object.keys(detail.params ?? {}).length})</summary>
        <pre className="library-json mono">{JSON.stringify(detail.params ?? {}, null, 2)}</pre>
      </details>

      <div className="wb-output-toggle" role="tablist" aria-label="Task output sections">
        <button
          type="button"
          role="tab"
          aria-selected={view === "logs"}
          className={`project-ws-tab ${view === "logs" ? "is-active" : ""}`}
          onClick={() => setView("logs")}
        >
          Logs ({logs.length})
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={view === "results"}
          className={`project-ws-tab ${view === "results" ? "is-active" : ""}`}
          onClick={() => setView("results")}
        >
          Results{detail ? ` (${view === "results" ? total : "…"})` : ""}
        </button>
      </div>

      {view === "logs" && (
        <div className="wb-output-section" role="tabpanel" aria-label="Task logs">
          <div className="wb-filter-row">
            <div className="runs-search">
              <SearchIcon size={13} />
              <input
                className="input"
                type="search"
                value={logSearch}
                onChange={(e) => setLogSearch(e.target.value)}
                placeholder="Filter loaded log lines…"
                aria-label="Filter task logs"
              />
            </div>
            <span className="pp-select-control">
              <select
                value={logLevel}
                onChange={(e) => setLogLevel(e.target.value)}
                aria-label="Filter task logs by level"
              >
                <option value="">All levels</option>
                {levels.map((l) => (
                  <option key={l} value={l}>{l}</option>
                ))}
              </select>
              <ChevronDownIcon size={12} />
            </span>
          </div>
          <p className="wb-pane-note">
            Showing a bounded tail (last {logs.length} lines). Search and level filters apply to the loaded lines.
          </p>
          {filteredLogs.length === 0 ? (
            <div className="runs-empty wb-pane-state">
              <strong>{logs.length === 0 ? "No log lines recorded" : "No log lines match"}</strong>
              <p>{logs.length === 0 ? "This task did not emit log output." : "Adjust the log search or level filter."}</p>
            </div>
          ) : (
            <div className="wb-log-list mono" aria-label="Task log lines">
              {filteredLogs.map((l) => (
                <div key={l.seq} className={`wb-log-line wb-log-line--${l.level}`}>
                  <span className="wb-log-seq">{l.seq}</span>
                  <span className="wb-log-level">{l.level}</span>
                  <span className="wb-log-msg">{l.msg}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {view === "results" && (
        <div className="wb-output-section" role="tabpanel" aria-label="Task results">
          <div className="wb-filter-row">
            <div className="runs-search">
              <SearchIcon size={13} />
              <input
                className="input"
                type="search"
                value={resultSearch}
                onChange={(e) => setResultSearch(e.target.value)}
                placeholder="Search target or detail (backend query)…"
                aria-label="Search task results"
              />
            </div>
            <input
              className="input mono wb-state-input"
              value={resultState}
              onChange={(e) => setResultState(e.target.value)}
              placeholder="Exact state (open, found…)"
              aria-label="Filter task results by state"
            />
          </div>
          {resultsLoading && rows.length === 0 && (
            <p className="runs-muted wb-pane-state" role="status">Loading results…</p>
          )}
          {resultsError && (
            <div className="project-inline-error wb-pane-state" role="alert">
              <AlertTriangleIcon size={13} /> {resultsError}
            </div>
          )}
          {!resultsError && !resultsLoading && rows.length === 0 && (
            <div className="runs-empty wb-pane-state">
              <strong>{total === 0 ? "No matching results" : "No results loaded"}</strong>
              <p>Adjust search or state filters, or inspect logs instead.</p>
            </div>
          )}
          {rows.length > 0 && (
            <div className="wb-table-wrap">
              <table className="wb-results-table mono">
                <thead>
                  <tr>
                    <th>#</th>
                    <th>Target</th>
                    <th>Port</th>
                    <th>State</th>
                    <th>Detail</th>
                    <th>ms</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => (
                    <tr key={r.seq}>
                      <td>{r.seq}</td>
                      <td>{r.target}</td>
                      <td>{r.port ?? "—"}</td>
                      <td>{r.state}</td>
                      <td title={r.detail}>{r.detail || "—"}</td>
                      <td>{r.durMs ?? "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div className="wb-results-foot">
            <span className="mono text-muted">
              {rows.length} of {total} row{total === 1 ? "" : "s"} · bounded query
            </span>
            {rows.length < total && (
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                disabled={resultsLoading}
                onClick={() => void loadResults(rows.length, true)}
              >
                {resultsLoading ? "Loading…" : "Load more"}
              </button>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

function OutputPane({
  projectId,
  initialTaskId,
  initialRunId,
  onOpenTask,
  onOpenRun,
}: {
  projectId: string;
  initialTaskId?: string;
  initialRunId?: string;
  onOpenTask: (taskId: string) => void;
  onOpenRun: (runId: string) => void;
}) {
  const [tasks, setTasks] = useState<WorkbenchTaskSummary[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [scopeFilter, setScopeFilter] = useState<"all" | "run">(initialRunId ? "run" : "all");
  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(initialTaskId ?? null);
  const [refreshTick, setRefreshTick] = useState(0);
  const req = useRef(0);

  const load = useCallback(() => {
    const r = ++req.current;
    setLoading(true);
    setError("");
    workbenchTasks(projectId, 200)
      .then((list) => {
        if (r !== req.current) return;
        setTasks(list);
      })
      .catch((err) => {
        if (r !== req.current) return;
        setTasks(null);
        setError(errorText(err));
      })
      .finally(() => {
        if (r === req.current) setLoading(false);
      });
  }, [projectId]);

  useEffect(() => {
    load();
    return () => {
      req.current++;
    };
  }, [load, refreshTick]);

  const statuses = useMemo(
    () => [...new Set((tasks ?? []).map((t) => t.status))].sort(),
    [tasks],
  );

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (tasks ?? []).filter((t) => {
      if (scopeFilter === "run" && initialRunId && t.runId !== initialRunId) return false;
      if (statusFilter && t.status !== statusFilter) return false;
      if (!q) return true;
      return (
        t.id.toLowerCase().includes(q) ||
        t.tool.toLowerCase().includes(q) ||
        (t.runId ?? "").toLowerCase().includes(q) ||
        (t.conversationId ?? "").toLowerCase().includes(q)
      );
    });
  }, [initialRunId, query, scopeFilter, statusFilter, tasks]);

  useEffect(() => {
    if (selectedTaskId && filtered.some((t) => t.id === selectedTaskId)) return;
    if (initialTaskId && filtered.some((t) => t.id === initialTaskId)) {
      setSelectedTaskId(initialTaskId);
      return;
    }
    setSelectedTaskId(filtered[0]?.id ?? null);
  }, [filtered, initialTaskId, selectedTaskId]);

  const selectedSummary = filtered.find((t) => t.id === selectedTaskId) ?? null;

  return (
    <div className="wb-pane-grid">
      <section className="wb-side-pane" aria-label="Project tasks">
        <div className="wb-pane-head">
          <div className="section-label">Task output</div>
          <button
            type="button"
            className="icon-btn"
            title="Refresh project tasks"
            aria-label="Refresh project tasks"
            onClick={() => setRefreshTick((v) => v + 1)}
          >
            <RotateCcwIcon size={13} />
          </button>
        </div>
        <div className="wb-filter-row wb-filter-row--stack">
          <div className="runs-search">
            <SearchIcon size={13} />
            <input
              className="input"
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search task, tool, Run, chat…"
              aria-label="Search project tasks"
            />
          </div>
          <div className="wb-filter-selects">
            <span className="pp-select-control">
              <select
                value={statusFilter}
                onChange={(e) => setStatusFilter(e.target.value)}
                aria-label="Filter project tasks by status"
              >
                <option value="">All statuses</option>
                {statuses.map((s) => (
                  <option key={s} value={s}>{statusLabel(s as never)}</option>
                ))}
              </select>
              <ChevronDownIcon size={12} />
            </span>
            {initialRunId && (
              <span className="pp-select-control">
                <select
                  value={scopeFilter}
                  onChange={(e) => setScopeFilter(e.target.value as "all" | "run")}
                  aria-label="Filter project tasks by Run"
                >
                  <option value="run">This Run</option>
                  <option value="all">All project tasks</option>
                </select>
                <ChevronDownIcon size={12} />
              </span>
            )}
          </div>
        </div>
        {loading && tasks === null && (
          <p className="runs-muted wb-pane-state" role="status">Loading project tasks…</p>
        )}
        {error && (
          <div className="project-inline-error project-inline-error--action wb-pane-state" role="alert">
            <span className="project-inline-error-text">
              <AlertTriangleIcon size={13} /> {error}
            </span>
            <button type="button" className="btn btn--ghost btn--sm" onClick={() => setRefreshTick((v) => v + 1)}>
              Retry
            </button>
          </div>
        )}
        {!loading && !error && filtered.length === 0 && (
          <div className="runs-empty wb-pane-state">
            <strong>{tasks && tasks.length === 0 ? "No tasks recorded" : "No tasks match"}</strong>
            <p>
              {tasks && tasks.length === 0
                ? "Project tasks appear when a conversation or Playbook Run invokes deterministic tools."
                : "Adjust search, status, or Run scope filters."}
            </p>
          </div>
        )}
        {filtered.length > 0 && (
          <ul className="wb-file-list">
            {filtered.map((t) => (
              <li key={t.id}>
                <button
                  type="button"
                  className={`wb-task-row ${selectedTaskId === t.id ? "is-selected" : ""}`}
                  onClick={() => setSelectedTaskId(t.id)}
                  aria-pressed={selectedTaskId === t.id}
                >
                  <span className="wb-task-row-top">
                    <span className="mono">{toolDisplayName(t.tool)}</span>
                    <span className={statusPillClass(t.status as never)}>{statusLabel(t.status as never)}</span>
                  </span>
                  <span className="wb-task-row-meta mono text-muted">
                    {t.id.slice(0, 14)} · {fmtDate(t.createdAt)}
                  </span>
                  {t.runId && <span className="wb-task-row-meta mono text-muted">Run {t.runId.slice(0, 14)}</span>}
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section className="wb-main-pane" aria-label="Selected task output">
        {selectedSummary ? (
          <TaskOutputDetail
            key={`${projectId}:${selectedSummary.id}`}
            projectId={projectId}
            taskId={selectedSummary.id}
            onOpenTask={onOpenTask}
            onOpenRun={onOpenRun}
          />
        ) : (
          <div className="runs-empty">
            <span className="runs-empty-icon" aria-hidden="true"><ListIcon size={18} /></span>
            <strong>Select a task</strong>
            <p>Task logs and results are loaded on demand from project-scoped backend queries.</p>
          </div>
        )}
      </section>
    </div>
  );
}

function ArtifactsPane({
  projectId,
  initialArtifactId,
  initialRunId,
  onOpenFinding,
  onOpenProjectTab,
}: {
  projectId: string;
  initialArtifactId?: string;
  initialRunId?: string;
  onOpenFinding?: (findingId: string) => void;
  onOpenProjectTab?: (tab: "findings" | "reports") => void;
}) {
  const [artifacts, setArtifacts] = useState<WorkbenchArtifact[] | null>(null);
  const [reports, setReports] = useState<ReportListItem[]>([]);
  const [findings, setFindings] = useState<Finding[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(initialArtifactId ?? null);
  const [preview, setPreview] = useState<WorkbenchFilePreview | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewError, setPreviewError] = useState("");
  const [notice, setNotice] = useState<string | null>(null);
  const [refreshTick, setRefreshTick] = useState(0);
  const req = useRef(0);
  const previewReq = useRef(0);
  const reportOpenReq = useRef(0);

  useEffect(
    () => () => {
      reportOpenReq.current++;
    },
    [],
  );

  useEffect(() => {
    const r = ++req.current;
    setLoading(true);
    setError("");
    Promise.all([
      workbenchArtifacts(projectId, 200),
      projectReports(projectId).catch(() => [] as ReportListItem[]),
      findingsList(projectId).catch(() => [] as Finding[]),
    ])
      .then(([arts, reps, fs]) => {
        if (r !== req.current) return;
        setArtifacts(arts);
        setReports(reps);
        setFindings(fs);
        setSelectedId((cur) => {
          if (cur && arts.some((a) => a.id === cur)) return cur;
          if (initialArtifactId && arts.some((a) => a.id === initialArtifactId)) return initialArtifactId;
          return arts[0]?.id ?? null;
        });
      })
      .catch((err) => {
        if (r !== req.current) return;
        setArtifacts(null);
        setError(errorText(err));
      })
      .finally(() => {
        if (r === req.current) setLoading(false);
      });
    return () => {
      req.current++;
    };
  }, [initialArtifactId, projectId, refreshTick]);

  const selected = useMemo(
    () => (artifacts ?? []).find((a) => a.id === selectedId) ?? null,
    [artifacts, selectedId],
  );

  useEffect(() => {
    previewReq.current++;
    setPreview(null);
    setPreviewError("");
    if (!selected) return;
    if (!selected.readable) return;
    const pr = ++previewReq.current;
    setPreviewLoading(true);
    workbenchArtifactPreview(projectId, selected.id)
      .then((res) => {
        if (pr === previewReq.current) setPreview(res);
      })
      .catch((err) => {
        if (pr === previewReq.current) setPreviewError(errorText(err));
      })
      .finally(() => {
        if (pr === previewReq.current) setPreviewLoading(false);
      });
    return () => {
      previewReq.current++;
    };
  }, [projectId, selected]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (artifacts ?? []).filter((a) => {
      if (!q) return true;
      return (
        a.name.toLowerCase().includes(q) ||
        a.kind.toLowerCase().includes(q) ||
        a.taskId.toLowerCase().includes(q) ||
        (a.runId ?? "").toLowerCase().includes(q) ||
        (a.tool ?? "").toLowerCase().includes(q) ||
        (a.path ?? "").toLowerCase().includes(q)
      );
    });
  }, [artifacts, query]);

  const openReport = async (r: ReportListItem) => {
    const reqSeq = ++reportOpenReq.current;
    setNotice(null);
    try {
      await projectReportOpen(projectId, r.id);
      if (reqSeq !== reportOpenReq.current) return;
      setNotice(`Opened report ${r.file}.`);
    } catch (err) {
      if (reqSeq !== reportOpenReq.current) return;
      setNotice(`Could not open report ${r.file}: ${errorText(err)}`);
    }
  };

  return (
    <div className="wb-artifacts-layout">
      <div className="wb-pane-grid wb-pane-grid--artifacts">
        <section className="wb-side-pane" aria-label="Project artifacts">
          <div className="wb-pane-head">
            <div className="section-label">Generated artifacts</div>
            <button
              type="button"
              className="icon-btn"
              title="Refresh artifacts"
              aria-label="Refresh artifacts"
              onClick={() => setRefreshTick((v) => v + 1)}
            >
              <RotateCcwIcon size={13} />
            </button>
          </div>
          <div className="wb-filter-row">
            <div className="runs-search">
              <SearchIcon size={13} />
              <input
                className="input"
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Search artifact, tool, Task, Run…"
                aria-label="Search artifacts"
              />
            </div>
          </div>
          {loading && artifacts === null && (
            <p className="runs-muted wb-pane-state" role="status">Loading project artifacts…</p>
          )}
          {error && (
            <div className="project-inline-error project-inline-error--action wb-pane-state" role="alert">
              <span className="project-inline-error-text">
                <AlertTriangleIcon size={13} /> {error}
              </span>
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => setRefreshTick((v) => v + 1)}>
                Retry
              </button>
            </div>
          )}
          {!loading && !error && filtered.length === 0 && (
            <div className="runs-empty wb-pane-state">
              <span className="runs-empty-icon" aria-hidden="true"><BoxIcon size={18} /></span>
              <strong>{artifacts && artifacts.length === 0 ? "No artifacts generated" : "No artifacts match"}</strong>
              <p>
                {artifacts && artifacts.length === 0
                  ? "Artifacts appear after project tasks complete and save files."
                  : "Adjust the search to inspect other saved artifacts."}
              </p>
            </div>
          )}
          {filtered.length > 0 && (
            <ul className="wb-file-list">
              {filtered.map((a) => (
                <li key={a.id}>
                  <button
                    type="button"
                    className={`wb-artifact-row ${selectedId === a.id ? "is-selected" : ""}`}
                    onClick={() => setSelectedId(a.id)}
                    aria-pressed={selectedId === a.id}
                  >
                    <span className="wb-artifact-top">
                      <span className="mono">{a.name}</span>
                      <span className="pill pill--muted mono">{a.kind}</span>
                      {initialRunId && a.runId === initialRunId && (
                        <span className="pill pill--info">this Run</span>
                      )}
                    </span>
                    <span className="wb-artifact-meta mono text-muted">
                      {fmtSize(a.sizeBytes)} · {a.tool || "unknown tool"} · {fmtDate(a.createdAt)}
                    </span>
                    {a.path && <span className="wb-artifact-path mono">{a.path}</span>}
                    {!a.readable && (
                      <span className="wb-artifact-unavailable">
                        {a.unavailable || "Not readable through project Workbench."}
                      </span>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="wb-main-pane" aria-label="Artifact preview and provenance">
          {!selected ? (
            <div className="runs-empty">
              <span className="runs-empty-icon" aria-hidden="true"><BoxIcon size={18} /></span>
              <strong>Select an artifact</strong>
              <p>Inspect origin Task/Run provenance and supported bounded previews.</p>
            </div>
          ) : (
            <div className="wb-artifact-detail">
              <header className="wb-artifact-head">
                <div>
                  <span className="ops-eyebrow mono">Artifact · {selected.kind}</span>
                  <h4 className="wb-task-title mono">{selected.name}</h4>
                  {selected.path && <code className="wb-artifact-detail-path mono">{selected.path}</code>}
                </div>
                <div className="wb-task-actions">
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => onOpenProjectTab?.("reports")}
                    disabled={!onOpenProjectTab}
                    title="Open the project Reports tab"
                  >
                    Project reports
                  </button>
                </div>
              </header>
              <dl className="wb-task-facts mono">
                <div><dt>Project</dt><dd>{selected.projectId}</dd></div>
                <div><dt>Task</dt><dd>{selected.taskId}</dd></div>
                {selected.runId && <div><dt>Run</dt><dd>{selected.runId}</dd></div>}
                {selected.conversationId && <div><dt>Conversation</dt><dd>{selected.conversationId}</dd></div>}
                <div><dt>Tool</dt><dd>{selected.tool || "—"}</dd></div>
                <div><dt>Task status</dt><dd>{selected.taskStatus || "—"}</dd></div>
                <div><dt>Size</dt><dd>{fmtSize(selected.sizeBytes)}</dd></div>
                <div><dt>Created</dt><dd>{fmtDate(selected.createdAt)}</dd></div>
              </dl>
              {!selected.readable ? (
                <div className="project-inline-error wb-pane-state" role="alert">
                  <AlertTriangleIcon size={13} /> {selected.unavailable || "Artifact path is not safe to preview."}
                </div>
              ) : previewLoading ? (
                <p className="runs-muted wb-pane-state" role="status">Loading artifact preview…</p>
              ) : previewError ? (
                <div className="project-inline-error wb-pane-state" role="alert">
                  <AlertTriangleIcon size={13} /> {previewError}
                </div>
              ) : preview ? (
                <FilePreviewView preview={preview} />
              ) : (
                <div className="runs-empty wb-pane-state">
                  <strong>Preview not loaded</strong>
                  <p>Select the artifact again to request a bounded preview.</p>
                </div>
              )}
            </div>
          )}
        </section>
      </div>

      <div className="wb-related-grid">
        <section className="wb-related-pane" aria-label="Related reports">
          <div className="wb-pane-head">
            <div className="section-label">Related reports ({reports.length})</div>
          </div>
          {notice && <p className="wb-related-notice" role="status">{notice}</p>}
          {reports.length === 0 ? (
            <p className="library-muted-note">No project reports exported yet.</p>
          ) : (
            <ul className="wb-related-list">
              {reports.slice(0, 20).map((r) => (
                <li key={r.id} className="wb-related-row">
                  <div className="wb-related-main">
                    <span className="mono">{r.file}</span>
                    <span className="mono text-muted">{fmtDate(r.createdAt)} · {r.taskCount} task{r.taskCount === 1 ? "" : "s"}</span>
                  </div>
                  <button type="button" className="btn btn--ghost btn--sm" onClick={() => void openReport(r)}>
                    Open report
                  </button>
                </li>
              ))}
            </ul>
          )}
        </section>
        <section className="wb-related-pane" aria-label="Related findings">
          <div className="wb-pane-head">
            <div className="section-label">Findings &amp; evidence ({findings.length})</div>
            {onOpenProjectTab && (
              <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenProjectTab("findings")}>
                Findings tab
              </button>
            )}
          </div>
          {findings.length === 0 ? (
            <p className="library-muted-note">No findings recorded for this project.</p>
          ) : (
            <ul className="wb-related-list">
              {findings.slice(0, 20).map((f) => (
                <li key={f.id} className="wb-related-row">
                  <div className="wb-related-main">
                    <span>{f.title}</span>
                    <span className="mono text-muted">{f.severity} · {f.state || "draft"} · {f.asset || "no asset"}</span>
                  </div>
                  {onOpenFinding && (
                    <button type="button" className="btn btn--ghost btn--sm" onClick={() => onOpenFinding(f.id)}>
                      Open finding
                    </button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </div>
  );
}

function TerminalPane({ projectName }: { projectName: string }) {
  return (
    <div className="wb-terminal-deferred">
      <div className="wb-terminal-head">
        <span className="wb-terminal-icon" aria-hidden="true"><TerminalIcon size={18} /></span>
        <div className="wb-terminal-title-block">
          <span className="wb-terminal-kicker">Workbench · Terminal</span>
          <h3>Interactive terminal deferred</h3>
        </div>
      </div>
      <p>
        {projectName} Workbench does not expose an unrestricted OS shell. Agent1337&apos;s existing
        secure execution model runs shell commands through the gateway-approved{" "}
        <span className="mono">shell_run</span> tool or Playbook steps, with explicit parameters,
        workspace boundaries, approval gates, and audit.
      </p>
      <p>
        There is no interactive PTY session layer in the backend today, so this Workbench ships
        without a terminal rather than adding a second execution path. Use conversation tasks or
        Playbooks when you need approved command execution.
      </p>
      <div className="wb-terminal-boundaries">
        <span className="wb-terminal-label">Current boundaries</span>
        <ul className="library-constraint-list">
          <li>No gateway bypass and no second filesystem root.</li>
          <li>Project scope and workspace boundaries remain enforced by the backend.</li>
          <li>Sensitive file/output content is never injected into LLM context automatically.</li>
        </ul>
      </div>
      <p className="wb-terminal-next">
        Need command execution now? Add an approved{" "}
        <span className="mono">shell_run</span> step in a conversation or a Playbook. Every call
        still enters through <span className="mono">gateway.Execute</span> with scope, autonomy mode,
        approval gates, deny list, and audit.
      </p>
    </div>
  );
}

export function WorkbenchPanel({
  request,
  onClose,
  onOpenTask,
  onOpenRun,
  onOpenFinding,
  onOpenProjectTab,
}: WorkbenchPanelProps) {
  const [section, setSection] = useState<WorkbenchSection>(request.section);
  const [visited, setVisited] = useState<Set<WorkbenchSection>>(
    () => new Set<WorkbenchSection>([request.section]),
  );

  useEffect(() => {
    setSection(request.section);
    setVisited(new Set<WorkbenchSection>([request.section]));
  }, [request.section, request.nonce]);

  useEffect(() => {
    setVisited((prev) => {
      if (prev.has(section)) return prev;
      const next = new Set(prev);
      next.add(section);
      return next;
    });
  }, [section]);

  const tabs: { id: WorkbenchSection; label: string }[] = [
    { id: "files", label: "Files" },
    { id: "output", label: "Output" },
    { id: "artifacts", label: "Artifacts" },
    { id: "terminal", label: "Terminal" },
  ];

  return (
    <section className="workbench-overlay pp-workbench" aria-label="Contextual Workbench" role="region">
      <header className="workbench-head">
        <div className="workbench-head-main">
          <button
            type="button"
            className="btn btn--ghost btn--sm workbench-back"
            onClick={onClose}
            title={`Return to ${request.origin.label}`}
            aria-label={`Return to ${request.origin.label}`}
          >
            <ArrowLeftIcon size={12} /> Return
          </button>
          <div className="workbench-title-block">
            <span className="ops-eyebrow mono">Workbench · {request.projectName}</span>
            <h2 className="workbench-title">Project files, output &amp; artifacts</h2>
            <span className="workbench-origin">
              <span className="workbench-origin-kind">{originKindLabel(request.origin.kind)}</span>
              <span className="workbench-origin-label mono">{request.origin.label}</span>
            </span>
          </div>
        </div>
        <button type="button" className="icon-btn" onClick={onClose} aria-label="Close Workbench" title="Close Workbench (Esc)">
          <XIcon size={15} />
        </button>
      </header>

      <nav className="project-ws-tabs ops-tabs workbench-tabs" role="tablist" aria-label="Workbench sections">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            aria-selected={section === t.id}
            className={`project-ws-tab ${section === t.id ? "is-active" : ""}`}
            onClick={() => setSection(t.id)}
          >
            <span>{t.label}</span>
          </button>
        ))}
      </nav>

      <div className="workbench-body" role="tabpanel">
        {visited.has("files") && (
          <div className="wb-panel" hidden={section !== "files"}>
            <FilesPane
              key={`${request.projectId}:${request.nonce ?? "files"}:${request.origin.filePath ?? ""}`}
              projectId={request.projectId}
              projectName={request.projectName}
              initialPath={request.origin.filePath}
            />
          </div>
        )}
        {visited.has("output") && (
          <div className="wb-panel" hidden={section !== "output"}>
            <OutputPane
              key={`${request.projectId}:${request.nonce ?? "output"}:${request.origin.taskId ?? ""}:${request.origin.runId ?? ""}`}
              projectId={request.projectId}
              initialTaskId={request.origin.taskId}
              initialRunId={request.origin.runId}
              onOpenTask={onOpenTask}
              onOpenRun={onOpenRun}
            />
          </div>
        )}
        {visited.has("artifacts") && (
          <div className="wb-panel" hidden={section !== "artifacts"}>
            <ArtifactsPane
              key={`${request.projectId}:${request.nonce ?? "artifacts"}:${request.origin.artifactId ?? ""}:${request.origin.runId ?? ""}`}
              projectId={request.projectId}
              initialArtifactId={request.origin.artifactId}
              initialRunId={request.origin.runId}
              onOpenFinding={onOpenFinding}
              onOpenProjectTab={onOpenProjectTab}
            />
          </div>
        )}
        {visited.has("terminal") && (
          <div className="wb-panel" hidden={section !== "terminal"}>
            <TerminalPane projectName={request.projectName} />
          </div>
        )}
      </div>
    </section>
  );
}
