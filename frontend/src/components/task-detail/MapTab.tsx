import { useEffect, useMemo, useState } from "react";
import { GlobeIcon } from "../icons";
import { GeoMap } from "../GeoMap";
import { taskResults, type ResultRow } from "../../lib/wails";
import { useTaskStore } from "../../stores/taskStore";
import { clusterLabel, clusterPoints, countryTallies, formatCoord, geoPoints } from "../../lib/geo";
import { EMPTY_RESULTS } from "./constants";

/** Batas baris yang dipindai untuk koordinat. ip_geo dibatasi 64 target. */
const GEO_ROW_LIMIT = 500;

/**
 * MapTab menaruh host yang punya koordinat di atas peta dunia.
 *
 * Sumbernya kolom `extra`: `ip_geo` menulis latitude/longitude di sana.
 * Baris tanpa koordinat (host privat, lookup gagal) tidak digambar sama
 * sekali — menaruhnya di (0,0) akan menjadi klaim lokasi yang salah.
 */
export function MapTab({ taskId, active }: { taskId: string; active: boolean }) {
  const [rows, setRows] = useState<ResultRow[]>([]);
  const [loaded, setLoaded] = useState(false);
  const liveRows = useTaskStore((s) => s.liveResults[taskId] ?? EMPTY_RESULTS);

  useEffect(() => {
    let cancelled = false;
    setLoaded(false);
    taskResults(taskId, 0, GEO_ROW_LIMIT, {})
      .then((r) => {
        if (!cancelled) setRows(r.rows);
      })
      .catch(() => undefined)
      .finally(() => {
        if (!cancelled) setLoaded(true);
      });
    return () => {
      cancelled = true;
    };
  }, [taskId, active]);

  // Selama run berjalan buffer live lebih baru daripada hasil query yang
  // diambil saat tab dibuka, tetapi query itu tetap memuat baris yang
  // dipancarkan sebelum drawer dibuka. Keduanya digabung per seq supaya
  // peta tidak kehilangan titik hanya karena urutan pembukaan tab.
  const source = useMemo(() => {
    if (!active || liveRows.length === 0) return rows;
    const bySeq = new Map<number, ResultRow>();
    for (const r of rows) bySeq.set(r.seq, r);
    for (const r of liveRows) bySeq.set(r.seq, r);
    return [...bySeq.values()].sort((a, b) => a.seq - b.seq);
  }, [active, rows, liveRows]);
  const points = useMemo(() => geoPoints(source), [source]);
  const countries = useMemo(() => countryTallies(points), [points]);
  // Penanda digabung per jarak layar, bukan per kota: San Francisco dan
  // Mountain View berjarak di bawah satu piksel pada skala dunia, jadi
  // menggambarnya terpisah hanya menghasilkan satu bercak yang labelnya
  // milik salah satu host.
  const clusters = useMemo(() => clusterPoints(points), [points]);
  const hostCount = useMemo(() => points.reduce((n, p) => n + p.targets.length, 0), [points]);

  return (
    <div className="drawer-section">
      <div className="drawer-panel">
        <div className="drawer-panel-head">
          <span className="section-label">Where these hosts are</span>
          <span className="drawer-rule" />
          <span className="drawer-block-meta mono">
            {points.length === 0
              ? "no coordinates"
              : `${hostCount} ${hostCount === 1 ? "host" : "hosts"} · ${clusters.length} ${
                  clusters.length === 1 ? "marker" : "markers"
                }`}
          </span>
        </div>

        {points.length > 0 ? (
          <div className="geo-body">
            <GeoMap clusters={clusters} maxWidth={520} />

            {countries.length > 0 && (
              <div className="geo-countries">
                {countries.map((c) => (
                  <span key={c.country} className="geo-country mono">
                    {c.country}
                    <span className="geo-country-count">{c.count}</span>
                  </span>
                ))}
              </div>
            )}

            <ul className="geo-list">
              {clusters.map((c) => (
                <li key={c.key} className="geo-list-row">
                  <span className="geo-list-place">{clusterLabel(c) || "Unknown location"}</span>
                  <span className="geo-list-coord mono">{formatCoord(c.lat, c.lon)}</span>
                  <span className="geo-list-target mono" title={c.targets.join(", ")}>
                    {c.targets.length === 1 ? c.targets[0] : `${c.targets.length} hosts`}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        ) : (
          <div className="geo-empty">
            <span className="geo-empty-icon" aria-hidden="true">
              <GlobeIcon size={20} />
            </span>
            <strong>{loaded ? "No coordinates in this run" : "Looking for coordinates…"}</strong>
            {loaded && (
              <span>
                Run <code className="mono">ip_geo</code> on the hosts from this engagement to place
                them on the map. Private and reserved addresses are classified offline and have no
                location.
              </span>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
