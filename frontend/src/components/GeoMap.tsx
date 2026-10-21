import { useMemo, useState } from "react";
import { formatCoord, placeLabel, type GeoPoint } from "../lib/geo";
import { WORLD_H, WORLD_LAND_PATH, WORLD_W } from "../lib/worldLand";

export interface GeoMapProps {
  points: GeoPoint[];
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
export function GeoMap({ points, maxWidth = 520 }: GeoMapProps) {
  const [active, setActive] = useState<string | null>(null);

  // Titik dengan banyak target digambar lebih besar: satu titik yang
  // menampung sepuluh host lebih penting daripada satu host sendirian.
  const sorted = useMemo(
    () => [...points].sort((a, b) => a.count - b.count),
    [points],
  );
  const activePoint = active ? sorted.find((p) => p.key === active) : undefined;
  const maxCount = sorted.reduce((m, p) => Math.max(m, p.count), 1);

  return (
    <div className="geo-map" style={{ maxWidth }}>
      <div className="geo-map-frame">
        <svg
          className="geo-map-svg"
          viewBox={`0 0 ${WORLD_W} ${WORLD_H}`}
          role="img"
          aria-label={`World map with ${points.length} geolocated ${points.length === 1 ? "host" : "hosts"}`}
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
            {sorted.map((p) => {
              const isActive = p.key === active;
              // Radius inti 2.4–4.6 px: cukup terlihat di 720 px, tidak
              // menutupi kota tetangga di Eropa.
              const r = 2.4 + (p.count / maxCount) * 2.2;
              return (
                <g
                  key={p.key}
                  className={`geo-point${isActive ? " is-active" : ""}`}
                  tabIndex={0}
                  role="img"
                  aria-label={`${p.target} — ${placeLabel(p) || formatCoord(p.lat, p.lon)}`}
                  onMouseEnter={() => setActive(p.key)}
                  onFocus={() => setActive(p.key)}
                  onBlur={() => setActive(null)}
                >
                  <circle className="geo-point-halo" cx={p.x} cy={p.y} r={r * 3.4} />
                  <circle className="geo-point-core" cx={p.x} cy={p.y} r={r} />
                  {p.count > 1 && (
                    <text
                      className="geo-point-count"
                      x={p.x}
                      y={p.y - r - 3}
                      textAnchor="middle"
                    >
                      {p.count}
                    </text>
                  )}
                </g>
              );
            })}
          </g>
        </svg>
      </div>

      <div className="geo-readout" aria-live="polite">
        {activePoint ? (
          <>
            <span className="geo-readout-place">
              {placeLabel(activePoint) || "Unknown location"}
            </span>
            <span className="geo-readout-coord mono">
              {formatCoord(activePoint.lat, activePoint.lon)}
            </span>
            <span className="geo-readout-target mono" title={activePoint.targets.join(", ")}>
              {activePoint.targets.length === 1
                ? activePoint.targets[0]
                : `${activePoint.targets.length} hosts`}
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
