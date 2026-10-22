import { useMemo, useState } from "react";
import { clusterLabel, formatCoord, type GeoCluster } from "../lib/geo";
import { WORLD_H, WORLD_LAND_PATH, WORLD_W } from "../lib/worldLand";

export interface GeoMapProps {
  /** Penanda siap gambar — sudah digabung oleh `clusterPoints`. */
  clusters: GeoCluster[];
  /** Lebar maksimum peta; tingginya mengikuti rasio viewBox. */
  maxWidth?: number;
}

/** Garis bantu setiap 30 derajat — cukup untuk membaca posisi tanpa ramai. */
const GRATICULE_LON = Array.from({ length: 13 }, (_, i) => -180 + i * 30);
const GRATICULE_LAT = Array.from({ length: 5 }, (_, i) => -60 + i * 30);

/**
 * GeoMap menggambar titik hasil `ip_geo` di atas peta dunia.
 *
 * Garis pantai adalah konstanta yang sudah diproyeksikan (lihat
 * lib/worldLand.ts), jadi peta tidak butuh jaringan, tile, atau library
 * pemetaan. Titik dan garis pantai memakai rumus proyeksi yang sama
 * (equirectangular), sehingga titik tidak melayang di lepas pantai.
 */
export function GeoMap({ clusters, maxWidth = 520 }: GeoMapProps) {
  const [active, setActive] = useState<string | null>(null);

  // Kecil ke besar: penanda terpadat digambar terakhir, jadi ia yang
  // terlihat saat dua klaster berdekatan. Penanda yang sedang disorot
  // dinaikkan ke paling atas supaya yang dibaca cocok dengan yang ditunjuk.
  const ordered = useMemo(() => {
    const byCount = [...clusters].sort((a, b) => a.count - b.count);
    if (!active) return byCount;
    return [...byCount.filter((c) => c.key !== active), ...byCount.filter((c) => c.key === active)];
  }, [clusters, active]);
  const activeCluster = active ? clusters.find((c) => c.key === active) : undefined;
  const maxCount = clusters.reduce((m, c) => Math.max(m, c.count), 1);
  const hostTotal = clusters.reduce((n, c) => n + c.count, 0);

  return (
    <div className="geo-map" style={{ maxWidth }}>
      <div className="geo-map-frame">
        <svg
          className="geo-map-svg"
          viewBox={`0 0 ${WORLD_W} ${WORLD_H}`}
          role="img"
          aria-label={`World map with ${hostTotal} geolocated ${hostTotal === 1 ? "host" : "hosts"}`}
          onMouseLeave={() => setActive(null)}
        >
          <g className="geo-graticule" aria-hidden="true">
            {GRATICULE_LON.map((lon) => {
              const x = ((lon + 180) / 360) * WORLD_W;
              return (
                <line
                  key={`lon${lon}`}
                  x1={x}
                  y1={0}
                  x2={x}
                  y2={WORLD_H}
                  className={lon === 0 ? "is-prime" : undefined}
                />
              );
            })}
            {GRATICULE_LAT.map((lat) => {
              const y = ((90 - lat) / 180) * WORLD_H;
              return (
                <line
                  key={`lat${lat}`}
                  x1={0}
                  y1={y}
                  x2={WORLD_W}
                  y2={y}
                  className={lat === 0 ? "is-prime" : undefined}
                />
              );
            })}
          </g>

          <path className="geo-land" d={WORLD_LAND_PATH} aria-hidden="true" />

          <g className="geo-points">
            {ordered.map((c) => {
              const isActive = c.key === active;
              // Radius inti 2.4–4.6 px: cukup terlihat di 720 px, tidak
              // menutupi kota tetangga di Eropa.
              const r = 2.4 + (c.count / maxCount) * 2.2;
              const place = clusterLabel(c);
              return (
                <g
                  key={c.key}
                  className={`geo-point${isActive ? " is-active" : ""}`}
                  tabIndex={0}
                  role="img"
                  aria-label={`${c.targets[0]}${c.targets.length > 1 ? ` and ${c.targets.length - 1} more` : ""} — ${place || formatCoord(c.lat, c.lon)}`}
                  onMouseEnter={() => setActive(c.key)}
                  onFocus={() => setActive(c.key)}
                  onBlur={() => setActive(null)}
                >
                  <circle className="geo-point-halo" cx={c.x} cy={c.y} r={r * 3.4} />
                  <circle className="geo-point-core" cx={c.x} cy={c.y} r={r} />
                  {c.count > 1 && (
                    <text className="geo-point-count" x={c.x} y={c.y - r - 3} textAnchor="middle">
                      {c.count}
                    </text>
                  )}
                </g>
              );
            })}
          </g>
        </svg>
      </div>

      <div className="geo-readout" aria-live="polite">
        {activeCluster ? (
          <>
            <span className="geo-readout-place">
              {clusterLabel(activeCluster) || "Unknown location"}
            </span>
            <span className="geo-readout-coord mono">
              {formatCoord(activeCluster.lat, activeCluster.lon)}
            </span>
            <span
              className="geo-readout-target mono"
              title={activeCluster.targets.join(", ")}
            >
              {activeCluster.targets.length === 1
                ? activeCluster.targets[0]
                : `${activeCluster.targets.length} hosts`}
            </span>
          </>
        ) : (
          <span className="geo-readout-hint">
            Hover a point to see which host it belongs to.
          </span>
        )}
      </div>
    </div>
  );
}
