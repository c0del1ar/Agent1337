/**
 * geo — menaruh baris hasil yang punya koordinat di atas peta dunia.
 *
 * Satu-satunya tool yang menulis latitude/longitude adalah `ip_geo`, dan
 * nilainya ada di kolom `extra` bersama country/city/asn. Modul ini tidak
 * peduli tool mana yang menulis: apa pun yang punya sepasang koordinat
 * valid akan tampil.
 */

import { parseExtra } from "./resultExtra";
import type { ResultRow } from "./wails";
import { WORLD_H, WORLD_W } from "./worldLand";

/** Titik dengan koordinat, sudah diproyeksikan ke ruang viewBox peta. */
export interface GeoPoint {
  /** Kunci stabil: koordinat yang sudah dibulatkan, dipakai juga untuk merge. */
  key: string;
  lat: number;
  lon: number;
  /** Posisi di viewBox 720x360. */
  x: number;
  y: number;
  /** Target pertama yang jatuh di koordinat ini. */
  target: string;
  /** Semua target di koordinat ini (geolokasi kota bisa menumpuk). */
  targets: string[];
  count: number;
  city?: string;
  country?: string;
  countryCode?: string;
  org?: string;
}

/** Satu baris negara beserta jumlah host di dalamnya. */
export interface CountryTally {
  country: string;
  count: number;
}

/**
 * project memetakan lon/lat ke viewBox peta (equirectangular).
 * Rumusnya sama dengan yang dipakai menghasilkan WORLD_LAND_PATH; kalau
 * salah satunya berubah, titik akan melayang di lepas pantai.
 */
export function project(lon: number, lat: number): { x: number; y: number } {
  return {
    x: ((lon + 180) / 360) * WORLD_W,
    y: ((90 - lat) / 180) * WORLD_H,
  };
}

/** Angka koordinat dari payload tool; string numerik juga diterima. */
function coord(v: unknown, max: number): number | null {
  const n = typeof v === "number" ? v : typeof v === "string" ? Number(v.trim()) : NaN;
  if (!Number.isFinite(n)) return null;
  if (n < -max || n > max) return null;
  return n;
}

function text(v: unknown): string | undefined {
  if (typeof v !== "string") return undefined;
  const s = v.trim();
  return s === "" ? undefined : s;
}

/**
 * geoPoints menyaring baris yang bisa diletakkan di peta.
 *
 * Baris tanpa koordinat valid dilewati, bukan ditaruh di (0,0): ip_geo
 * menulis state `private`/`reserved`/`error` tanpa latitude/longitude, dan
 * menggambarnya di Teluk Guinea akan menjadi klaim yang salah.
 */
export function geoPoints(rows: ResultRow[]): GeoPoint[] {
  const byKey = new Map<string, GeoPoint>();
  for (const row of rows) {
    const extra = parseExtra(row.extra);
    if (!extra) continue;
    const lat = coord(extra.latitude, 90);
    const lon = coord(extra.longitude, 180);
    if (lat === null || lon === null) continue;

    const key = `${lat.toFixed(2)},${lon.toFixed(2)}`;
    const seen = byKey.get(key);
    if (seen) {
      // Dua host di kota yang sama berbagi satu titik: menggambar dua
      // lingkaran identik hanya membuat titiknya tampak lebih besar
      // tanpa memberi tahu apa pun. `count` mengikuti jumlah host unik,
      // bukan jumlah baris — satu host yang dipindai dua kali tetap satu.
      if (!seen.targets.includes(row.target)) {
        seen.targets.push(row.target);
        seen.count = seen.targets.length;
      }
      continue;
    }
    const { x, y } = project(lon, lat);
    byKey.set(key, {
      key,
      lat,
      lon,
      x,
      y,
      target: row.target,
      targets: [row.target],
      count: 1,
      city: text(extra.city),
      country: text(extra.country),
      countryCode: text(extra.country_code),
      org: text(extra.org),
    });
  }
  return [...byKey.values()];
}

/** placeLabel merangkum lokasi satu titik untuk tooltip dan daftar. */
export function placeLabel(p: GeoPoint): string {
  return [p.city, p.country].filter(Boolean).join(", ");
}

/**
 * countryTallies menghitung host per negara, terbanyak dulu.
 *
 * Satuannya host, bukan penanda: klaster dunia menggabungkan beberapa kota
 * menjadi satu titik, tetapi negara yang menampung dua host tetap harus
 * terbaca "2" — sama dengan angka di kepala panel. Karena itu fungsi ini
 * membaca titik (yang masih membawa country), bukan klaster. Titik tanpa
 * country dihitung sebagai "Unknown" supaya totalnya cocok.
 */
