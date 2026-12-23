import { useEffect, useRef } from "react";
import { createPortal } from "react-dom";
import type {
  ReportComparison,
  ReportCoverage,
  ReportTechnique,
} from "../lib/wails";
import { useFocusTrap } from "../lib/focusTrap";
import { AlertTriangleIcon, ChevronRightIcon, XIcon } from "./icons";

export interface ReportCompareModalProps {
  open: boolean;
  projectName: string;
  comparison: ReportComparison | null;
  loading: boolean;
  error: string;
  onClose: () => void;
}

function fmtTime(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function detectionLabel(d?: string): string {
  switch (d) {
    case "detected":
      return "detected";
    case "not_detected":
      return "NOT detected";
    case "unknown":
      return "unknown";
    default:
      return "unrated";
  }
}

function detectionClass(d?: string): string {
  switch (d) {
    case "detected":
      return "report-pill report-pill--detected";
    case "not_detected":
      return "report-pill report-pill--missed";
    default:
      return "report-pill report-pill--muted";
  }
}

function signed(n: number): string {
  return n > 0 ? `+${n}` : String(n);
}

function deltaClass(n: number, goodWhenPositive: boolean): string {
  if (n === 0) return "report-delta report-delta--zero";
  const good = goodWhenPositive ? n > 0 : n < 0;
  return `report-delta ${good ? "report-delta--good" : "report-delta--bad"}`;
}

function CoverageCard({ label, cov }: { label: string; cov: ReportCoverage }) {
  return (
    <div className="report-coverage-card">
      <span className="report-coverage-label">{label}</span>
      <span className="report-coverage-value">
        {cov.rated}/{cov.total}
      </span>
      <span className="report-coverage-sub">
        rated · <strong>{cov.detected}</strong> detected
      </span>
    </div>
  );
}

function TechniqueList({
  title,
  items,
  tone,
}: {
  title: string;
  items: ReportTechnique[];
  tone: "good" | "bad";
}) {
  if (items.length === 0) return null;
  return (
    <section className="report-compare-section">
      <h3 className={`report-compare-heading report-compare-heading--${tone}`}>
        {title} <span className="report-compare-count">{items.length}</span>
      </h3>
      <ul className="report-technique-list">
        {items.map((t) => (
          <li key={t.id} className="report-technique-row">
            <span className="mono report-technique-id">{t.id}</span>
            {t.name && <span className="report-technique-name">{t.name}</span>}
            <span className={detectionClass(t.detection)}>{detectionLabel(t.detection)}</span>
            <span className="report-technique-meta">
              {t.tasks} task{t.tasks === 1 ? "" : "s"}
              {t.tools && t.tools.length > 0 ? ` · ${t.tools.join(", ")}` : ""}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

export function ReportCompareModal({
  open,
  projectName,
  comparison,
  loading,
  error,
  onClose,
}: ReportCompareModalProps) {
  const panelRef = useRef<HTMLDivElement | null>(null);
  useFocusTrap(panelRef, open);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  if (!open) return null;

  const added = comparison?.tasksAdded ?? [];
  const removed = comparison?.tasksRemoved ?? [];
  const gained = comparison?.techniquesGained ?? [];
  const lost = comparison?.techniquesLost ?? [];
  const transitions = comparison?.transitions ?? [];
  const counters = comparison?.counterDeltas ?? [];
  const states = comparison?.stateDeltas ?? [];
  const hasChanges =
    added.length + removed.length + gained.length + lost.length +
      transitions.length + counters.length + states.length >
    0;

  return createPortal(
    <div className="approval-modal-overlay" onClick={onClose}>
      <div
        ref={panelRef}
        className="report-compare-modal"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label="Report comparison"
        tabIndex={-1}
      >
        <div className="report-compare-head">
          <div className="report-compare-title">
            <span className="report-compare-icon" aria-hidden="true">
              Δ
            </span>
            <div>
              <div className="report-compare-title-main">Report comparison</div>
              <div className="report-compare-title-sub mono">{projectName}</div>
            </div>
          </div>
          <button type="button" className="icon-btn" onClick={onClose} aria-label="Close comparison" title="Close (Esc)">
            <XIcon size={14} />
          </button>
        </div>

        <div className="report-compare-body">
          {loading && <p className="report-compare-muted">Comparing snapshots…</p>}

          {!loading && error && (
            <div className="report-compare-error">
              <AlertTriangleIcon size={14} />
              <span>{error}</span>
            </div>
          )}

          {!loading && !error && comparison && (
            <>
              <div className="report-compare-range">
                <span className="mono">{fmtTime(comparison.from.createdAt)}</span>
                <ChevronRightIcon size={12} />
                <span className="mono">{fmtTime(comparison.to.createdAt)}</span>
              </div>

              <div className="report-coverage-grid">
                <CoverageCard label="Before" cov={comparison.fromCoverage} />
                <span className="report-coverage-arrow" aria-hidden="true">
                  →
                </span>
                <CoverageCard label="After" cov={comparison.toCoverage} />
                <div className="report-coverage-summary">
                  <div>
                    <span className="report-coverage-summary-label">Tasks</span>
                    <span className={deltaClass(added.length - removed.length, true)}>
                      {signed(added.length - removed.length)}
                    </span>
                  </div>
                  <div>
                    <span className="report-coverage-summary-label">Detected</span>
                    <span className={deltaClass(
                      comparison.toCoverage.detected - comparison.fromCoverage.detected,
                      true,
                    )}>
                      {signed(comparison.toCoverage.detected - comparison.fromCoverage.detected)}
                    </span>
                  </div>
                </div>
              </div>

              {!hasChanges && (
                <p className="report-compare-empty">
                  No differences — coverage, techniques, and findings are unchanged between these reports.
                </p>
              )}

              <TechniqueList title="Techniques gained" items={gained} tone="good" />
              <TechniqueList title="Techniques lost" items={lost} tone="bad" />

              {transitions.length > 0 && (
                <section className="report-compare-section">
                  <h3 className="report-compare-heading">Detection transitions</h3>
                  <table className="report-compare-table">
                    <thead>
                      <tr>
                        <th>Technique</th>
                        <th>Before</th>
                        <th>After</th>
                      </tr>
                    </thead>
                    <tbody>
                      {transitions.map((t) => (
                        <tr key={t.technique}>
                          <td className="mono">
                            {t.technique}
                            {t.name ? ` ${t.name}` : ""}
                          </td>
                          <td>
                            <span className={detectionClass(t.from)}>{detectionLabel(t.from)}</span>
                          </td>
                          <td>
                            <span className={detectionClass(t.to)}>{detectionLabel(t.to)}</span>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </section>
              )}

              {(added.length > 0 || removed.length > 0) && (
                <section className="report-compare-section">
                  <h3 className="report-compare-heading">Task changes</h3>
                  <table className="report-compare-table">
                    <thead>
                      <tr>
                        <th>Change</th>
                        <th>Task</th>
                        <th>Tool</th>
                        <th>Detection</th>
                      </tr>
                    </thead>
                    <tbody>
                      {added.map((t) => (
                        <tr key={"add-" + t.id}>
                          <td><span className="report-pill report-pill--good">added</span></td>
                          <td className="mono">{t.id}</td>
                          <td className="mono">{t.tool}</td>
                          <td><span className={detectionClass(t.detection)}>{detectionLabel(t.detection)}</span></td>
                        </tr>
                      ))}
                      {removed.map((t) => (
                        <tr key={"del-" + t.id}>
                          <td><span className="report-pill report-pill--bad">removed</span></td>
                          <td className="mono">{t.id}</td>
                          <td className="mono">{t.tool}</td>
                          <td><span className={detectionClass(t.detection)}>{detectionLabel(t.detection)}</span></td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </section>
              )}

              {counters.length > 0 && (
                <section className="report-compare-section">
                  <h3 className="report-compare-heading">Counter changes</h3>
                  <table className="report-compare-table">
                    <thead>
                      <tr>
                        <th>Counter</th>
                        <th>Before</th>
                        <th>After</th>
                        <th>Δ</th>
                      </tr>
                    </thead>
                    <tbody>
                      {counters.map((c) => (
                        <tr key={c.key}>
                          <td className="mono">{c.key}</td>
                          <td className="mono">{c.from}</td>
                          <td className="mono">{c.to}</td>
                          <td className={deltaClass(c.delta, true)}>{signed(c.delta)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </section>
              )}

              {states.length > 0 && (
                <section className="report-compare-section">
                  <h3 className="report-compare-heading">Result state changes</h3>
                  <table className="report-compare-table">
                    <thead>
                      <tr>
                        <th>State</th>
                        <th>Before</th>
                        <th>After</th>
                        <th>Δ</th>
                      </tr>
                    </thead>
                    <tbody>
                      {states.map((s) => (
                        <tr key={s.state}>
                          <td className="mono">{s.state}</td>
                          <td className="mono">{s.from}</td>
                          <td className="mono">{s.to}</td>
                          <td className={deltaClass(s.delta, s.state === "open" || s.state === "confirmed" || s.state === "found")}>
                            {signed(s.delta)}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </section>
              )}
            </>
          )}
        </div>

        <div className="report-compare-foot mono">
          <span>Snapshots are captured at export time — re-export the project to compare fresh data.</span>
          <button type="button" className="btn btn--ghost" style={{ fontSize: "var(--text-meta)" }} onClick={onClose}>
            Esc to close
          </button>
        </div>
      </div>
    </div>,
    document.body,
  );
}
