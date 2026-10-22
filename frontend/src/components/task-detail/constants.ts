import type { LogRow, ResultRow } from "../../lib/wails";

/**
 * Referensi kosong yang stabil.
 *
 * Selector zustand dipanggil di setiap render; `?? []` membuat array baru
 * setiap kali dan memaksa semua memo di bawahnya menghitung ulang. Satu
 * konstanta per tipe membuat "belum ada baris" menjadi nilai yang sama.
 */
export const EMPTY_LOGS: LogRow[] = [];
export const EMPTY_RESULTS: ResultRow[] = [];

/** Jumlah baris log yang dimuat saat drawer dibuka pertama kali. */
export const LOG_TAIL = 300;
