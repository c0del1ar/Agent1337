/**
 * attack.ts — menyusun matriks coverage MITRE ATT&CK dari task percakapan.
 *
 * Sumber datanya dua: `ToolList` (mitreId/mitreName/tactic/tacticRank per
 * tool) dan task percakapan (status + verdict deteksi blue team). Tidak
 * ada tabel teknik di sini — kalau UI menyimpan daftar sendiri, daftar itu
 * akan menyimpang dari manifest begitu tool baru ditambahkan.
 *
 * Satu sel matriks = satu teknik. Warna sel menjawab satu pertanyaan:
 * "kalau teknik ini dicoba di engagement ini, apakah defender melihatnya?"
 * Karena itu sel yang tekniknya belum pernah dijalankan tetap tampil
 * (redup, "not run"), bukan hilang: lubang di coverage adalah informasi.
 */

import type { TaskDTO, ToolInfo } from "./wails";

/** DetectionState adalah verdict blue team per task, ditambah dua keadaan turunan. */
export type DetectionState =
  | "detected"
  | "not_detected"
  | "unknown"
  | "unrated"
  | "not_run";

export interface TechniqueCell {
  id: string;
  name: string;
  tactic: string;
  tacticRank: number;
  state: DetectionState;
  /** Jumlah task yang menjalankan teknik ini. */
  runs: number;
  /** Jumlah task yang sudah dinilai. */
  rated: number;
  /** Jumlah task yang dinilai "detected". */
  detected: number;
  tools: string[];
  taskIds: string[];
}

export interface TacticColumn {
  tactic: string;
  rank: number;
  cells: TechniqueCell[];
}

export interface AttackMatrix {
  columns: TacticColumn[];
  techniques: number;
  /** Teknik yang punya minimal satu task. */
  exercised: number;
  rated: number;
  detected: number;
  /** Teknik yang tidak punya taktik yang dikenal. */
  unmapped: TechniqueCell[];
}

/** Urutan prioritas saat beberapa task berbagi satu teknik. */
const STATE_PRIORITY: Record<DetectionState, number> = {
  detected: 5,
  unknown: 4,
  not_detected: 3,
  unrated: 2,
  not_run: 1,
};

export const STATE_LABEL: Record<DetectionState, string> = {
  detected: "Detected",
  not_detected: "Not detected",
  unknown: "Unknown",
  unrated: "Unrated",
  not_run: "Not run",
};

function normalizeDetection(raw: string | undefined): DetectionState {
  switch (raw) {
    case "detected":
    case "not_detected":
    case "unknown":
      return raw;
    default:
      return "unrated";
  }
}

/**
 * worstState memilih verdict yang paling perlu perhatian.
 *
 * "detected" menang atas yang lain karena satu teknik yang terdeteksi
 * berarti defender punya jalur melihatnya — itu kesimpulan yang lebih
 * kuat daripada "not_detected" pada run lain di teknik yang sama. Kalau
 * tidak ada yang terdeteksi, "unknown" menang atas "not_detected" karena
 * "kami tidak tahu" tidak boleh menyamar sebagai "mereka tidak melihat".
 */
function worstState(a: DetectionState, b: DetectionState): DetectionState {
  return STATE_PRIORITY[b] > STATE_PRIORITY[a] ? b : a;
}

/**
 * buildAttackMatrix menyusun kolom per taktik dari manifest tool.
 *
 * `tasks` boleh berisi task dari tool apa pun; task tanpa MitreID tidak
 * masuk matriks. `tools` menentukan daftar teknik yang mungkin — teknik
 * yang tidak pernah dijalankan tetap muncul sebagai sel "not_run".
 */
export function buildAttackMatrix(
  tasks: TaskDTO[],
  tools: ToolInfo[],
): AttackMatrix {
  const byTechnique = new Map<string, { id: string; name: string; tactic: string; rank: number }>();
  const toolByName = new Map<string, ToolInfo>();
  for (const tool of tools) {
    toolByName.set(tool.name, tool);
    const id = tool.mitreId?.trim();
    if (!id) continue;
    if (!byTechnique.has(id)) {
      byTechnique.set(id, {
        id,
        name: tool.mitreName ?? "",
        tactic: tool.tactic ?? "",
        rank: typeof tool.tacticRank === "number" ? tool.tacticRank : -1,
      });
    }
  }

  const cells = new Map<string, TechniqueCell>();
  for (const [id, meta] of byTechnique) {
    cells.set(id, {
      id,
      name: meta.name,
      tactic: meta.tactic,
      tacticRank: meta.rank,
      state: "not_run",
      runs: 0,
      rated: 0,
      detected: 0,
      tools: [],
      taskIds: [],
    });
  }

  for (const task of tasks) {
    const tool = toolByName.get(task.tool);
    const id = tool?.mitreId?.trim();
    if (!id) continue;
    const cell = cells.get(id);
    if (!cell) continue;

    const state = normalizeDetection(task.detection);
    cell.runs += 1;
    if (state !== "unrated") cell.rated += 1;
    if (state === "detected") cell.detected += 1;
    cell.state = cell.state === "not_run" ? state : worstState(cell.state, state);
    if (!cell.tools.includes(task.tool)) cell.tools.push(task.tool);
    cell.taskIds.push(task.id);
  }

  const columns = new Map<string, TacticColumn>();
  const unmapped: TechniqueCell[] = [];
  for (const cell of cells.values()) {
    if (cell.tacticRank < 0 || !cell.tactic) {
      unmapped.push(cell);
      continue;
    }
    let col = columns.get(cell.tactic);
    if (!col) {
      col = { tactic: cell.tactic, rank: cell.tacticRank, cells: [] };
      columns.set(cell.tactic, col);
    }
    col.cells.push(cell);
  }

  const ordered = [...columns.values()].sort((a, b) => a.rank - b.rank);
  for (const col of ordered) {
    col.cells.sort((a, b) => a.id.localeCompare(b.id));
  }
  unmapped.sort((a, b) => a.id.localeCompare(b.id));

  let exercised = 0;
  let rated = 0;
  let detected = 0;
  for (const cell of cells.values()) {
    if (cell.runs > 0) exercised += 1;
    if (cell.rated > 0) rated += 1;
    if (cell.detected > 0) detected += 1;
  }

  return {
    columns: ordered,
    techniques: cells.size,
    exercised,
    rated,
    detected,
    unmapped,
  };
}

/**
 * coverageText merangkum seberapa banyak matriks yang sudah dinilai.
 * Kalimat ini sengaja menyebut angka mentah, bukan persentase: "3/38"
 * membuat ukuran sampel terlihat, "8%" menyamarkan bahwa itu tiga task.
 */
export function coverageText(m: AttackMatrix): string {
  if (m.techniques === 0) return "no techniques";
  return `${m.rated}/${m.techniques} rated · ${m.detected} detected`;
}
