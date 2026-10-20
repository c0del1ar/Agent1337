/**
 * useDocumentVisible — melaporkan apakah jendela sedang terlihat.
 *
 * Beberapa komponen menjalankan ticker 1 Hz (durasi task, elapsed timer,
 * poll log) yang hanya berguna kalau ada yang melihatnya. Saat jendela
 * di-minimize atau aplikasi di latar belakang, ticker itu tetap membangunkan
 * main thread tiap detik dan menahan baterai tanpa manfaat.
 *
 * Nilai kembali berubah ke true saat jendela kembali tampil, sehingga effect
 * pemanggil jalan ulang dan menyegarkan angka yang tertinggal — bukan
 * menampilkan nilai basi sampai tick berikutnya.
 */

import { useEffect, useState } from "react";

function currentlyVisible(): boolean {
  if (typeof document === "undefined") return true;
  return document.visibilityState !== "hidden";
}

export function useDocumentVisible(): boolean {
  const [visible, setVisible] = useState(currentlyVisible);

  useEffect(() => {
    if (typeof document === "undefined") return;
    const onChange = () => setVisible(currentlyVisible());
    document.addEventListener("visibilitychange", onChange);
    return () => document.removeEventListener("visibilitychange", onChange);
  }, []);

  return visible;
}
