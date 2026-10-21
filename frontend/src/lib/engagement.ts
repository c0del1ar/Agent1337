import type { EngagementSummary, EngagementTarget } from "./wails";

/**
 * Urutan severity dari paling berat. Dipakai untuk bar maupun untuk memilih
 * "tingkat terburuk yang ada", jadi urutannya adalah kontrak, bukan selera.
 */
export const SEVERITY_ORDER = ["critical", "high", "medium", "low"] as const;

export type SeverityLevel = (typeof SEVERITY_ORDER)[number];

export interface SeveritySlice {
  level: SeverityLevel;
  count: number;
  /** Porsi terhadap total temuan, 0–100. */
  pct: number;
}

/**
 * severitySlices menyiapkan bar severity. Tingkat tanpa temuan dibuang:
 * segmen berukuran nol hanya menambah legenda tanpa memberi informasi.
 */
export function severitySlices(summary: EngagementSummary): SeveritySlice[] {
  const counts = summary.severity ?? {};
  const total = SEVERITY_ORDER.reduce((n, level) => n + (counts[level] ?? 0), 0);
  if (total <= 0) return [];
  return SEVERITY_ORDER.filter((level) => (counts[level] ?? 0) > 0).map((level) => ({
    level,
    count: counts[level] ?? 0,
    pct: ((counts[level] ?? 0) / total) * 100,
  }));
}

/**
 * worstSeverity mengembalikan tingkat terberat yang muncul. Dipakai sebagai
 * warna aksen tile: satu critical sudah cukup untuk membuat tile berteriak,
 * berapa pun banyak low di sekitarnya.
 */
export function worstSeverity(summary: EngagementSummary): SeverityLevel | null {
  for (const level of SEVERITY_ORDER) {
    if ((summary.severity?.[level] ?? 0) > 0) return level;
  }
  return null;
}

/** hasEngagementSignal: apakah tile ini punya apa pun untuk ditampilkan. */
export function hasEngagementSignal(summary: EngagementSummary): boolean {
  return summary.targets > 0 || summary.openPorts > 0 || summary.findings > 0;
}

/**
 * targetLine merangkum satu target. Bagian yang nol tidak ditulis, supaya
 * "10.0.0.2 · 1 port" tidak menjadi "1 port · 0 findings".
 */
export function targetLine(t: EngagementTarget): string {
  const parts: string[] = [];
  if (t.open > 0) parts.push(`${t.open} port${t.open === 1 ? "" : "s"}`);
  if (t.findings > 0) parts.push(`${t.findings} finding${t.findings === 1 ? "" : "s"}`);
  return parts.join(" · ");
}

/**
 * engagementHeadline kalimat satu baris untuk judul tile. Sengaja tidak
 * memakai kata "engagement" — pengguna melihatnya sebagai "sesi ini".
 */
export function engagementHeadline(summary: EngagementSummary): string {
  if (summary.targets === 0) return "No results recorded yet";
  const hosts = `${summary.targets} host${summary.targets === 1 ? "" : "s"}`;
  if (summary.openPorts > 0) {
    return `${hosts} · ${summary.openPorts} open port${summary.openPorts === 1 ? "" : "s"}`;
  }
  return hosts;
}

/**
 * summarySignature menghasilkan kunci ringan yang berubah ketika hasil
 * agregat mungkin berubah. Dipakai sebagai pemicu refetch: memakai seluruh
 * objek task sebagai dependency akan memicu query DB pada setiap event
 * counter selama scan berjalan.
 */
export function summarySignature(
  tasks: Array<{ id: string; status: string }>,
): string {
  return tasks
    .filter((t) => TERMINAL_STATUSES.has(t.status))
    .map((t) => t.id)
    .sort()
    .join(",");
}

const TERMINAL_STATUSES = new Set([
  "completed",
  "completed_with_errors",
  "failed",
  "canceled",
]);