export function countryTallies(points: GeoPoint[], max = 5): CountryTally[] {
  const counts = new Map<string, number>();
  for (const p of points) {
    const name = p.country ?? p.countryCode ?? "Unknown";
    counts.set(name, (counts.get(name) ?? 0) + p.count);
  }
  return [...counts.entries()]
    .map(([country, count]) => ({ country, count }))
    .sort((a, b) => (b.count !== a.count ? b.count - a.count : a.country.localeCompare(b.country)))
    .slice(0, max);
}

/** formatCoord menampilkan koordinat dengan arah, mis. "51.51°N 0.13°W". */
export function formatCoord(lat: number, lon: number): string {
  const ns = lat >= 0 ? "N" : "S";
  const ew = lon >= 0 ? "E" : "W";
  return `${Math.abs(lat).toFixed(2)}°${ns} ${Math.abs(lon).toFixed(2)}°${ew}`;
}

/**
 * Satu penanda di peta: satu titik, atau beberapa titik yang saling
 * menimpa pada skala dunia.
 */
export interface GeoCluster {
  key: string;
  x: number;
  y: number;
  lat: number;
  lon: number;
  /** Jumlah host di dalam klaster. */
  count: number;
  targets: string[];
  /** Label tempat yang berbeda di dalam klaster, urut sesuai kemunculan. */
  places: string[];
}

/**
 * CLUSTER_RADIUS adalah jarak (dalam satuan viewBox 720x360) di bawah mana
 * dua penanda akan saling menutupi. Inti penanda terbesar berjari-jari 4.6,
 * jadi dua inti bertabrakan saat jaraknya kurang dari ~9.2; 10 memberi
 * sedikit ruang. Pada lebar render 518 px, 10 satuan ≈ 7 px.
 */
export const CLUSTER_RADIUS = 10;

/**
 * clusterPoints menggabungkan penanda yang saling menimpa.
 *
 * Tanpa ini, dua host di kota yang sama (San Francisco dan Mountain View
 * berjarak <1 px pada skala dunia) tampil sebagai satu bercak dengan label
 * hitungan milik salah satunya — angka di peta lalu tidak cocok dengan
 * jumlah host yang sebenarnya. Klaster berjangkar pada anggota dengan host
 * terbanyak dan tidak digeser: posisinya selalu koordinat nyata salah satu
 * host, bukan rata-rata yang tidak dimiliki host mana pun.
 */
export function clusterPoints(
  points: GeoPoint[],
  radius = CLUSTER_RADIUS,
): GeoCluster[] {
  // Urutan asli dipertahankan sebagai pemecah seri supaya daftar host di
  // klaster mengikuti urutan baris (seq), bukan urutan hash.
  const firstSeen = new Map<string, number>();
  points.forEach((p, i) => {
    for (const t of p.targets) if (!firstSeen.has(t)) firstSeen.set(t, i);
  });
  const rank = (p: GeoPoint) => firstSeen.get(p.targets[0]) ?? 0;

  // Terpadat dulu supaya klaster berjangkar di lokasi dengan host
  // terbanyak; seri diselesaikan dengan urutan asli agar deterministik.
  const sorted = [...points].sort(
    (a, b) => b.count - a.count || rank(a) - rank(b),
  );
  const clusters: GeoCluster[] = [];
  for (const p of sorted) {
    const host = clusters.find((c) => Math.hypot(c.x - p.x, c.y - p.y) < radius);
    if (!host) {
      clusters.push({
        key: p.key,
        x: p.x,
        y: p.y,
        lat: p.lat,
        lon: p.lon,
        count: p.count,
        targets: [...p.targets],
        places: placeLabel(p) ? [placeLabel(p)] : [],
      });
      continue;
    }
    host.count += p.count;
    for (const t of p.targets) if (!host.targets.includes(t)) host.targets.push(t);
    const place = placeLabel(p);
    if (place && !host.places.includes(place)) host.places.push(place);
  }
  // Anggota digabung dalam urutan kepadatan, jadi targets perlu diurutkan
  // ulang ke urutan baris supaya tooltip tidak melompat-lompat.
  for (const c of clusters) {
    c.targets.sort(
      (a, b) =>
        (firstSeen.get(a) ?? Number.MAX_SAFE_INTEGER) -
        (firstSeen.get(b) ?? Number.MAX_SAFE_INTEGER),
    );
  }
  return clusters;
}

/** clusterLabel merangkum tempat satu klaster untuk tooltip dan daftar. */
export function clusterLabel(c: GeoCluster): string {
  if (c.places.length === 0) return "";
  if (c.places.length === 1) return c.places[0];
  return `${c.places[0]} +${c.places.length - 1} more`;
}
