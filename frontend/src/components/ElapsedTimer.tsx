import { useCallback, useEffect, useMemo, useState } from "react";
import { useDocumentVisible } from "../lib/visibility";

export function normalizeTs(ts?: number | null): number | null {
  if (!ts || ts <= 0) return null;
  return ts > 1e11 ? ts : ts * 1000;
}

export function formatDuration(ms: number): string {
  if (ms <= 0) return "0s";
  const sec = Math.floor(ms / 1000);
  if (sec < 60) {
    return `${sec}s`;
  }
  const min = Math.floor(sec / 60);
  const remSec = sec % 60;
  if (min < 60) {
    return `${min}m ${remSec < 10 ? "0" : ""}${remSec}s`;
  }
  const hr = Math.floor(min / 60);
  const remMin = min % 60;
  return `${hr}h ${remMin < 10 ? "0" : ""}${remMin}m`;
}

export function formatClock(ms: number): string {
  if (ms <= 0) return "00:00";
  const totalSec = Math.floor(ms / 1000);
  const sec = totalSec % 60;
  const min = Math.floor(totalSec / 60) % 60;
  const hr = Math.floor(totalSec / 3600);
  const secStr = String(sec).padStart(2, "0");
  const minStr = String(min).padStart(2, "0");
  if (hr > 0) {
    return `${hr}:${minStr}:${secStr}`;
  }
  return `${minStr}:${secStr}`;
}

export interface UseElapsedTimerOptions {
  startedAt?: number | null;
  finishedAt?: number | null;
  createdAt?: number | null;
  active?: boolean;
}

export function useElapsedTimer({
  startedAt,
  finishedAt,
  createdAt,
  active,
}: UseElapsedTimerOptions) {
  const startMs = normalizeTs(startedAt) ?? (active ? normalizeTs(createdAt) : null);
  const endMs = normalizeTs(finishedAt);

  const isRunning = Boolean(active && startMs && !endMs);

  const calculateElapsed = useCallback(() => {
    if (!startMs) return 0;
    if (endMs) return Math.max(0, endMs - startMs);
    if (isRunning) return Math.max(0, Date.now() - startMs);
    return 0;
  }, [startMs, endMs, isRunning]);

  const [elapsedMs, setElapsedMs] = useState<number>(calculateElapsed);
  // Timer hanya berjalan saat jendela terlihat. Saat kembali tampil,
  // calculateElapsed membaca Date.now() lagi, jadi angkanya langsung benar.
  const visible = useDocumentVisible();

  useEffect(() => {
    setElapsedMs(calculateElapsed());
    if (!isRunning || !visible) return;

    const timer = setInterval(() => {
      setElapsedMs(calculateElapsed());
    }, 500);

    return () => clearInterval(timer);
  }, [isRunning, visible, calculateElapsed]);

  const formatted = useMemo(() => formatDuration(elapsedMs), [elapsedMs]);
  const clock = useMemo(() => formatClock(elapsedMs), [elapsedMs]);

  return { elapsedMs, isRunning, formatted, clock };
}

export interface ElapsedTimerProps extends UseElapsedTimerOptions {
  compact?: boolean;
  prefix?: string;
  className?: string;
}

export function ElapsedTimer({
  startedAt,
  finishedAt,
  createdAt,
  active,
  compact = false,
  prefix = "",
  className = "",
}: ElapsedTimerProps) {
  const { elapsedMs, isRunning, formatted, clock } = useElapsedTimer({
    startedAt,
    finishedAt,
    createdAt,
    active,
  });

  if (elapsedMs === 0 && !isRunning) return null;

  if (isRunning) {
    return (
      <span
        className={`task-timer task-timer--running mono ${
          compact ? "task-timer--compact" : ""
        } ${className}`}
        title={`Running for ${clock}`}
        aria-label={`Elapsed time: ${clock}`}
      >
        <span className="task-timer-dot" />
        {prefix}
        <span>{clock}</span>
      </span>
    );
  }

  return (
    <span
      className={`task-timer task-timer--done mono ${
        compact ? "task-timer--compact" : ""
      } ${className}`}
      title={`Duration: ${formatted}`}
      aria-label={`Duration: ${formatted}`}
    >
      {prefix}
      <span>{formatted}</span>
    </span>
  );
}
