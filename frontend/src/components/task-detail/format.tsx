import { AlertTriangleIcon, CheckIcon, PlayIcon } from "../icons";
import { statusLabel } from "../TaskCard";
import type { TaskDTO } from "../../lib/wails";

export function fmtTime(unix: number): string {
  if (!unix) return "—";
  return new Date(unix * 1000).toLocaleString();
}

export function fmtDuration(secs: number): string {
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m ${secs % 60}s`;
  return `${Math.floor(mins / 60)}h ${mins % 60}m`;
}

export function fmtStamp(unix: number): string {
  if (!unix) return "—";
  const d = new Date(unix * 1000);
  return `${d.toLocaleDateString(undefined, { month: "short", day: "numeric" })} ${d.toLocaleTimeString(
    undefined,
    { hour12: false },
  )}`;
}

export function elapsedSecs(createdAt: number, finishedAt?: number, now?: number): string {
  const end = finishedAt ?? now ?? Math.floor(Date.now() / 1000);
  const secs = Math.max(0, Math.floor(end - createdAt));
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m${secs % 60 ? ` ${secs % 60}s` : ""}`;
  return `${Math.floor(mins / 60)}h${mins % 60}m`;
}

type Tone = "ok" | "info" | "warn" | "error" | "muted";

/** Counter keys emitted by tools are machine names; give them human labels. */
const COUNTER_META: Record<string, { label: string; tone?: Tone }> = {
  found: { label: "matches found", tone: "ok" },
  open: { label: "open ports", tone: "ok" },
  live: { label: "live hosts", tone: "ok" },
  hosts_up: { label: "hosts up", tone: "ok" },
  ports_open: { label: "open ports", tone: "ok" },
  services: { label: "services", tone: "info" },
  pages: { label: "pages crawled", tone: "info" },
  crawled: { label: "pages crawled", tone: "info" },
  account: { label: "accounts found", tone: "ok" },
  profile: { label: "profiles found", tone: "ok" },
  repo: { label: "repos found", tone: "ok" },
  resolved: { label: "resolved", tone: "ok" },
  pass: { label: "passed", tone: "ok" },
  checks: { label: "checks run", tone: "info" },
  usernames: { label: "usernames checked", tone: "info" },
  none: { label: "not found", tone: "muted" },
  not_found: { label: "not found", tone: "muted" },
  no_response: { label: "no response", tone: "muted" },
  closed: { label: "closed", tone: "muted" },
  skip: { label: "skipped", tone: "muted" },
  errors: { label: "errors", tone: "error" },
  error: { label: "errors", tone: "error" },
  fail: { label: "failed", tone: "error" },
  warn: { label: "warnings", tone: "warn" },
  warnings: { label: "warnings", tone: "warn" },
  rejected: { label: "rejected", tone: "warn" },
  unknown: { label: "unknown", tone: "warn" },
};

export function counterMeta(key: string): { label: string; tone?: Tone } {
  return (
    COUNTER_META[key] ?? {
      label: key.replace(/_/g, " "),
    }
  );
}

export function runStatusCopy(task: TaskDTO): {
  tone: Tone;
  title: string;
  body: string;
} {
  switch (task.status) {
    case "pending_confirmation":
      return {
        tone: "warn",
        title: "Waiting for your approval",
        body: "This tool is paused until you decide whether it may run. Review the request below before continuing.",
      };
    case "queued":
      return {
        tone: "info",
        title: "Queued to start",
        body: "The assistant has scheduled this task. It begins as soon as a worker is free.",
      };
    case "running":
      return {
        tone: "info",
        title: "Running now",
        body: "The tool is working. Results, logs, and files update automatically as they arrive.",
      };
    case "canceling":
      return {
        tone: "warn",
        title: "Stopping…",
        body: "The task is shutting down. Partial results may still be saved.",
      };
    case "paused":
      return {
        tone: "warn",
        title: "Paused",
        body: "This task is paused. Resume it from the tasks list when you are ready.",
      };
    case "completed":
      return {
        tone: "ok",
        title: "Finished successfully",
        body: "The tool completed and saved its output. Review what it found, then check the files it produced.",
      };
    case "completed_with_errors":
      return {
        tone: "warn",
        title: "Finished with some errors",
        body: "The tool completed, but part of the run failed. The logs show which checks did not finish.",
      };
    case "failed":
      return {
        tone: "error",
        title: "Task failed",
        body: "The tool stopped before finishing. The reason and the logs below explain what went wrong.",
      };
    case "canceled":
      return {
        tone: "muted",
        title: "Canceled",
        body: "This task was stopped before it finished. No further work will run.",
      };
    default:
      return {
        tone: "info",
        title: statusLabel(task.status),
        body: "This run is in progress.",
      };
  }
}

export function SummaryTabIcon({ tone }: { tone: Tone }) {
  if (tone === "error" || tone === "warn") return <AlertTriangleIcon size={17} />;
  if (tone === "ok") return <CheckIcon size={17} />;
  return <PlayIcon size={17} />;
}
