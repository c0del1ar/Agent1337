import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  playbookDelete,
  playbookInspect,
  playbookList,
  playbookRun,
  playbookSave,
  playbookValidate,
  toolList,
  type Playbook,
  type PlaybookInspection,
  type PlaybookInputField,
  type PlaybookStep,
  type ToolInfo,
  type WorkspaceEntry,
} from "../../lib/wails";
import { useChatStore } from "../../stores/chatStore";
import { errorText } from "../../stores/toastStore";
import { toolDisplayName } from "../TaskCard";
import {
  AlertTriangleIcon,
  ChevronRightIcon,
  ListIcon,
  RotateCcwIcon,
  SearchIcon,
} from "../icons";

export interface PlaybookLibraryProps {
  projects: WorkspaceEntry[];
  onOpenRun: (runId: string) => void;
  onOpenProjects?: () => void;
  onOpenSettingsTab?: (tab: "playbooks") => void;
  seedTool?: { tool: string; nonce: number } | null;
}

function fmtDate(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

function clonePlaybook(pb: Playbook): Playbook {
  return {
    ...pb,
    steps: pb.steps.map((s) => ({ tool: s.tool, params: { ...(s.params ?? {}) } })),
  };
}

function valueText(value: unknown): string {
  if (value === undefined || value === null) return "";
  if (typeof value === "string") return value;
  if (typeof value === "object") return JSON.stringify(value);
  return String(value);
}

function setParamValue(pb: Playbook, stepIndex: number, name: string, raw: string): Playbook {
  const steps = pb.steps.map((s, i) => {
    if (i !== stepIndex) return s;
    const params = { ...(s.params ?? {}) };
    if (raw === "") delete params[name];
    else params[name] = raw;
    return { ...s, params };
  });
  return { ...pb, steps };
}

function PlaybookField({
  field,
  current,
  onChange,
}: {
  field: PlaybookInputField;
  current: unknown;
  onChange: (raw: string) => void;
}) {
  const currentText = valueText(current);
  const labelId = `pb-field-${field.step}-${field.name}`;
  const defaultLabel =
    field.default !== undefined && field.default !== null
      ? `Default: ${valueText(field.default)}`
      : field.required
        ? "Required"
        : "Optional";
  return (
    <div className="pb-field">
      <div className="pb-field-head">
        <label htmlFor={labelId} className="mono">{field.name}</label>
        <span className="pill pill--muted mono">{field.type}</span>
        {field.required && <span className="pill pill--warn">required</span>}
        {field.usesSlot && (
          <span className="pill pill--info mono">
            ← step {(field.usesSlotRefs ?? []).join(", ") || "?"}
          </span>
        )}
        {field.missing && !field.usesSlot && <span className="pill pill--warn">missing</span>}
      </div>
      {field.description && <p className="pb-field-desc">{field.description}</p>}
      {field.usesSlot ? (
        <div className="pb-field-slot mono" aria-label={`${field.name} chained value`}>
          {currentText || `{{${field.usesSlotRefs?.[0] ?? 1}}}`}
          <span className="text-muted"> — resolved to task:&lt;id&gt; at run time</span>
        </div>
      ) : field.type === "enum" ? (
        <select
          id={labelId}
          className="input mono"
          value={currentText}
          onChange={(e) => onChange(e.target.value)}
        >
          <option value="">{defaultLabel}</option>
          {(field.enum ?? []).map((opt) => (
            <option key={opt} value={opt}>{opt}</option>
          ))}
        </select>
      ) : field.type === "bool" ? (
        <select
          id={labelId}
          className="input mono"
          value={currentText}
          onChange={(e) => onChange(e.target.value)}
        >
          <option value="">{defaultLabel}</option>
          <option value="true">true</option>
          <option value="false">false</option>
        </select>
      ) : field.type === "json" ? (
        <textarea
          id={labelId}
          className="input mono pb-field-textarea"
          rows={3}
          value={currentText}
          placeholder={defaultLabel}
          onChange={(e) => onChange(e.target.value)}
        />
      ) : (
        <input
          id={labelId}
          className="input mono"
          type={field.type === "int" ? "number" : "text"}
          min={field.min ?? undefined}
          max={field.max ?? undefined}
          value={currentText}
          placeholder={
            field.default !== undefined && field.default !== null
              ? valueText(field.default)
              : field.required
                ? "Required"
                : "Optional"
          }
          onChange={(e) => onChange(e.target.value)}
        />
      )}
      <div className="pb-field-meta mono text-muted">
        <span>{defaultLabel}</span>
        {field.min !== undefined || field.max !== undefined ? (
          <span>
            range {field.min ?? "—"}…{field.max ?? "—"}
          </span>
        ) : null}
      </div>
    </div>
  );
}

export function PlaybookLibrary({
  projects,
  onOpenRun,
  onOpenProjects,
  onOpenSettingsTab,
  seedTool,
}: PlaybookLibraryProps) {
  const conversations = useChatStore((s) => s.conversations);
  const [playbooks, setPlaybooks] = useState<Playbook[] | null>(null);
  const [tools, setTools] = useState<ToolInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [draft, setDraft] = useState<Playbook | null>(null);
  const [baseline, setBaseline] = useState("");
  const [inspection, setInspection] = useState<PlaybookInspection | null>(null);
  const [inspectionStale, setInspectionStale] = useState(false);
  const [busy, setBusy] = useState<"save" | "validate" | "run" | "delete" | null>(null);
  const [notice, setNotice] = useState<{ kind: "ok" | "error" | "warn"; msg: string } | null>(null);
  const [inventoryState, setInventoryState] = useState<
    Record<string, "loading" | "valid" | "attention" | "unavailable" | "error">
  >({});
  const [projectId, setProjectId] = useState(projects[0]?.id ?? "");
  const [convId, setConvId] = useState("");
  const [seedNonce, setSeedNonce] = useState(-1);
  const inspectReq = useRef(0);
  const listReq = useRef(0);

  const dirty = draft ? JSON.stringify(draft) !== baseline : false;

  const selectPlaybook = useCallback(async (pb: Playbook) => {
    const copy = clonePlaybook(pb);
    setSelectedId(pb.id);
    setDraft(copy);
    setBaseline(JSON.stringify(copy));
    setInspection(null);
    setInspectionStale(false);
    setNotice(null);
    const req = ++inspectReq.current;
    try {
      const insp = await playbookInspect(pb.id);
      if (req === inspectReq.current) {
        setInspection(insp);
        setInspectionStale(false);
      }
    } catch (err) {
      if (req === inspectReq.current) {
        setNotice({ kind: "error", msg: `Could not inspect playbook: ${errorText(err)}` });
      }
    }
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const [list, toolListResult] = await Promise.all([
        playbookList(),
        toolList().catch(() => [] as ToolInfo[]),
      ]);
      setPlaybooks(list);
      setTools(toolListResult);
      setSelectedId((cur) => {
        if (cur === "__new__") return cur;
        if (cur && list.some((p) => p.id === cur)) return cur;
        return list[0]?.id ?? null;
      });
      const req = ++listReq.current;
      setInventoryState(Object.fromEntries(list.map((p) => [p.id, "loading" as const])));
      for (const pb of list) {
        void playbookInspect(pb.id)
          .then((insp) => {
            if (req !== listReq.current) return;
            setInventoryState((prev) => ({
              ...prev,
              [pb.id]: insp.ready ? "valid" : insp.valid ? "unavailable" : "attention",
            }));
          })
          .catch(() => {
            if (req !== listReq.current) return;
            setInventoryState((prev) => ({ ...prev, [pb.id]: "error" }));
          });
      }
    } catch (err) {
      setPlaybooks(null);
      setError(errorText(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    return () => {
      inspectReq.current++;
      listReq.current++;
    };
  }, [load]);

  // When the list loads or selectedId changes, hydrate the selected saved
  // playbook unless a new unsaved draft is being edited.
  useEffect(() => {
    if (!playbooks && selectedId) {
      if (selectedId !== "__new__") void playbookInspect(selectedId).then((insp) => {
        setInspection(insp);
      }).catch(() => undefined);
      return;
    }
    if (!playbooks || selectedId === "__new__" || !selectedId) return;
    const pb = playbooks.find((p) => p.id === selectedId);
    if (pb && (!draft || draft.id !== selectedId)) {
      void selectPlaybook(pb);
    }
  }, [playbooks, selectedId, draft, selectPlaybook]);

  useEffect(() => {
    if (projects.length === 0) {
      setProjectId("");
      return;
    }
    if (!projectId || !projects.some((p) => p.id === projectId)) {
      setProjectId(projects[0].id);
    }
  }, [projectId, projects]);

  const projectConversations = useMemo(
    () => conversations.filter((c) => c.workspaceId === projectId && !c.ephemeral),
    [conversations, projectId],
  );
  useEffect(() => {
    if (convId && !projectConversations.some((c) => c.id === convId)) setConvId("");
  }, [convId, projectConversations]);

  const validateNow = useCallback(async (pb: Playbook, quiet = false) => {
    const req = ++inspectReq.current;
    if (!quiet) setBusy("validate");
    if (!quiet) setNotice(null);
    try {
      const insp = await playbookValidate(pb);
      if (req === inspectReq.current) {
        setInspection(insp);
        setInspectionStale(false);
      }
      return insp;
    } catch (err) {
      if (req === inspectReq.current && !quiet) {
        setNotice({ kind: "error", msg: errorText(err) });
      }
      return null;
    } finally {
      if (!quiet) setBusy((b) => (b === "validate" ? null : b));
    }
  }, []);

  const startNew = useCallback((toolName?: string) => {
    const firstTool = toolName || tools[0]?.name || "";
    const pb: Playbook = {
      id: "",
      name: toolName ? `${toolDisplayName(toolName)} workflow` : "",
      description: "",
      steps: [{ tool: firstTool, params: {} }],
      createdAt: 0,
    };
    setSelectedId("__new__");
    setDraft(pb);
    setBaseline(JSON.stringify(pb));
    setInspection(null);
    setInspectionStale(false);
    setNotice(null);
    if (firstTool) void validateNow(pb, true);
  }, [tools, validateNow]);

  useEffect(() => {
    if (!seedTool || seedTool.nonce === seedNonce) return;
    setSeedNonce(seedTool.nonce);
    startNew(seedTool.tool);
  }, [seedNonce, seedTool, startNew]);

  const patchDraft = (updater: (pb: Playbook) => Playbook) => {
    setDraft((prev) => {
      if (!prev) return prev;
      const next = updater(prev);
      return next;
    });
    setInspectionStale(true);
    setNotice(null);
  };

  const changeTool = (stepIndex: number, tool: string) => {
    patchDraft((pb) => ({
      ...pb,
      steps: pb.steps.map((s, i) => (i === stepIndex ? { tool, params: {} } : s)),
    }));
    // Refresh schema fields through backend validation; debounce not needed
    // for discrete tool changes.
    window.setTimeout(() => {
      setDraft((cur) => {
        if (cur) void validateNow(cur, true);
        return cur;
      });
    }, 0);
  };

  const addStep = () => {
    patchDraft((pb) => ({
      ...pb,
      steps: [...pb.steps, { tool: tools[0]?.name ?? "", params: {} }],
    }));
  };

  const removeStep = (stepIndex: number) => {
    patchDraft((pb) => ({
      ...pb,
      steps: pb.steps.filter((_, i) => i !== stepIndex),
    }));
  };

  const saveDraft = async (): Promise<Playbook | null> => {
    if (!draft) return null;
    setBusy("save");
    setNotice(null);
    try {
      const saved = await playbookSave(draft);
      const copy = clonePlaybook(saved);
      setDraft(copy);
      setBaseline(JSON.stringify(copy));
      setSelectedId(saved.id);
      setPlaybooks((prev) => {
        const list = prev ?? [];
        return list.some((p) => p.id === saved.id)
          ? list.map((p) => (p.id === saved.id ? saved : p))
          : [...list, saved].sort((a, b) => a.name.localeCompare(b.name));
      });
      setNotice({ kind: "ok", msg: `Saved "${saved.name}".` });
      try {
        const insp = await playbookInspect(saved.id);
        setInspection(insp);
        setInspectionStale(false);
      } catch {
        await validateNow(copy, true);
      }
      return saved;
    } catch (err) {
      setNotice({ kind: "error", msg: errorText(err) });
      return null;
    } finally {
      setBusy((b) => (b === "save" ? null : b));
    }
  };

  const runDraft = async () => {
    if (!draft) return;
    if (!projectId) {
      setNotice({ kind: "error", msg: "A project is required to run a Playbook." });
      return;
    }
    setBusy("run");
    setNotice(null);
    try {
      const insp = await playbookValidate(draft);
      setInspection(insp);
      setInspectionStale(false);
      if (!insp.valid) {
        setNotice({
          kind: "error",
          msg: `Validation failed: ${insp.errors.join("; ")}`,
        });
        return;
      }
      if (!insp.available) {
        const missing = insp.dependencies.filter((d) => d.required && !d.satisfied).map((d) => d.name);
        setNotice({
          kind: "error",
          msg: `Unavailable dependencies: ${missing.join(", ")}. Install at least one alternative, then retry.`,
        });
        return;
      }
      let savedId = draft.id;
      if (!savedId || dirty) {
        const saved = await playbookSave(draft);
        savedId = saved.id;
        const copy = clonePlaybook(saved);
        setDraft(copy);
        setBaseline(JSON.stringify(copy));
        setSelectedId(saved.id);
        setPlaybooks((prev) => {
          const list = prev ?? [];
          return list.some((p) => p.id === saved.id)
            ? list.map((p) => (p.id === saved.id ? saved : p))
            : [...list, saved].sort((a, b) => a.name.localeCompare(b.name));
        });
      }
      const view = await playbookRun(savedId, projectId, convId);
      setNotice({
        kind: "ok",
        msg: convId
          ? `Playbook started — Run ${view.runId} linked to the selected conversation.`
          : `Playbook started — Run ${view.runId} linked to the project (no conversation, deterministic steps only).`,
      });
      onOpenRun(view.runId);
    } catch (err) {
      setNotice({ kind: "error", msg: errorText(err) });
    } finally {
      setBusy((b) => (b === "run" ? null : b));
    }
  };

  const deleteDraft = async () => {
    if (!draft?.id) return;
    if (!window.confirm(`Delete playbook "${draft.name}"?`)) return;
    setBusy("delete");
    setNotice(null);
    try {
      await playbookDelete(draft.id);
      const remaining = (playbooks ?? []).filter((p) => p.id !== draft.id);
      setPlaybooks(remaining);
      setDraft(null);
      setInspection(null);
      setBaseline("");
      setNotice({ kind: "ok", msg: `Deleted "${draft.name}".` });
      if (remaining.length > 0) {
        setSelectedId(remaining[0].id);
      } else {
        setSelectedId(null);
      }
    } catch (err) {
      setNotice({ kind: "error", msg: errorText(err) });
    } finally {
      setBusy((b) => (b === "delete" ? null : b));
    }
  };

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (playbooks ?? []).filter((pb) => {
      if (!q) return true;
      return (
        pb.name.toLowerCase().includes(q) ||
        (pb.description ?? "").toLowerCase().includes(q) ||
        pb.steps.some((s) => s.tool.toLowerCase().includes(q))
      );
    });
  }, [playbooks, query]);

  const availableTools = useMemo(() => new Set(tools.map((t) => t.name)), [tools]);
  const inspectionSteps = inspection?.steps ?? [];

  return (
    <div className="library-split pp-library-playbooks" aria-label="Playbook library">
      <section className="library-catalog" aria-label="Saved playbooks">
        <div className="library-toolbar library-toolbar--playbooks">
          <div className="runs-search library-search">
            <SearchIcon size={13} />
            <input
              className="input"
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search playbooks, descriptions, tools…"
              aria-label="Search playbooks"
            />
          </div>
          <div className="library-sort-row">
            <button type="button" className="btn btn--primary btn--sm" onClick={() => startNew()}>
              + New playbook
            </button>
            <button
              type="button"
              className="icon-btn"
              title="Refresh playbooks"
              aria-label="Refresh playbooks"
              onClick={() => void load()}
            >
              <RotateCcwIcon size={13} />
            </button>
          </div>
        </div>

        {loading && playbooks === null && (
          <p className="runs-muted library-state" role="status">Loading playbooks…</p>
        )}
        {error && (
          <div className="project-inline-error project-inline-error--action library-state" role="alert">
            <span className="project-inline-error-text">
              <AlertTriangleIcon size={13} /> Could not load playbooks.{" "}
              <span className="project-error-detail">{error}</span>
            </span>
            <button type="button" className="btn btn--ghost btn--sm" onClick={() => void load()}>
              Retry
            </button>
          </div>
        )}
        {!loading && !error && playbooks && filtered.length === 0 && (
          <div className="runs-empty library-state">
            <span className="runs-empty-icon" aria-hidden="true"><ListIcon size={18} /></span>
            <strong>{playbooks.length === 0 ? "No playbooks yet" : "No matching playbooks"}</strong>
            <p>
              {playbooks.length === 0
                ? "Create a saved workflow of registry tool steps. Playbooks run through the same gateway as agent calls."
                : "Adjust the search to inspect other saved workflows."}
            </p>
            {playbooks.length === 0 && (
              <button type="button" className="btn btn--primary btn--sm" onClick={() => startNew()}>
                + New playbook
              </button>
            )}
          </div>
        )}

        {filtered.length > 0 && (
          <ul className="library-list" aria-label="Playbook results">
            {filtered.map((pb) => (
              <li key={pb.id}>
                <button
                  type="button"
                  className={`library-row ${selectedId === pb.id ? "is-selected" : ""}`}
                  onClick={() => void selectPlaybook(pb)}
                  aria-pressed={selectedId === pb.id}
                >
                  <span className="library-row-main">
                    <span className="library-row-title-row">
                      <span className="library-row-title">{pb.name}</span>
                      <span className="pill pill--muted mono">
                        {pb.steps.length} step{pb.steps.length === 1 ? "" : "s"}
                      </span>
                    </span>
                    {pb.description && <span className="library-row-desc">{pb.description}</span>}
                    <span className="library-row-meta mono">
                      {pb.steps.map((s, i) => (
                        <span key={i}>
                          {i > 0 ? " → " : ""}
                          {s.tool || "unspecified"}
                        </span>
                      ))}
                    </span>
                    <span className="library-row-requirement">Project required</span>
                  </span>
                  <span className="library-row-side">
                    {inventoryState[pb.id] && inventoryState[pb.id] !== "loading" && (
                      <span className={`pp-playbook-state pp-playbook-state--${inventoryState[pb.id]}`}>
                        {inventoryState[pb.id] === "valid"
                          ? "Valid"
                          : inventoryState[pb.id] === "unavailable"
                            ? "Dependency unavailable"
                            : inventoryState[pb.id] === "attention"
                              ? "Needs attention"
                              : "Unavailable"}
                      </span>
                    )}
                    <ChevronRightIcon size={13} />
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="library-detail" aria-label="Playbook details">
        {!draft ? (
          <div className="runs-empty">
            <span className="runs-empty-icon" aria-hidden="true"><ListIcon size={18} /></span>
            <strong>Select a playbook</strong>
            <p>Inspect its workflow, prerequisites, required inputs, validation state, and launch it in a project.</p>
            <button type="button" className="btn btn--primary btn--sm" onClick={() => startNew()}>
              + New playbook
            </button>
          </div>
        ) : (
          <div className="library-detail-scroll">
            <header className="library-detail-head">
              <div className="library-detail-title-block">
                <span className="ops-eyebrow mono">
                  {draft.id ? "Playbook" : "New playbook"}
                </span>
                <input
                  className="input library-title-input"
                  aria-label="Playbook name"
                  value={draft.name}
                  placeholder="Playbook name"
                  onChange={(e) => patchDraft((pb) => ({ ...pb, name: e.target.value }))}
                />
                <div className="library-detail-id-row mono">
                  {draft.id && <span>{draft.id}</span>}
                  {draft.createdAt > 0 && <span>· created {fmtDate(draft.createdAt)}</span>}
                  {dirty && <span className="pill pill--warn">unsaved changes</span>}
                </div>
              </div>
              <div className="library-detail-head-actions">
                {inspection && (
                  <span className={`pill ${inspection.ready ? "pill--ok" : inspection.valid ? "pill--warn" : "pill--error"}`}>
                    <span className="pill-dot" />
                    {inspection.ready ? "Ready" : inspection.valid ? "Dependency unavailable" : "Needs attention"}
                  </span>
                )}
              </div>
            </header>

            {notice && (
              <div
                className={`banner ${notice.kind === "ok" ? "banner--ok" : notice.kind === "warn" ? "banner--warn" : "banner--error"}`}
                role={notice.kind === "error" ? "alert" : "status"}
              >
                {notice.msg}
              </div>
            )}

            <div className="library-actions">
              <button
                type="button"
                className="btn btn--primary btn--sm"
                onClick={() => void runDraft()}
                disabled={busy !== null || !projectId}
                title={!projectId ? "Create or register a project first" : "Validate, save if needed, and launch a project Run"}
              >
                {busy === "run" ? "Starting…" : "Run playbook"}
              </button>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={() => void validateNow(draft)}
                disabled={busy !== null}
              >
                {busy === "validate" ? "Validating…" : "Validate inputs"}
              </button>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={() => void saveDraft()}
                disabled={busy !== null || (!dirty && !!draft.id)}
              >
                {busy === "save" ? "Saving…" : "Save"}
              </button>
              {draft.id && (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => void deleteDraft()}
                  disabled={busy !== null}
                >
                  Delete
                </button>
              )}
              {onOpenSettingsTab && draft.id && (
                <button
                  type="button"
                  className="btn btn--ghost btn--sm"
                  onClick={() => onOpenSettingsTab("playbooks")}
                  title="Open the raw JSON step editor in Settings"
                >
                  Advanced editor
                </button>
              )}
            </div>

            <div className="pb-launch-grid">
              <label className="field">
                <span>Project (required)</span>
                <select
                  className="input mono"
                  aria-label="Playbook project"
                  value={projectId}
                  onChange={(e) => setProjectId(e.target.value)}
                  disabled={projects.length === 0}
                >
                  {projects.length === 0 && <option value="">No projects available</option>}
                  {projects.map((p) => (
                    <option key={p.id} value={p.id}>{p.name}</option>
                  ))}
                </select>
              </label>
              <label className="field">
                <span>Conversation (optional)</span>
                <select
                  className="input mono"
                  aria-label="Playbook conversation"
                  value={convId}
                  onChange={(e) => setConvId(e.target.value)}
                  disabled={!projectId || projectConversations.length === 0}
                >
                  <option value="">None — project-scoped Run</option>
                  {projectConversations.map((c) => (
                    <option key={c.id} value={c.id}>{c.title || c.id}</option>
                  ))}
                </select>
              </label>
            </div>
            {projects.length === 0 && (
              <div className="library-missing-projects">
                <span>Playbooks require a registered project so the Run has an authorized scope context.</span>
                {onOpenProjects && (
                  <button type="button" className="btn btn--ghost btn--sm" onClick={onOpenProjects}>
                    Open projects
                  </button>
                )}
              </div>
            )}
            <p className="library-action-note">
              {convId
                ? "The Run is linked to the selected project conversation. Steps still execute deterministically through gateway.Execute without invoking the LLM."
                : "No conversation is created or required. Tasks and the Run are linked to the project; steps execute sequentially through gateway.Execute."}
            </p>

            <div className="pb-run-summary" aria-label="Pre-execution summary">
              <div>
                <span className="pb-run-summary-label">Project</span>
                <span>{projects.find((p) => p.id === projectId)?.name ?? "Not selected"}</span>
              </div>
              <div>
                <span className="pb-run-summary-label">Conversation</span>
                <span>
                  {projectConversations.find((c) => c.id === convId)?.title ||
                    "None — project-scoped Run"}
                </span>
              </div>
              <div>
                <span className="pb-run-summary-label">Steps</span>
                <span className="mono">{draft.steps.length}</span>
              </div>
              <div>
                <span className="pb-run-summary-label">Validation</span>
                <span>
                  {inspection
                    ? inspection.ready
                      ? "Valid and ready"
                      : inspection.valid
                        ? "Dependency unavailable"
                        : "Needs attention"
                    : "Not validated"}
                </span>
              </div>
            </div>

            <label className="field pb-description-field">
              <span>Description</span>
              <textarea
                className="input"
                rows={2}
                value={draft.description ?? ""}
                placeholder="What this workflow does"
                onChange={(e) => patchDraft((pb) => ({ ...pb, description: e.target.value }))}
              />
            </label>

            {inspection && (
              <section className="library-section" aria-label="Validation state">
                <h4 className="library-section-title">
                  Validation &amp; prerequisites
                  {inspectionStale && <span className="pill pill--warn">inputs changed — validate again</span>}
                </h4>
                {!inspection.valid && (
                  <ul className="pb-error-list" role="alert">
                    {inspection.errors.map((e, i) => (
                      <li key={i}><AlertTriangleIcon size={12} /> {e}</li>
                    ))}
                  </ul>
                )}
                {inspection.valid && (
                  <p className="library-muted-note">Schema and parameter validation passed against the gateway contract.</p>
                )}
                {inspection.dependencies.length > 0 ? (
                  <ul className="library-req-list">
                    {inspection.dependencies.map((d) => (
                      <li key={d.name} className="library-req-item">
                        <div className="library-req-head">
                          <span className="mono">{d.name}</span>
                          <span className={`pill ${d.satisfied ? "pill--ok" : "pill--warn"}`}>
                            {d.satisfied ? "Available" : "Missing"}
                          </span>
                        </div>
                        <div className="library-req-alts">
                          {(d.alternatives ?? []).map((a) => (
                            <span key={a.name} className={`mono ${a.found ? "text-ok" : "text-muted"}`}>
                              {a.found ? "✓" : "○"} {a.name}
                            </span>
                          ))}
                          {(d.usedBySteps ?? []).length > 0 && (
                            <span className="text-muted">
                              step{(d.usedBySteps ?? []).length === 1 ? "" : "s"} {(d.usedBySteps ?? []).join(", ")}
                            </span>
                          )}
                        </div>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="library-muted-note">No external binary dependencies declared by these steps.</p>
                )}
                {(inspection.offensive || inspection.requiresPrivilege) && (
                  <ul className="library-constraint-list">
                    {inspection.offensive && (
                      <li>Includes offensive-class steps: project program scope and approval gates are still enforced by the gateway.</li>
                    )}
                    {inspection.requiresPrivilege && (
                      <li>One or more steps declare elevated privilege requirements.</li>
                    )}
                  </ul>
                )}
              </section>
            )}

            <section className="library-section" aria-label="Workflow steps">
              <h4 className="library-section-title">Workflow ({draft.steps.length} step{draft.steps.length === 1 ? "" : "s"})</h4>
              <ol className="pb-workflow-list">
                {draft.steps.map((step, i) => {
                  const si = inspectionSteps.find((s) => s.step === i + 1);
                  return (
                    <li key={i} className="pb-workflow-step">
                      <div className="pb-workflow-head">
                        <span className="pb-step-num mono">{i + 1}</span>
                        {draft.id ? (
                          <code className="mono">{step.tool}</code>
                        ) : (
                          <select
                            className="input mono"
                            aria-label={`Step ${i + 1} tool`}
                            value={step.tool}
                            onChange={(e) => changeTool(i, e.target.value)}
                          >
                            {!availableTools.has(step.tool) && (
                              <option value={step.tool}>{step.tool || "Select tool"}</option>
                            )}
                            {tools.map((t) => (
                              <option key={t.name} value={t.name}>{t.name} — {toolDisplayName(t.name)}</option>
                            ))}
                          </select>
                        )}
                        {si?.riskLevel && <span className="pill pill--muted mono">{si.riskLevel} risk</span>}
                        {si?.availability && (
                          <span className={`pill ${si.availability.available ? "pill--ok" : "pill--warn"}`}>
                            {si.availability.available ? "Available" : "Unavailable"}
                          </span>
                        )}
                        {!draft.id && draft.steps.length > 1 && (
                          <button
                            type="button"
                            className="btn btn--ghost btn--sm"
                            onClick={() => removeStep(i)}
                            aria-label={`Remove step ${i + 1}`}
                          >
                            Remove
                          </button>
                        )}
                      </div>
                      {si?.description && <p className="pb-workflow-desc">{si.description}</p>}
                      {si?.validationError && (
                        <p className="pb-step-error" role="alert">{si.validationError}</p>
                      )}
                      {si && si.fields.length > 0 && (
                        <div className="pb-fields-grid">
                          {si.fields.map((f) => {
                            const current = step.params?.[f.name];
                            return (
                              <PlaybookField
                                key={`${i}-${f.name}`}
                                field={f}
                                current={current}
                                onChange={(raw) => {
                                  patchDraft((pb) => setParamValue(pb, i, f.name, raw));
                                }}
                              />
                            );
                          })}
                        </div>
                      )}
                    </li>
                  );
                })}
              </ol>
              {!draft.id && (
                <button type="button" className="btn btn--ghost btn--sm" onClick={addStep}>
                  + Add step
                </button>
              )}
            </section>
          </div>
        )}
      </section>
    </div>
  );
}
