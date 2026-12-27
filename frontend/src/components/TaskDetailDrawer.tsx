import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  FolderIcon,
  GlobeIcon,
  ListIcon,
  ShieldIcon,
  TerminalIcon,
  UsersIcon,
  XIcon,
} from "./icons";
import { statusLabel, statusPillClass, toolDisplayName } from "./TaskCard";
import { ElapsedTimer } from "./ElapsedTimer";
import {
  taskCancel,
  taskGet,
  taskRetry,
  type TaskDTO,
} from "../lib/wails";
import {
  decideTaskGate,
  isGateDecisionFailure,
  isGateDecisionPending,
  type GateDecision,
} from "../app/security/gateDecisionCoordinator";
import { useAgentStore } from "../stores/agentStore";
import { useTaskStore } from "../stores/taskStore";
import { useFocusTrap } from "../lib/focusTrap";
import { OverviewTab } from "./task-detail/OverviewTab";
import { ResultsTab } from "./task-detail/ResultsTab";
import { MapTab } from "./task-detail/MapTab";
import { LogsTab } from "./task-detail/LogsTab";
import { FilesTab } from "./task-detail/FilesTab";
import { DetectionTab } from "./task-detail/DetectionTab";
import { WorkersTab } from "./task-detail/WorkersTab";
import type { Tab } from "./task-detail/types";

/** Tool yang menulis latitude/longitude ke kolom `extra`. */
const GEO_TOOLS = new Set(["ip_geo"]);

export interface TaskDetailDrawerProps {
  taskId: string;
  onClose: () => void;
  onOpenRun?: (runId: string) => void;
  onOpenWorkbench?: (taskId: string, artifactId?: string) => void;
}

