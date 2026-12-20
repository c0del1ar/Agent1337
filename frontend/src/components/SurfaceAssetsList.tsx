import { useEffect, useMemo, useState } from "react";
import { assetsList, assetCounts, coverageList, type Asset, type CoverageEntry } from "../lib/wails";
import { useChatStore } from "../stores/chatStore";

const KIND_ORDER = ["domain", "host", "ip", "url", "service", "tech", "other"] as const;

function kindRank(kind: string): number {
  const idx = KIND_ORDER.indexOf(kind as (typeof KIND_ORDER)[number]);
  return idx < 0 ? KIND_ORDER.length : idx;
}

/** Proyek aktif percakapan (atau pilihan workspace berikutnya). */
export function activeProjectId(state: {
  activeConvId: string | null;
  conversations: { id: string; workspaceId?: string }[];
  pendingWorkspaceId: string | null;
}): string {
  return (
    (state.activeConvId
      ? state.conversations.find((c) => c.id === state.activeConvId)?.workspaceId
      : "") ||
    state.pendingWorkspaceId ||
    ""
  );
}

export function SurfaceAssetsList() {
  const projectId = useChatStore((s) => activeProjectId(s));
  const [assets, setAssets] = useState<Asset[]>([]);
  const [coverage, setCoverage] = useState<CoverageEntry[]>([]);
  const [kindCounts, setKindCounts] = useState<Record<string, number>>({});
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    let cancelled = false;
    if (!projectId) {
      setAssets([]);
      setCoverage([]);
      setKindCounts({});
      setLoaded(false);
      return;
    }
    Promise.all([assetsList(projectId), assetCounts(projectId), coverageList(projectId)])
      .then(([a, c, cov]) => {
        if (cancelled) return;
        setAssets(a);
        setKindCounts(c);
        setCoverage(cov);
        setLoaded(true);
      })
      .catch(() => {
        if (cancelled) return;
        setAssets([]);
        setKindCounts({});
        setCoverage([]);
        setLoaded(true);
      });
    return () => {
      cancelled = true;
    };
  }, [projectId]);

  const sorted = useMemo(
    () => [...assets].sort((a, b) => kindRank(a.kind) - kindRank(b.kind) || b.lastSeen - a.lastSeen),
    [assets],
  );

  if (!projectId) {
    return (
      <div className="surface-assets-empty" data-testid="surface-assets-empty">
        Open a conversation inside a project to inspect its persisted asset graph.
      </div>
    );
  }

  return (
    <div className="surface-assets-panel" data-testid="surface-assets-panel">
      <div className="surface-assets-head">
        <span className="surface-assets-title">Asset Graph</span>
        <span className="mono surface-assets-count">{assets.length}</span>
      </div>

      {Object.keys(kindCounts).length > 0 && (
        <div className="surface-assets-kinds">
          {KIND_ORDER.filter((k) => (kindCounts[k] ?? 0) > 0).map((k) => (
            <span key={k} className="pill surface-asset-kind-pill mono">
              {kindCounts[k]} {k}
            </span>
          ))}
        </div>
      )}

      {!loaded && <div className="surface-assets-empty">Loading assets…</div>}

      {loaded && sorted.length === 0 && (
        <div className="surface-assets-empty">
          No persisted assets yet — run recon (discover_hosts, port_scan, http_probe) or use asset_upsert.
        </div>
      )}

      {loaded && sorted.length > 0 && (
        <ul className="surface-assets-list" aria-label="Persisted project assets">
          {sorted.map((a) => (
            <li key={a.id} className="surface-asset-row">
              <span className="surface-asset-kind mono">{a.kind}</span>
              <span className="surface-asset-value mono">{a.value}</span>
              {a.service && <span className="surface-asset-meta">{a.service}</span>}
              {a.tech && <span className="surface-asset-meta">{a.tech}</span>}
            </li>
          ))}
        </ul>
      )}

      {coverage.length > 0 && (
        <div className="surface-coverage-list" data-testid="surface-coverage-list">
          <div className="surface-assets-head">
            <span className="surface-assets-title">Coverage Ledger</span>
            <span className="mono surface-assets-count">{coverage.length}</span>
          </div>
          <ul className="surface-coverage-rows">
            {coverage.slice(0, 20).map((c) => (
              <li key={c.id} className="surface-coverage-row">
                <span className="surface-asset-value mono">{c.asset}</span>
                <span className="surface-asset-meta">{c.technique}</span>
                <span className={`pill surface-coverage-status is-${c.status}`}>{c.status}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
