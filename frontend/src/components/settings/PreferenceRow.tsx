import { useId, type ReactNode } from "react";

interface Props {
  title: string;
  label?: string;
  children: ReactNode;
  checked: boolean;
  disabled?: boolean;
  onToggle: () => void;
}

export function PreferenceRow({ title, label, children, checked, disabled, onToggle }: Props) {
  const descriptionId = useId();
  return (
    <div className="settings-row">
      <div className="settings-row-text">
        <div className="settings-row-title">{title}</div>
        <div className="settings-row-desc" id={descriptionId}>
          {children}
        </div>
      </div>
      <div className="settings-switch-group">
        <span className={`settings-switch-state ${checked ? "is-on" : "is-off"}`}>
          {checked ? "On" : "Off"}
        </span>
        <button
          type="button"
          role="switch"
          aria-checked={checked}
          className="settings-switch"
          aria-label={label ?? title}
          aria-describedby={descriptionId}
          disabled={disabled}
          onClick={onToggle}
        >
          <span className="settings-switch-track">
            <span className="settings-switch-thumb" />
          </span>
        </button>
      </div>
    </div>
  );
}
