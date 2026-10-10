/**
 * StepIndicator — PLAN/05 §4.4: "plan/step indicator (while chaining
 * tools)", dengan aturan yang mengikat: "based on real tasks (not AI
 * text): each line = a task ID; click = open detail".
 *
 * Kenapa tidak ada baris "pending": loop agent SEKUENSIAL dan blocking
 * (internal/agent/loop.go memanggil gw.TaskSummary yang menunggu task
 * terminal sebelum iterasi berikutnya). Model baru memutuskan tool
 * berikutnya setelah melihat ringkasan tool sebelumnya, jadi pada
 * detik ini memang belum ada task yang "menunggu". Baris yang
 * dicentang ke depan hanya akan mengarang-something yang belum ada,
 * persis yang dilarang spec. Yang ditampilkan: task yang benar-benar
 * ada, dengan status langsung dari task manager.
 *
 * Karena itu fitur ini tidak butuh backend baru sama sekali. Sumbernya
 * sudah ada di store: taskStore menyimpan setiap task beserta
 * conversationId-nya, dan event task:status / task:progress memperbarui
 * baris yang sedang berjalan tanpa render ulang daftar.
 */

import { useMemo } from "react";
import { statusLabel, toolDisplayName } from "./TaskCard";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import type { TaskDTO } from "../lib/wails";

/** chains panjang di-scroll, bukan dipotong diam-diam. */
const STEPS_MAX = 12;

export interface Step {
  id: string;
  tool: string;
  label: string;
  status: TaskDTO["status"];
  icon: string;
  detail: string;
  tone: "ok" | "warn" | "error" | "muted" | "info";
  done: boolean;
}

/**
 * Ringkasan progres satu task. Memakai angka yang SUDAH ada di store
 * (done/total atau counter) — bukan mengarang progres dari status.
 */
function stepDetail(t: TaskDTO): string {
  const running = t.status === "running" || t.status === "queued";
  if (running && t.total && t.total > 0) {
    return `${t.done ?? 0}/${t.total}`;
  }
  if (running) {
    const c = t.counters ?? {};
    for (const key of ["live", "open", "found", "responded", "grabbed", "pages", "errors"]) {
      if (c[key] !== undefined && c[key] > 0) {
        return `${key.replace("_", " ")} ${c[key]}`;
      }
    }
  }
  if (t.status === "completed_with_errors") {
    const errCount = t.counters?.["errors"] ?? t.counters?.["error"];
    if (errCount !== undefined && errCount > 0) {
      return `Done (${errCount} error${errCount > 1 ? "s" : ""})`;
    }
    return "Done (with errors)";
  }
  if (t.gateDecision === "denied") {
    return "denied by user";
  }
  if (t.gateDecision === "approved" && t.status === "pending_confirmation") {
    return "approved · starting…";
  }
  if (t.status === "failed" && t.failReason) return t.failReason;
  if (t.status === "pending_confirmation") {
    return t.gateReason || "needs approval";
  }
  return statusLabel(t.status);
}

/** Ikon + nada per status. Warna tidak pernah sendirian: selalu ikon
 *  DAN teks (PLAN/05 §6, keputusan U7). */
function stepVisual(status?: TaskDTO["status"], gateDecision?: string): { icon: string; tone: Step["tone"]; done: boolean } {
  if (gateDecision === "denied") {
    return { icon: "⊘", tone: "error", done: true };
  }
  if (gateDecision === "approved" && status === "pending_confirmation") {
    return { icon: "⟳", tone: "info", done: false };
  }
  switch (status) {
    case "completed":
      return { icon: "✓", tone: "ok", done: true };
    case "completed_with_errors":
      return { icon: "✓", tone: "warn", done: true };
    case "failed":
      return { icon: "✗", tone: "error", done: true };
    case "canceled":
      return { icon: "⊘", tone: "muted", done: true };
    case "canceling":
      return { icon: "⟳", tone: "warn", done: false };
    case "running":
      return { icon: "⟳", tone: "info", done: false };
    case "queued":
      return { icon: "⟳", tone: "info", done: false };
    case "pending_confirmation":
      return { icon: "⚠", tone: "warn", done: false };
    default:
      return { icon: "•", tone: "muted", done: false };
  }
}

/**
 * deriveSteps — seluruh logika tampilan, dipisah dari React supaya
 * bisa diuji tanpa DOM. Input: task milik percakapan aktif (urut
 * creation time), output: baris untuk checklist.
 *
 * Ekspor untuk pengujian; bukan API publik.
 */
