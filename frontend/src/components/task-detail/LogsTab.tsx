import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { CopyIcon, DownloadIcon } from "../icons";
import { taskLogAfter, taskLogTail } from "../../lib/wails";
import {
  appendLiveLogs,
  resetLiveLogs,
  useTaskStore,
} from "../../stores/taskStore";
import { useDocumentVisible } from "../../lib/visibility";
import { EMPTY_LOGS, LOG_TAIL } from "./constants";

export function LogsTab({ taskId, active }: { taskId: string; active: boolean }) {
  const liveLogs = useTaskStore((s) => s.liveLogs[taskId] ?? EMPTY_LOGS);
  const [follow, setFollow] = useState(true);
  const [levelFilter, setLevelFilter] = useState<string>("");
  const [search, setSearch] = useState<string>("");
  const [windowLimit, setWindowLimit] = useState<number>(300);
  const [wrapLines, setWrapLines] = useState<boolean>(false);
  const [copied, setCopied] = useState(false);
  const [unreadCount, setUnreadCount] = useState(0);
  const visible = useDocumentVisible();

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
  // Saat jendela tersembunyi, poll berhenti — tidak ada yang membaca log,
  // dan event batching tetap mengisi buffer sehingga catch-up saat kembali
  // cukup satu panggilan.
  useEffect(() => {
    if (!active || !visible) return;
    const t = setInterval(() => {
      const buf = useTaskStore.getState().liveLogs[taskId] ?? [];
      const lastSeq = buf.length > 0 ? buf[buf.length - 1].seq : 0;
      taskLogAfter(taskId, lastSeq, 200)
        .then((lines) => appendLiveLogs(taskId, lines))
        .catch(() => undefined);
    }, 1000);
    return () => clearInterval(t);
  }, [taskId, active, visible]);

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
      <div className="drawer-console">
        <div className="drawer-console-head">
          <span className="drawer-code-dots" aria-hidden="true">
            <i />
            <i />
            <i />
          </span>
          <span className="console-title mono">task-{taskId.slice(0, 8)}.log</span>
          <span className={`console-stream mono ${active ? "is-live" : ""}`}>
            <i />
            {active ? "live" : "saved"}
          </span>
          <span className="spacer" />
          <span className="console-count mono">
            {displayedLogs.length}
            {displayedLogs.length !== filteredLogs.length ? ` / ${filteredLogs.length}` : ""}
            {filteredLogs.length !== liveLogs.length ? ` / ${liveLogs.length}` : ""} lines
          </span>
        </div>
        <div className="results-toolbar drawer-log-toolbar" style={{ flexWrap: "wrap", gap: 8 }}>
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
            title="Only show messages at this severity"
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
          <div className="console-actions">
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
          </div>
        </div>

        <div className="drawer-console-stage">
          {unreadCount > 0 && !follow && (
            <button
              className="log-unread-badge"
              onClick={jumpToBottom}
              aria-label={`${unreadCount} new log lines, click to jump to bottom`}
            >
              ↓ {unreadCount} new line{unreadCount === 1 ? "" : "s"}
            </button>
          )}
          <div
            className="log-view"
            ref={parentRef}
            onScroll={handleScroll}
            tabIndex={0}
            aria-label="Task live execution log stream"
          >
            <div style={{ height: virtualizer.getTotalSize(), position: "relative" }}>
              {virtualizer.getVirtualItems().map((vRow) => {
                const l = displayedLogs[vRow.index];
                if (!l) return null;
                return (
                  <div
                    key={l.seq}
                    ref={wrapLines ? virtualizer.measureElement : undefined}
                    data-index={vRow.index}
                    className={`log-line mono task-log--${l.level} log-line--virtual ${
                      wrapLines ? "is-wrapped" : ""
                    }`}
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
              {displayedLogs.length === 0 && (
                <div className="log-empty">
                  {liveLogs.length === 0
                    ? "This task has not written any log lines yet. Logs appear here while the tool runs."
                    : "No log lines match the current filter."}
                </div>
              )}
            </div>
          </div>
          <div className="drawer-console-foot mono">
            <span>follow: {follow ? "on" : "paused"}</span>
            <span>wrap: {wrapLines ? "on" : "off"}</span>
            <span>level: {levelFilter || "all"}</span>
            <span className="spacer" />
            <span>tail {windowLimit === 0 ? "all" : windowLimit}</span>
          </div>
        </div>
      </div>
    </div>
  );
}
