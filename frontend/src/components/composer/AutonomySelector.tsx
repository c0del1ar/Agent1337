import {
  useState,
  useRef,
  useEffect,
  type ReactNode,
  type KeyboardEvent as ReactKeyboardEvent,
} from "react";
import type { AgentMode } from "../../lib/wails";
import {
  AlertTriangleIcon,
  CheckIcon,
  ChevronDownIcon,
  FileTextIcon,
  LockIcon,
  PlayIcon,
  ShieldIcon,
} from "../icons";

export interface AutonomySelectorProps {
  mode: AgentMode;
  onSelectMode: (mode: AgentMode) => void;
  disabled?: boolean;
}

export const MODE_LABELS: Record<AgentMode, string> = {
  plan: "Plan",
  cautious: "Cautious",
  standard: "Standard",
  full: "Full Access",
};

export const MODE_HINTS: Record<AgentMode, string> = {
  plan: "Drafts a plan only — nothing executes",
  cautious: "Every execution asks for approval first",
  standard: "High-risk commands ask for approval",
  full: "All gates bypassed — the audit trail still records everything",
};

export const MODE_ICONS: Record<AgentMode, ReactNode> = {
  plan: <FileTextIcon size={15} />,
  cautious: <LockIcon size={15} />,
  standard: <ShieldIcon size={15} />,
  full: <PlayIcon size={15} />,
};

export function AutonomySelector({ mode, onSelectMode, disabled }: AutonomySelectorProps) {
  const [modeMenuOpen, setModeMenuOpen] = useState(false);
  const [confirmFull, setConfirmFull] = useState(false);
  const modeSelectRef = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const confirmButton = useRef<HTMLButtonElement>(null);
  const fullItem = useRef<HTMLButtonElement>(null);

  // Click outside and Escape handler for mode select menu
  useEffect(() => {
    if (!modeMenuOpen) return;
    const first = modeSelectRef.current?.querySelector<HTMLButtonElement>('[aria-checked="true"]');
    first?.focus();
    const handleClickOutside = (e: Event) => {
      if (modeSelectRef.current && !modeSelectRef.current.contains(e.target as Node)) {
        setModeMenuOpen(false);
        setConfirmFull(false);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        trigger.current?.focus();
        setModeMenuOpen(false);
        setConfirmFull(false);
      }
    };
    window.addEventListener("mousedown", handleClickOutside);
    document.addEventListener("focusin", handleClickOutside);
    window.addEventListener("keydown", handleKeyDown, true);
    return () => {
      window.removeEventListener("mousedown", handleClickOutside);
      document.removeEventListener("focusin", handleClickOutside);
      window.removeEventListener("keydown", handleKeyDown, true);
    };
  }, [modeMenuOpen]);

  useEffect(() => {
    if (confirmFull) confirmButton.current?.focus();
  }, [confirmFull]);

  useEffect(() => {
    if (!disabled) return;
    setModeMenuOpen(false);
    setConfirmFull(false);
  }, [disabled]);

  const applyMode = (next: AgentMode) => {
    if (disabled) return;
    setModeMenuOpen(false);
    setConfirmFull(false);
    trigger.current?.focus();
    onSelectMode(next);
  };

  const chooseMode = (m: AgentMode) => {
    if (disabled) return;
    if (m === "full" && !confirmFull) {
      setConfirmFull(true);
      return;
    }
    applyMode(m);
  };

  const onModeMenuKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    const items = Array.from(
      e.currentTarget.querySelectorAll<HTMLButtonElement>(".mode-item")
    );
    if (items.length === 0) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);

    if (e.key === "ArrowDown") {
      e.preventDefault();
      items[idx === -1 ? 0 : (idx + 1) % items.length].focus();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      items[idx === -1 ? items.length - 1 : (idx - 1 + items.length) % items.length].focus();
    } else if (e.key === "Home") {
      e.preventDefault();
      items[0].focus();
    } else if (e.key === "End") {
      e.preventDefault();
      items[items.length - 1].focus();
    }
  };

  return (
    <div className="mode-select" ref={modeSelectRef}>
      <button
        ref={trigger}
        type="button"
        className={"mode-trigger mode-trigger--" + mode + (modeMenuOpen ? " is-open" : "")}
        onClick={() => setModeMenuOpen((v) => !v)}
        disabled={disabled}
        title={"Approval mode: " + MODE_LABELS[mode] + " — " + MODE_HINTS[mode]}
        aria-label={"Agent mode: " + MODE_LABELS[mode]}
        aria-haspopup="menu"
        aria-expanded={modeMenuOpen}
      >
        <span className="mode-trigger-icon">{MODE_ICONS[mode]}</span>
        <span className="mode-trigger-label">{MODE_LABELS[mode]}</span>
        <ChevronDownIcon size={13} className="mode-trigger-chevron" />
      </button>
      {modeMenuOpen && !disabled && (
        <div
          className="mode-menu"
          role="menu"
          aria-label="Agent mode"
          onKeyDown={onModeMenuKeyDown}
        >
          <div className="mode-menu-header">
            <span className="mode-menu-title">Approval mode</span>
            <span className="mode-menu-sub">What the agent may do without asking</span>
          </div>
          <div className="mode-menu-list">
            {(Object.keys(MODE_LABELS) as AgentMode[]).map((m) => (
              <button
                key={m}
                ref={m === "full" ? fullItem : undefined}
                type="button"
                className={"mode-item " + (m === mode ? "is-active" : "")}
                role="menuitemradio"
                aria-checked={m === mode}
                onClick={() => chooseMode(m)}
              >
                <span className={"mode-item-icon mode-item-icon--" + m}>
                  {MODE_ICONS[m]}
                </span>
                <span className="mode-item-text">
                  <span className="mode-item-title">{MODE_LABELS[m]}</span>
                  <span className="mode-hint">{MODE_HINTS[m]}</span>
                </span>
                {m === mode && (
                  <span className="mode-item-check" aria-hidden="true">
                    <CheckIcon size={14} />
                  </span>
                )}
              </button>
            ))}
          </div>
          {confirmFull && (
            <div className="mode-confirm" role="alertdialog" aria-label="Confirm full access">
              <span className="mode-confirm-head">
                <AlertTriangleIcon size={14} />
                Full Access bypasses every gate
              </span>
              The agent may run anything — including destructive commands — without asking.
              The audit trail still records everything.
              <div className="mode-confirm-actions">
                <button
                  type="button"
                  className="btn btn--danger"
                  ref={confirmButton}
                  onClick={() => applyMode("full")}
                >
                  Confirm Full Access
                </button>
                <button
                  type="button"
                  className="btn btn--ghost"
                  onClick={() => { setConfirmFull(false); fullItem.current?.focus(); }}
                >
                  Cancel
                </button>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
