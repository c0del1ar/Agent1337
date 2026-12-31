import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { taskLogTail, type LogRow } from "../../lib/wails";
import { resetLiveLogs, useTaskStore } from "../../stores/taskStore";
import { LOG_RENDER_MAX, LOG_TAIL_LINES } from "./constants";
import { useChatFollow } from "./useChatFollow";

interface ToolOutputProps {
  taskId?: string;
  emptyText: string;
  showDetails: boolean;
  onToggleDetails: () => void;
}

const noLogs: LogRow[] = [];

export function ToolOutput({ taskId, emptyText, showDetails, onToggleDetails }: ToolOutputProps) {
  const logs = useTaskStore((state) => {
    if (!taskId) return noLogs;
    const live = state.liveLogs[taskId];
    return live?.length ? live : state.activity[taskId] ?? noLogs;
  });
  const heading = useRef<HTMLSpanElement>(null);
  const [readState, setReadState] = useState<"loading" | "failed" | "empty">(taskId ? "loading" : "empty");
  const hasLogs = logs.length > 0;
  useEffect(() => {
    if (!taskId || hasLogs || readState !== "loading") return;
    // The foldout mounts per task. Ignore reads from a previous opening or
    // task, and never replace newer events with a delayed history snapshot.
    let closed = false;
    taskLogTail(taskId, LOG_TAIL_LINES).then((lines) => {
      if (closed || useTaskStore.getState().liveLogs[taskId]?.length) return;
      if (lines.length) resetLiveLogs(taskId, lines);
      else setReadState("empty");
    }).catch(() => {
      if (!closed) setReadState("failed");
    });
    return () => { closed = true; };
  }, [taskId, hasLogs, readState]);

  const latest = useMemo(() => logs.length > LOG_RENDER_MAX ? logs.slice(-LOG_RENDER_MAX) : logs, [logs]);
  const { scrollRef, isPinned, jumpToLatest, onScroll, onWheel, onKeyDown } =
    useChatFollow(null, hasLogs);
  const [lastFollowed, setLastFollowed] = useState(latest);
  // Keep the last displayed window while reading, even if the live buffer rolls over.
  if (isPinned && lastFollowed !== latest) setLastFollowed(latest);
  const displayed = isPinned ? latest : lastFollowed;
  const outputStatus = isPinned ? "" : latest === displayed ? "Output paused" : "New output available";
  const [copyState, setCopyState] = useState<"idle" | "copying" | "copied" | "failed">("idle");
  const feedbackId = useId();
  const feedback = copyState === "copied" ? "Output copied"
    : copyState === "failed" ? "Could not copy output. Try again." : "";

  // WebKit can shift scrollTop when old rows roll off without changing
  // scrollHeight. Restore the tail before that scroll event looks like a pause.
  useLayoutEffect(() => {
    if (isPinned && latest.length > 0) jumpToLatest();
  }, [isPinned, latest, jumpToLatest, showDetails]);

  function scrollOutput(event: KeyboardEvent<HTMLDivElement>) {
    const output = event.currentTarget;
    if (event.target !== output || output.scrollHeight <= output.clientHeight ||
        event.shiftKey || event.ctrlKey || event.metaKey || event.altKey) return;
    onKeyDown(event);
    if (event.defaultPrevented) return;

    // Native paging can keep moving after End jumps to the live tail.
    switch (event.key) {
      case "ArrowUp":
        output.scrollTop -= 40;
        break;
      case "ArrowDown":
        output.scrollTop += 40;
        break;
      case "PageUp":
        output.scrollTop -= output.clientHeight;
        break;
      case "PageDown":
        output.scrollTop += output.clientHeight;
        break;
      case "Home":
        output.scrollTop = 0;
        break;
      default: return;
    }
    event.preventDefault();
  }

  async function copyOutput() {
    if (copyState === "copying") return;
    setCopyState("copying");
    try {
      await navigator.clipboard.writeText(displayed.map((line) => line.msg).join("\n"));
      setCopyState("copied");
    } catch {
      setCopyState("failed");
    }
  }

  return (
    <div className="zcode-foldout-section">
      <div className="zcode-foldout-section-title">
        <span ref={heading} tabIndex={-1}>Live Output</span>
        {displayed.length > 0 && (
          <span className="zcode-foldout-count">
            {isPinned && logs.length > displayed.length
              ? `last ${displayed.length} of ${logs.length}`
              : `${displayed.length} ${displayed.length === 1 ? "line" : "lines"}`}
          </span>
        )}
      </div>
      {displayed.length > 0 ? (
        <>
          <div className="chat-output-actions">
            <button type="button" onClick={onToggleDetails} aria-pressed={showDetails}>Log details</button>
            <button type="button" onClick={() => {
              jumpToLatest();
              scrollRef.current?.focus();
            }}>Jump to latest</button>
            <button type="button" onClick={() => void copyOutput()}
              aria-disabled={copyState === "copying" || undefined} aria-describedby={feedback ? feedbackId : undefined}>
              Copy output
            </button>
            <span role="status" className={outputStatus ? undefined : "sr-only"}>{outputStatus}</span>
            <span role="status" className={feedback ? undefined : "sr-only"} id={feedbackId}>{feedback}</span>
          </div>
          <div className="zcode-foldout-terminal mono" ref={scrollRef} tabIndex={0}
            role="region" aria-label="Tool output" onScroll={onScroll} onKeyDown={scrollOutput}
            onWheel={(event) => {
              const output = event.currentTarget;
              if (output.scrollHeight > output.clientHeight) onWheel(event);
            }}>
            <div className="chat-terminal-lines">
              {displayed.map((line) => (
                <div key={line.seq} className={showDetails ? `zcode-terminal-line zcode-log--${line.level}` : "chat-terminal-line"}>
                  {showDetails && (
                    <>
                      <span className="zcode-term-ts">
                        {new Date(line.ts > 1e11 ? line.ts : line.ts * 1000).toLocaleTimeString()}
                      </span>
                      <span className="zcode-term-level">{line.level.toUpperCase()}</span>
                    </>
                  )}
                  <span className="zcode-term-msg">{line.msg}</span>
                </div>
              ))}
            </div>
          </div>
        </>
      ) : readState === "failed" ? (
        <div className="chat-output-actions">
          <span role="alert">Could not load saved output.</span>
          <button type="button" onClick={() => {
            heading.current?.focus();
            setReadState("loading");
          }}>Retry loading output</button>
        </div>
      ) : (
        <div className="zcode-foldout-empty mono" role="status">
          {readState === "loading" ? "Loading output…" : emptyText}
        </div>
      )}
    </div>
  );
}
