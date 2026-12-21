import { useRef } from "react";
import { KeyboardIcon, XIcon } from "./icons";
import { useFocusTrap } from "../lib/focusTrap";

export interface ShortcutsModalProps {
  open: boolean;
  onClose: () => void;
}

interface ShortcutItem {
  keys: string[];
  desc: string;
}

interface ShortcutCategory {
  title: string;
  items: ShortcutItem[];
}

const SHORTCUT_CATEGORIES: ShortcutCategory[] = [
  {
    title: "Compositor & Tiles (Hyprland-first)",
    items: [
      { keys: ["Ctrl/⌘", "P"], desc: "Command palette as launcher (primary navigation)" },
      { keys: ["Ctrl/⌘", "1..3"], desc: "Workspaces (1: Chat Solo, 2: Split, 3: Tasks Solo)" },
      { keys: ["Ctrl/⌘", ";"], desc: "Move focus between tiles (Chat ↔ Tasks)" },
      { keys: ["Ctrl/⌘", "W"], desc: "Solo / restore focused tile over canvas" },
      { keys: ["Ctrl/⌘", "G"], desc: "Security approvals inbox (press 'a' approve, 'd' deny)" },
      { keys: ["Ctrl/⌘", "I"], desc: "Focus composer prompt from any tile" },
      { keys: ["Hold Ctrl"], desc: "Which-key hint bar showing quick continuations" },
    ],
  },
  {
    title: "Prompt & Chat",
    items: [
      { keys: ["Ctrl/⌘", "K"], desc: "Command palette (alternative)" },
      { keys: ["Ctrl/⌘", "N"], desc: "Start new conversation" },
      { keys: ["Ctrl/⌘", "Shift", "N"], desc: "Start new private session" },
      { keys: ["Enter"], desc: "Send message" },
      { keys: ["Shift", "Enter"], desc: "Insert new line in prompt" },
    ],
  },
  {
    title: "Sidebars & Windows",
    items: [
      { keys: ["Ctrl/⌘", "B"], desc: "Toggle left navigation sidebar (expand / collapse)" },
      { keys: ["Ctrl/⌘", "Shift", "T"], desc: "Toggle right task sidebar & agent tree" },
      { keys: ["Ctrl/⌘", "Shift", "S"], desc: "Toggle left navigation sidebar (alternative)" },
      { keys: ["Esc"], desc: "Close drawer/modal, blur input, or step back from a soloed workspace" },
    ],
  },
  {
    title: "Execution & Control",
    items: [
      { keys: ["Ctrl/⌘", "Shift", "C"], desc: "Cancel active or focused running task" },
      { keys: ["Ctrl/⌘", "Shift", "A"], desc: "ATT&CK coverage matrix for this conversation" },
    ],
  },
  {
    title: "General & Help",
    items: [
      { keys: ["Ctrl/⌘", "+"], desc: "Increase UI font size one step" },
      { keys: ["Ctrl/⌘", "-"], desc: "Decrease UI font size one step" },
      { keys: ["Ctrl/⌘", "0"], desc: "Reset UI font size to standard (100%)" },
      { keys: ["Ctrl/⌘", "/"], desc: "Open this keyboard shortcuts cheatsheet" },
      { keys: ["?"], desc: "Show shortcuts (when not typing)" },
    ],
  },
];

export function ShortcutsModal({ open, onClose }: ShortcutsModalProps) {
  const panelRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(panelRef, open);

  if (!open) return null;

  return (
    <div className="drawer-overlay" onClick={onClose}>
      <div
        ref={panelRef}
        className="shortcuts-modal"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label="Keyboard Shortcuts"
        tabIndex={-1}
      >
        <div className="drawer-head">
          <div className="drawer-title">
            <KeyboardIcon size={16} />
            <span className="drawer-name">Keyboard Shortcuts</span>
          </div>
          <button className="icon-btn" onClick={onClose} aria-label="Close shortcuts">
            <XIcon size={14} />
          </button>
        </div>

        <div className="shortcuts-body">
          {SHORTCUT_CATEGORIES.map((cat) => (
            <div key={cat.title} className="shortcuts-group">
              <div className="shortcuts-group-title">{cat.title}</div>
              <div className="shortcuts-list">
                {cat.items.map((item, idx) => (
                  <div key={idx} className="shortcut-row">
                    <span className="shortcut-desc">{item.desc}</span>
                    <span className="shortcut-keys">
                      {item.keys.map((k, kIdx) => (
                        <kbd key={kIdx} className="shortcut-kbd mono">
                          {k}
                        </kbd>
                      ))}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>

        <div className="shortcuts-footer">
          <span className="text-muted text-xs">
            Tip: Press <kbd className="shortcut-kbd mono">Esc</kbd> anytime to dismiss overlays.
          </span>
          <button type="button" className="btn btn--secondary" onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    </div>
  );
}
