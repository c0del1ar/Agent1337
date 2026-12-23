import { useEffect, useMemo, useRef, useState } from "react";
import {
  toolAvailability,
  toolAvailabilityAll,
  toolList,
  type ToolAvailabilityInfo,
  type ToolInfo,
} from "../../lib/wails";
import { errorText } from "../../stores/toastStore";
import { toolDisplayName } from "../TaskCard";
import {
  AlertTriangleIcon,
  BoxIcon,
  ChevronDownIcon,
  RotateCcwIcon,
  SearchIcon,
} from "../icons";

export interface ToolsLibraryProps {
  onUseInConversation: (toolName: string) => void;
  onAddToWorkflow: (toolName: string) => void;
}

type SortKey = "name" | "category" | "risk" | "availability";

const RISK_RANK: Record<string, number> = { high: 0, medium: 1, low: 2, info: 3 };

function riskClass(risk?: string): string {
  switch (risk) {
    case "high":
      return "pill pill--danger";
    case "medium":
      return "pill pill--warn";
    case "low":
      return "pill pill--info";
    default:
      return "pill pill--muted";
  }
}

function paramTypeLabel(type: string): string {
  switch (type) {
    case "hostlist":
      return "host list";
    case "url":
      return "URL";
    case "file":
      return "attachment ref";
    case "json":
      return "JSON";
    default:
      return type;
  }
}

