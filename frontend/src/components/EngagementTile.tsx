import { useEffect, useMemo, useRef, useState } from "react";
import { AlertTriangleIcon, ChevronDownIcon, ChevronRightIcon, ShieldIcon } from "./icons";
import { engagementSummary, type EngagementSummary } from "../lib/wails";
import {
  SEVERITY_ORDER,
  engagementHeadline,
  hasEngagementSignal,
  severitySlices,
  summarySignature,
  targetLine,
  worstSeverity,
  type SeverityLevel,
} from "../lib/engagement";
import { useTaskStore } from "../stores/taskStore";

export interface EngagementTileProps {
  conversationId: string | null;
}

const SEVERITY_LABEL: Record<SeverityLevel, string> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
};

/**
 * EngagementTile merangkum seluruh task percakapan: berapa host tersentuh,
 * berapa port terbuka, dan bagaimana sebaran temuan per severity.
 *
 * Angka di sini sengaja bukan penjumlahan counter task. Counter milik satu
 * run, jadi memindai host yang sama dua kali akan menghitung port yang sama
 * dua kali; backend menghitungnya dari baris hasil sehingga angkanya tetap
 * "berapa banyak yang terbuka", bukan "berapa kali terlihat terbuka".
 */
export function EngagementTile({ conversationId }: EngagementTileProps) {
  const [summary, setSummary] = useState<EngagementSummary | null>(null);
  const [open, setOpen] = useState(true);
  const tasks = useTaskStore((s) => s.tasks);
  const order = useTaskStore((s) => s.order);

  // Signature hanya berubah ketika ada task yang mencapai status akhir,
  // sehingga scan yang sedang berjalan tidak memicu query agregat pada
  // setiap event counter.
  const signature = useMemo(() => {
    if (!conversationId) return "";
    const mine = order
      .map((id) => tasks[id])
      .filter((t) => t && t.conversationId === conversationId);
    return summarySignature(mine);
  }, [order, tasks, conversationId]);

  // Request yang lebih lama tidak boleh menimpa hasil yang lebih baru saat
  // beberapa task selesai berdekatan.
  const requestSeq = useRef(0);

  useEffect(() => {
    if (!conversationId) {
      setSummary(null);
      return;
    }
    const seq = ++requestSeq.current;
    let cancelled = false;
    engagementSummary(conversationId).then((s) => {
      if (cancelled || seq !== requestSeq.current) return;
      setSummary(s);
    });
    return () => {
      cancelled = true;
    };
  }, [conversationId, signature]);

  if (!summary || !hasEngagementSignal(summary)) return null;

  const slices = severitySlices(summary);
  const worst = worstSeverity(summary);
  const running = summary.running;

  return (
    <section
      className={`engagement-tile pp-session-summary ${worst ? `engagement-tile--${worst}` : ""}`}
      aria-label="Engagement overview"
    >
      <button
        type="button"
        className="engagement-head"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
      >
        <span className="engagement-emblem" aria-hidden="true">
          <ShieldIcon size={13} />
        </span>
        <span className="engagement-headline">
          <span className="engagement-title">This session</span>
          <span className="engagement-sub">{engagementHeadline(summary)}</span>
        </span>
        {running > 0 && (
          <span className="engagement-running">
            <span className="signal-led is-live" />
            {running} active
          </span>
        )}
        <span className="engagement-caret" aria-hidden="true">
          {open ? <ChevronDownIcon size={11} /> : <ChevronRightIcon size={11} />}
        </span>
      </button>

      {open && (
        <div className="engagement-body">
          <div className="engagement-metrics" aria-label="Session metrics">
            <span className="engagement-metric">
              <span className="engagement-metric-value">{summary.targets}</span>
              <span className="engagement-metric-label">hosts</span>
            </span>
            <span className="engagement-metric">
              <span className="engagement-metric-value">{summary.openPorts}</span>
              <span className="engagement-metric-label">open ports</span>
            </span>
            <span className={`engagement-metric ${summary.findings > 0 ? "is-finding" : ""}`}>
              <span className="engagement-metric-value">{summary.findings}</span>
              <span className="engagement-metric-label">findings</span>
            </span>
            <span className="engagement-metric">
              <span className="engagement-metric-value">{summary.tasks}</span>
              <span className="engagement-metric-label">tasks</span>
            </span>
          </div>

          {slices.length > 0 && (
            <>
              <div className="engagement-bar" role="img" aria-label={severityAria(summary)}>
                {slices.map((s) => (
                  <span
                    key={s.level}
                    className={`engagement-bar-seg is-${s.level}`}
                    style={{ width: `${s.pct}%` }}
                  />
                ))}
              </div>
              <div className="engagement-legend">
                {slices.map((s) => (
                  <span key={s.level} className={`engagement-legend-item is-${s.level}`}>
                    <span className="engagement-legend-dot" />
                    <span className="mono">{s.count}</span>
                    {SEVERITY_LABEL[s.level]}
                  </span>
                ))}
              </div>
            </>
          )}

          {summary.topTargets.length > 0 && (
            <ul className="engagement-targets">
              {summary.topTargets.map((t) => (
                <li key={t.target} className="engagement-target">
                  <span className="engagement-target-name mono" title={t.target}>
                    {t.target}
                  </span>
                  <span className="engagement-target-meta mono">{targetLine(t)}</span>
                </li>
              ))}
            </ul>
          )}

          {summary.failed > 0 && (
            <div className="engagement-note">
              <AlertTriangleIcon size={11} />
              <span>
                {summary.failed} run{summary.failed === 1 ? "" : "s"} ended with errors
              </span>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

/**
 * severityAria merangkum bar sebagai kalimat. Bar-nya sendiri dekoratif,
 * jadi pembaca layar perlu teks yang menyebut angka dan tingkatannya.
 */
function severityAria(summary: EngagementSummary): string {
  const parts = SEVERITY_ORDER.filter((level) => (summary.severity?.[level] ?? 0) > 0).map(
    (level) => `${summary.severity[level]} ${level}`,
  );
  return `Findings by severity: ${parts.join(", ")}`;
}
