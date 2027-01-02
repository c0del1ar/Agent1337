import { useEffect, useRef, useState, type FormEvent } from "react";
import { createPortal } from "react-dom";
import { useFocusTrap } from "../lib/focusTrap";
import { notifyProjectsChanged } from "../lib/projectEvents";
import {
  workspaceAdd,
  workspaceCreate,
  type WorkspaceEntry,
} from "../lib/wails";
import { FolderIcon, PlusIcon, XIcon } from "./icons";

export interface CreateProjectModalProps {
  open: boolean;
  onClose: () => void;
  onCreated: (entry: WorkspaceEntry) => void;
}

/**
 * Beginner-friendly project creation. The default path asks only for a
 * name and delegates filesystem creation entirely to Phase 0's
 * WorkspaceCreate binding. Opening an existing folder remains available
 * as an explicit advanced action.
 */
export function CreateProjectModal({ open, onClose, onCreated }: CreateProjectModalProps) {
  const panelRef = useRef<HTMLDivElement | null>(null);
  const nameRef = useRef<HTMLInputElement>(null);
  const mountedRef = useRef(true);
  useFocusTrap(panelRef, open);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState<"create" | "open" | null>(null);
  const [error, setError] = useState("");
  const [showAdvanced, setShowAdvanced] = useState(false);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    if (!open) return;
    // Let the focus trap remember the trigger before focusing the field.
    nameRef.current?.focus();
    setName("");
    setBusy(null);
    setError("");
    setShowAdvanced(false);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, busy, onClose]);

  if (!open) return null;

  const create = async (e?: FormEvent) => {
    e?.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || busy) return;
    setBusy("create");
    setError("");
    try {
      const entry = await workspaceCreate(trimmed);
      if (!mountedRef.current) return;
      if (!entry) {
        setError("Project creation returned no entry.");
        return;
      }
      notifyProjectsChanged();
      onCreated(entry);
      onClose();
    } catch (err) {
      if (mountedRef.current) setError(String(err).replace(/^Error:\s*/, ""));
    } finally {
      if (mountedRef.current) setBusy(null);
    }
  };

  const openExisting = async () => {
    if (busy) return;
    setBusy("open");
    setError("");
    try {
      const entry = await workspaceAdd();
      if (!mountedRef.current || !entry) return; // cancelled OS dialog
      notifyProjectsChanged();
      onCreated(entry);
      onClose();
    } catch (err) {
      if (mountedRef.current) setError(String(err).replace(/^Error:\s*/, ""));
    } finally {
      if (mountedRef.current) setBusy(null);
    }
  };

  return createPortal(
    <div className="approval-modal-overlay" onClick={() => !busy && onClose()}>
      <div
        ref={panelRef}
        className="create-project-modal"
        role="dialog"
        aria-modal="true"
        aria-label="Create project"
        tabIndex={-1}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="create-project-head">
          <div className="create-project-title-wrap">
            <span className="create-project-icon" aria-hidden="true">
              <FolderIcon size={16} />
            </span>
            <div>
              <div className="create-project-title" role="heading" aria-level={2}>
                Create project
              </div>
              <div className="create-project-sub">
                Projects organize conversations, reports, and task artifacts.
              </div>
            </div>
          </div>
          <button
            type="button"
            className="icon-btn"
            onClick={onClose}
            disabled={busy !== null}
            aria-label="Close create project dialog"
            title="Close (Esc)"
          >
            <XIcon size={14} />
          </button>
        </div>

        <form className="create-project-body" onSubmit={(e) => void create(e)}>
          <label className="create-project-field">
            <span>Project name</span>
            <input
              className="input"
              ref={nameRef}
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. Acme Q4 engagement"
              maxLength={80}
              disabled={busy !== null}
              aria-label="Project name"
            />
          </label>
          <p className="create-project-note">
            A project is storage and organization — <strong>not an authorization boundary</strong>.
            Configure Authorized Scope separately; discovered assets are never automatically authorized.
          </p>
          {error && (
            <div className="create-project-error" role="alert">
              {error}
            </div>
          )}
          <div className="create-project-actions">
            <button type="button" className="btn btn--ghost" onClick={onClose} disabled={busy !== null}>
              Cancel
            </button>
            <button
              type="submit"
              className="btn btn--primary"
              disabled={!name.trim() || busy !== null}
            >
              <PlusIcon size={13} />
              {busy === "create" ? "Creating…" : "Create project"}
            </button>
          </div>
          <div className="create-project-advanced">
            <button
              type="button"
              className="create-project-advanced-toggle"
              onClick={() => setShowAdvanced((v) => !v)}
              aria-expanded={showAdvanced}
            >
              Advanced: open an existing project folder
            </button>
            {showAdvanced && (
              <div className="create-project-advanced-body">
                <p>
                  Choose a folder already on disk. Its files stay where they are; only project
                  metadata and workspace results are registered.
                </p>
                <button
                  type="button"
                  className="btn btn--ghost"
                  onClick={() => void openExisting()}
                  disabled={busy !== null}
                >
                  <FolderIcon size={13} />
                  {busy === "open" ? "Opening…" : "Choose folder…"}
                </button>
              </div>
            )}
          </div>
        </form>
      </div>
    </div>,
    document.body,
  );
}
