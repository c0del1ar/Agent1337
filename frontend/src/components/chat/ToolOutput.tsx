import { useEffect, useId, useMemo, useState, type KeyboardEvent } from "react";
import type { LogRow } from "../../lib/wails";
import { LOG_RENDER_MAX } from "./constants";
import { useChatFollow } from "./useChatFollow";

interface ToolOutputProps {
  logs: LogRow[];
  emptyText: string;
  showDetails: boolean;
  onToggleDetails: () => void;
}

export function ToolOutput({ logs, emptyText, showDetails, onToggleDetails }: ToolOutputProps) {
  const latest = useMemo(() => logs.length > LOG_RENDER_MAX ? logs.slice(-LOG_RENDER_MAX) : logs, [logs]);
  const { scrollRef, isPinned, jumpToLatest, onActivity, onScroll, onWheel, onKeyDown } =
    useChatFollow(null, logs.length > 0);
  const [lastFollowed, setLastFollowed] = useState(latest);
  // Keep the last displayed window while reading, even if the live buffer rolls over.
  if (isPinned && lastFollowed !== latest) setLastFollowed(latest);
  const displayed = isPinned ? latest : lastFollowed;
  const outputStatus = isPinned ? "" : latest === displayed ? "Output paused" : "New output available";
  const [copyState, setCopyState] = useState<"idle" | "copying" | "copied" | "failed">("idle");
  const feedbackId = useId();
  const feedback = copyState === "copied" ? "Output copied"
    : copyState === "failed" ? "Could not copy output. Try again." : "";

  useEffect(() => {
    if (isPinned && latest.length > 0) onActivity();
  }, [isPinned, latest, onActivity]);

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
        <span>Live Output</span>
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
      ) : <div className="zcode-foldout-empty mono">{emptyText}</div>}
    </div>
  );
}
