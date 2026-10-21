/**
 * toastStore — umpan balik singkat untuk aksi yang hasilnya tidak terlihat
 * di layar (export file, hapus workspace, simpan pengaturan).
 *
 * Sebelumnya aksi seperti export hanya menulis ke console. Di build
 * terpaket console tidak terlihat, jadi export yang berhasil dan yang
 * gagal tampak identik; user menekan tombol lagi atau mengira sudah ada
 * file yang sebenarnya tidak pernah ditulis. `alert()` di sidebar memang
 * terlihat, tapi ia memblokir seluruh window dan tidak bisa di-dismiss
 * selain dengan klik OK.
 *
 * Store ini sengaja kecil dan tanpa dependensi: satu daftar, satu timer
 * per toast. Toast tidak pernah menahan aksi — yang penting pesannya
 * sempat terbaca.
 */

import { create } from "zustand";

export type ToastKind = "info" | "success" | "error";

export interface Toast {
  id: string;
  kind: ToastKind;
  message: string;
  /** Path/berkas yang dihasilkan, bila ada — ditampilkan sebagai detail mono. */
  detail?: string;
}

interface ToastState {
  toasts: Toast[];
  push: (kind: ToastKind, message: string, detail?: string) => string;
  dismiss: (id: string) => void;
  clear: () => void;
}

/** Lama toast tampil. Error lebih lama: user perlu waktu membacanya. */
const LIFETIME_MS: Record<ToastKind, number> = {
  success: 5000,
  info: 5000,
  error: 9000,
};

let seq = 0;
const timers = new Map<string, ReturnType<typeof setTimeout>>();

export const useToastStore = create<ToastState>((set, get) => ({
  toasts: [],

  push: (kind, message, detail) => {
    const id = `toast_${++seq}`;
    // Maksimal tiga toast: antrean panjang menutupi UI dan pesan lama
    // sudah tidak relevan saat yang baru muncul.
    const kept = get().toasts.slice(-2);
    set({ toasts: [...kept, { id, kind, message, detail }] });

    const timer = setTimeout(() => get().dismiss(id), LIFETIME_MS[kind]);
    timers.set(id, timer);
    return id;
  },

  dismiss: (id) => {
    const timer = timers.get(id);
    if (timer) {
      clearTimeout(timer);
      timers.delete(id);
    }
    set((state) => ({ toasts: state.toasts.filter((t) => t.id !== id) }));
  },

  clear: () => {
    for (const timer of timers.values()) clearTimeout(timer);
    timers.clear();
    set({ toasts: [] });
  },
}));

/** Bentuk ringkas untuk pemanggil: `toast.success("…")`. */
export const toast = {
  info: (message: string, detail?: string) =>
    useToastStore.getState().push("info", message, detail),
  success: (message: string, detail?: string) =>
    useToastStore.getState().push("success", message, detail),
  error: (message: string, detail?: string) =>
    useToastStore.getState().push("error", message, detail),
};

/**
 * errorText merapikan error binding menjadi kalimat yang bisa dibaca.
 * Wails membungkus error Go dengan prefix "Error: "; pesan Go sendiri
 * sudah cukup jelas untuk user, jadi prefix itu dibuang.
 */
export function errorText(err: unknown): string {
  const raw = err instanceof Error ? err.message : String(err);
  return raw.replace(/^Error:\s*/, "").trim() || "Unknown error";
}
