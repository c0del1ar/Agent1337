import { isMacPlatform } from "../lib/platform";

export interface WhichKeyBarProps {
  visible: boolean;
}

const HINTS = [
  { key: "P", label: "Palette" },
  { key: "1..3", label: "Workspaces" },
  { key: ";", label: "Tile focus" },
  { key: "W", label: "Solo" },
  { key: "G", label: "Approvals" },
  { key: "I", label: "Composer" },
  { key: "N", label: "New chat" },
  { key: "⇧N", label: "Private chat" },
  { key: "B", label: "Sidebar" },
  { key: "+/-", label: "Font size" },
  { key: "/", label: "Cheatsheet" },
];

export function WhichKeyBar({ visible }: WhichKeyBarProps) {
  if (!visible) return null;

  return (
    <div
      className="which-key-bar"
      role="tooltip"
      aria-label="Ctrl keyboard continuations"
    >
      <span style={{ fontWeight: 700, color: "var(--accent)", marginRight: 4 }}>
        {isMacPlatform() ? "⌘" : "Ctrl +"}
      </span>
      {HINTS.map((h, i) => (
        <span key={h.key} className="which-key-item">
          <kbd className="which-key-kbd mono">{h.key}</kbd>
          <span>{h.label}</span>
          {i < HINTS.length - 1 && <span style={{ opacity: 0.3, marginLeft: 4 }}>·</span>}
        </span>
      ))}
    </div>
  );
}
