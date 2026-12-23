import { useEffect, useState } from "react";
import {
  evidenceAttachmentPreview,
  trafficGet,
  type AttachmentEvidencePreview,
  type EvidenceRef,
  type TrafficFlowDetail,
} from "../lib/wails";
import { AlertTriangleIcon, ChevronRightIcon, FileTextIcon, GlobeIcon, TerminalIcon } from "./icons";

export interface EvidenceListProps {
  projectId: string;
  refs: EvidenceRef[];
  onOpenTask?: (taskId: string) => void;
  onOpenWorkbenchTask?: (taskId: string) => void;
  onOpenFinding?: (findingId: string) => void;
  contextFindingId?: string;
  compact?: boolean;
}

interface TrafficReveal {
  loading: boolean;
  error: string;
  flow: TrafficFlowDetail | null;
  showSensitive: boolean;
  showFullBody: boolean;
}

interface AttachmentReveal {
  loading: boolean;
  error: string;
  preview: AttachmentEvidencePreview | null;
}

const SENSITIVE_HEADER_RE =
  /(authorization|cookie|api[-_]?key|token|secret|session|password|passwd|csrf|xsrf)/i;

function fmtTime(ts?: number): string {
  if (!ts) return "—";
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return "—";
  return d.toLocaleString(undefined, {
    month: "short",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function evidenceKindLabel(kind: EvidenceRef["kind"]): string {
  switch (kind) {
    case "task":
      return "Task";
    case "attachment":
      return "Attachment";
    case "traffic":
      return "Traffic";
    default:
      return "Reference";
  }
}

export function redactHeaderJSON(raw?: string, showSensitive = false): string {
  if (!raw || !raw.trim()) return "";
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return raw;
    const out: Record<string, unknown> = {};
    for (const [key, value] of Object.entries(parsed)) {
      out[key] = !showSensitive && SENSITIVE_HEADER_RE.test(key) ? "[redacted]" : value;
    }
    return JSON.stringify(out, null, 2);
  } catch {
    return raw;
  }
}

const BODY_PREVIEW_LIMIT = 4000;

function bodyView(body: string | undefined, full: boolean): { text: string; truncated: boolean } {
  const value = body ?? "";
  if (full || value.length <= BODY_PREVIEW_LIMIT) return { text: value, truncated: false };
  return { text: value.slice(0, BODY_PREVIEW_LIMIT), truncated: true };
}

/**
 * Evidence metadata + explicit detail disclosure.
 * Lists never fetch traffic bodies or attachment contents. Sensitive headers
 * are redacted by default and opening detail requires an explicit click.
 */
export function EvidenceList({
  projectId,
  refs,
  onOpenTask,
  onOpenWorkbenchTask,
  onOpenFinding,
  contextFindingId,
  compact = false,
}: EvidenceListProps) {
  const [trafficOpen, setTrafficOpen] = useState<Record<string, TrafficReveal>>({});
  const [attachmentOpen, setAttachmentOpen] = useState<Record<string, AttachmentReveal>>({});

  useEffect(() => {
    setTrafficOpen({});
    setAttachmentOpen({});
  }, [projectId]);

  const revealTraffic = async (ref: EvidenceRef) => {
    if (trafficOpen[ref.id]?.flow || trafficOpen[ref.id]?.loading) return;
    setTrafficOpen((m) => ({
      ...m,
      [ref.id]: {
        ...(m[ref.id] ?? { showSensitive: false, showFullBody: false }),
        loading: true,
        error: "",
        flow: null,
      },
    }));
    try {
      const flow = await trafficGet(projectId, ref.id);
      setTrafficOpen((m) => ({
        ...m,
        [ref.id]: {
          ...(m[ref.id] ?? { showSensitive: false, showFullBody: false }),
          loading: false,
          error: "",
          flow,
        },
      }));
    } catch (err) {
      setTrafficOpen((m) => ({
        ...m,
        [ref.id]: {
          ...(m[ref.id] ?? { showSensitive: false, showFullBody: false }),
          loading: false,
          error: String(err).replace(/^Error:\s*/, ""),
          flow: null,
        },
      }));
    }
  };

  const revealAttachment = async (ref: EvidenceRef) => {
    if (attachmentOpen[ref.id]?.preview || attachmentOpen[ref.id]?.loading) return;
    setAttachmentOpen((m) => ({
      ...m,
      [ref.id]: { loading: true, error: "", preview: null },
    }));
    try {
      const preview = await evidenceAttachmentPreview(projectId, ref.id);
      setAttachmentOpen((m) => ({
        ...m,
        [ref.id]: { loading: false, error: "", preview },
      }));
    } catch (err) {
      setAttachmentOpen((m) => ({
        ...m,
        [ref.id]: {
          loading: false,
          error: String(err).replace(/^Error:\s*/, ""),
          preview: null,
        },
      }));
    }
  };

  if (refs.length === 0) {
    return <p className="evidence-empty">No evidence references recorded.</p>;
  }

  return (
    <ul className={`evidence-list pp-evidence-list ${compact ? "evidence-list--compact" : ""}`} aria-label="Evidence references">
      {refs.map((ref, idx) => {
        const key = `${ref.ref || "ref"}-${idx}`;
        const tOpen = trafficOpen[ref.id];
        const aOpen = attachmentOpen[ref.id];
        const available = ref.found;
        return (
          <li key={key} className={`evidence-item evidence-item--${ref.kind} ${available ? "" : "is-unavailable"}`} data-evidence-kind={ref.kind}>
            <div className="evidence-head">
              <span className="evidence-kind mono">
                {ref.kind === "task" ? (
                  <TerminalIcon size={12} />
                ) : ref.kind === "traffic" ? (
                  <GlobeIcon size={12} />
                ) : (
                  <FileTextIcon size={12} />
                )}
                {evidenceKindLabel(ref.kind)}
              </span>
              <span className={`evidence-availability ${available ? "is-ok" : "is-missing"}`}>
                {available ? "Available" : "Unavailable"}
              </span>
              <span className="evidence-ref mono" title={ref.ref}>
                {ref.ref || "—"}
              </span>
            </div>
            {ref.summary && <p className="evidence-summary">{ref.summary}</p>}
            <div className="evidence-meta">
              {ref.origin && <span>{ref.origin}</span>}
              {ref.timestamp && <span className="mono">{fmtTime(ref.timestamp)}</span>}
              {ref.taskId && ref.kind !== "task" && <span className="mono">task {ref.taskId}</span>}
              {ref.conversationId && <span className="mono">conversation {ref.conversationId}</span>}
            </div>

            {!compact && available && (
              <div className="evidence-actions">
                {ref.kind === "task" && (
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => onOpenTask?.(ref.taskId || ref.id)}
                    disabled={!onOpenTask}
                  >
                    <TerminalIcon size={12} /> Open originating task
                  </button>
                )}
                {ref.kind === "task" && onOpenWorkbenchTask && (
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => onOpenWorkbenchTask(ref.taskId || ref.id)}
                  >
                    Open output in Workbench
                  </button>
                )}
                {ref.kind === "traffic" && (
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => void revealTraffic(ref)}
                    disabled={tOpen?.loading}
                    aria-expanded={Boolean(tOpen?.flow)}
                  >
                    {tOpen?.loading ? "Loading traffic…" : tOpen?.flow ? "Traffic detail revealed" : "Reveal traffic detail"}
                  </button>
                )}
                {ref.kind === "attachment" && (
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => void revealAttachment(ref)}
                    disabled={aOpen?.loading}
                    aria-expanded={Boolean(aOpen?.preview)}
                  >
                    {aOpen?.loading
                      ? "Loading attachment…"
                      : aOpen?.preview
                        ? "Attachment preview revealed"
                        : "Preview attachment content"}
                  </button>
                )}
                {contextFindingId && onOpenFinding && (
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() => onOpenFinding(contextFindingId)}
                  >
                    Open finding
                  </button>
                )}
              </div>
            )}

            {!compact && tOpen?.error && (
              <div className="project-inline-error" role="alert">
                <AlertTriangleIcon size={13} /> {tOpen.error}
              </div>
            )}
            {!compact && tOpen?.flow && (
              <div className="evidence-detail" aria-label={`Traffic detail for ${ref.ref}`}>
                <div className="evidence-detail-head">
                  <span className="section-label">Captured traffic detail</span>
                  <span className="evidence-warning">
                    <AlertTriangleIcon size={12} /> May contain credentials or personal data
                  </span>
                </div>
                <div className="evidence-detail-meta mono">
                  {tOpen.flow.method} {tOpen.flow.url} · HTTP {tOpen.flow.respStatus || "—"} ·{" "}
                  {fmtTime(tOpen.flow.startedAt)}
                </div>
                <div className="evidence-detail-toggles">
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() =>
                      setTrafficOpen((m) => ({
                        ...m,
                        [ref.id]: { ...tOpen, showSensitive: !tOpen.showSensitive },
                      }))
                    }
                  >
                    {tOpen.showSensitive ? "Hide sensitive header values" : "Reveal sensitive header values"}
                  </button>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    onClick={() =>
                      setTrafficOpen((m) => ({
                        ...m,
                        [ref.id]: { ...tOpen, showFullBody: !tOpen.showFullBody },
                      }))
                    }
                  >
                    {tOpen.showFullBody ? "Truncate bodies again" : "Show full captured bodies"}
                  </button>
                </div>
                {tOpen.flow.reqHeaders && (
                  <details className="evidence-detail-section">
                    <summary>
                      {tOpen.showSensitive ? "Request headers (sensitive values revealed)" : "Request headers (redacted)"}
                    </summary>
                    <pre className="evidence-pre mono">
                      {redactHeaderJSON(tOpen.flow.reqHeaders, tOpen.showSensitive)}
                    </pre>
                  </details>
                )}
                {tOpen.flow.reqBody && (
                  <details className="evidence-detail-section">
                    <summary>Request body</summary>
                    {(() => {
                      const b = bodyView(tOpen.flow.reqBody, tOpen.showFullBody);
                      return (
                        <>
                          <pre className="evidence-pre mono">{b.text}</pre>
                          {b.truncated && <span className="evidence-truncated">Body truncated at 4,000 characters.</span>}
                        </>
                      );
                    })()}
                  </details>
                )}
                {tOpen.flow.respHeaders && (
                  <details className="evidence-detail-section">
                    <summary>
                      {tOpen.showSensitive ? "Response headers (sensitive values revealed)" : "Response headers (redacted)"}
                    </summary>
                    <pre className="evidence-pre mono">
                      {redactHeaderJSON(tOpen.flow.respHeaders, tOpen.showSensitive)}
                    </pre>
                  </details>
                )}
                {tOpen.flow.respBody && (
                  <details className="evidence-detail-section">
                    <summary>Response body</summary>
                    {(() => {
                      const b = bodyView(tOpen.flow.respBody, tOpen.showFullBody);
                      return (
                        <>
                          <pre className="evidence-pre mono">{b.text}</pre>
                          {b.truncated && <span className="evidence-truncated">Body truncated at 4,000 characters.</span>}
                        </>
                      );
                    })()}
                  </details>
                )}
              </div>
            )}

            {!compact && aOpen?.error && (
              <div className="project-inline-error" role="alert">
                <AlertTriangleIcon size={13} /> {aOpen.error}
              </div>
            )}
            {!compact && aOpen?.preview && (
              <div className="evidence-detail" aria-label={`Attachment preview ${aOpen.preview.filename}`}>
                <div className="evidence-detail-head">
                  <span className="section-label">
                    Attachment preview · {aOpen.preview.filename}
                  </span>
                  <span className="evidence-warning">
                    <AlertTriangleIcon size={12} /> Bounded first {aOpen.preview.lines.length} lines
                    {aOpen.preview.truncated ? " (truncated)" : ""}
                  </span>
                </div>
                <pre className="evidence-pre mono">{aOpen.preview.lines.join("\n") || "(empty file)"}</pre>
              </div>
            )}

            {!compact && ref.kind === "unknown" && (
              <span className="evidence-unsupported">
                Unsupported evidence reference format — shown as metadata only.
              </span>
            )}
            {!compact && !available && ref.kind !== "unknown" && (
              <span className="evidence-unsupported">
                Reference is unavailable in this project. It may have been removed or belong to another project.
              </span>
            )}
            {compact && <ChevronRightIcon size={11} className="evidence-compact-arrow" />}
          </li>
        );
      })}
    </ul>
  );
}
