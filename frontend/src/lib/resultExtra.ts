/**
 * resultExtra — membaca kolom `extra` baris hasil scanner.
 *
 * Setiap tool menulis JSON berbeda ke kolom ini (port_scan hanya
 * {"service"}, http_probe menulis status/server/tech, ip_geo menulis
 * koordinat dan ASN). UI tidak boleh tahu tool mana yang menulis, jadi
 * di sini hanya ada aturan umum: ambil skalar yang dikenal, sisanya
 * tetap terlihat di panel JSON mentah.
 */

import type { ResultRow } from "./wails";

export interface ExtraFact {
  label: string;
  value: string;
  tone?: "ok" | "warn" | "error" | "info";
}

/** Kunci yang ditonjolkan, urut sesuai kepentingan bagi pembaca temuan. */
const FACT_LABELS: Array<[string, string]> = [
  ["severity", "Severity"],
  ["cvss_severity", "CVSS severity"],
  ["cvss", "CVSS score"],
  ["epss", "EPSS"],
  ["kev", "Known exploited"],
  ["ransomware", "Ransomware"],
  ["cve", "CVE"],
  ["status", "HTTP status"],
  ["title", "Title"],
  ["server", "Server"],
  ["framework", "Framework"],
  ["tech", "Tech"],
  ["tls", "TLS"],
  ["redirect_to", "Redirects to"],
  ["service", "Service"],
  ["version", "Version"],
  ["banner", "Banner"],
  ["os", "OS"],
  ["ip", "IP"],
  ["country", "Country"],
  ["region", "Region"],
  ["city", "City"],
  ["asn", "ASN"],
  ["org", "Org"],
  ["isp", "ISP"],
  ["latitude", "Latitude"],
  ["longitude", "Longitude"],
];

/** Nilai skalar jadi teks; objek/array kosong dilewati. */
function formatValue(v: unknown): string | null {
  if (v === null || v === undefined) return null;
  if (typeof v === "boolean") return v ? "yes" : "no";
  if (typeof v === "number") return Number.isFinite(v) ? String(v) : null;
  if (typeof v === "string") {
    const s = v.trim();
    return s === "" ? null : s;
  }
  if (Array.isArray(v)) {
    const parts = v.filter((x) => typeof x === "string" || typeof x === "number").map(String);
    return parts.length > 0 ? parts.join(", ") : null;
  }
  return null;
}

/** Tingkat keparahan → warna, memakai kosakata yang dipakai tool. */
function toneFor(key: string, value: string): ExtraFact["tone"] | undefined {
  if (key === "kev" && value === "yes") return "error";
  if (key === "ransomware" && value.toLowerCase() === "known") return "error";
  switch (value.toLowerCase()) {
    case "critical":
    case "high":
      return "error";
    case "medium":
    case "moderate":
      return "warn";
    case "low":
      return "info";
  }
  return undefined;
}

/** parseExtra mengembalikan objek `extra`, atau null kalau kosong/rusak. */
export function parseExtra(raw?: string): Record<string, unknown> | null {
  if (!raw) return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
    return Object.keys(parsed).length > 0 ? (parsed as Record<string, unknown>) : null;
  } catch {
    return null;
  }
}

/** extraFacts menyaring `extra` jadi daftar fakta yang layak ditonjolkan. */
export function extraFacts(obj: Record<string, unknown>): ExtraFact[] {
  const facts: ExtraFact[] = [];
  for (const [key, label] of FACT_LABELS) {
    const value = formatValue(obj[key]);
    if (value === null) continue;
    facts.push({ label, value, tone: toneFor(key, value) });
  }
  return facts;
}

export interface TargetGroup {
  target: string;
  rows: ResultRow[];
}

/**
 * groupByTarget mengelompokkan baris per host, mempertahankan urutan
 * kemunculan pertama — urutan itu mengikuti sort yang dipilih user, jadi
 * grup tidak boleh diurutkan ulang sendiri.
 */
export function groupByTarget(rows: ResultRow[]): TargetGroup[] {
  const groups = new Map<string, TargetGroup>();
  for (const row of rows) {
    const existing = groups.get(row.target);
    if (existing) existing.rows.push(row);
    else groups.set(row.target, { target: row.target, rows: [row] });
  }
  return [...groups.values()];
}
