/**
 * ToastHost — menampilkan toast dari toastStore.
 *
 * Satu tempat render di App, jadi setiap aksi bisa memberi umpan balik
 * tanpa tiap komponen punya status sendiri. `aria-live="polite"` supaya
 * pembaca layar mengumumkan pesan tanpa menghentikan apa yang sedang
 * dibaca; error memakai `role="alert"` agar langsung terbaca.
 */

import { AlertTriangleIcon, CheckIcon, XIcon } from "./icons";
import { useToastStore, type Toast } from "../stores/toastStore";

function ToastRow({ toast }: { toast: Toast }) {
  const dismiss = useToastStore((s) => s.dismiss);
  const icon =
    toast.kind === "error" ? (
      <AlertTriangleIcon size={14} />
    ) : toast.kind === "success" ? (
      <CheckIcon size={14} />
    ) : null;

  return (
    <div
      className={`toast toast--${toast.kind}`}
      role={toast.kind === "error" ? "alert" : "status"}
    >
      {icon && <span className="toast-icon">{icon}</span>}
      <div className="toast-body">
        <span className="toast-message">{toast.message}</span>
        {toast.detail && <span className="toast-detail mono">{toast.detail}</span>}
      </div>
      <button
        type="button"
        className="toast-close"
        onClick={() => dismiss(toast.id)}
        aria-label="Dismiss notification"
      >
        <XIcon size={12} />
      </button>
    </div>
  );
}

export function ToastHost() {
  const toasts = useToastStore((s) => s.toasts);
  if (toasts.length === 0) return null;

  return (
    <div className="toast-host" aria-live="polite">
      {toasts.map((t) => (
        <ToastRow key={t.id} toast={t} />
      ))}
    </div>
  );
}
