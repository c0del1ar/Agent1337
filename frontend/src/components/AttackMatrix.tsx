/**
 * AttackMatrix — heatmap coverage MITRE ATT&CK untuk satu percakapan.
 *
 * Bentuknya sengaja matriks, bukan daftar: kolom adalah taktik (urutan
 * kemajuan serangan kiri→kanan) dan setiap sel adalah satu teknik yang
 * dimiliki tool di build ini. Teknik yang belum pernah dijalankan tetap
 * tampil redup supaya lubang coverage terlihat sebagai lubang, bukan
 * sebagai ruang kosong.
 *
 * Sel bisa diklik untuk membuka task yang menjalankannya; sel "not run"
 * tidak punya tujuan sehingga tidak bisa diklik.
 */

import { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangleIcon, RotateCcwIcon, ShieldIcon, XIcon } from "./icons";
import { toolList, type TaskDTO, type ToolInfo } from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
import {
  STATE_LABEL,
  buildAttackMatrix,
  coverageText,
  type DetectionState,
} from "../lib/attack";

export interface AttackMatrixProps {
  open: boolean;
  onClose: () => void;
  tasks: TaskDTO[];
  onOpenTask: (id: string) => void;
}

export function AttackMatrix({ open, onClose, tasks, onOpenTask }: AttackMatrixProps) {
  const [tools, setTools] = useState<ToolInfo[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [active, setActive] = useState<string | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(panelRef, open);

  // Manifest tool hanya diambil saat panel dibuka: daftar ini statis per
  // build dan tidak perlu ikut di muatan awal aplikasi.
  //
  // Kegagalan disimpan sebagai error, bukan ditelan: tanpa itu panel tetap
  // menampilkan "Loading tool manifests…" selamanya dan user tidak bisa
  // membedakan lambat dari mati. `attempt` memaksa efek jalan ulang.
  useEffect(() => {
    if (!open || tools) return;
    let cancelled = false;
    setError(null);
    toolList()
      .then((list) => {
        if (!cancelled) setTools(list);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setError(err instanceof Error ? err.message : String(err));
      });
    return () => {
      cancelled = true;
    };
  }, [open, tools, attempt]);

  const retry = () => {
    setTools(null);
    setError(null);
    setAttempt((n) => n + 1);
  };

  useEffect(() => {
    if (!open) setActive(null);
  }, [open]);

  const matrix = useMemo(
    () => (tools ? buildAttackMatrix(tasks, tools) : null),
    [tasks, tools],
  );

  const activeCell = useMemo(() => {
    if (!matrix || !active) return null;
    for (const col of matrix.columns) {
      const hit = col.cells.find((c) => c.id === active);
      if (hit) return hit;
    }
    return matrix.unmapped.find((c) => c.id === active) ?? null;
  }, [matrix, active]);

  if (!open) return null;

  return (
    <div className="drawer-overlay" onClick={onClose}>
      <div
        ref={panelRef}
        className="attack-modal"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label="MITRE ATT&CK coverage"
        tabIndex={-1}
      >
        <div className="drawer-head">
          <div className="drawer-title">
            <ShieldIcon size={16} />
            <span className="drawer-name">ATT&CK coverage</span>
          </div>
          <span className="attack-head-meta mono">
            {matrix ? coverageText(matrix) : error ? "unavailable" : "loading…"}
          </span>
          <button className="icon-btn" onClick={onClose} aria-label="Close coverage matrix">
            <XIcon size={14} />
          </button>
        </div>

        {!matrix && error ? (
          <div className="attack-empty attack-error" role="alert">
            <strong>
              <AlertTriangleIcon size={14} /> Could not load tool manifests
            </strong>
            <span className="attack-error-msg mono">{error}</span>
            <button type="button" className="attack-retry" onClick={retry}>
              <RotateCcwIcon size={12} /> Retry
            </button>
          </div>
        ) : !matrix ? (
          <div className="attack-loading mono">Loading tool manifests…</div>
        ) : matrix.techniques === 0 ? (
          <div className="attack-empty">
            <strong>No ATT&CK-mapped tools in this build</strong>
            <span>
              Tool manifests carry a MITRE technique id; none of the registered
              tools declare one.
            </span>
          </div>
        ) : (
          <div className="attack-body">
            <p className="attack-lede">
              One cell per technique the build can emulate. A filled cell means
              the technique ran in this conversation and shows whether defenders
              noticed it; a dim cell means the technique exists but was never
              exercised here.
            </p>

            <div className="attack-grid-scroll">
              <div
                className="attack-grid"
                style={{
                  // Lebar minimum per kolom: id sub-teknik ("T1590.002") butuh
                  // ~88px untuk terbaca utuh. Di bawah itu kolom menggencet
                  // dan yang terpotong justru akhiran yang membedakan
                  // sub-teknik — lebih baik grid menggeser horizontal.
                  gridTemplateColumns: `repeat(${matrix.columns.length}, minmax(92px, 1fr))`,
                }}
                role="grid"
                aria-label="ATT&CK technique matrix"
              >
                {matrix.columns.map((col) => (
                  <div key={col.tactic} className="attack-col" role="columnheader">
                    <span className="attack-col-name">{col.tactic}</span>
                    <span className="attack-col-count mono">{col.cells.length}</span>
                  </div>
                ))}
                {matrix.columns.map((col) => (
                  <div key={`${col.tactic}-cells`} className="attack-col-cells">
                    {col.cells.map((cell) => (
                      <button
                        key={cell.id}
                        type="button"
                        className={`attack-cell attack-cell--${cell.state} ${
                          active === cell.id ? "is-active" : ""
                        }`}
                        onClick={() => setActive(active === cell.id ? null : cell.id)}
                        title={`${cell.id} ${cell.name} — ${STATE_LABEL[cell.state]}`}
                        aria-pressed={active === cell.id}
                      >
                        <span className="attack-cell-id mono">{cell.id}</span>
                        {cell.runs > 0 && (
                          <span className="attack-cell-runs mono">{cell.runs}</span>
                        )}
                      </button>
                    ))}
                  </div>
                ))}
              </div>
            </div>

            {matrix.unmapped.length > 0 && (
              <div className="attack-unmapped">
                <span className="attack-unmapped-label mono">Unmapped technique ids</span>
                <div className="attack-unmapped-list">
                  {matrix.unmapped.map((cell) => (
                    <button
                      key={cell.id}
                      type="button"
                      className="attack-chip mono"
                      onClick={() => setActive(cell.id)}
                    >
                      {cell.id}
                    </button>
                  ))}
                </div>
              </div>
            )}

            <div className="attack-legend" aria-label="Legend">
              {(["detected", "not_detected", "unknown", "unrated", "not_run"] as DetectionState[]).map(
                (state) => (
                  <span key={state} className="attack-legend-item">
                    <span className={`attack-swatch attack-cell--${state}`} aria-hidden="true" />
                    <span>{STATE_LABEL[state]}</span>
                  </span>
                ),
              )}
            </div>

            {activeCell && (
              <div className="attack-detail">
                <div className="attack-detail-head">
                  <span className="attack-detail-id mono">{activeCell.id}</span>
                  <span className={`pill attack-pill attack-cell--${activeCell.state}`}>
                    {STATE_LABEL[activeCell.state]}
                  </span>
                  <button
                    type="button"
                    className="icon-btn"
                    onClick={() => setActive(null)}
                    aria-label="Close technique detail"
                  >
                    <XIcon size={12} />
                  </button>
                </div>
                <div className="attack-detail-name">{activeCell.name || "Unnamed technique"}</div>
                <div className="attack-detail-meta mono">
                  {activeCell.tactic || "Unmapped"} · {activeCell.runs} run
                  {activeCell.runs === 1 ? "" : "s"} · {activeCell.rated} rated
                </div>
                {activeCell.tools.length > 0 && (
                  <div className="attack-detail-tools">
                    {activeCell.tools.map((tool) => (
                      <span key={tool} className="attack-tool mono">
                        {tool}
                      </span>
                    ))}
                  </div>
                )}
                {activeCell.taskIds.length > 0 && (
                  <div className="attack-detail-tasks">
                    {activeCell.taskIds.map((id) => (
                      <button
                        key={id}
                        type="button"
                        className="attack-task-link mono"
                        onClick={() => {
                          onClose();
                          onOpenTask(id);
                        }}
                      >
                        {id.slice(0, 8)}…
                      </button>
                    ))}
                  </div>
                )}
                {activeCell.state === "unrated" && (
                  <p className="attack-detail-hint">
                    Rate detection on these tasks to close the gap — an unrated
                    technique is not the same as an undetected one.
                  </p>
                )}
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
