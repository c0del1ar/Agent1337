import { useEffect, useMemo, useState } from "react";
import { AlertTriangleIcon, CheckIcon, DownloadIcon } from "../icons";
import { conversationExportReport, coverageCounts, engagementSummary, type EngagementSummary } from "../../lib/wails";
import { hasEngagementSignal } from "../../lib/engagement";
import { toast, errorText } from "../../stores/toastStore";
import { useChatStore } from "../../stores/chatStore";
import { useTaskStore } from "../../stores/taskStore";

const COVERAGE_STATUSES = ["tested", "finding", "skipped", "planned"] as const;

/** Ringkasan ledger coverage proyek untuk kartu assessment. */
function coverageSummaryText(counts: Record<string, number>): string {
  const total = COVERAGE_STATUSES.reduce((n, s) => n + (counts[s] ?? 0), 0);
  if (total <= 0) return "";
  const parts = COVERAGE_STATUSES.filter((s) => (counts[s] ?? 0) > 0).map(
    (s) => `${counts[s]} ${s}`,
  );
  return parts.join(" · ");
}

export interface AssessmentSummaryCardProps {
  conversationId: string | null;
}

export function AssessmentSummaryCard({ conversationId }: AssessmentSummaryCardProps) {
  const [summary, setSummary] = useState<EngagementSummary | null>(null);
  const [coverage, setCoverage] = useState<Record<string, number>>({});
  const tasks = useTaskStore((s) => s.tasks);
  const order = useTaskStore((s) => s.order);
  const conversations = useChatStore((s) => s.conversations);
  const pendingWorkspaceId = useChatStore((s) => s.pendingWorkspaceId);
  const projectId = useMemo(() => {
    const convWs = conversationId
      ? conversations.find((c) => c.id === conversationId)?.workspaceId
      : "";
    return convWs || pendingWorkspaceId || "";
  }, [conversationId, conversations, pendingWorkspaceId]);

  const convTasks = useMemo(() => {
    if (!conversationId) return [];
    return order
      .map((id) => tasks[id])
      .filter((t) => t && t.conversationId === conversationId);
  }, [conversationId, order, tasks]);

  const isRunning = useMemo(() => {
    return convTasks.some((t) => t.status === "running" || t.status === "queued");
  }, [convTasks]);

  useEffect(() => {
    if (!conversationId || convTasks.length === 0) {
      setSummary(null);
      return;
    }
    let cancelled = false;
    engagementSummary(conversationId)
      .then((s) => {
        if (!cancelled) setSummary(s);
      })
      .catch(() => setSummary(null));
    return () => {
      cancelled = true;
    };
  }, [conversationId, convTasks.length, isRunning]);

  useEffect(() => {
    if (!projectId || !summary || isRunning) {
      setCoverage({});
      return;
    }
    let cancelled = false;
    coverageCounts(projectId)
      .then((c) => {
        if (!cancelled) setCoverage(c);
      })
      .catch(() => {
        if (!cancelled) setCoverage({});
      });
    return () => {
      cancelled = true;
    };
  }, [projectId, summary, isRunning]);

  if (!summary || !hasEngagementSignal(summary) || isRunning) {
    return null;
  }

  const coverageText = coverageSummaryText(coverage);

  const handleExport = () => {
    if (!conversationId) return;
    conversationExportReport(conversationId)
      .then((path) => {
        if (path) toast.success("Assessment report exported", path);
      })
      .catch((err) => toast.error("Could not export report", errorText(err)));
  };

  const hasErrors = summary.failed > 0;

  return (
    <div
      className={`assessment-summary-card ${hasErrors ? "has-errors" : ""}`}
      role="region"
      aria-label="Assessment summary outcome"
    >
      <div className="assessment-summary-head">
        <div className="assessment-summary-title-box">
          <span className="assessment-summary-icon">
            {hasErrors ? <AlertTriangleIcon size={16} /> : <CheckIcon size={16} />}
          </span>
          <div>
            <h3 className="assessment-summary-title">Assessment Completed</h3>
            <p className="assessment-summary-sub">
              Target surface mapped across {summary.targets} host{summary.targets === 1 ? "" : "s"} with {summary.openPorts} open port{summary.openPorts === 1 ? "" : "s"}.
            </p>
          </div>
        </div>
        <span className={`pill ${hasErrors ? "pill--warn" : "pill--success"} mono`}>
          {hasErrors ? "Finished with errors" : "Complete"}
        </span>
      </div>

      <div className="assessment-summary-metrics">
        <div className="assessment-metric-item">
          <span className="assessment-metric-val mono">{summary.targets}</span>
          <span className="assessment-metric-lbl">Hosts Mapped</span>
        </div>
        <div className="assessment-metric-item">
          <span className="assessment-metric-val mono">{summary.openPorts}</span>
          <span className="assessment-metric-lbl">Open Ports</span>
        </div>
        <div className={`assessment-metric-item ${summary.findings > 0 ? "is-finding" : ""}`}>
          <span className="assessment-metric-val mono">{summary.findings}</span>
          <span className="assessment-metric-lbl">Findings</span>
        </div>
        <div className="assessment-metric-item">
          <span className="assessment-metric-val mono">{summary.tasks}</span>
          <span className="assessment-metric-lbl">Total Tasks</span>
        </div>
      </div>

      {coverageText && (
        <div className="assessment-summary-coverage" data-testid="assessment-coverage-summary">
          <span className="assessment-coverage-label">Coverage</span>
          <span className="mono assessment-coverage-value">{coverageText}</span>
        </div>
      )}

      <div className="assessment-summary-actions">
        <button
          type="button"
          className="btn btn--primary zcode-btn-sm"
          onClick={handleExport}
          title="Export markdown report for this assessment"
        >
          <DownloadIcon size={13} />
          <span>Export Markdown Report</span>
        </button>
      </div>
    </div>
  );
}
