/**
 * CommandPalette — Ctrl/Cmd+K (PLAN/05 §6, backlog PLAN/08): satu
 * permukaan untuk aksi aplikasi dan perpindahan percakapan. Tanpa
 * dependensi eksternal: input + daftar terfilter + navigasi keyboard.
 */

import { Fragment, useEffect, useMemo, useRef, useState } from "react";

export interface Command {
  id: string;
  label: string;
  /** Pintasan keyboard bila ada (ditampilkan di kanan). */
  hint?: string;
  section: "Actions" | "Conversations";
  run: () => void;
}

/** Filter murni — dipisah agar bisa diuji tanpa render. */
export function filterCommands(commands: Command[], query: string): Command[] {
  const q = query.trim().toLowerCase();
  if (!q) return commands;
  return commands.filter(
    (c) =>
      c.label.toLowerCase().includes(q) || c.section.toLowerCase().includes(q),
  );
}

interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  commands: Command[];
}

export function CommandPalette({ open, onClose, commands }: CommandPaletteProps) {
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLUListElement>(null);

  const filtered = useMemo(() => filterCommands(commands, query), [commands, query]);

  // Reset tiap kali dibuka/diketik; fokuskan input.
  useEffect(() => {
    if (open) {
      setQuery("");
      setIndex(0);
      // Setelah mount transisi: input wajib fokus untuk mengetik.
      requestAnimationFrame(() => inputRef.current?.focus());
    }
  }, [open]);

  // Jaga item terpilih tetap terlihat.
  useEffect(() => {
    const el = listRef.current?.children[index] as HTMLElement | undefined;
    el?.scrollIntoView({ block: "nearest" });
  }, [index]);

  if (!open) return null;

  const runAt = (i: number) => {
    const cmd = filtered[i];
    if (!cmd) return;
    onClose();
    cmd.run();
  };

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setIndex((i) => Math.min(i + 1, filtered.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setIndex((i) => Math.max(i - 1, 0));
    } else if (e.key === "Enter") {
      e.preventDefault();
      runAt(index);
    }
    // Escape ditangani hierarki global di App (palette paling atas).
  };

  let lastSection = "";
  return (
    <div className="palette-overlay" onMouseDown={onClose}>
      <div
        className="palette"
        role="dialog"
        aria-modal="true"
        aria-label="Command palette"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <input
          ref={inputRef}
          className="palette-input"
          placeholder="Type a command or search…"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setIndex(0);
          }}
          onKeyDown={onKey}
          aria-label="Search commands"
        />
        <ul className="palette-list" ref={listRef}>
          {filtered.length === 0 && <li className="palette-empty">No matching commands</li>}
          {filtered.map((c, i) => {
            const header =
              c.section !== lastSection ? (
                <li key={`sec-${c.section}`} className="palette-section" aria-hidden="true">
                  {c.section}
                </li>
              ) : null;
            lastSection = c.section;
            return (
              <FragmentRow key={c.id} header={header}>
                <button
                  className={`palette-item ${i === index ? "is-active" : ""}`}
                  onMouseEnter={() => setIndex(i)}
                  onClick={() => runAt(i)}
                  role="option"
                  aria-selected={i === index}
                >
                  <span className="palette-label">{c.label}</span>
                  {c.hint && <kbd className="palette-hint">{c.hint}</kbd>}
                </button>
              </FragmentRow>
            );
          })}
        </ul>
      </div>
    </div>
  );
}

function FragmentRow({
  header,
  children,
}: {
  header: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <Fragment>
      {header}
      <li>{children}</li>
    </Fragment>
  );
}
