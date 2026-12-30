import { useId, useState } from "react";
import type { ToolResultRecord } from "../../lib/wails";
import { useTaskStore } from "../../stores/taskStore";
import { CheckIcon, CopyIcon } from "../icons";
import { toolDisplayName } from "../TaskCard";

type WorkLogEntry = string | { tool: string; result?: ToolResultRecord };

const statuses: Record<string, string> = {
  completed: "Completed",
  completed_with_errors: "Completed with errors",
  error: "Failed",
  failed: "Failed",
  rejected: "Rejected",
  denied: "Denied",
  canceled: "Canceled",
  pending_confirmation: "Needs approval",
  queued: "Queued",
  running: "Running",
};

function entryText(entry: WorkLogEntry): string {
  if (typeof entry === "string") return entry.trim();
  const { tool, result } = entry;
  const task = result?.taskId ? useTaskStore.getState().tasks[result.taskId] : undefined;
  const state = task?.status || result?.summary?.status || result?.status;
  const status = state === "ok" && !result?.taskId ? "Completed"
    : state && Object.hasOwn(statuses, state) ? statuses[state]
    : "No confirmed result";
  return `${toolDisplayName(tool)} · ${status}`;
}

const maxWorkLogLength = 24 * 1024;

function formatWorkLog(entries: WorkLogEntry[]): string {
  let text = "Work log";
  const omitted = "\n\n[Work log truncated]";
  for (const entry of entries) {
    const line = entryText(entry);
    if (!line) continue;
    const available = maxWorkLogLength - omitted.length - text.length - 2;
    if (line.length > available) {
      const prefix = line.slice(0, available).replace(/[\uD800-\uDBFF]$/, "");
      return text + (prefix && `\n\n${prefix}`) + omitted;
    }
    text += `\n\n${line}`;
  }
  return text;
}

export function CopyWorkLog({ getEntries }: { getEntries: () => WorkLogEntry[] }) {
  const [state, setState] = useState<"idle" | "copying" | "copied" | "failed">("idle");
  const feedbackId = useId();
  const feedback = state === "copied" ? "Work log copied"
    : state === "failed" ? "Could not copy the work log. Try again." : "";
  async function copy() {
    if (state === "copying") return;
    setState("copying");
    try {
      await navigator.clipboard.writeText(formatWorkLog(getEntries()));
      setState("copied");
    } catch {
      setState("failed");
    }
  }

  return (
    <div className="chat-work-actions">
      <button type="button" className="zcode-copy-btn" aria-disabled={state === "copying" || undefined}
        aria-describedby={feedback ? feedbackId : undefined}
        onClick={() => void copy()}>
        {state === "copied" ? <CheckIcon size={12} /> : <CopyIcon size={12} />}
        Copy work log
      </button>
      <span role="status" aria-live="polite" aria-atomic="true">
        <span id={feedbackId}>{feedback}</span>
      </span>
    </div>
  );
}
