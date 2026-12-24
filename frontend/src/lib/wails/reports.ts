// Project report history, comparison, export, STIX, and audit export bindings.

import { callBinding, hasBackend } from "./core";
import type { ReportComparison, ReportListItem } from "./types/reports";

export async function conversationExportReport(
  convId: string,
): Promise<string> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<string>("ConversationExportReport", convId);
}

export async function taskExportReport(taskId: string): Promise<string> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<string>("TaskExportReport", taskId);
}

/**
 * Ekspor laporan HTML seluruh proyek (agregat semua percakapan).
 * Hasilnya disimpan di <folder proyek>/Reports/ dan langsung dibuka
 * di browser oleh backend. Mengembalikan path file.
 */
export async function projectExportReport(id: string): Promise<string> {
  return callBinding<string>("ProjectExportReport", id);
}

/** Riwayat report satu proyek, terbaru dulu. */
export async function projectReports(projectId: string): Promise<ReportListItem[]> {
  return callBinding<ReportListItem[]>("ProjectReports", projectId);
}

/**
 * Bandingkan dua report proyek: teknik baru/hilang, transisi deteksi,
 * task baru/hilang, delta counter, dan delta state baris hasil.
 */
export async function projectCompareReports(
  projectId: string,
  fromId: string,
  toId: string,
): Promise<ReportComparison> {
  return callBinding<ReportComparison>("ProjectCompareReports", projectId, fromId, toId);
}

/** Buka file report dari riwayat di aplikasi default. */
export async function projectReportOpen(projectId: string, reportId: string): Promise<void> {
  return callBinding<void>("ProjectReportOpen", projectId, reportId);
}

/**
 * Ekspor IOC proyek sebagai bundle STIX 2.1 JSON (MISP/OpenCTI/CERT).
 * Sumber: artifact iocs.json dari ioc_extract + temuan blocklist_check
 * dan subdomain_takeover. Disimpan di <folder proyek>/Reports/*.stix.json.
 * Error bila proyek belum punya IOC apa pun.
 */
export async function projectExportStix(id: string): Promise<string> {
  return callBinding<string>("ProjectExportStix", id);
}

export async function auditExport(): Promise<string> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<string>("AuditExport");
}
