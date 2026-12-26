import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  FINDING_NEXT_STATES,
  findingSetState,
  findingsDelete,
  findingsExport,
  findingsList,
  findingsRender,
  findingsSave,
  findingDetail,
  assetsList,
  type Asset,
  type Finding,
  type FindingDetailView,
  type WorkspaceEntry,
} from "../lib/wails";
import { errorText, toast } from "../stores/toastStore";
import { EvidenceList } from "./EvidenceList";
import type { WorkbenchOrigin } from "./WorkbenchPanel";
import { MarkdownBody } from "./MarkdownBody";
import {
  confidenceLabel,
  findingStateLabel,
  severityPillClass,
} from "./FindingBadges";
import type { AssetFocus } from "./ProjectAssetsPanel";
import {
  AlertTriangleIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  PlusIcon,
  SearchIcon,
  ShieldIcon,
  TerminalIcon,
} from "./icons";

export interface ProjectFindingsPanelProps {
  project: WorkspaceEntry;
  focusFindingId?: string | null;
  onOpenAsset: (focus: AssetFocus) => void;
  onOpenTask?: (taskId: string) => void;
  onOpenWorkbench?: (req: {
    section: "files" | "output" | "artifacts";
    origin: WorkbenchOrigin;
  }) => void;
}

const SEVERITIES = ["critical", "high", "medium", "low", "info"];
const STATES = ["draft", "submitted", "triaged", "resolved", "duplicate", "not_applicable", "informative"];
const CONFIDENCES = ["", "low", "medium", "high"];
const SEVERITY_RANK: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3, info: 4 };
const TEMPLATES = ["hackerone", "bugcrowd", "generic"];

