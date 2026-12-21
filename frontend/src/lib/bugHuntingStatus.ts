/**
 * Hook posture Bug Hunting Platform efektif untuk UI status (status bar,
 * hero empty state, TaskSidebar). Satu sumber: binding backend
 * BugHuntingStatus, di-refresh saat settings/scope berubah lewat event
 * window + programs:delta.
 */
import { useEffect, useState } from "react";
import { bugHuntingStatus, onEvent, type BugHuntingStatus } from "./wails";

export const BUG_HUNTING_CHANGED_EVENT = "agent1337:bug-hunting-changed";

export const NEUTRAL_STATUS: BugHuntingStatus = {
  enabled: false,
  scopeLoaded: false,
  guardActive: false,
};

/** Dipanggil setelah Settings/Scope menyimpan mode agar semua posture
 * yang ter-mount langsung membaca ulang keadaan efektif. */
export function notifyBugHuntingChanged(): void {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new Event(BUG_HUNTING_CHANGED_EVENT));
  }
}

export function useBugHuntingStatus(workspaceId?: string | null): BugHuntingStatus {
  const [status, setStatus] = useState<BugHuntingStatus>(NEUTRAL_STATUS);

  useEffect(() => {
    let alive = true;
    const refresh = () => {
      bugHuntingStatus(workspaceId ?? "")
        .then((s) => {
          if (alive) setStatus(s);
        })
        .catch(() => {
          if (alive) setStatus(NEUTRAL_STATUS);
        });
    };
    refresh();
    const onChange = () => refresh();
    window.addEventListener(BUG_HUNTING_CHANGED_EVENT, onChange);
    const offDelta = onEvent("programs:delta", onChange);
    return () => {
      alive = false;
      window.removeEventListener(BUG_HUNTING_CHANGED_EVENT, onChange);
      offDelta();
    };
  }, [workspaceId]);

  return status;
}

/** Label posture ringkas yang dipakai konsisten di beberapa surface. */
export function postureLabel(s: BugHuntingStatus): string {
  if (s.guardActive) return "Scope enforced";
  if (s.enabled) return "Scope: load Authorized Scope";
  return "Neutral toolkit";
}