export function TaskDetailDrawer({ taskId, onClose, onOpenRun, onOpenWorkbench }: TaskDetailDrawerProps) {
  const [tab, setTab] = useState<Tab>("overview");
  const [runNote, setRunNote] = useState<string | null>(null);
  const [gateBusy, setGateBusy] = useState<GateDecision | null>(null);
  const [gateError, setGateError] = useState<string | null>(null);
  const [dbTask, setDbTask] = useState<TaskDTO | null>(null);
  const liveTask = useTaskStore((s) => s.tasks[taskId]);
  const task = liveTask ?? (dbTask?.id === taskId ? dbTask : null);
  const active = task ? ["queued", "running", "canceling"].includes(task.status) : false;
  const taskIdRef = useRef(taskId);
  taskIdRef.current = taskId;
  const lastSessionTaskIdRef = useRef(taskId);
  const viewSessionRef = useRef(0);
  if (lastSessionTaskIdRef.current !== taskId) {
    lastSessionTaskIdRef.current = taskId;
    viewSessionRef.current += 1;
  }
  const retryNoteSeqRef = useRef(0);
  const aliveRef = useRef(true);
  const closeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    aliveRef.current = true;
    return () => {
      aliveRef.current = false;
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    setDbTask(null);
    setRunNote(null);
    setGateBusy(null);
    setGateError(null);
    taskGet(taskId).then((t) => {
      if (!cancelled) setDbTask(t);
    });
    return () => {
      cancelled = true;
    };
  }, [taskId]);

  const reloadTask = useCallback(async () => {
    const requestedTaskId = taskId;
    const requestedSession = viewSessionRef.current;
    const next = await taskGet(requestedTaskId);
    if (
      !next ||
      !aliveRef.current ||
      taskIdRef.current !== requestedTaskId ||
      viewSessionRef.current !== requestedSession
    ) {
      return;
    }
    setDbTask(next);
  }, [taskId]);

  const [closing, setClosing] = useState(false);
  const drawerRef = useRef<HTMLElement | null>(null);
  // Drawer punya tombol Close sendiri dan menutupi sisi kanan workspace;
  // tanpa trap, Tab dari dalam drawer berjalan ke UI yang tertutup.
  useFocusTrap(drawerRef, !closing);

  useEffect(() => {
    setClosing(false);
    return () => {
      if (closeTimerRef.current !== null) {
        clearTimeout(closeTimerRef.current);
        closeTimerRef.current = null;
      }
    };
  }, [taskId]);

  const handleClose = useCallback(() => {
    if (closing) return;
    setClosing(true);
    closeTimerRef.current = setTimeout(() => {
      closeTimerRef.current = null;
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

  // Hook ini harus dipanggil SEBELUM cabang "Loading task…" di bawah:
  // task yang belum ada di store (semua task dari riwayat) membuat render
  // pertama melewati cabang itu, dan hook yang baru muncul di render
  // berikutnya mengubah jumlah hook di tengah umur komponen.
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
      list.push(["workers", `Agents (${convAgents.length})`, UsersIcon]);
    }
    // Tab peta hanya muncul untuk tool yang menulis koordinat. Menampilkannya
    // di setiap task berarti tab kosong di hampir semua run; menyembunyikannya
    // untuk tool lain menghindari janji yang tidak bisa ditepati. Daftar ini
    // tidak bisa diturunkan dari hasil tanpa query tambahan, jadi tool baru
    // yang mulai menulis latitude/longitude harus ditambahkan di sini.
    if (task && GEO_TOOLS.has(task.tool)) {
      list.splice(2, 0, ["map", "Map", GlobeIcon]);
    }
    return list;
  }, [convAgents.length, task?.tool]);

  if (!task) {
    // Cabang loading berstruktur SAMA dengan cabang penuh (overlay →
    // aside → head → body kosong): React mempertahankan node DOM saat
    // taskGet selesai — isi terisi tanpa ganti subtree, tanpa blink.
    return (
      <div className={`drawer-overlay pp-drawer-overlay ${closing ? "is-closing" : ""}`} onClick={handleClose}>
        <aside
          ref={drawerRef}
          className={`drawer task-drawer pp-drawer ${closing ? "is-closing" : ""}`}
          onClick={(e) => e.stopPropagation()}
          role="dialog"
          aria-modal="true"
          aria-label="Task detail"
          tabIndex={-1}
        >
          <div className="drawer-head">
            <div className="drawer-title">
              <span className="drawer-emblem is-loading" aria-hidden="true">
                <TerminalIcon size={15} />
              </span>
              <span className="drawer-identity">
                <span className="drawer-eyebrow mono">Task telemetry</span>
                <span className="drawer-name">Loading task…</span>
              </span>
            </div>
            <button className="icon-btn" onClick={handleClose} aria-label="Close">
              <XIcon />
            </button>
          </div>
          <div className="drawer-body" />
        </aside>
      </div>
    );
  }

  const statusText =
    statusLabel(task.status) +
    (task.status === "completed_with_errors" && task.counters?.["errors"]
      ? ` (${task.counters["errors"]} error${task.counters["errors"] > 1 ? "s" : ""})`
      : "") +
    (task.status === "failed" && task.failReason ? ` (${task.failReason})` : "");

  const decideGate = async (decision: GateDecision) => {
    if (gateBusy || isGateDecisionPending(taskId)) return;
    const targetTaskId = taskId;
    const targetTool = task.tool;
    setGateBusy(decision);
    setGateError(null);
    try {
      const outcome = await decideTaskGate(targetTaskId, decision);
      if (!aliveRef.current || taskIdRef.current !== targetTaskId) return;
      if (outcome.status === "accepted") {
        void reloadTask().catch(() => undefined);
      } else if (isGateDecisionFailure(outcome)) {
        setGateError(
          `Could not ${decision === "approved" ? "approve" : "deny"} ${toolDisplayName(targetTool)} — ${outcome.error || "the backend did not respond"}.`,
        );
      }
    } finally {
      if (aliveRef.current && taskIdRef.current === targetTaskId) setGateBusy(null);
    }
  };

  return (
    <div className={`drawer-overlay pp-drawer-overlay ${closing ? "is-closing" : ""}`} onClick={handleClose}>
      <aside
        ref={drawerRef}
        className={`drawer task-drawer pp-drawer ${closing ? "is-closing" : ""}`}
        data-status={task.status}
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label={`Task detail ${task.tool}`}
        tabIndex={-1}
      >
        <div className="drawer-head">
          <div className="drawer-title">
            <span className="drawer-emblem" aria-hidden="true">
              <TerminalIcon size={15} />
            </span>
            <span className="drawer-identity">
              <span className="drawer-eyebrow mono">Task · {task.id.slice(0, 8)}</span>
              <span className="drawer-name">{toolDisplayName(task.tool)}</span>
            </span>
            <ElapsedTimer
              startedAt={task.startedAt}
              finishedAt={task.finishedAt}
              createdAt={task.createdAt}
              active={active}
            />
            <span className={statusPillClass(task.status)} title={statusText}>
              <span className="pill-dot" />
              <span className="pill-text">{statusText}</span>
            </span>
          </div>
          <div className="drawer-actions">
            {!active && (
              <button
                className="btn btn--ghost"
                title="Run this tool again with the same parameters"
                onClick={() => {
                  const retryTaskId = task.id;
                  const retrySession = viewSessionRef.current;
                  const retrySeq = ++retryNoteSeqRef.current;
                  taskRetry(retryTaskId)
                    .then((r) => {
                      if (
                        !aliveRef.current ||
                        taskIdRef.current !== retryTaskId ||
                        viewSessionRef.current !== retrySession ||
                        retryNoteSeqRef.current !== retrySeq
                      ) {
                        return;
                      }
                      setRunNote(
                        r.status === "ok"
                          ? `Re-run submitted: ${r.taskId}`
                          : r.status === "pending_confirmation"
                            ? `Re-run waiting for approval: ${r.taskId}`
                            : `${r.status}: ${r.error ?? "rejected"}`,
                      );
                    })
                    .catch((err) => {
                      if (
                        !aliveRef.current ||
                        taskIdRef.current !== retryTaskId ||
                        viewSessionRef.current !== retrySession ||
                        retryNoteSeqRef.current !== retrySeq
                      ) {
                        return;
                      }
                      setRunNote(String(err));
                    });
                }}
              >
                Run again
              </button>
            )}
            {runNote && <span className="text-muted settings-note">{runNote}</span>}
            {onOpenWorkbench && (
              <button
                type="button"
                className="btn btn--ghost"
                title="Open this task's output and artifacts in the contextual Workbench"
                onClick={() => onOpenWorkbench(task.id)}
              >
                Workbench
              </button>
            )}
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

        <div
          className="drawer-tabs"
          role="tablist"
          aria-label="Task detail sections"
          onKeyDown={(e) => {
            // Tablist mengikuti pola ARIA: satu tab saja yang masuk urutan
            // Tab, dan panah berpindah antar tab. Tanpa ini tujuh tab
            // berarti tujuh kali Tab sebelum sampai ke isi drawer.
            const keys = ["ArrowRight", "ArrowLeft", "Home", "End"];
            if (!keys.includes(e.key)) return;
            const buttons = Array.from(
              e.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]'),
            );
            const cur = buttons.findIndex((b) => b === document.activeElement);
            if (cur === -1) return;
            e.preventDefault();
            const next =
              e.key === "Home"
                ? 0
                : e.key === "End"
                  ? buttons.length - 1
                  : (cur + (e.key === "ArrowRight" ? 1 : -1) + buttons.length) % buttons.length;
            buttons[next].focus();
            setTab(tabsList[next][0]);
          }}
        >
          {tabsList.map(([id, label, Icon]) => (
            <button
              key={id}
              role="tab"
              id={`task-tab-${id}`}
              aria-selected={tab === id}
              aria-controls={`task-panel-${id}`}
              tabIndex={tab === id ? 0 : -1}
              className={`drawer-tab ${tab === id ? "drawer-tab--active" : ""}`}
              onClick={() => setTab(id)}
            >
              <Icon size={13} />
              {label}
            </button>
          ))}
        </div>

        <div
          className="drawer-body"
          role="tabpanel"
          id={`task-panel-${tab}`}
          aria-labelledby={`task-tab-${tab}`}
          tabIndex={0}
        >
          {tab === "overview" && (
            <OverviewTab
              task={task}
              onOpenTab={setTab}
              onOpenRun={onOpenRun}
              gateBusy={gateBusy}
              gateError={gateError}
              onApprove={() => void decideGate("approved")}
              onDeny={() => void decideGate("denied")}
            />
          )}
          {tab === "results" && <ResultsTab key={taskId} taskId={taskId} active={active} />}
          {tab === "map" && <MapTab key={taskId} taskId={taskId} active={active} />}
          {tab === "logs" && <LogsTab key={taskId} taskId={taskId} active={active} />}
          {tab === "files" && (
            <FilesTab
              key={taskId}
              taskId={taskId}
              onOpenWorkbench={
                onOpenWorkbench ? (artifactId) => onOpenWorkbench(task.id, artifactId) : undefined
              }
            />
          )}
          {tab === "detection" && <DetectionTab key={taskId} task={task} onSaved={reloadTask} />}
          {tab === "workers" && <WorkersTab key={taskId} conversationId={task.conversationId} />}
        </div>
      </aside>
    </div>
  );
}