function fmtDate(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, {
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function emptyFinding(): Finding {
  return {
    id: "",
    projectId: "",
    title: "",
    severity: "medium",
    confidence: "",
    asset: "",
    bodyMd: "",
    evidence: "[]",
    state: "draft",
    createdAt: 0,
    updatedAt: 0,
  };
}

export function ProjectFindingsPanel({
  project,
  focusFindingId,
  onOpenAsset,
  onOpenTask,
  onOpenWorkbench,
}: ProjectFindingsPanelProps) {
  const [findings, setFindings] = useState<Finding[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [severityFilter, setSeverityFilter] = useState("");
  const [stateFilter, setStateFilter] = useState("");
  const [assetFilter, setAssetFilter] = useState("");
  const [categoryFilter, setCategoryFilter] = useState("");
  const [sortBy, setSortBy] = useState<"updated" | "created" | "severity" | "title">("updated");

  const [detail, setDetail] = useState<FindingDetailView | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState("");
  const [focusNote, setFocusNote] = useState("");

  const [projectAssets, setProjectAssets] = useState<Asset[]>([]);
  const [editing, setEditing] = useState<Finding | null>(null);
  const [saving, setSaving] = useState(false);
  const [editError, setEditError] = useState("");
  const [nextState, setNextState] = useState("");
  const [reportUrl, setReportUrl] = useState("");
  const [bounty, setBounty] = useState("");
  const [movingState, setMovingState] = useState(false);
  const [moveError, setMoveError] = useState("");
  const [exporting, setExporting] = useState(false);
  const [template, setTemplate] = useState("hackerone");

  const projectRef = useRef(project.id);
  projectRef.current = project.id;
  const listReqRef = useRef(0);
  const detailReqRef = useRef(0);
  const selectedIdRef = useRef<string | null>(null);
  const selectionGenRef = useRef(0);
  const editorGenRef = useRef(0);
  const selectFinding = useCallback((id: string | null) => {
    if (selectedIdRef.current !== id) selectionGenRef.current += 1;
    selectedIdRef.current = id;
    setSelectedId(id);
    setMoveError("");
  }, []);
  const beginEditor = useCallback((next: Finding) => {
    editorGenRef.current += 1;
    setEditing(next);
  }, []);
  const closeEditor = useCallback(() => {
    editorGenRef.current += 1;
    setEditing(null);
  }, []);
  useEffect(() => {
    return () => {
      projectRef.current = "";
      listReqRef.current++;
      detailReqRef.current++;
      editorGenRef.current++;
    };
  }, []);

  const loadFindings = useCallback(async () => {
    const pid = project.id;
    const req = ++listReqRef.current;
    setLoading(true);
    setError("");
    try {
      const list = await findingsList(pid);
      if (projectRef.current !== pid || listReqRef.current !== req) return;
      setFindings(list);
    } catch (err) {
      if (projectRef.current !== pid || listReqRef.current !== req) return;
      setFindings(null);
      setError(errorText(err));
    } finally {
      if (projectRef.current === pid && listReqRef.current === req) setLoading(false);
    }
  }, [project.id]);

  const loadDetail = useCallback(
    async (findingId: string) => {
      const pid = project.id;
      const req = ++detailReqRef.current;
      setDetailLoading(true);
      setDetailError("");
      try {
        const next = await findingDetail(pid, findingId);
        if (projectRef.current !== pid || detailReqRef.current !== req) return;
        setDetail(next);
        setNextState("");
        setReportUrl(next.finding.platformReportUrl ?? "");
        setBounty(next.finding.bountyAmount ? String(next.finding.bountyAmount) : "");
      } catch (err) {
        if (projectRef.current !== pid || detailReqRef.current !== req) return;
        setDetail(null);
        setDetailError(errorText(err));
      } finally {
        if (projectRef.current === pid && detailReqRef.current === req) {
          setDetailLoading(false);
        }
      }
    },
    [project.id],
  );

  useEffect(() => {
    listReqRef.current++;
    detailReqRef.current++;
    setFindings(null);
    selectFinding(null);
    setDetail(null);
    setDetailError("");
    setDetailLoading(false);
    closeEditor();
    setEditError("");
    setMoveError("");
    setFocusNote("");
    setQuery("");
    setSeverityFilter("");
    setStateFilter("");
    setAssetFilter("");
    setCategoryFilter("");
    setSortBy("updated");
    void loadFindings();
  }, [closeEditor, project.id, loadFindings, selectFinding]);

  useEffect(() => {
    if (!findings) return;
    if (focusFindingId) {
      const match = findings.find((f) => f.id === focusFindingId);
      if (match) {
        selectFinding(match.id);
        setFocusNote("");
        return;
      }
      setFocusNote("The referenced finding is not available in this project.");
      return;
    }
    if (!selectedId && !editing && findings.length > 0) selectFinding(findings[0].id);
  }, [editing, findings, focusFindingId, selectedId, selectFinding]);

  useEffect(() => {
    let alive = true;
    assetsList(project.id)
      .then((list) => {
        if (alive) setProjectAssets(list);
      })
      .catch(() => {
        if (alive) setProjectAssets([]);
      });
    return () => {
      alive = false;
    };
  }, [project.id]);

  useEffect(() => {
    if (!selectedId) {
      detailReqRef.current++;
      setDetail(null);
      setDetailError("");
      setDetailLoading(false);
      return;
    }
    closeEditor();
    void loadDetail(selectedId);
  }, [closeEditor, selectedId, loadDetail]);

  const categories = useMemo(() => {
    const present = new Set<string>();
    for (const f of findings ?? []) {
      const cat = (f.vrtId || f.sourceTool || "").trim();
      if (cat) present.add(cat);
    }
    return [...present].sort();
  }, [findings]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    const assetQ = assetFilter.trim().toLowerCase();
    const list = (findings ?? []).filter((f) => {
      if (severityFilter && f.severity !== severityFilter) return false;
      if (stateFilter && (f.state || "draft") !== stateFilter) return false;
      if (assetQ && !f.asset.toLowerCase().includes(assetQ)) return false;
      if (categoryFilter && (f.vrtId || f.sourceTool || "") !== categoryFilter) return false;
      if (!q) return true;
      return (
        f.title.toLowerCase().includes(q) ||
        f.asset.toLowerCase().includes(q) ||
        (f.vrtId ?? "").toLowerCase().includes(q) ||
        (f.cwe ?? "").toLowerCase().includes(q) ||
        (f.sourceTool ?? "").toLowerCase().includes(q) ||
        (f.bodyMd ?? "").toLowerCase().includes(q)
      );
    });
    return list.slice().sort((a, b) => {
      switch (sortBy) {
        case "created":
          return a.createdAt - b.createdAt;
        case "severity":
          return (SEVERITY_RANK[a.severity] ?? 9) - (SEVERITY_RANK[b.severity] ?? 9) ||
            b.updatedAt - a.updatedAt;
        case "title":
          return a.title.localeCompare(b.title);
        default:
          return b.updatedAt - a.updatedAt;
      }
    });
  }, [assetFilter, categoryFilter, findings, query, severityFilter, sortBy, stateFilter]);

  const startCreate = () => {
    beginEditor({ ...emptyFinding(), affectedAssetIds: [] });
    setEditError("");
    selectFinding(null);
    setDetail(null);
  };

  const startEdit = (f: Finding, detailView?: FindingDetailView | null) => {
    const additional = (detailView?.assets ?? [])
      .filter((a) => a.role !== "primary")
      .map((a) => a.asset.id);
    beginEditor({ ...f, affectedAssetIds: additional });
    setEditError("");
  };

  const saveEditing = async () => {
    if (!editing) return;
    const targetProjectId = project.id;
    const editingTarget = editing;
    const selectedAtStart = selectedIdRef.current;
    const selectionGenAtStart = selectionGenRef.current;
    const editorGenAtStart = editorGenRef.current;
    const ownsSession = () =>
      projectRef.current === targetProjectId &&
      selectionGenRef.current === selectionGenAtStart &&
      editorGenRef.current === editorGenAtStart;
    setSaving(true);
    setEditError("");
    try {
      const saved = await findingsSave(targetProjectId, editingTarget);
      if (projectRef.current !== targetProjectId) return;
      await loadFindings();
      if (!ownsSession()) return;
      selectFinding(saved.id);
      closeEditor();
      if (selectedAtStart === saved.id) await loadDetail(saved.id);
    } catch (err) {
      if (ownsSession()) setEditError(errorText(err));
    } finally {
      setSaving(false);
    }
  };

  const removeSelected = async (f: Finding) => {
    if (!window.confirm(`Delete finding "${f.title}"? This cannot be undone.`)) return;
    const targetProjectId = project.id;
    const targetFindingId = f.id;
    setEditError("");
    try {
      await findingsDelete(targetProjectId, targetFindingId);
      if (projectRef.current !== targetProjectId) return;
      await loadFindings();
      if (projectRef.current !== targetProjectId) return;
      if (selectedIdRef.current === targetFindingId) {
        selectFinding(null);
        setDetail(null);
      }
    } catch (err) {
      toast.error("Could not delete finding", errorText(err));
    }
  };

  const applyTransition = async () => {
    if (!detail || !nextState) return;
    const targetProjectId = project.id;
    const targetFindingId = detail.finding.id;
    setMovingState(true);
    setMoveError("");
    try {
      const amount = Number.parseInt(bounty, 10);
      await findingSetState(
        targetProjectId,
        targetFindingId,
        nextState,
        reportUrl,
        detail.finding.platformReportId ?? "",
        Number.isFinite(amount) ? amount : 0,
        detail.finding.currency ?? "USD",
      );
      await loadFindings();
      if (projectRef.current === targetProjectId && selectedIdRef.current === targetFindingId) {
        await loadDetail(targetFindingId);
      }
    } catch (err) {
      if (projectRef.current === targetProjectId && selectedIdRef.current === targetFindingId) {
        setMoveError(errorText(err));
      }
    } finally {
      setMovingState(false);
    }
  };

  const exportText = async (f: Finding, copy: boolean) => {
    setExporting(true);
    try {
      if (copy) {
        const md = await findingsRender(project.id, f.id, template);
        await navigator.clipboard?.writeText(md);
        toast.success(`Copied ${template} markdown`, f.title);
      } else {
        const path = await findingsExport(project.id, f.id, template);
        toast.success("Finding exported", path);
      }
    } catch (err) {
      toast.error("Could not export finding", errorText(err));
    } finally {
      setExporting(false);
    }
  };

  const nextStates = detail ? FINDING_NEXT_STATES[detail.finding.state || "draft"] ?? [] : [];

  return (
    <section className="project-panel project-findings-panel pp-project-findings" aria-label="Project findings">
      <div className="project-panel-head">
        <div>
          <div className="section-label">Findings</div>
          <p className="project-panel-sub">
            Review findings, triage lifecycle state, and trace evidence back to its originating
            tasks and assets.
          </p>
        </div>
        <div className="project-finding-head-actions">
          {findings && <span className="project-panel-count mono">{filtered.length} shown</span>}
          <button type="button" className="btn btn--primary btn--sm" onClick={startCreate}>
            <PlusIcon size={12} /> New finding
          </button>
        </div>
      </div>

      {loading && <p className="project-panel-sub" role="status">Loading findings…</p>}
      {error && (
        <div className="project-inline-error project-inline-error--action" role="alert">
          <span className="project-inline-error-text">
            <AlertTriangleIcon size={13} /> Could not load findings. <span className="project-error-detail">{error}</span>
          </span>
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => void loadFindings()}>
            Retry
          </button>
        </div>
      )}

      {!loading && !error && findings && findings.length === 0 && !editing && (
        <div className="project-empty project-empty--reports">
          <span className="project-empty-icon" aria-hidden="true">
            <ShieldIcon size={18} />
          </span>
          <div className="project-empty-copy">
            <div className="project-empty-title">No findings yet</div>
            <p>
              Confirmed tool results can be filed by the agent, or you can record a finding
              manually. Severity and confidence remain separate fields.
            </p>
          </div>
          <button type="button" className="btn btn--primary btn--sm" onClick={startCreate}>
            <PlusIcon size={12} /> New finding
          </button>
        </div>
      )}

      {!loading && !error && findings && findings.length > 0 && (
        <div className="project-finding-filters">
          <div className="project-search-field">
            <SearchIcon size={13} />
            <input
              className="input"
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search findings…"
              aria-label="Search findings"
            />
          </div>
          <span className="pp-select-control">
            <select
              value={severityFilter}
              onChange={(e) => setSeverityFilter(e.target.value)}
              aria-label="Filter findings by severity"
            >
              <option value="">All severities</option>
              {SEVERITIES.map((s) => (
                <option key={s} value={s}>{s}</option>
              ))}
            </select>
            <ChevronDownIcon size={12} />
          </span>
          <span className="pp-select-control">
            <select
              value={stateFilter}
              onChange={(e) => setStateFilter(e.target.value)}
              aria-label="Filter findings by status"
            >
              <option value="">All statuses</option>
              {STATES.map((s) => (
                <option key={s} value={s}>{findingStateLabel(s)}</option>
              ))}
            </select>
            <ChevronDownIcon size={12} />
          </span>
          <input
            className="input"
            value={assetFilter}
            onChange={(e) => setAssetFilter(e.target.value)}
            placeholder="Affected asset…"
            aria-label="Filter findings by affected asset"
          />
          <span className="pp-select-control">
            <select
              value={categoryFilter}
              onChange={(e) => setCategoryFilter(e.target.value)}
              aria-label="Filter findings by type or source"
            >
              <option value="">All types</option>
              {categories.map((c) => (
                <option key={c} value={c}>{c}</option>
              ))}
            </select>
            <ChevronDownIcon size={12} />
          </span>
          <span className="pp-select-control">
            <select
              value={sortBy}
              onChange={(e) => setSortBy(e.target.value as typeof sortBy)}
              aria-label="Sort findings"
            >
              <option value="updated">Recently updated</option>
              <option value="created">First detected</option>
              <option value="severity">Severity high→low</option>
              <option value="title">Title A–Z</option>
            </select>
            <ChevronDownIcon size={12} />
          </span>
        </div>
      )}

      {(findings && findings.length > 0 || editing) && !error && (
        <div className="project-finding-layout">
          <div className="project-finding-list-pane">
            {filtered.length === 0 && !editing && (
              <p className="project-panel-sub">No findings match the current filters.</p>
            )}
            <ul className="project-finding-list" aria-label="Findings list">
              {filtered.map((f) => (
                <li key={f.id}>
                  <button
                    type="button"
                    className={`project-finding-row ${selectedId === f.id ? "is-selected" : ""}`}
                    onClick={() => {
                      selectFinding(f.id);
                      closeEditor();
                      setFocusNote("");
                    }}
                    aria-pressed={selectedId === f.id}
                  >
                    <span className="project-finding-row-top">
                      <span className={`pill ${severityPillClass(f.severity)} pp-severity`}>{f.severity}</span>
                      <span className={`finding-state-pill state-${f.state ?? "draft"}`}>
                        {findingStateLabel(f.state)}
                      </span>
                      <span className="project-finding-confidence pp-confidence">
                        confidence {confidenceLabel(f.confidence)}
                      </span>
                    </span>
                    <span className="project-finding-row-title">{f.title}</span>
                    <span className="project-finding-row-meta">
                      <span className="mono">{f.asset}</span>
                      <span>{fmtDate(f.updatedAt)}</span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </div>

          <div className="project-finding-detail-pane" aria-live="polite">
            {focusNote && <p className="project-panel-sub">{focusNote}</p>}
            {editing ? (
              <div className="project-finding-editor">
                <div className="project-finding-editor-head">
                  <div className="section-label">{editing.id ? "Edit finding" : "New finding"}</div>
                  <button type="button" className="btn btn--ghost btn--sm" onClick={closeEditor}>
                    Cancel
                  </button>
                </div>
                <input
                  className="input"
                  placeholder="Finding title"
                  aria-label="Finding title"
                  value={editing.title}
                  onChange={(e) => setEditing({ ...editing, title: e.target.value })}
                />
                <div className="project-finding-editor-grid">
                  <label>
                    <span>Severity</span>
                    <select
                      className="input"
                      value={editing.severity}
                      onChange={(e) => setEditing({ ...editing, severity: e.target.value })}
                    >
                      {SEVERITIES.map((s) => <option key={s}>{s}</option>)}
                    </select>
                  </label>
                  <label>
                    <span>Confidence</span>
                    <select
                      className="input"
                      value={editing.confidence ?? ""}
                      aria-label="Confidence"
                      onChange={(e) => setEditing({ ...editing, confidence: e.target.value })}
                    >
                      {CONFIDENCES.map((c) => (
                        <option key={c} value={c}>{confidenceLabel(c)}</option>
                      ))}
                    </select>
                  </label>
                  <label>
                    <span>VRT id</span>
                    <input
                      className="input mono"
                      value={editing.vrtId ?? ""}
                      placeholder="category.subcategory"
                      onChange={(e) => setEditing({ ...editing, vrtId: e.target.value })}
                    />
                  </label>
                  <label>
                    <span>CWE</span>
                    <input
                      className="input mono"
                      value={editing.cwe ?? ""}
                      placeholder="CWE-89"
                      onChange={(e) => setEditing({ ...editing, cwe: e.target.value })}
                    />
                  </label>
                </div>
                <input
                  className="input mono"
                  placeholder="Primary affected asset — URL / host / service"
                  aria-label="Affected asset"
                  value={editing.asset}
                  onChange={(e) => setEditing({ ...editing, asset: e.target.value })}
                />
                {projectAssets.length > 0 && (
                  <div className="project-finding-asset-picker">
                    <div className="section-label">Additional affected assets</div>
                    <p className="project-panel-sub">
                      Primary asset above is linked automatically. Select additional observed
                      project assets explicitly when the finding spans more than one asset.
                    </p>
                    <div className="project-finding-asset-options">
                      {projectAssets
                        .filter(
                          (a) =>
                            a.id !== editing.assetId &&
                            a.value.toLowerCase() !== editing.asset.trim().toLowerCase(),
                        )
                        .map((a) => {
                          const checked = (editing.affectedAssetIds ?? []).includes(a.id);
                          return (
                            <label key={a.id} className="project-finding-asset-option">
                              <input
                                type="checkbox"
                                checked={checked}
                                onChange={(e) => {
                                  const cur = new Set(editing.affectedAssetIds ?? []);
                                  if (e.target.checked) cur.add(a.id);
                                  else cur.delete(a.id);
                                  setEditing({ ...editing, affectedAssetIds: [...cur] });
                                }}
                              />
                              <span className="pill mono">{a.kind}</span>
                              <span className="mono">{a.value}</span>
                            </label>
                          );
                        })}
                    </div>
                  </div>
                )}
                <textarea
                  className="input project-finding-md"
                  placeholder="Description, steps to reproduce, impact (markdown)"
                  aria-label="Finding description markdown"
                  value={editing.bodyMd}
                  onChange={(e) => setEditing({ ...editing, bodyMd: e.target.value })}
                />
                <textarea
                  className="input project-finding-md"
                  placeholder="Remediation guidance (markdown, optional)"
                  aria-label="Remediation markdown"
                  value={editing.remediationMd ?? ""}
                  onChange={(e) => setEditing({ ...editing, remediationMd: e.target.value })}
                />
                {editError && (
                  <div className="project-inline-error" role="alert">
                    <AlertTriangleIcon size={13} /> {editError}
                  </div>
                )}
                <div className="project-finding-editor-actions">
                  <button
                    type="button"
                    className="btn btn--primary btn--sm"
                    disabled={saving || !editing.title.trim() || !editing.asset.trim() || !editing.bodyMd.trim()}
                    onClick={() => void saveEditing()}
                  >
                    {saving ? "Saving…" : "Save finding"}
                  </button>
                </div>
              </div>
            ) : (
              <>
                {!selectedId && <p className="project-panel-sub">Select a finding to investigate.</p>}
                {detailLoading && <p className="project-panel-sub" role="status">Loading finding detail…</p>}
                {detailError && (
                  <div className="project-inline-error project-inline-error--action" role="alert">
                    <span className="project-inline-error-text">
                      <AlertTriangleIcon size={13} /> Could not load finding detail.{" "}
                      <span className="project-error-detail">{detailError}</span>
                    </span>
                    {selectedId && (
                      <button
                        type="button"
                        className="btn btn--ghost btn--sm"
                        onClick={() => void loadDetail(selectedId)}
                      >
                        Retry
                      </button>
                    )}
                  </div>
                )}
                {!detailLoading && detail && (
                  <div className="project-finding-detail">
                    <div className="project-finding-title-row">
                      <span className={`pill ${severityPillClass(detail.finding.severity)} pp-severity`}>
                        {detail.finding.severity}
                      </span>
                      <span className={`finding-state-pill state-${detail.finding.state ?? "draft"}`}>
                        {findingStateLabel(detail.finding.state)}
                      </span>
                      <span className="pill pill--muted pp-confidence">
                        confidence {confidenceLabel(detail.finding.confidence)}
                      </span>
                    </div>
                    <h3 className="project-finding-title">{detail.finding.title}</h3>

                    <div className="project-finding-detail-actions">
                      <button type="button" className="btn btn--ghost btn--sm" onClick={() => startEdit(detail.finding, detail)}>
                        Edit finding
                      </button>
                      {onOpenWorkbench && (
                        <button
                          type="button"
                          className="btn btn--ghost btn--sm"
                          onClick={() =>
                            onOpenWorkbench({
                              section: "files",
                              origin: {
                                kind: "finding",
                                label: `Finding: ${detail.finding.title}`,
                                findingId: detail.finding.id,
                              },
                            })
                          }
                        >
                          Workbench
                        </button>
                      )}
                      <select
                        className="input"
                        value={template}
                        aria-label="Export template"
                        onChange={(e) => setTemplate(e.target.value)}
                      >
                        {TEMPLATES.map((t) => <option key={t}>{t}</option>)}
                      </select>
                      <button
                        type="button"
                        className="btn btn--ghost btn--sm"
                        disabled={exporting}
                        onClick={() => void exportText(detail.finding, true)}
                      >
                        Copy markdown
                      </button>
                      <button
                        type="button"
                        className="btn btn--ghost btn--sm"
                        disabled={exporting}
                        onClick={() => void exportText(detail.finding, false)}
                      >
                        Export markdown
                      </button>
                      <button
                        type="button"
                        className="btn btn--danger btn--sm"
                        onClick={() => void removeSelected(detail.finding)}
                      >
                        Delete
                      </button>
                    </div>

                    {detail.finding.bodyMd && (
                      <div className="project-finding-prose">
                        <div className="section-label">Description</div>
                        <MarkdownBody text={detail.finding.bodyMd} />
                      </div>
                    )}

                    <div className="project-subsection">
                      <div className="section-label">
                        Affected assets ({(detail.assets?.length ?? 0) > 0 ? detail.assets.length : 1})
                      </div>
                      <ul className="project-affect-assets-list">
                        {(detail.assets?.length ?? 0) > 0 ? (
                          detail.assets.map((link) => (
                            <li key={link.asset.id} className="project-affect-asset-row">
                              <button
                                type="button"
                                className="project-link-btn mono"
                                onClick={() =>
                                  onOpenAsset({ id: link.asset.id, value: link.asset.value })
                                }
                              >
                                {link.asset.value}
                              </button>
                              <span className="pill mono">{link.asset.kind}</span>
                              <span className="project-row-meta">{link.role}</span>
                              {link.source && <span className="project-row-meta">{link.source}</span>}
                            </li>
                          ))
                        ) : (
                          <li className="project-affect-asset-row">
                            <button
                              type="button"
                              className="project-link-btn mono"
                              onClick={() => onOpenAsset({ value: detail.finding.asset })}
                            >
                              {detail.finding.asset}
                            </button>
                          </li>
                        )}
                      </ul>
                    </div>

                    <div className="project-subsection">
                      <div className="section-label">Supporting evidence ({detail.evidence.length})</div>
                      <EvidenceList
                        projectId={project.id}
                        refs={detail.evidence}
                        onOpenTask={onOpenTask}
                        onOpenWorkbenchTask={
                          onOpenWorkbench
                            ? (taskId) =>
                                onOpenWorkbench({
                                  section: "output",
                                  origin: {
                                    kind: "evidence",
                                    label: `Evidence from ${detail.finding.title}`,
                                    taskId,
                                    findingId: detail.finding.id,
                                  },
                                })
                            : undefined
                        }
                        contextFindingId={detail.finding.id}
                      />
                    </div>

                    {detail.finding.remediationMd && (
                      <div className="project-finding-prose project-finding-prose--remediation">
                        <div className="section-label">Remediation</div>
                        <MarkdownBody text={detail.finding.remediationMd} />
                      </div>
                    )}

                    {nextStates.length > 0 && (
                      <div className="project-subsection project-finding-lifecycle">
                        <div className="section-label">Lifecycle</div>
                        <div className="project-finding-transition-row">
                          <select
                            className="input"
                            value={nextState}
                            aria-label="Move finding to status"
                            onChange={(e) => setNextState(e.target.value)}
                          >
                            <option value="">Move to…</option>
                            {nextStates.map((st) => (
                              <option key={st} value={st}>{findingStateLabel(st)}</option>
                            ))}
                          </select>
                          {nextState === "submitted" && (
                            <input
                              className="input mono"
                              placeholder="Platform report URL (optional)"
                              aria-label="Platform report URL"
                              value={reportUrl}
                              onChange={(e) => setReportUrl(e.target.value)}
                            />
                          )}
                          {nextState === "resolved" && (
                            <input
                              className="input mono"
                              type="number"
                              placeholder="Bounty (optional)"
                              aria-label="Bounty amount"
                              value={bounty}
                              onChange={(e) => setBounty(e.target.value)}
                            />
                          )}
                          <button
                            type="button"
                            className="btn btn--primary btn--sm"
                            disabled={!nextState || movingState}
                            onClick={() => void applyTransition()}
                          >
                            {movingState ? "Applying…" : "Apply transition"}
                          </button>
                        </div>
                        {moveError && (
                          <div className="project-inline-error" role="alert">
                            <AlertTriangleIcon size={13} /> {moveError}
                          </div>
                        )}
                      </div>
                    )}

                    <div className="project-subsection">
                      <div className="section-label">Technical details</div>
                      <dl className="project-detail-grid">
                        <div>
                          <dt>Source tool</dt>
                          <dd className="mono">{detail.finding.sourceTool || "—"}</dd>
                        </div>
                        <div>
                          <dt>First detected</dt>
                          <dd>{fmtDate(detail.finding.createdAt)}</dd>
                        </div>
                        <div>
                          <dt>Last updated</dt>
                          <dd>{fmtDate(detail.finding.updatedAt)}</dd>
                        </div>
                        {detail.finding.conversationId && (
                          <div>
                            <dt>Origin conversation</dt>
                            <dd className="mono">{detail.finding.conversationId}</dd>
                          </div>
                        )}
                        {detail.finding.vrtId && (
                          <div>
                            <dt>Type / VRT</dt>
                            <dd className="mono">{detail.finding.vrtId}</dd>
                          </div>
                        )}
                        {detail.finding.cwe && (
                          <div>
                            <dt>CWE</dt>
                            <dd className="mono">{detail.finding.cwe}</dd>
                          </div>
                        )}
                      </dl>
                    </div>

                    {detail.events.length > 0 && (
                      <details className="project-scope-terms">
                        <summary>State history ({detail.events.length})</summary>
                        <ul className="project-row-list">
                          {detail.events.map((e, idx) => (
                            <li key={`${e.at}-${idx}`} className="project-provenance-row">
                              <span className="project-row-main">
                                {findingStateLabel(e.fromState)} → {findingStateLabel(e.toState)}
                              </span>
                              <span className="project-row-meta mono">{fmtDate(e.at)}</span>
                            </li>
                          ))}
                        </ul>
                      </details>
                    )}

                    {detail.retests.length > 0 && (
                      <details className="project-scope-terms">
                        <summary>Retest history ({detail.retests.length})</summary>
                        <ul className="project-row-list">
                          {detail.retests.map((r) => (
                            <li key={r.id} className="project-provenance-row">
                              <span className="project-row-main">
                                {r.result} · {r.tool || "unknown tool"}
                                {r.note ? ` · ${r.note}` : ""}
                              </span>
                              <span className="project-row-meta mono">{fmtDate(r.at)}</span>
                              {r.taskId && (
                                <button
                                  type="button"
                                  className="btn btn--ghost btn--sm"
                                  onClick={() => onOpenTask?.(r.taskId!)}
                                  disabled={!onOpenTask}
                                >
                                  <TerminalIcon size={11} /> Task
                                </button>
                              )}
                            </li>
                          ))}
                        </ul>
                      </details>
                    )}
                  </div>
                )}
              </>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
