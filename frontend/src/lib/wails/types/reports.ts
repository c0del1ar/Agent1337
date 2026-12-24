// Domain types for reports — re-exported by lib/wails.ts.

// ---- report history + compare ----

/** Satu report proyek yang pernah diexport. */
export interface ReportListItem {
  id: string;
  projectId: string;
  path: string;
  /** Nama file saja — untuk ditampilkan di sidebar. */
  file: string;
  createdAt: number;
  taskCount: number;
}

export interface ReportCoverage {
  total: number;
  rated: number;
  detected: number;
}

export interface ReportMeta {
  id: string;
  path: string;
  createdAt: number;
  taskCount: number;
}

export interface ReportTaskDelta {
  id: string;
  tool: string;
  status: string;
  detection?: string;
  createdAt?: number;
}

export interface ReportTechnique {
  id: string;
  name?: string;
  detection?: string;
  tasks: number;
  tools?: string[];
}

export interface ReportDetectionTransition {
  technique: string;
  name?: string;
  from: string;
  to: string;
}

export interface ReportCounterDelta {
  key: string;
  from: number;
  to: number;
  delta: number;
}

export interface ReportStateDelta {
  state: string;
  from: number;
  to: number;
  delta: number;
}

/** Hasil perbandingan dua report proyek (snapshot → snapshot). */
export interface ReportComparison {
  from: ReportMeta;
  to: ReportMeta;
  fromCoverage: ReportCoverage;
  toCoverage: ReportCoverage;
  tasksAdded: ReportTaskDelta[] | null;
  tasksRemoved: ReportTaskDelta[] | null;
  techniquesGained: ReportTechnique[] | null;
  techniquesLost: ReportTechnique[] | null;
  transitions: ReportDetectionTransition[] | null;
  counterDeltas: ReportCounterDelta[] | null;
  stateDeltas: ReportStateDelta[] | null;
}
