/**
 * CommandPalette — Ctrl/Cmd+P / Ctrl/Cmd+K (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3).
 * Launcher: chats, tasks, actions, projects — fuzzy-scored. Primary navigation.
 */

import { Fragment, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  FileTextIcon,
  FolderIcon,
  HexagonIcon,
  PlugIcon,
  SearchIcon,
  XIcon,
} from "./icons";
import { useFocusTrap } from "../lib/focusTrap";

export type CommandSection = "Actions" | "Conversations" | "Projects" | "Tasks";
export type CategoryFilterId = "all" | "actions" | "chats" | "projects" | "tasks";

export interface Command {
  id: string;
  label: string;
  sublabel?: string;
  badge?: string;
  badgeClass?: string;
  hint?: string;
  icon?: ReactNode;
  section: CommandSection;
  keywords?: string[];
  run: () => void;
}

export interface CategoryTab {
  id: CategoryFilterId;
  label: string;
  section?: CommandSection;
}

export const CATEGORIES: CategoryTab[] = [
  { id: "all", label: "All" },
  { id: "actions", label: "Actions", section: "Actions" },
  { id: "chats", label: "Chats", section: "Conversations" },
  { id: "projects", label: "Projects", section: "Projects" },
  { id: "tasks", label: "Tasks", section: "Tasks" },
];

/**
 * Fuzzy score a target string against a query.
 * Returns score > 0 if match, or 0 if no match.
 */
export function fuzzyMatchScore(target: string, query: string): number {
  if (!target || !query) return 0;
  const t = target.toLowerCase();
  const q = query.toLowerCase();

  // 1. Exact match
  if (t === q) return 1000;

  // 2. Starts with query
  if (t.startsWith(q)) return 600 + (100 / (t.length || 1));

  // 3. Substring match
  const idx = t.indexOf(q);
  if (idx !== -1) {
    const isWordBoundary = idx === 0 || /[\s_\-:/.]/.test(t[idx - 1]);
    return (isWordBoundary ? 400 : 250) - idx * 2;
  }

  // 4. Subsequence / Acronym matching (e.g. "ws2" -> "Workspace 2: Split View")
  let qIdx = 0;
  let score = 0;
  let prevMatchIdx = -2;

  for (let i = 0; i < t.length && qIdx < q.length; i++) {
    if (t[i] === q[qIdx]) {
      score += 15;
      if (i === prevMatchIdx + 1) {
        score += 25; // consecutive match bonus
      }
      if (i === 0 || /[\s_\-:/.]/.test(t[i - 1])) {
        score += 35; // word boundary bonus
      }
      prevMatchIdx = i;
      qIdx++;
    }
  }

  if (qIdx === q.length) {
    return score;
  }

  return 0;
}

/**
 * Filter and fuzzy-rank commands by query and category filter.
 */
export function filterCommands(
  commands: Command[],
  query: string,
  categoryFilter: CategoryFilterId = "all"
): Command[] {
  let list = commands;
  if (categoryFilter !== "all") {
    const matchedCategory = CATEGORIES.find((c) => c.id === categoryFilter);
    if (matchedCategory?.section) {
      list = list.filter((c) => c.section === matchedCategory.section);
    }
  }

  const q = query.trim().toLowerCase();
  if (!q) return list;

  const scored: { cmd: Command; score: number }[] = [];

  for (const cmd of list) {
    let maxScore = 0;

    // Match label
    const labelScore = fuzzyMatchScore(cmd.label, q);
    if (labelScore > maxScore) maxScore = labelScore;

    // Match section name (supports "actions", "tasks", etc.)
    const sectionScore = fuzzyMatchScore(cmd.section, q);
    if (sectionScore > 0) {
      maxScore = Math.max(maxScore, sectionScore * 0.7);
    }

    // Match sublabel
    if (cmd.sublabel) {
      const subScore = fuzzyMatchScore(cmd.sublabel, q);
      if (subScore > 0) {
        maxScore = Math.max(maxScore, subScore * 0.85);
      }
    }

    // Match badge text (e.g. "running", "failed")
    if (cmd.badge) {
      const badgeScore = fuzzyMatchScore(cmd.badge, q);
      if (badgeScore > 0) {
        maxScore = Math.max(maxScore, badgeScore * 0.8);
      }
    }

    // Match keywords
    if (cmd.keywords) {
      for (const kw of cmd.keywords) {
        const kwScore = fuzzyMatchScore(kw, q);
        if (kwScore > 0) {
          maxScore = Math.max(maxScore, kwScore * 0.9);
        }
      }
    }

    if (maxScore > 0) {
      scored.push({ cmd, score: maxScore });
    }
  }

  scored.sort((a, b) => b.score - a.score);
  return scored.map((s) => s.cmd);
}

function getSectionIcon(section: CommandSection) {
  switch (section) {
    case "Actions":
      return <HexagonIcon size={14} className="palette-icon palette-icon--action" />;
    case "Conversations":
      return <FileTextIcon size={14} className="palette-icon palette-icon--chat" />;
    case "Projects":
      return <FolderIcon size={14} className="palette-icon palette-icon--project" />;
    case "Tasks":
      return <PlugIcon size={14} className="palette-icon palette-icon--task" />;
  }
}

interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  commands: Command[];
}

