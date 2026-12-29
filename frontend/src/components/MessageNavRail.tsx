import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from "react";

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
  onJump?: () => void;
}

/**
 * Di bawah jumlah ini rail hanya jadi noise: percakapan pendek sudah
 * terlihat seluruhnya, dan tanda yang menunjuk ke pesan yang sama-sama
 * ada di layar tidak menolong siapa pun.
 */
const MIN_ITEMS = 2;

/**
 * Conversation shortcuts in a disclosure beside the reading area. The
 * current item follows scroll position and each item jumps to its message.
 */
export function MessageNavRail({ items, scrollRef, anchors, onJump }: MessageNavRailProps) {
  const [active, setActive] = useState(0);
  const [open, setOpen] = useState(false);
  const toggle = useRef<HTMLButtonElement>(null);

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

  const jumpTo = useCallback(
    (item: MessageNavItem, index: number) => {
      const container = scrollRef.current;
      const el = anchors.current?.get(item.key);
      if (!container || !el) return;
      onJump?.();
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
    [scrollRef, anchors, onJump],
  );

  const marks = useMemo(
    () =>
      items.map((item, i) => (
        <button
          key={item.key}
          type="button"
          className="chat-nav-mark"
          onClick={() => { jumpTo(item, i); setOpen(false); toggle.current?.focus(); }}
          title={item.text || "Jump to message"}
          aria-label={`Jump to message ${i + 1}: ${item.text || "attachment"}`}
          aria-current={i === active ? "true" : undefined}
        >
          <span className="chat-history-item">{item.text || "Attachment"}</span>
        </button>
      )),
    [items, active, jumpTo],
  );

  if (!visible) return null;

  return (
    <nav className="chat-history" aria-label="Message history" onKeyDown={(event) => {
      if (event.key !== "Escape" || !open) return;
      event.preventDefault();
      event.stopPropagation();
      setOpen(false);
      toggle.current?.focus();
    }} onBlur={(event) => {
      if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false);
    }}>
      <button type="button" ref={toggle} aria-expanded={open} onClick={() => setOpen((value) => !value)}>
        History
      </button>
      {open && <div className="chat-history-list">{marks}</div>}
    </nav>
  );
}
