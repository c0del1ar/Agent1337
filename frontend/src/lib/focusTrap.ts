/**
 * Focus trap untuk overlay (drawer, modal, palette).
 *
 * Overlay yang terlihat seperti modal tapi tidak menahan fokus membuat
 * keyboard user bisa men-Tab ke UI di belakangnya — mereka lalu menekan
 * Enter pada tombol yang tidak terlihat. Trap ini menjaga tiga hal:
 *
 * 1. fokus masuk ke overlay saat dibuka,
 * 2. Tab/Shift+Tab berputar di dalam overlay,
 * 3. fokus kembali ke elemen asal saat overlay ditutup.
 *
 * Overlay bisa bertumpuk (palette di atas drawer, misalnya). Karena itu
 * trap disimpan sebagai stack: hanya trap teratas yang menangani Tab,
 * sehingga Tab tidak melompat ke overlay yang tertutup.
 */

import { useEffect, type RefObject } from "react";

const FOCUSABLE_SELECTOR = [
  "a[href]",
  "details > summary:first-of-type",
  "button:not([disabled])",
  "input:not([disabled])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  '[tabindex]:not([tabindex="-1"])',
].join(",");

/** Trap yang sedang aktif, urut pembukaan. Entri terakhir = teratas. */
const trapStack: RefObject<HTMLElement | null>[] = [];

/** Daftar elemen yang bisa difokus di dalam root, urut DOM. */
export function focusableWithin(root: HTMLElement | null): HTMLElement[] {
  if (!root) return [];
  return Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR)).filter((el) => {
    if (el.getAttribute("tabindex") === "-1" || el.matches(":disabled, input[type=hidden]")) return false;
    if (el.closest('[hidden], [inert], [aria-hidden="true"]')) return false;
    for (let ancestor = el.parentElement; ancestor; ancestor = ancestor.parentElement) {
      if (
        ancestor.matches("details:not([open])") &&
        !ancestor.querySelector(":scope > summary")?.contains(el)
      ) {
        return false;
      }
    }
    return el.checkVisibility?.({ visibilityProperty: true }) ?? true;
  });
}

/**
 * useFocusTrap menahan fokus di dalam `ref` selama `active` benar.
 *
 * Fokus awal masuk ke kontainer overlay itu sendiri (yang diberi
 * tabIndex={-1}), bukan ke kontrol pertamanya: screen reader lalu
 * mengumumkan label dialog, dan urutan baca dimulai dari judul — bukan
 * dari tombol Close.
 *
 * Listener dipasang di fase bubble dan menghormati `defaultPrevented`:
 * komponen yang sudah menangani Tab sendiri (palette memakai Tab untuk
 * berpindah kategori) tetap menang.
 */
export function useFocusTrap(ref: RefObject<HTMLElement | null>, active: boolean): void {
  useEffect(() => {
    if (!active) return;
    const root = ref.current;
    if (!root) return;

    const previouslyFocused = document.activeElement instanceof HTMLElement ? document.activeElement : null;

    trapStack.push(ref);
    if (!root.contains(document.activeElement)) {
      // Kontainer overlay (tabIndex=-1) yang difokus, bukan kontrol
      // pertama: screen reader lalu mengumumkan label dialog dan
      // pembacaan dimulai dari judul, bukan dari tombol Close.
      if (root.tabIndex === -1) {
        root.focus();
      } else {
        (focusableWithin(root)[0] ?? root).focus();
      }
    }

    const onKeyDown = (e: KeyboardEvent) => {
      // With a Linux screen reader active, WebKitGTK can report Shift+Tab
      // as Unidentified while preserving its physical Tab code.
      const isTab = e.key === "Tab" || (e.key === "Unidentified" && e.code === "Tab");
      if (!isTab || e.defaultPrevented) return;
      if (trapStack[trapStack.length - 1] !== ref) return;

      const items = focusableWithin(root);
      if (items.length === 0) {
        e.preventDefault();
        root.focus();
        return;
      }
      const first = items[0];
      const last = items[items.length - 1];
      const current = document.activeElement;

      // Fokus di kontainer (atau sudah keluar dari overlay): arahkan ke
      // ujung yang sesuai arah Tab. Tanpa ini Shift+Tab dari kontainer
      // berjalan mundur keluar overlay.
      if (current === root || !root.contains(current)) {
        e.preventDefault();
        (e.shiftKey ? last : first).focus();
        return;
      }
      if (e.shiftKey && current === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && current === last) {
        e.preventDefault();
        first.focus();
      }
    };

    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      const i = trapStack.indexOf(ref);
      if (i !== -1) trapStack.splice(i, 1);
      // Elemen asal bisa sudah dilepas dari DOM kalau overlay ditutup
      // dengan mengganti seluruh layar; memanggil focus() pada node
      // seperti itu tidak berbahaya, hanya tidak berpengaruh.
      previouslyFocused?.focus();
    };
  }, [active, ref]);
}
