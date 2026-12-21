import { useCallback, useEffect, useMemo, useState, type RefObject } from "react";

export interface MessageNavItem {
  /** Kunci stabil yang sama dengan kunci render pesan di timeline. */
  key: string;
  /** Cuplikan teks pesan — dipakai sebagai tooltip tiap tanda. */
  text: string;
}

interface MessageNavRailProps {
  items: MessageNavItem[];
  /** Container yang benar-benar di-scroll (.chat-scroll). */
  scrollRef: RefObject<HTMLDivElement | null>;
  /** Peta kunci pesan → elemen anchor di timeline. */
  anchors: RefObject<Map<string, HTMLElement>>;
}

/**
 * Di bawah jumlah ini rail hanya jadi noise: percakapan pendek sudah
 * terlihat seluruhnya, dan tanda yang menunjuk ke pesan yang sama-sama
 * ada di layar tidak menolong siapa pun.
 */
const MIN_ITEMS = 2;

/**
 * Di bawah lebar ini rail disembunyikan: ia mengambang di tepi kanan,
 * dan pada tile chat yang sempit tanda-tandanya akan menimpa teks.
 * Ambangnya di bawah lebar tile split-view (sekitar 560px) supaya rail
 * tetap ada di sana — konten chat di tile itu masih menyisakan gutter.
 */
const MIN_WIDTH = 460;

/**
 * MessageNavRail — peta riwayat percakapan yang mengambang di tepi kanan:
 * satu tanda putus-putus per pesan user. Klik tanda untuk melompat ke
 * pesan itu; tanda yang menyala mengikuti posisi scroll saat ini.
 *
 * Markup-nya nav + button (bukan div ber-onClick), jadi bisa dicapai
 * keyboard dan dibacakan screen reader sebagai daftar lompatan.
 */
export function MessageNavRail({ items, scrollRef, anchors }: MessageNavRailProps) {
  const [active, setActive] = useState(0);
  const [tooNarrow, setTooNarrow] = useState(false);

  const visible = items.length >= MIN_ITEMS;

  // Posisi aktif = pesan user terakhir yang judulnya sudah melewati tepi
  // atas viewport. Perhitungannya dari getBoundingClientRect, bukan
  // offsetTop: anchor bisa berada di bawah induk berposisi lain, dan
  // offsetTop akan menunjuk ke offsetParent yang salah.
  const syncActive = useCallback(() => {
    const container = scrollRef.current;
    if (!container) return;
    const top = container.getBoundingClientRect().top + 32;
    let next = 0;
    items.forEach((item, i) => {
      const el = anchors.current?.get(item.key);
      if (el && el.getBoundingClientRect().top <= top) next = i;
    });
    setActive(next);
  }, [items, scrollRef, anchors]);

  useEffect(() => {
    if (!visible) return;
    const container = scrollRef.current;
    if (!container) return;
    syncActive();
    container.addEventListener("scroll", syncActive, { passive: true });
    return () => container.removeEventListener("scroll", syncActive);
  }, [visible, syncActive, scrollRef]);

  // Lebar diukur dari container, bukan viewport: tile chat bisa jauh
  // lebih sempit dari jendela (split view) atau lebih lebar (solo).
  useEffect(() => {
    if (!visible) return;
    const container = scrollRef.current;
    if (!container || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver((entries) => {
      const w = entries[0]?.contentRect.width ?? 0;
      setTooNarrow(w > 0 && w < MIN_WIDTH);
    });
    ro.observe(container);
    return () => ro.disconnect();
  }, [visible, scrollRef]);

  const jumpTo = useCallback(
    (item: MessageNavItem, index: number) => {
      const container = scrollRef.current;
      const el = anchors.current?.get(item.key);
      if (!container || !el) return;
      setActive(index);
      // Judul pesan diletakkan sedikit di bawah tepi atas, bukan tepat di
      // tepi — pesan yang menempel di border terbaca seperti terpotong.
      const offset =
        el.getBoundingClientRect().top - container.getBoundingClientRect().top + container.scrollTop - 12;
      const reduceMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
      if (typeof container.scrollTo === "function") {
        container.scrollTo({ top: Math.max(0, offset), behavior: reduceMotion ? "auto" : "smooth" });
      } else {
        container.scrollTop = Math.max(0, offset);
      }
    },
    [scrollRef, anchors],
  );

  const marks = useMemo(
    () =>
      items.map((item, i) => (
        <button
          key={item.key}
          type="button"
          className={`chat-nav-mark ${i === active ? "chat-nav-mark--active" : ""}`}
          onClick={() => jumpTo(item, i)}
          title={item.text || "Jump to message"}
          aria-label={`Jump to message ${i + 1}: ${item.text || "attachment"}`}
          aria-current={i === active ? "true" : undefined}
        >
          <span className="chat-nav-mark-bar" aria-hidden="true" />
        </button>
      )),
    [items, active, jumpTo],
  );

  if (!visible || tooNarrow) return null;

  return (
    <nav className="chat-nav-rail" aria-label={`Message history — ${items.length} messages`}>
      <span className="chat-nav-count mono" aria-hidden="true">{items.length}</span>
      {marks}
    </nav>
  );
}
