import { useEffect, useId, useRef, type ReactNode } from "react";
import { useFocusTrap } from "../../lib/focusTrap";

interface Props {
  label: string;
  title: string;
  children: ReactNode;
  confirmLabel: string;
  cancelLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
  busy?: boolean;
  confirmDisabled?: boolean;
  destructive?: boolean;
}

export function SettingsConfirmation({
  label,
  title,
  children,
  confirmLabel,
  cancelLabel = "Cancel",
  onConfirm,
  onCancel,
  busy,
  confirmDisabled,
  destructive,
}: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const descriptionId = useId();
  useFocusTrap(ref, true);

  useEffect(() => {
    const workspace = ref.current?.closest<HTMLElement>(".settings-page");
    return () => {
      // Some confirmation flows replace their initiating control. Allow the
      // next view to focus first, then fall back to the selected connection.
      queueMicrotask(() => {
        if (!workspace?.isConnected || document.activeElement !== document.body) return;
        const fallback =
          workspace.querySelector<HTMLElement>(".runtime-list button[aria-current]:enabled") ??
          workspace.querySelector<HTMLElement>(".settings-nav-item[aria-current]");
        fallback?.focus();
      });
    };
  }, []);

  return (
    <div className="settings-confirm-layer">
      <div
        className="provider-confirm"
        ref={ref}
        tabIndex={-1}
        role="alertdialog"
        aria-modal="true"
        aria-label={label}
        aria-describedby={descriptionId}
        aria-busy={busy || undefined}
        onKeyDown={(event) => {
          if (event.key !== "Escape") return;
          event.preventDefault();
          event.stopPropagation();
          if (!busy) onCancel();
        }}
      >
        <div className="provider-confirm-title">{title}</div>
        <p className="provider-confirm-text" id={descriptionId}>
          {children}
        </p>
        <div className="provider-confirm-actions">
          <button type="button" className="btn btn--ghost" disabled={busy} onClick={onCancel}>
            {cancelLabel}
          </button>
          <button
            type="button"
            className={destructive ? "btn btn--danger" : "btn btn--primary"}
            disabled={busy || confirmDisabled}
            onClick={onConfirm}
          >
            {confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