export function CommandPalette({ open, onClose, commands }: CommandPaletteProps) {
  const [query, setQuery] = useState("");
  const [categoryFilter, setCategoryFilter] = useState<CategoryFilterId>("all");
  const [index, setIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  // Palette modal: Tab tidak boleh bocor ke workspace di belakang overlay.
  // Handler Tab milik input (pindah kategori) memanggil preventDefault,
  // dan trap menghormatinya.
  useFocusTrap(panelRef, open);

  const filtered = useMemo(
    () => filterCommands(commands, query, categoryFilter),
    [commands, query, categoryFilter]
  );

  // Compute counts per category tab for the current query
  const counts = useMemo(() => {
    const res: Record<CategoryFilterId, number> = {
      all: 0,
      actions: 0,
      chats: 0,
      projects: 0,
      tasks: 0,
    };
    for (const cat of CATEGORIES) {
      res[cat.id] = filterCommands(commands, query, cat.id).length;
    }
    return res;
  }, [commands, query]);

  // Reset when opened
  useEffect(() => {
    if (open) {
      setQuery("");
      setCategoryFilter("all");
      setIndex(0);
      requestAnimationFrame(() => inputRef.current?.focus());
    }
  }, [open]);

  // Keep active item in view
  useEffect(() => {
    const el = listRef.current?.children[index] as HTMLElement | undefined;
    if (typeof el?.scrollIntoView === "function") {
      el.scrollIntoView({ block: "nearest" });
    }
  }, [index]);

  if (!open) return null;

  const runAt = (i: number) => {
    const cmd = filtered[i];
    if (!cmd) return;
    onClose();
    cmd.run();
  };

  const cycleCategory = (direction: 1 | -1) => {
    const ids: CategoryFilterId[] = ["all", "actions", "chats", "projects", "tasks"];
    const curIdx = ids.indexOf(categoryFilter);
    const nextIdx = (curIdx + direction + ids.length) % ids.length;
    setCategoryFilter(ids[nextIdx]);
    setIndex(0);
  };

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setIndex((i) => Math.min(i + 1, filtered.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setIndex((i) => Math.max(i - 1, 0));
    } else if (e.key === "Tab") {
      e.preventDefault();
      cycleCategory(e.shiftKey ? -1 : 1);
    } else if (e.key === "Enter") {
      e.preventDefault();
      runAt(index);
    }
  };

  let lastSection = "";

  return (
    <div className="palette-overlay" onMouseDown={onClose}>
      <div
        ref={panelRef}
        className="palette"
        role="dialog"
        aria-modal="true"
        aria-label="Command launcher"
        tabIndex={-1}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="palette-header">
          <div className="palette-input-wrap">
            <SearchIcon size={16} className="palette-search-icon" />
            <input
              ref={inputRef}
              className="palette-input"
              placeholder="Search actions, chats, projects, tasks… (Tab to filter)"
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setIndex(0);
              }}
              onKeyDown={onKey}
              aria-label="Search launcher"
            />
            {query && (
              <button
                type="button"
                className="palette-clear-btn"
                onClick={() => {
                  setQuery("");
                  setIndex(0);
                  inputRef.current?.focus();
                }}
                aria-label="Clear query"
              >
                <XIcon size={14} />
              </button>
            )}
          </div>

          <div className="palette-tabs" role="tablist" aria-label="Category filters">
            {CATEGORIES.map((cat) => {
              const count = counts[cat.id];
              return (
                <button
                  key={cat.id}
                  type="button"
                  role="tab"
                  aria-selected={categoryFilter === cat.id}
                  className={`palette-tab ${categoryFilter === cat.id ? "is-active" : ""}`}
                  onClick={() => {
                    setCategoryFilter(cat.id);
                    setIndex(0);
                    inputRef.current?.focus();
                  }}
                >
                  <span>{cat.label}</span>
                  {count > 0 && <span className="palette-tab-count mono">{count}</span>}
                </button>
              );
            })}
          </div>
        </div>

        <ul className="palette-list" ref={listRef} role="listbox">
          {filtered.length === 0 && (
            <li className="palette-empty" role="status">
              <span>No matching results for &ldquo;{query}&rdquo;</span>
              {categoryFilter !== "all" && (
                <button
                  type="button"
                  className="palette-reset-filter"
                  onClick={() => setCategoryFilter("all")}
                >
                  Show in All categories
                </button>
              )}
            </li>
          )}
          {filtered.map((c, i) => {
            const showHeader = categoryFilter === "all" && c.section !== lastSection;
            const header = showHeader ? (
              <li key={`sec-${c.section}`} className="palette-section" aria-hidden="true">
                {c.section}
              </li>
            ) : null;
            if (showHeader) {
              lastSection = c.section;
            }

            return (
              <FragmentRow key={c.id} header={header}>
                <button
                  className={`palette-item ${i === index ? "is-active" : ""}`}
                  onMouseEnter={() => setIndex(i)}
                  onClick={() => runAt(i)}
                  role="option"
                  aria-selected={i === index}
                >
                  <span className="palette-item-icon" aria-hidden="true">
                    {c.icon || getSectionIcon(c.section)}
                  </span>
                  <div className="palette-item-content">
                    <div className="palette-item-main">
                      <span className="palette-label">{c.label}</span>
                      {c.badge && (
                        <span className={`pill ${c.badgeClass || "pill--muted"} mono palette-badge`}>
                          {c.badge}
                        </span>
                      )}
                    </div>
                    {c.sublabel && (
                      <span className="palette-sublabel mono">{c.sublabel}</span>
                    )}
                  </div>
                  {c.hint && <kbd className="palette-hint mono">{c.hint}</kbd>}
                </button>
              </FragmentRow>
            );
          })}
        </ul>

        <div className="palette-footer" aria-hidden="true">
          <span><kbd className="mono">↑</kbd><kbd className="mono">↓</kbd> navigate</span>
          <span><kbd className="mono">Enter</kbd> open</span>
          <span><kbd className="mono">Tab</kbd> cycle filters</span>
          <span><kbd className="mono">Esc</kbd> close</span>
          <span className="palette-footer-brand">
            <span className="palette-footer-mark" />
            {filtered.length} result{filtered.length === 1 ? "" : "s"}
          </span>
        </div>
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
