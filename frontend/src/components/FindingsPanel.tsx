import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  FINDING_NEXT_STATES,
  findingSetState,
  findingsDelete,
  findingsExport,
  findingsList,
  findingsRender,
  findingsSave,
  type Finding,
  type WorkspaceEntry,
} from "../lib/wails";
import { toast } from "../stores/toastStore";
import { MarkdownBody } from "./MarkdownBody";
import { useFocusTrap } from "../lib/focusTrap";
import { AlertTriangleIcon, PlusIcon, ShieldIcon, XIcon } from "./icons";

/**
 * Panel temuan per proyek (issue #22): daftar temuan (severity/VRT),
 * editor (semua field + body markdown), ekspor markdown per template
 * platform, hapus. Temuan baru bisa dibuat manual; biasanya agent yang
 * mengarsipkan lewat finding_create.
 */

const SEVERITIES = ["critical", "high", "medium", "low", "info"];
const STATES = ["draft", "submitted", "triaged", "resolved", "duplicate", "not_applicable", "informative"];
const PLATFORMS = ["", "hackerone", "bugcrowd", "other"];
const TEMPLATES = ["hackerone", "bugcrowd", "generic"];
const STATE_LABEL: Record<string, string> = {
  draft: "draft",
  submitted: "submitted",
  triaged: "triaged",
  resolved: "resolved",
  duplicate: "duplicate",
  not_applicable: "N/A",
  informative: "informative",
};

const emptyFinding = (): Finding => ({
  id: "",
  projectId: "",
  title: "",
  severity: "medium",
  asset: "",
  bodyMd: "",
  evidence: "[]",
  createdAt: 0,
  updatedAt: 0,
});

export interface FindingsPanelProps {
  open: boolean;
  project: WorkspaceEntry | null;
  onClose: () => void;
  /** Draft pra-isi dari promote-to-finding (TaskDetailDrawer). */
  initialDraft?: Finding | null;
  /** Dipanggil saat draft pra-isi dikonsumsi (sekali). */
  onConsumeDraft?: () => void;
}