export function ToolsLibrary({ onUseInConversation, onAddToWorkflow }: ToolsLibraryProps) {
  const [tools, setTools] = useState<ToolInfo[] | null>(null);
  const [availability, setAvailability] = useState<Record<string, ToolAvailabilityInfo>>({});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [category, setCategory] = useState("");
  const [availabilityFilter, setAvailabilityFilter] = useState("");
  const [privilegeFilter, setPrivilegeFilter] = useState("");
  const [kindFilter, setKindFilter] = useState("");
  const [sortBy, setSortBy] = useState<SortKey>("name");
  const [sortDir, setSortDir] = useState<"asc" | "desc">("asc");
  const [selectedName, setSelectedName] = useState<string | null>(null);
  const reqRef = useRef(0);
  const requirementsRef = useRef<HTMLDivElement | null>(null);

  const load = () => {
    const req = ++reqRef.current;
    setLoading(true);
    setError("");
    Promise.all([
      toolList(),
      toolAvailabilityAll().catch(() => [] as ToolAvailabilityInfo[]),
    ])
      .then(async ([list, avail]) => {
        if (req !== reqRef.current) return;
        const map: Record<string, ToolAvailabilityInfo> = {};
        for (const a of avail) map[a.name] = a;
        // Older backend without the batch binding: fall back to the existing
        // single-tool read-only check so every row still gets truthful
        // backend availability instead of an indefinite "Checking…" state.
        const missing = list.filter((t) => !map[t.name]);
        if (missing.length > 0) {
          const singles = await Promise.all(
            missing.map((t) => toolAvailability(t.name).catch(() => null)),
          );
          if (req !== reqRef.current) return;
          for (const a of singles) if (a) map[a.name] = a;
        }
        setTools(list);
        setAvailability(map);
      })
      .catch((err) => {
        if (req !== reqRef.current) return;
        setTools(null);
        setError(errorText(err));
      })
      .finally(() => {
        if (req === reqRef.current) setLoading(false);
      });
  };

  useEffect(() => {
    load();
    return () => {
      reqRef.current++;
    };
  }, []);

  const selectedCandidate = useMemo(() => {
    if (!tools) return null;
    return tools.find((t) => t.name === selectedName) ?? null;
  }, [tools, selectedName]);

  const selectedAvailability = selectedCandidate
    ? availability[selectedCandidate.name]
    : undefined;

  // If the batch availability call was unavailable, resolve one detail on
  // demand using the existing single-tool read-only binding.
  useEffect(() => {
    const name = selectedCandidate?.name;
    if (!name || selectedAvailability) return;
    let alive = true;
    toolAvailability(name)
      .then((a) => {
        if (alive && a) setAvailability((prev) => ({ ...prev, [name]: a }));
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [selectedCandidate?.name, selectedAvailability]);

  const categories = useMemo(
    () => [...new Set((tools ?? []).map((t) => t.category).filter(Boolean))].sort(),
    [tools],
  );

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    const out = (tools ?? []).filter((t) => {
      if (category && t.category !== category) return false;
      if (kindFilter && t.kind !== kindFilter) return false;
      if (availabilityFilter) {
        const available = availability[t.name]?.available ?? false;
        if (availabilityFilter === "available" && !available) return false;
        if (availabilityFilter === "unavailable" && available) return false;
      }
      if (privilegeFilter === "elevated" && !t.requiresPrivilege) return false;
      if (privilegeFilter === "standard" && t.requiresPrivilege) return false;
      if (!q) return true;
      return (
        t.name.toLowerCase().includes(q) ||
        toolDisplayName(t.name).toLowerCase().includes(q) ||
        t.description.toLowerCase().includes(q) ||
        t.category.toLowerCase().includes(q) ||
        t.kind.toLowerCase().includes(q) ||
        (t.riskLevel ?? "").toLowerCase().includes(q) ||
        (t.inputKind ?? "").toLowerCase().includes(q) ||
        (t.binaries ?? []).some((b) => b.toLowerCase().includes(q))
      );
    });
    const dir = sortDir === "asc" ? 1 : -1;
    out.sort((a, b) => {
      let cmp = 0;
      switch (sortBy) {
        case "category":
          cmp = a.category.localeCompare(b.category) || a.name.localeCompare(b.name);
          break;
        case "risk":
          cmp = (RISK_RANK[a.riskLevel ?? "info"] ?? 9) - (RISK_RANK[b.riskLevel ?? "info"] ?? 9) ||
            a.name.localeCompare(b.name);
          break;
        case "availability":
          cmp = Number(availability[b.name]?.available ?? false) - Number(availability[a.name]?.available ?? false) ||
            a.name.localeCompare(b.name);
          break;
        default:
          cmp = a.name.localeCompare(b.name);
      }
      return cmp * dir;
    });
    return out;
  }, [availability, availabilityFilter, category, kindFilter, privilegeFilter, query, sortBy, sortDir, tools]);

  const selected = useMemo(() => {
    if (!filtered.length) return null;
    return filtered.find((t) => t.name === selectedName) ?? filtered[0];
  }, [filtered, selectedName]);

  const selectedAvail = selected ? availability[selected.name] : undefined;
  const requiredParams = selected?.params.filter((p) => p.required) ?? [];
  const optionalParams = selected?.params.filter((p) => !p.required) ?? [];

  const inspectRequirements = () => {
    const el = requirementsRef.current;
    if (el && typeof el.scrollIntoView === "function") {
      el.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
    el?.focus();
  };

  return (
    <div className="library-split pp-library-tools" aria-label="Tool library">
      <section className="library-catalog" aria-label="Registered tools">
        <div className="library-toolbar">
          <div className="runs-search library-search">
            <SearchIcon size={13} />
            <input
              className="input"
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="Search tools, capabilities, categories…"
              aria-label="Search tools"
            />
          </div>
          <div className="library-filters" role="group" aria-label="Tool filters">
            <label className="library-filter-field">
              <span className="library-filter-label">Category</span>
              <span className="library-select-wrap">
                <select
                  className="input mono"
                  value={category}
                  onChange={(e) => setCategory(e.target.value)}
                  aria-label="Filter tools by category"
                >
                  <option value="">All categories</option>
                  {categories.map((c) => (
                    <option key={c} value={c}>{c}</option>
                  ))}
                </select>
                <ChevronDownIcon size={12} />
              </span>
            </label>
            <label className="library-filter-field">
              <span className="library-filter-label">Availability</span>
              <span className="library-select-wrap">
                <select
                  className="input mono"
                  value={availabilityFilter}
                  onChange={(e) => setAvailabilityFilter(e.target.value)}
                  aria-label="Filter tools by availability"
                >
                  <option value="">Any availability</option>
                  <option value="available">Available</option>
                  <option value="unavailable">Unavailable</option>
                </select>
                <ChevronDownIcon size={12} />
              </span>
            </label>
            <label className="library-filter-field">
              <span className="library-filter-label">Kind</span>
              <span className="library-select-wrap">
                <select
                  className="input mono"
                  value={kindFilter}
                  onChange={(e) => setKindFilter(e.target.value)}
                  aria-label="Filter tools by kind"
                >
                  <option value="">Any kind</option>
                  <option value="scanner">Scanner</option>
                  <option value="utility">Utility</option>
                </select>
                <ChevronDownIcon size={12} />
              </span>
            </label>
            <label className="library-filter-field">
              <span className="library-filter-label">Privilege</span>
              <span className="library-select-wrap">
                <select
                  className="input mono"
                  value={privilegeFilter}
                  onChange={(e) => setPrivilegeFilter(e.target.value)}
                  aria-label="Filter tools by privilege"
                >
                  <option value="">Any privilege</option>
                  <option value="standard">Standard privileges</option>
                  <option value="elevated">Elevated privileges</option>
                </select>
                <ChevronDownIcon size={12} />
              </span>
            </label>
          </div>
          <div className="library-sort-row">
            {tools && (
              <span className="library-inventory-count mono">
                {filtered.length === tools.length
                  ? `${tools.length} tool${tools.length === 1 ? "" : "s"}`
                  : `${filtered.length} of ${tools.length}`}
              </span>
            )}
            <label className="library-inline-label">
              <span>Sort</span>
              <span className="library-select-wrap">
                <select
                  className="input mono"
                  value={sortBy}
                  onChange={(e) => setSortBy(e.target.value as SortKey)}
                  aria-label="Sort tools by"
                >
                  <option value="name">Name</option>
                  <option value="category">Category</option>
                  <option value="risk">Risk</option>
                  <option value="availability">Availability</option>
                </select>
                <ChevronDownIcon size={12} />
              </span>
            </label>
            <button
              type="button"
              className="btn btn--ghost btn--sm"
              onClick={() => setSortDir((d) => (d === "asc" ? "desc" : "asc"))}
              aria-label={`Sort direction ${sortDir === "asc" ? "ascending" : "descending"}`}
            >
              {sortDir === "asc" ? "A→Z" : "Z→A"}
            </button>
            <button
              type="button"
              className="icon-btn"
              title="Refresh tool inventory"
              aria-label="Refresh tools"
              onClick={load}
            >
              <RotateCcwIcon size={13} />
            </button>
          </div>
        </div>

        {loading && tools === null && (
          <p className="runs-muted library-state" role="status">Loading registered tools…</p>
        )}
        {error && (
          <div className="project-inline-error project-inline-error--action library-state" role="alert">
            <span className="project-inline-error-text">
              <AlertTriangleIcon size={13} /> Could not load tools.{" "}
              <span className="project-error-detail">{error}</span>
            </span>
            <button type="button" className="btn btn--ghost btn--sm" onClick={load}>
              Retry
            </button>
          </div>
        )}
        {!loading && !error && tools && filtered.length === 0 && (
          <div className="runs-empty library-state">
            <strong>{tools.length === 0 ? "No tools registered" : "No matching tools"}</strong>
            <p>
              {tools.length === 0
                ? "The registry reported no tools. Check the backend build and retry."
                : "Adjust the search, category, availability, or kind filters."}
            </p>
          </div>
        )}

        {filtered.length > 0 && (
          <ul className="library-list" aria-label="Tool results">
            {filtered.map((t) => {
              const a = availability[t.name];
              return (
                <li key={t.name}>
                  <button
                    type="button"
                    className={`library-row ${selected?.name === t.name ? "is-selected" : ""}`}
                    onClick={() => setSelectedName(t.name)}
                    aria-pressed={selected?.name === t.name}
                  >
                    <span className="library-row-main">
                      <span className="library-row-title-row">
                        <span className="library-row-title">{toolDisplayName(t.name)}</span>
                        <code className="library-row-name mono">{t.name}</code>
                        <span className="pill pill--muted mono">{t.category}</span>
                      </span>
                      <span className="library-row-desc">{t.description}</span>
                      <span className="library-row-meta mono">
                        <span>{t.kind}</span>
                        {t.riskLevel && <span>· {t.riskLevel} risk</span>}
                        {t.inputKind && <span>· {t.inputKind} input</span>}
                        {t.requiresPrivilege && <span>· privilege</span>}
                        {t.offensive && <span>· scope-gated</span>}
                      </span>
                    </span>
                    <span className="library-row-side">
                      <span
                        className={`pill ${a ? (a.available ? "pill--ok" : "pill--warn") : "pill--muted"}`}
                        title={
                          a
                            ? a.available
                              ? "Backend binary check satisfied"
                              : `Missing: ${(a.missing ?? []).join(", ")}`
                            : "Availability not loaded"
                        }
                      >
                        <span className="pill-dot" />
                        {a ? (a.available ? "Available" : "Unavailable") : "Checking…"}
                      </span>
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      <section className="library-detail" aria-label="Tool details">
        {!selected ? (
          <div className="runs-empty">
            <span className="runs-empty-icon" aria-hidden="true"><BoxIcon size={18} /></span>
            <strong>Select a tool</strong>
            <p>Inspect the registry manifest, requirements, parameter schema, and backend availability.</p>
          </div>
        ) : (
          <div className="library-detail-scroll">
            <header className="library-detail-head">
              <div className="library-detail-title-block">
                <span className="ops-eyebrow mono">Tool · {selected.category}</span>
                <h3 className="library-detail-title">{toolDisplayName(selected.name)}</h3>
                <code className="library-detail-id mono">{selected.name} · v{selected.version}</code>
              </div>
              <span className={`pill ${selectedAvail ? (selectedAvail.available ? "pill--ok" : "pill--warn") : "pill--muted"}`}>
                <span className="pill-dot" />
                {selectedAvail ? (selectedAvail.available ? "Available" : "Unavailable") : "Checking…"}
              </span>
            </header>

            <p className="library-detail-description">{selected.description}</p>
            <p className="library-availability-note" role="note">
              Availability reports external binary readiness only. It never grants authorization:
              every run still passes through the security gateway (scope, autonomy mode, approvals,
              deny list, and audit).
            </p>

            <div className="library-actions">
              <button
                type="button"
                className="btn btn--primary btn--sm"
                onClick={() => onUseInConversation(selected.name)}
              >
                Use in current conversation
              </button>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={() => onAddToWorkflow(selected.name)}
              >
                Add to workflow
              </button>
              <button
                type="button"
                className="btn btn--ghost btn--sm"
                onClick={inspectRequirements}
              >
                Inspect requirements
              </button>
            </div>
            <p className="library-action-note">
              Conversation and workflow actions reference the tool without bypassing the gateway;
              execution still requires the existing approved runtime.
            </p>

            <div className="library-badges">
              <span className={riskClass(selected.riskLevel)}>{selected.riskLevel ?? "info"} risk</span>
              <span className="pill pill--muted mono">{selected.kind}</span>
              {selected.inputKind && <span className="pill pill--muted mono">{selected.inputKind} input</span>}
              {selected.offensive && <span className="pill pill--warn">offensive · scope required</span>}
              {selected.requiresPrivilege && <span className="pill pill--warn">elevated privileges</span>}
              {selected.scopeOmit && <span className="pill pill--muted">omits out-of-scope targets</span>}
            </div>

            <div className="library-meta-grid">
              <div className="library-meta-item">
                <span className="library-meta-label">Function</span>
                <span>{selected.kind === "scanner" ? "Scanner task with persisted output" : "Utility inline result"}</span>
              </div>
              <div className="library-meta-item">
                <span className="library-meta-label">Category</span>
                <span className="mono">{selected.category}</span>
              </div>
              <div className="library-meta-item">
                <span className="library-meta-label">Max targets</span>
                <span className="mono">{selected.maxTargets > 0 ? selected.maxTargets : "—"}</span>
              </div>
              <div className="library-meta-item">
                <span className="library-meta-label">ATT&amp;CK</span>
                <span className="mono">
                  {selected.mitreId ? `${selected.mitreId}${selected.mitreName ? ` · ${selected.mitreName}` : ""}` : "—"}
                </span>
              </div>
              {selected.tactic && (
                <div className="library-meta-item">
                  <span className="library-meta-label">Tactic</span>
                  <span>{selected.tactic}</span>
                </div>
              )}
              <div className="library-meta-item">
                <span className="library-meta-label">Chainable states</span>
                <span className="mono">
                  {selected.chainStates?.length ? selected.chainStates.join(", ") : "legacy live/open"}
                </span>
              </div>
            </div>

            <section
              ref={requirementsRef}
              tabIndex={-1}
              className="library-section"
              aria-label="Tool requirements"
              id="library-tool-requirements"
            >
              <h4 className="library-section-title">Availability &amp; requirements</h4>
              {selectedAvail && (selectedAvail.requirements?.length ?? 0) > 0 ? (
                <ul className="library-req-list">
                  {selectedAvail.requirements!.map((req) => (
                    <li key={req.requirement} className="library-req-item">
                      <div className="library-req-head">
                        <span className="mono">{req.requirement}</span>
                        <span className={`pill ${req.satisfied ? "pill--ok" : "pill--warn"}`}>
                          {req.satisfied ? "Satisfied" : "Missing"}
                        </span>
                      </div>
                      <div className="library-req-alts">
                        {req.alternatives.map((alt) => (
                          <span key={alt.name} className={`mono ${alt.found ? "text-ok" : "text-muted"}`}>
                            {alt.found ? "✓" : "○"} {alt.name}
                          </span>
                        ))}
                        {req.alternatives.length > 1 && (
                          <span className="text-muted">one alternative required</span>
                        )}
                      </div>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="library-muted-note">
                  {selected.binaries?.length
                    ? "Availability details are still loading; declared requirements: " + selected.binaries.join(", ")
                    : "No external binary requirement is declared in the registry manifest."}
                </p>
              )}
              <ul className="library-constraint-list">
                {selected.requiresPrivilege && (
                  <li>Requires elevated OS privileges on the target platform for full functionality.</li>
                )}
                {selected.offensive && (
                  <li>Offensive-class tool: requires loaded project program scope when Bug Hunting mode is active, and is always approval-gated.</li>
                )}
                {selected.scopeOmit && (
                  <li>Out-of-scope targets are dropped per-target before execution rather than failing the whole call.</li>
                )}
                <li>Execution modes: conversation-driven agent calls and Playbook steps, always through gateway.Execute.</li>
                <li>Backend policy remains authoritative for autonomy mode, confirmation gates, deny list, and audit.</li>
              </ul>
            </section>

            <section className="library-section" aria-label="Parameters">
              <h4 className="library-section-title">Parameters</h4>
              {selected.params.length === 0 ? (
                <p className="library-muted-note">This tool takes no parameters.</p>
              ) : (
                <>
                  <div className="library-param-group-label">
                    Required ({requiredParams.length})
                  </div>
                  {requiredParams.length === 0 ? (
                    <p className="library-muted-note">No required parameters.</p>
                  ) : (
                    <ul className="library-param-list">
                      {requiredParams.map((p) => (
                        <li key={p.name} className="library-param-item">
                          <div className="library-param-head">
                            <code className="mono">{p.name}</code>
                            <span className="pill pill--muted mono">{paramTypeLabel(p.type)}</span>
                            <span className="pill pill--warn">required</span>
                          </div>
                          {p.description && <p>{p.description}</p>}
                          <ParamConstraints p={p} />
                        </li>
                      ))}
                    </ul>
                  )}
                  {optionalParams.length > 0 && (
                    <details className="library-disclosure">
                      <summary>Optional parameters ({optionalParams.length})</summary>
                      <ul className="library-param-list">
                        {optionalParams.map((p) => (
                          <li key={p.name} className="library-param-item">
                            <div className="library-param-head">
                              <code className="mono">{p.name}</code>
                              <span className="pill pill--muted mono">{paramTypeLabel(p.type)}</span>
                            </div>
                            {p.description && <p>{p.description}</p>}
                            <ParamConstraints p={p} />
                          </li>
                        ))}
                      </ul>
                    </details>
                  )}
                </>
              )}
            </section>

            <details className="library-disclosure">
              <summary>Manifest &amp; availability JSON</summary>
              <pre className="library-json mono">
                {JSON.stringify({ tool: selected, availability: selectedAvail ?? null }, null, 2)}
              </pre>
            </details>
          </div>
        )}
      </section>
    </div>
  );
}

function ParamConstraints({ p }: { p: ToolInfo["params"][number] }) {
  const hasDefault = p.default !== undefined && p.default !== null;
  const hasEnum = p.enum && p.enum.length > 0;
  const hasRange = p.min !== undefined || p.max !== undefined;
  const hasSchema = p.schema && Object.keys(p.schema).length > 0;
  if (!hasDefault && !hasEnum && !hasRange && !hasSchema) return null;
  return (
    <div className="library-param-constraints mono">
      {hasDefault && <span>default: {JSON.stringify(p.default)}</span>}
      {hasEnum && <span>enum: {p.enum!.join(" | ")}</span>}
      {hasRange && (
        <span>
          range: {p.min ?? "—"} … {p.max ?? "—"}
        </span>
      )}
      {hasSchema && <span>schema: {JSON.stringify(p.schema)}</span>}
    </div>
  );
}
