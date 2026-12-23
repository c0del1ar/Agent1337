import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  assetDetail,
  assetsList,
  type Asset,
  type AssetDetailView,
  type WorkspaceEntry,
} from "../lib/wails";
import { errorText } from "../stores/toastStore";
import { EvidenceList } from "./EvidenceList";
import { severityPillClass } from "./FindingBadges";
import {
  AlertTriangleIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  FolderIcon,
  GlobeIcon,
  SearchIcon,
  TerminalIcon,
} from "./icons";

export interface AssetFocus {
  id?: string;
  value?: string;
}

export interface ProjectAssetsPanelProps {
  project: WorkspaceEntry;
  focusAsset?: AssetFocus | null;
  onOpenFinding: (findingId: string) => void;
  onOpenTask?: (taskId: string) => void;
}

const KIND_ORDER = ["domain", "host", "ip", "url", "service", "tech", "other"];

function kindRank(kind: string): number {
  const idx = KIND_ORDER.indexOf(kind);
  return idx < 0 ? KIND_ORDER.length : idx;
}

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

function assetIcon(kind: string) {
  if (kind === "url") return <GlobeIcon size={13} />;
  if (kind === "service") return <TerminalIcon size={13} />;
  return <FolderIcon size={13} />;
}

export function ProjectAssetsPanel({
  project,
  focusAsset,
  onOpenFinding,
  onOpenTask,
}: ProjectAssetsPanelProps) {
  const [assets, setAssets] = useState<Asset[] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [kindFilter, setKindFilter] = useState("");
  const [sortBy, setSortBy] = useState<"last_seen" | "first_seen" | "kind" | "value">("last_seen");

  const [detail, setDetail] = useState<AssetDetailView | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState("");
  const [focusNote, setFocusNote] = useState("");

  const projectRef = useRef(project.id);
  projectRef.current = project.id;
  const listReqRef = useRef(0);
  const detailReqRef = useRef(0);
  useEffect(() => {
    return () => {
      projectRef.current = "";
      listReqRef.current++;
      detailReqRef.current++;
    };
  }, []);

  const loadAssets = useCallback(async () => {
    const pid = project.id;
    const req = ++listReqRef.current;
    setLoading(true);
    setError("");
    try {
      const list = await assetsList(pid);
      if (projectRef.current !== pid || listReqRef.current !== req) return;
      setAssets(list);
    } catch (err) {
      if (projectRef.current !== pid || listReqRef.current !== req) return;
      setAssets(null);
      setError(errorText(err));
    } finally {
      if (projectRef.current === pid && listReqRef.current === req) setLoading(false);
    }
  }, [project.id]);

  const loadDetail = useCallback(
    async (assetId: string) => {
      const pid = project.id;
      const req = ++detailReqRef.current;
      setDetailLoading(true);
      setDetailError("");
      try {
        const next = await assetDetail(pid, assetId);
        if (projectRef.current !== pid || detailReqRef.current !== req) return;
        setDetail(next);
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
    setAssets(null);
    setSelectedId(null);
    setDetail(null);
    setDetailError("");
    setDetailLoading(false);
    setFocusNote("");
    setQuery("");
    setKindFilter("");
    setSortBy("last_seen");
    listReqRef.current++;
    detailReqRef.current++;
    void loadAssets();
  }, [project.id, loadAssets]);

  useEffect(() => {
    if (!assets) return;
    if (focusAsset) {
      const wantedId = focusAsset.id?.trim();
      const wantedValue = focusAsset.value?.trim().toLowerCase();
      const match = assets.find(
        (a) => (wantedId && a.id === wantedId) || (wantedValue && a.value.toLowerCase() === wantedValue),
      );
      if (match) {
        setSelectedId(match.id);
        setFocusNote("");
        return;
      }
      setFocusNote(
        `No project asset matches ${focusAsset.value || focusAsset.id || "the selected finding asset"}.`,
      );
      return;
    }
    if (!selectedId && assets.length > 0) setSelectedId(assets[0].id);
  }, [assets, focusAsset, selectedId]);

  useEffect(() => {
    if (!selectedId) {
      detailReqRef.current++;
      setDetail(null);
      setDetailError("");
      setDetailLoading(false);
      return;
    }
    void loadDetail(selectedId);
  }, [selectedId, loadDetail]);

  const kinds = useMemo(() => {
    const present = new Set((assets ?? []).map((a) => a.kind));
    return KIND_ORDER.filter((k) => present.has(k)).concat(
      [...present].filter((k) => !KIND_ORDER.includes(k)).sort(),
    );
  }, [assets]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    const list = (assets ?? []).filter((a) => {
      if (kindFilter && a.kind !== kindFilter) return false;
      if (!q) return true;
      return (
        a.value.toLowerCase().includes(q) ||
        (a.host ?? "").toLowerCase().includes(q) ||
        (a.ip ?? "").toLowerCase().includes(q) ||
        (a.service ?? "").toLowerCase().includes(q) ||
        (a.tech ?? "").toLowerCase().includes(q)
      );
    });
    return list.slice().sort((a, b) => {
      switch (sortBy) {
        case "first_seen":
          return a.firstSeen - b.firstSeen || a.value.localeCompare(b.value);
        case "kind":
          return kindRank(a.kind) - kindRank(b.kind) || a.value.localeCompare(b.value);
        case "value":
          return a.value.localeCompare(b.value);
        default:
          return b.lastSeen - a.lastSeen || a.value.localeCompare(b.value);
      }
    });
  }, [assets, kindFilter, query, sortBy]);

  return (
    <section className="project-panel project-assets-panel pp-project-assets" aria-label="Project assets">
      <div className="project-panel-head">
        <div>
          <div className="section-label">Assets</div>
          <p className="project-panel-sub">
            Observed assets for this project. Discovery never authorizes a target — verify
            Authorized Scope before assessment.
          </p>
        </div>
        {assets && (
          <span className="project-panel-count mono">
            {filtered.length === assets.length
              ? `${assets.length} observed`
              : `${filtered.length} of ${assets.length}`}
          </span>
        )}
      </div>

      {loading && <p className="project-panel-sub" role="status">Loading assets…</p>}
      {error && (
        <div className="project-inline-error project-inline-error--action" role="alert">
          <span className="project-inline-error-text">
            <AlertTriangleIcon size={13} /> Could not load assets. <span className="project-error-detail">{error}</span>
          </span>
          <button type="button" className="btn btn--ghost btn--sm" onClick={() => void loadAssets()}>
            Retry
          </button>
        </div>
      )}

      {!loading && !error && assets && assets.length === 0 && (
        <div className="project-empty project-empty--reports">
          <span className="project-empty-icon" aria-hidden="true">
            <FolderIcon size={18} />
          </span>
          <div className="project-empty-copy">
            <div className="project-empty-title">No assets observed yet</div>
            <p>
              Run discovery or recon workflows in a project chat (for example host discovery,
              port scan, or HTTP probing) to populate the asset inventory.
            </p>
          </div>
        </div>
      )}

      {!loading && !error && assets && assets.length > 0 && (
        <div className="project-asset-layout">
          <div className="project-asset-inventory">
            <div className="project-asset-filters">
              <div className="project-search-field">
                <SearchIcon size={13} />
                <input
                  className="input"
                  type="search"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="Search assets…"
                  aria-label="Search assets"
                />
              </div>
              <span className="pp-select-control">
                <select
                  value={kindFilter}
                  onChange={(e) => setKindFilter(e.target.value)}
                  aria-label="Filter assets by type"
                >
                  <option value="">All types</option>
                  {kinds.map((k) => (
                    <option key={k} value={k}>
                      {k}
                    </option>
                  ))}
                </select>
                <ChevronDownIcon size={12} />
              </span>
              <span className="pp-select-control">
                <select
                  value={sortBy}
                  onChange={(e) => setSortBy(e.target.value as typeof sortBy)}
                  aria-label="Sort assets"
                >
                  <option value="last_seen">Recently seen</option>
                  <option value="first_seen">First seen</option>
                  <option value="kind">Type</option>
                  <option value="value">Value A–Z</option>
                </select>
                <ChevronDownIcon size={12} />
              </span>
            </div>

            {filtered.length === 0 ? (
              <p className="project-panel-sub">No assets match the current filters.</p>
            ) : (
              <>
                <div className="project-asset-list-head" aria-hidden="true">
                  <span>Type</span>
                  <span>Asset</span>
                  <span>Last seen</span>
                  <span />
                </div>
                <ul className="project-asset-list" aria-label="Project asset inventory">
                  {filtered.map((a) => {
                    const context = [a.service || a.tech, a.host && a.host !== a.value ? a.host : ""]
                      .filter(Boolean)
                      .join(" · ");
                    return (
                      <li key={a.id}>
                        <button
                          type="button"
                          className={`project-asset-row ${selectedId === a.id ? "is-selected" : ""}`}
                          onClick={() => {
                            setSelectedId(a.id);
                            setFocusNote("");
                          }}
                          aria-pressed={selectedId === a.id}
                        >
                          <span className="project-asset-kind mono">
                            {assetIcon(a.kind)}
                            {a.kind}
                          </span>
                          <span className="project-asset-row-main">
                            <span className="project-asset-value mono">{a.value}</span>
                            <span className="project-asset-row-meta">
                              {context || "Observed asset"}
                            </span>
                          </span>
                          <span className="project-asset-row-seen mono">{fmtDate(a.lastSeen)}</span>
                          <ChevronRightIcon size={12} />
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </>
            )}
          </div>

          <div className="project-asset-detail" aria-live="polite">
            {focusNote && <p className="project-panel-sub">{focusNote}</p>}
            {!selectedId && <p className="project-panel-sub">Select an asset to inspect its context and provenance.</p>}
            {detailLoading && <p className="project-panel-sub" role="status">Loading asset details…</p>}
            {detailError && (
              <div className="project-inline-error project-inline-error--action" role="alert">
                <span className="project-inline-error-text">
                  <AlertTriangleIcon size={13} /> Could not load asset details.{" "}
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
              <div className="project-asset-detail-body">
                <div className="project-asset-detail-head">
                  <span className="pill mono">{detail.asset.kind}</span>
                  <h3 className="project-asset-detail-title mono">{detail.asset.value}</h3>
                </div>
                <p className="project-asset-authorization-note">
                  Observed asset only — never automatically an authorized assessment target.
                </p>

                <div className="project-subsection">
                  <div className="section-label">Observation context</div>
                  <dl className="project-detail-grid">
                    <div>
                      <dt>First seen</dt>
                      <dd>{fmtDate(detail.asset.firstSeen)}</dd>
                    </div>
                    <div>
                      <dt>Last seen</dt>
                      <dd>{fmtDate(detail.asset.lastSeen)}</dd>
                    </div>
                    {detail.asset.host && (
                      <div>
                        <dt>Host</dt>
                        <dd className="mono">{detail.asset.host}</dd>
                      </div>
                    )}
                    {detail.asset.ip && (
                      <div>
                        <dt>IP</dt>
                        <dd className="mono">{detail.asset.ip}</dd>
                      </div>
                    )}
                    {detail.asset.service && (
                      <div>
                        <dt>Service</dt>
                        <dd>{detail.asset.service}</dd>
                      </div>
                    )}
                    {detail.asset.tech && (
                      <div>
                        <dt>Technology</dt>
                        <dd>{detail.asset.tech}</dd>
                      </div>
                    )}
                  </dl>
                  {detail.asset.metaJson && (
                    <details className="project-scope-terms">
                      <summary>Asset metadata</summary>
                      <pre className="evidence-pre mono">{detail.asset.metaJson}</pre>
                    </details>
                  )}
                </div>

                <div className="project-subsection">
                  <div className="section-label">Related findings ({detail.relatedFindings.length})</div>
                  {detail.relatedFindings.length === 0 ? (
                    <p className="project-panel-sub">No findings reference this asset.</p>
                  ) : (
                    <ul className="project-asset-findings">
                      {detail.relatedFindings.map((rel) => (
                        <li key={rel.finding.id} className="project-asset-finding">
                          <button
                            type="button"
                            className="project-asset-finding-main"
                            onClick={() => onOpenFinding(rel.finding.id)}
                          >
                            <span className={`pill ${severityPillClass(rel.finding.severity)} pp-severity`}>
                              {rel.finding.severity}
                            </span>
                            <span className="project-asset-finding-title">{rel.finding.title}</span>
                            <span className="project-row-meta">{rel.finding.state || "draft"}</span>
                            <ChevronRightIcon size={12} />
                          </button>
                          {rel.evidence.length > 0 && (
                            <div className="project-asset-finding-evidence">
                              <EvidenceList projectId={project.id} refs={rel.evidence} compact />
                            </div>
                          )}
                        </li>
                      ))}
                    </ul>
                  )}
                </div>

                <div className="project-subsection">
                  <div className="section-label">Related assets ({detail.edges.length})</div>
                  {detail.edges.length === 0 ? (
                    <p className="project-panel-sub">No recorded relationships with other assets.</p>
                  ) : (
                    <ul className="project-row-list">
                      {detail.edges.map((e) => (
                        <li key={`${e.direction}-${e.relation}-${e.asset.id}`}>
                          <button
                            type="button"
                            className="project-ws-row"
                            onClick={() => setSelectedId(e.asset.id)}
                          >
                            <span className="pill mono">{e.relation}</span>
                            <span className="project-row-main mono">{e.asset.value}</span>
                            <span className="project-row-meta">{e.direction}</span>
                            <ChevronRightIcon size={12} />
                          </button>
                        </li>
                      ))}
                    </ul>
                  )}
                </div>

                <div className="project-subsection">
                  <div className="section-label">Coverage and provenance</div>
                  {detail.observations.length === 0 && detail.coverage.length === 0 ? (
                    <p className="project-panel-sub">
                      No task-level observation or coverage provenance is recorded for this asset yet.
                    </p>
                  ) : (
                    <ul className="project-row-list project-provenance-list">
                      {detail.observations.map((o) => (
                        <li key={o.id} className="project-provenance-row">
                          <span className="project-row-main">
                            {o.sourceTool || "unknown source"} · {fmtDate(o.observedAt)}
                          </span>
                          {o.taskId && (
                            <button
                              type="button"
                              className="btn btn--ghost btn--sm"
                              onClick={() => onOpenTask?.(o.taskId!)}
                              disabled={!onOpenTask}
                            >
                              <TerminalIcon size={11} /> Task {o.taskId.slice(0, 10)}…
                            </button>
                          )}
                          {o.conversationId && (
                            <span className="project-row-meta mono">conv {o.conversationId.slice(0, 10)}…</span>
                          )}
                        </li>
                      ))}
                      {detail.coverage.map((c) => (
                        <li key={c.id} className="project-provenance-row">
                          <span className="project-row-main">
                            Coverage · {c.technique} · {c.status}
                          </span>
                          {c.sourceTool && <span className="project-row-meta">{c.sourceTool}</span>}
                          {c.taskId && (
                            <button
                              type="button"
                              className="btn btn--ghost btn--sm"
                              onClick={() => onOpenTask?.(c.taskId!)}
                              disabled={!onOpenTask}
                            >
                              <TerminalIcon size={11} /> Task {c.taskId.slice(0, 10)}…
                            </button>
                          )}
                        </li>
                      ))}
                    </ul>
                  )}
                </div>
              </div>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