export function FindingsPanel({ open, project, onClose, initialDraft, onConsumeDraft }: FindingsPanelProps) {
  const panelRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(panelRef, open);
  const [items, setItems] = useState<Finding[]>([]);
  const [draft, setDraft] = useState<Finding | null>(null);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [exported, setExported] = useState("");
  /** Form transisi state (#23): target state + meta laporan/bounty. */
  const [moveState, setMoveState] = useState("");
  const [reportUrl, setReportUrl] = useState("");
  const [bounty, setBounty] = useState("");
  /** Filter state (#23) + template per baris untuk copy/save. */
  const [stateFilter, setStateFilter] = useState("");
  const [copyTpl, setCopyTpl] = useState<Record<string, string>>({});
  const [copying, setCopying] = useState("");

  const reload = (pid: string) => {
    setLoading(true);
    setError("");
    findingsList(pid)
      .then(setItems)
      .catch((err) => setError(String(err)))
      .finally(() => setLoading(false));
  };

  useEffect(() => {
    if (!open || !project) return;
    reload(project.id);
    setDraft(initialDraft ? { ...initialDraft } : null);
    setExported("");
    if (initialDraft) onConsumeDraft?.();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && e.target instanceof HTMLElement) {
        const tag = e.target.tagName;
        if (tag !== "TEXTAREA" && tag !== "INPUT") onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, project, onClose]);

  if (!open || !project) return null;

  const save = async () => {
    if (!draft) return;
    setSaving(true);
    setError("");
    try {
      const saved = await findingsSave(project.id, draft);
      setDraft(null);
      reload(project.id);
      void saved;
    } catch (err) {
      setError(String(err));
    } finally {
      setSaving(false);
    }
  };

  const remove = async (id: string) => {
    try {
      await findingsDelete(project.id, id);
      reload(project.id);
    } catch (err) {
      setError(String(err));
    }
  };

  const applyState = async () => {
    if (!draft || !moveState) return;
    setError("");
    try {
      const amt = Number.parseInt(bounty, 10);
      const next = await findingSetState(
        project.id, draft.id, moveState, reportUrl,
        draft.platformReportId ?? "", Number.isFinite(amt) ? amt : 0,
        draft.currency ?? "USD",
      );
      setDraft(null);
      setMoveState("");
      reload(project.id);
      void next;
    } catch (err) {
      setError(String(err));
    }
  };

  const copyMd = async (f: Finding) => {
    const tpl = copyTpl[f.id] ?? f.platform ?? "hackerone";
    setCopying(f.id);
    setError("");
    try {
      const md = await findingsRender(project.id, f.id, tpl);
      await navigator.clipboard.writeText(md);
      toast.success(`Copied ${tpl} markdown`, f.title);
    } catch (err) {
      setError(String(err));
    } finally {
      setCopying("");
    }
  };

  const exportMd = async (id: string, template: string) => {
    setExported("");
    try {
      setExported(await findingsExport(project.id, id, template));
    } catch (err) {
      setError(String(err));
    }
  };

  const edit = (f: Finding) => {
    setDraft({ ...f });
    setExported("");
    setMoveState("");
    setReportUrl(f.platformReportUrl ?? "");
    setBounty(f.bountyAmount ? String(f.bountyAmount) : "");
  };

  const counts = SEVERITIES.map(
    (s) => `${s}: ${items.filter((f) => f.severity === s).length}`,
  ).join(" · ");
  const bountyTotal = items.reduce((sum, f) => sum + (f.bountyAmount ?? 0), 0);
  const shown = stateFilter
    ? items.filter((f) => (f.state ?? "draft") === stateFilter)
    : items;

  return createPortal(
    <div className="approval-modal-overlay" onClick={draft ? undefined : onClose}>
      <div
        ref={panelRef}
        className="scope-panel-modal findings-panel-modal"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label="Findings"
        tabIndex={-1}
      >
        <div className="report-compare-head">
          <div className="report-compare-title">
            <span className="report-compare-icon" aria-hidden="true">
              <ShieldIcon size={14} />
            </span>
            <div>
              <div className="report-compare-title-main">Findings</div>
              <div className="report-compare-title-sub mono">
                {project.name} · {counts}
                {bountyTotal > 0 && ` · bounty ${bountyTotal}`}
              </div>
            </div>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close findings" title="Close (Esc)">
            <XIcon size={14} />
          </button>
        </div>

        <div className="scope-panel-body">
          {loading && <p className="report-compare-muted">Loading findings…</p>}
          {error && (
            <div className="report-compare-error">
              <AlertTriangleIcon size={14} />
              <span>{error}</span>
            </div>
          )}
          {exported && (
            <p className="report-compare-muted mono" title={exported}>
              exported: {exported}
            </p>
          )}

          {!loading && draft === null && (
            <>
              <div className="findings-toolbar">
                <select
                  className="input"
                  value={stateFilter}
                  aria-label="Filter by state"
                  onChange={(e) => setStateFilter(e.target.value)}
                >
                  <option value="">All states</option>
                  {STATES.map((st) => (
                    <option key={st} value={st}>
                      {STATE_LABEL[st] ?? st}
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  className="btn btn--ghost findings-new-btn"
                  onClick={() => setDraft(emptyFinding())}
                >
                  <PlusIcon size={12} />
                  <span>New finding</span>
                </button>
              </div>
              {items.length === 0 && (
                <p className="scope-entries-empty">
                  No findings yet — confirmed tool results can be filed by the agent
                  (finding_create), or add one manually.
                </p>
              )}
              {shown.map((f) => (
                <div key={f.id} className={`findings-row sev-border-${f.severity}`}>
                  <div className="findings-row-main">
                    <button
                      type="button"
                      className="findings-row-title"
                      onClick={() => edit(f)}
                      title="Edit finding"
                    >
                      <span className={`report-pill sev-pill-${f.severity}`}>{f.severity}</span>
                      <span className={`finding-state-pill state-${f.state ?? "draft"}`}>
                        {STATE_LABEL[f.state ?? "draft"] ?? f.state}
                      </span>
                      <span className="findings-row-name">{f.title}</span>
                      {(f.bountyAmount ?? 0) > 0 && (
                        <span className="mono findings-bounty">+{f.bountyAmount} {f.currency ?? ""}</span>
                      )}
                    </button>
                    <span className="mono findings-row-asset" title={f.vrtId || ""}>
                      {f.asset}
                    </span>
                  </div>
                  <div className="findings-row-actions">
                    <select
                      className="input findings-tpl-select"
                      value={copyTpl[f.id] ?? f.platform ?? "hackerone"}
                      aria-label={`Template for ${f.title}`}
                      onChange={(e) =>
                        setCopyTpl((m) => ({ ...m, [f.id]: e.target.value }))
                      }
                    >
                      {TEMPLATES.map((t) => (
                        <option key={t}>{t}</option>
                      ))}
                    </select>
                    <button
                      type="button"
                      className="btn btn--ghost"
                      title="Copy platform markdown to clipboard"
                      disabled={copying === f.id}
                      onClick={() => void copyMd(f)}
                    >
                      {copying === f.id ? "…" : "Copy"}
                    </button>
                    <button
                      type="button"
                      className="btn btn--ghost"
                      title="Export markdown to Reports/findings/"
                      onClick={() => void exportMd(f.id, copyTpl[f.id] ?? f.platform ?? "hackerone")}
                    >
                      Save
                    </button>
                    <button
                      type="button"
                      className="icon-btn"
                      aria-label={`Delete ${f.title}`}
                      title="Delete finding"
                      onClick={() => void remove(f.id)}
                    >
                      <XIcon size={12} />
                    </button>
                  </div>
                </div>
              ))}
            </>
          )}

          {draft !== null && (
            <div className="findings-editor">
              <input
                className="input"
                placeholder="Title — e.g. SQL injection in /login user parameter"
                value={draft.title}
                aria-label="Finding title"
                onChange={(e) => setDraft({ ...draft, title: e.target.value })}
              />
              <div className="findings-editor-grid">
                <label>
                  <span>Severity</span>
                  <select
                    className="input"
                    value={draft.severity}
                    onChange={(e) => setDraft({ ...draft, severity: e.target.value })}
                  >
                    {SEVERITIES.map((s) => (
                      <option key={s}>{s}</option>
                    ))}
                  </select>
                </label>
                <label>
                  <span>Platform</span>
                  <select
                    className="input"
                    value={draft.platform ?? ""}
                    onChange={(e) => setDraft({ ...draft, platform: e.target.value })}
                  >
                    {PLATFORMS.map((p) => (
                      <option key={p} value={p}>
                        {p === "" ? "—" : p}
                      </option>
                    ))}
                  </select>
                </label>
                <label>
                  <span>CVSS 3.1 vector</span>
                  <input
                    className="input mono"
                    placeholder="CVSS:3.1/AV:N/AC:L/…"
                    value={draft.cvssVector ?? ""}
                    onChange={(e) => setDraft({ ...draft, cvssVector: e.target.value })}
                  />
                </label>
                <label>
                  <span>VRT id</span>
                  <input
                    className="input mono"
                    placeholder="server_side_injection.sql_injection"
                    value={draft.vrtId ?? ""}
                    onChange={(e) => setDraft({ ...draft, vrtId: e.target.value })}
                  />
                </label>
              </div>
              <input
                className="input mono"
                placeholder="Asset — affected URL / endpoint / parameter"
                value={draft.asset}
                aria-label="Finding asset"
                onChange={(e) => setDraft({ ...draft, asset: e.target.value })}
              />
              <textarea
                className="input findings-editor-md"
                placeholder="Description, numbered steps to reproduce, impact (markdown)"
                value={draft.bodyMd}
                aria-label="Finding body markdown"
                onChange={(e) => setDraft({ ...draft, bodyMd: e.target.value })}
              />
              {draft.bodyMd.trim() !== "" && (
                <details className="findings-preview" open={false}>
                  <summary>Preview</summary>
                  <div className="findings-preview-body">
                    <MarkdownBody text={draft.bodyMd} />
                  </div>
                </details>
              )}
              <textarea
                className="input findings-editor-md"
                placeholder="Remediation (markdown, optional)"
                value={draft.remediationMd ?? ""}
                aria-label="Finding remediation markdown"
                onChange={(e) => setDraft({ ...draft, remediationMd: e.target.value })}
              />
              {(FINDING_NEXT_STATES[draft.state ?? "draft"] ?? []).length > 0 && (
                <div className="findings-state-row">
                  <select
                    className="input"
                    value={moveState}
                    aria-label="Move to state"
                    onChange={(e) => setMoveState(e.target.value)}
                  >
                    <option value="">Move to…</option>
                    {(FINDING_NEXT_STATES[draft.state ?? "draft"] ?? []).map((st) => (
                      <option key={st} value={st}>
                        {STATE_LABEL[st] ?? st}
                      </option>
                    ))}
                  </select>
                  {moveState === "submitted" && (
                    <input
                      className="input mono"
                      placeholder="Platform report URL"
                      aria-label="Platform report URL"
                      value={reportUrl}
                      onChange={(e) => setReportUrl(e.target.value)}
                    />
                  )}
                  {moveState === "resolved" && (
                    <input
                      className="input mono"
                      type="number"
                      placeholder="Bounty"
                      aria-label="Bounty amount"
                      value={bounty}
                      onChange={(e) => setBounty(e.target.value)}
                    />
                  )}
                  <button
                    type="button"
                    className="btn btn--ghost"
                    disabled={!moveState}
                    onClick={() => void applyState()}
                  >
                    Apply
                  </button>
                </div>
              )}
              <div className="scope-panel-foot">
                <span className="mono">
                  {draft.id ? `editing ${draft.id} · ${STATE_LABEL[draft.state ?? "draft"] ?? draft.state}` : "new finding"}
                </span>
                <span className="findings-editor-buttons">
                  <button type="button" className="btn btn--ghost" onClick={() => setDraft(null)}>
                    Cancel
                  </button>
                  <button
                    type="button"
                    className="btn btn--primary"
                    disabled={saving || !draft.title || !draft.asset || !draft.bodyMd}
                    onClick={() => void save()}
                  >
                    {saving ? "Saving…" : "Save finding"}
                  </button>
                </span>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>,
    document.body,
  );
}