export function deriveSteps(tasks: TaskDTO[]): Step[] {
  const validTasks = (Array.isArray(tasks) ? tasks : []).filter(Boolean);
  const ordered = [...validTasks].sort((a, b) => (a.createdAt ?? 0) - (b.createdAt ?? 0));
  const visible = ordered.slice(-STEPS_MAX);
  const hidden = ordered.length - visible.length;
  const steps: Step[] = visible.map((t) => {
    const v = stepVisual(t.status, t.gateDecision);
    return {
      id: t.id,
      tool: t.tool || "",
      label: toolDisplayName(t.tool),
      status: t.status,
      icon: v.icon,
      tone: v.tone,
      done: v.done,
      detail: stepDetail(t),
    };
  });
  if (hidden > 0) {
    // TASK, bukan langkah UI: penanda bahwa daftar dipotong. Menempelkan
    // "N langkah lain disembunyikan" di UI bisa dibaca sebagai langkah
    // yang bisa diklik, padahal tidak ada.
    steps.unshift({
      id: "__older__",
      tool: "",
      label: `+${hidden} task sebelumnya`,
      status: "completed",
      icon: "…",
      tone: "muted",
      done: true,
      detail: "",
    });
  }
  return steps;
}

/**
 * getDialogTasks — isolasi pipeline per dialog pertanyaan user.
 * Mengembalikan task milik conversationId aktif yang dieksekusi pada
 * giliran dialog terakhir (createdAt >= pesan user terakhir).
 * Menghindari penumpukan task dari pertanyaan-pertanyaan sebelumnya
 * yang memicu penanda "+N task sebelumnya".
 */
export function getDialogTasks(
  tasks: TaskDTO[],
  convId: string | null,
  messages: { role?: string; createdAt?: number }[] = []
): TaskDTO[] {
  if (!convId) return [];
  const validTasks = Array.isArray(tasks) ? tasks : [];
  const convTasks = validTasks.filter((t) => Boolean(t) && t.conversationId === convId);
  if (convTasks.length === 0) return [];

  // Cari pesan user terakhir pada percakapan aktif
  let lastUserCreatedAt: number | null = null;
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i];
    if (m && m.role === "user" && typeof m.createdAt === "number" && m.createdAt > 0) {
      lastUserCreatedAt = m.createdAt;
      break;
    }
  }

  // Jika belum ada pesan user (misal percakapan baru / mock langsung task), pakai semua task
  if (lastUserCreatedAt === null) {
    return convTasks;
  }

  const cutoffSec =
    lastUserCreatedAt > 1e11
      ? Math.floor(lastUserCreatedAt / 1000)
      : lastUserCreatedAt;

  return convTasks.filter((t) => {
    const taskSec =
      (t.createdAt ?? 0) > 1e11
        ? Math.floor((t.createdAt ?? 0) / 1000)
        : (t.createdAt ?? 0);
    // Toleransi 1 detik untuk variasi boundary detik antarevent/store
    return taskSec >= cutoffSec - 1;
  });
}

export function StepIndicator() {
  const convId = useChatStore((s) => s.activeConvId);
  const openTask = useChatStore((s) => s.onOpenTask);
  const messages = useChatStore((s) => s.messages);

  // Selector sempit (PLAN/05 §5): hanya peta task, bukan objek task.
  const tasks = useTaskStore((s) => s.tasks);
  const busy = useChatStore((s) => s.streaming);

  const steps = useMemo(() => {
    const dialogTasks = getDialogTasks(Object.values(tasks), convId, messages);
    return deriveSteps(dialogTasks);
  }, [tasks, convId, messages]);

  // Hanya tampil saat ada kerja nyata. Percakapan yang selesai dengan
  // satu toolutility (read_input) tidak perlu blok "Steps" — clutter
  // tanpa isi.
  const active = steps.some((s) => !s.done);
  if (steps.length === 0 || (!active && !busy)) return null;

  return (
    <section className="steps" role="region" aria-label="Steps in this conversation" aria-live="polite">
      <header className="steps-head">
        <span className="steps-title">Steps</span>
        {active && <span className="steps-live-dot mono">in progress</span>}
      </header>
      <ol className="steps-list">
        {/* deriveSteps bisa mengembalikan baris sintetis "__older__"
            ("+N task sebelumnya") — tidak dirender; daftar cukup
            memotong pada 12 langkah terakhir. */}
        {steps
          .filter((s) => s.id !== "__older__")
          .map((s) => {
            const cls = `steps-row steps-row--${s.tone}${s.done ? " steps-row--done" : ""}`;
            const inner = (
              <>
                <span className="steps-icon" aria-hidden="true">
                  {s.icon}
                </span>
                <span className="steps-label">{s.label}</span>
                {s.detail !== "" && <span className="steps-detail mono">{s.detail}</span>}
              </>
            );
            return (
              <li key={s.id} className={cls}>
                <button
                  type="button"
                  className="steps-btn"
                  onClick={() => openTask?.(s.id)}
                  // Nama aksesibel menyertakan status: "Discover Hosts,
                  // Running" — bukan cuma "Discover Hosts".
                  aria-label={`${s.label}, ${s.detail || statusLabel(s.status)}`}
                >
                  {inner}
                </button>
              </li>
            );
          })}
      </ol>
    </section>
  );
}