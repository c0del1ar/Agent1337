import type { Theme } from "../../lib/wails";
import { ArrowLeftIcon, MoonIcon, SlidersIcon, SunIcon } from "../icons";

export interface SettingsHeaderProps {
  theme: Theme;
  onClose: () => void;
  onToggleTheme: () => void;
}

export function SettingsHeader({ theme, onClose, onToggleTheme }: SettingsHeaderProps) {
  return (
    <header className="settings-page-header">
      <div className="settings-page-header-left">
        <button
          type="button"
          className="settings-back-btn"
          onClick={onClose}
          title="Back to workspace (Esc)"
          aria-keyshortcuts="Escape"
        >
          <ArrowLeftIcon size={16} />
          <span>Back to workspace</span>
        </button>
        <kbd className="settings-back-kbd mono" aria-hidden="true">Esc</kbd>
        <div className="settings-page-title-group">
          <SlidersIcon size={16} />
          <span className="settings-page-title">Settings</span>
        </div>
      </div>

      <div className="settings-page-header-right">
        <button
          type="button"
          className="btn btn--ghost"
          onClick={onToggleTheme}
          title={`Switch to ${theme === "dark" ? "light" : "dark"} theme`}
        >
          {theme === "dark" ? <SunIcon size={14} /> : <MoonIcon size={14} />}
          <span>{theme === "dark" ? "Light theme" : "Dark theme"}</span>
        </button>
      </div>
    </header>
  );
}
