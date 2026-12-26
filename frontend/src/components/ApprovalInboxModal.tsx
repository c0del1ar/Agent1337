import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { RiskLevel, TaskDTO } from "../lib/wails";
import { toolDisplayName } from "./TaskCard";
import { useFocusTrap } from "../lib/focusTrap";
import {
  CheckIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  CopyIcon,
  FileTextIcon,
  FolderIcon,
  GlobeIcon,
  RadioIcon,
  ShieldIcon,
  TerminalIcon,
  XIcon,
} from "./icons";

export interface ApprovalInboxModalProps {
  open: boolean;
  onClose: () => void;
  pendingTasks: TaskDTO[];
  onApprove: (id: string) => void;
  onDeny: (id: string) => void;
  onOpenDetails: (id: string) => void;
  onApproveAll?: () => void;
  onDenyAll?: () => void;
  onApproveMany?: (ids: string[]) => void;
  onDenyMany?: (ids: string[]) => void;
}

function riskMeta(level?: RiskLevel | string) {
  const l = (level || "high").toLowerCase();
  if (l === "high") {
    return {
      label: "HIGH RISK",
      badgeClass: "pill pill--danger mono",
      cardClass: "approval-risk-high",
      icon: "⚠",
    };
  }
  if (l === "medium") {
    return {
      label: "MEDIUM RISK",
      badgeClass: "pill pill--warn mono",
      cardClass: "approval-risk-medium",
      icon: "⚡",
    };
  }
  return {
    label: "LOW RISK",
    badgeClass: "pill pill--info mono",
    cardClass: "approval-risk-low",
    icon: "ℹ",
  };
}

export function isHighRiskTask(task: TaskDTO): boolean {
  if (task.gateLevel === "high") return true;
  const t = (task.tool || "").toLowerCase();
  if (
    t.includes("shell") ||
    t.includes("bash") ||
    t.includes("exec") ||
    t.includes("cmd") ||
    t.includes("exploit") ||
    t.includes("pwn") ||
    t.includes("delete") ||
    t.includes("write")
  ) {
    return true;
  }
  const cmd = task.params?.command;
  if (typeof cmd === "string" && cmd.trim()) return true;
  return false;
}

function ToolCategoryIcon({ tool }: { tool: string }) {
  const t = tool.toLowerCase();
  if (t.includes("shell") || t.includes("bash") || t.includes("exec") || t.includes("cmd")) {
    return <TerminalIcon size={14} className="accent-icon" />;
  }
  if (t.includes("file") || t.includes("write") || t.includes("edit") || t.includes("patch")) {
    return <FileTextIcon size={14} className="accent-icon" />;
  }
  if (t.includes("web") || t.includes("http") || t.includes("subdomain") || t.includes("dns")) {
    return <GlobeIcon size={14} className="accent-icon" />;
  }
  if (t.includes("port") || t.includes("scan") || t.includes("discover")) {
    return <RadioIcon size={14} className="accent-icon" />;
  }
  return <ShieldIcon size={14} className="accent-icon" />;
}

function CommandPreview({ command }: { command: string }) {
  const [copied, setCopied] = useState(false);

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      navigator.clipboard.writeText(command).then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 1800);
      }).catch(() => undefined);
    }
  };

  return (
    <div className="approval-cmd-box mono">
      <div className="approval-cmd-text">
        <span className="approval-cmd-code">$ {command}</span>
      </div>
      <button
        type="button"
        className="approval-cmd-copy-btn"
        onClick={handleCopy}
        title="Copy command to clipboard"
        aria-label="Copy command to clipboard"
      >
        {copied ? <CheckIcon size={12} /> : <CopyIcon size={12} />}
        <span>{copied ? "Copied" : "Copy"}</span>
      </button>
    </div>
  );
}

function DiffPreview({ diff, maxLines = 8 }: { diff: string; maxLines?: number }) {
  const [expanded, setExpanded] = useState(false);
  const lines = useMemo(() => diff.split("\n"), [diff]);
  const visibleLines = expanded ? lines : lines.slice(0, maxLines);
  const hasMore = lines.length > maxLines;

  return (
    <div className="approval-diff-box mono">
      <div className="approval-diff-header">
        <span className="approval-diff-badge">DIFF PREVIEW</span>
        <span className="approval-diff-meta">{lines.length} lines</span>
      </div>
      <div className="approval-diff-body">
        {visibleLines.map((line, idx) => {
          let lineType = "neutral";
          if (line.startsWith("+") && !line.startsWith("+++")) lineType = "add";
          else if (line.startsWith("-") && !line.startsWith("---")) lineType = "del";
          else if (line.startsWith("@@")) lineType = "hunk";

          return (
            <div key={idx} className={`approval-diff-line approval-diff-line--${lineType}`}>
              <span className="approval-diff-linenum">{idx + 1}</span>
              <span className="approval-diff-code">{line}</span>
            </div>
          );
        })}
      </div>
      {hasMore && (
        <button
          type="button"
          className="approval-diff-expand-btn"
          onClick={(e) => {
            e.stopPropagation();
            setExpanded((prev) => !prev);
          }}
        >
          {expanded ? "Collapse diff" : `Show all ${lines.length} lines (+${lines.length - maxLines} more)`}
        </button>
      )}
    </div>
  );
}

function extractPayload(params?: Record<string, unknown>) {
  if (!params) return null;
  const cmd = typeof params.command === "string" ? params.command : null;
  const diff =
    typeof params.diff === "string"
      ? params.diff
      : typeof params.patch === "string"
      ? params.patch
      : null;
  const content = typeof params.content === "string" ? params.content : null;
  const path =
    typeof params.path === "string"
      ? params.path
      : typeof params.file === "string"
      ? params.file
      : null;
  const targets =
    Array.isArray(params.targets)
      ? params.targets.join(", ")
      : typeof params.targets === "string"
      ? params.targets
      : typeof params.target === "string"
      ? params.target
      : null;
  const domain = typeof params.domain === "string" ? params.domain : null;
  const url = typeof params.url === "string" ? params.url : null;
  const ports =
    typeof params.ports === "string" || typeof params.ports === "number" ? String(params.ports) : null;

  return { cmd, diff, content, path, targets, domain, url, ports };
}

export function ApprovalInboxModal({
  open,
  onClose,
  pendingTasks,
  onApprove,
  onDeny,
  onOpenDetails,
  onApproveAll,
  onDenyAll,
  onApproveMany,
  onDenyMany,
}: ApprovalInboxModalProps) {
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [expandedParams, setExpandedParams] = useState<Record<string, boolean>>({});
  const listRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);
  // Inbox ini modal: persetujuan keamanan tidak boleh bisa dilewati
  // dengan Tab ke UI di belakangnya.
  useFocusTrap(panelRef, open);

  useEffect(() => {
    if (selectedIndex >= pendingTasks.length && pendingTasks.length > 0) {
      setSelectedIndex(pendingTasks.length - 1);
    }
  }, [pendingTasks.length, selectedIndex]);

  // Keep selected card in view
  useEffect(() => {
    if (selectedIndex >= 0 && selectedIndex < pendingTasks.length) {
      const el = listRef.current?.children[selectedIndex] as HTMLElement | undefined;
      if (typeof el?.scrollIntoView === "function") {
        el.scrollIntoView({ block: "nearest" });
      }
    }
  }, [selectedIndex, pendingTasks.length]);

  const [confirmHighRisk, setConfirmHighRisk] = useState(false);
  const confirmTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const highRiskTasks = useMemo(() => pendingTasks.filter(isHighRiskTask), [pendingTasks]);
  const lowRiskTasks = useMemo(() => pendingTasks.filter((t) => !isHighRiskTask(t)), [pendingTasks]);
  const hasHighRisk = highRiskTasks.length > 0;

  useEffect(() => {
    if (!hasHighRisk) {
      setConfirmHighRisk(false);
    }
  }, [hasHighRisk]);

  useEffect(() => {
    return () => {
      if (confirmTimerRef.current) clearTimeout(confirmTimerRef.current);
    };
  }, []);

  const handleApproveAll = useCallback(() => {
    if (onApproveAll) {
      onApproveAll();
    } else if (onApproveMany) {
      onApproveMany(pendingTasks.map((t) => t.id));
    } else {
      pendingTasks.forEach((t) => onApprove(t.id));
    }
    setConfirmHighRisk(false);
  }, [onApproveAll, onApproveMany, onApprove, pendingTasks]);

  const handleDenyAll = useCallback(() => {
    if (onDenyAll) {
      onDenyAll();
    } else if (onDenyMany) {
      onDenyMany(pendingTasks.map((t) => t.id));
    } else {
      pendingTasks.forEach((t) => onDeny(t.id));
    }
    setConfirmHighRisk(false);
  }, [onDenyAll, onDenyMany, onDeny, pendingTasks]);

  const toggleParams = (id: string, e: React.MouseEvent) => {
    e.stopPropagation();
    setExpandedParams((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  useEffect(() => {
    if (!open) return;

    const onKey = (e: KeyboardEvent) => {
      if (pendingTasks.length === 0) return;

      const active = pendingTasks[selectedIndex];

      // Shift+A: Risk-tiered batch approve
      if (e.shiftKey && (e.key === "A" || e.key.toLowerCase() === "a")) {
        e.preventDefault();
        if (hasHighRisk) {
          if (lowRiskTasks.length > 0) {
            // Batch approve low-risk / recon tasks only; hold active / destructive for manual review
            if (onApproveMany) {
              onApproveMany(lowRiskTasks.map((t) => t.id));
            } else {
              lowRiskTasks.forEach((t) => onApprove(t.id));
            }
            return;
          }
          // Only high-risk tasks remain: require hold-confirm / second keypress
          if (!confirmHighRisk) {
            setConfirmHighRisk(true);
            if (confirmTimerRef.current) clearTimeout(confirmTimerRef.current);
            confirmTimerRef.current = setTimeout(() => setConfirmHighRisk(false), 4000);
            return;
          }
        }
        handleApproveAll();
        setConfirmHighRisk(false);
        return;
      }

      // Shift+D: Batch deny all
      if (e.shiftKey && (e.key === "D" || e.key.toLowerCase() === "d")) {
        e.preventDefault();
        handleDenyAll();
        return;
      }

      if (e.key === "ArrowDown") {
        e.preventDefault();
        setSelectedIndex((i) => Math.min(i + 1, pendingTasks.length - 1));
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        setSelectedIndex((i) => Math.max(i - 1, 0));
      } else if (e.key === "Home") {
        e.preventDefault();
        setSelectedIndex(0);
      } else if (e.key === "End") {
        e.preventDefault();
        setSelectedIndex(pendingTasks.length - 1);
      } else if (!e.shiftKey && e.key.toLowerCase() === "a" && active) {
        e.preventDefault();
        onApprove(active.id);
      } else if (!e.shiftKey && e.key.toLowerCase() === "d" && active) {
        e.preventDefault();
        onDeny(active.id);
      } else if (e.key === "Enter" && active) {
        e.preventDefault();
        onOpenDetails(active.id);
      }
    };

    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [
    open,
    pendingTasks,
    selectedIndex,
    onApprove,
    onDeny,
    onOpenDetails,
    handleApproveAll,
    handleDenyAll,
    hasHighRisk,
    lowRiskTasks,
    confirmHighRisk,
    onApproveMany,
  ]);

  if (!open) return null;

  return (
    <div className="approval-modal-overlay" onClick={onClose}>
      <div
        ref={panelRef}
        className="approval-inbox-modal"
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label="Pending security approvals"
        tabIndex={-1}
      >
        <div className="approval-inbox-head">
          <div className="approval-inbox-title">
            <span className="approval-inbox-alert-dot" aria-hidden="true" />
            <ShieldIcon size={16} className="approval-head-icon" />
            <span>Security Gate Approvals ({pendingTasks.length})</span>
          </div>

          <div className="approval-head-right">
            {pendingTasks.length > 1 && (
              <div className="approval-batch-actions">
                <button
                  type="button"
                  className="btn btn--danger zcode-btn-sm"
                  onClick={handleDenyAll}
                  title="Deny all pending requests (Shift+D)"
                >
                  ✕ Deny All
                </button>
                <button
                  type="button"
                  className="btn btn--primary zcode-btn-sm"
                  onClick={handleApproveAll}
                  title="Approve all pending requests (Shift+A)"
                >
                  ✓ Approve All
                </button>
              </div>
            )}
            <button
              type="button"
              className="icon-btn"
              onClick={onClose}
              aria-label="Close approvals inbox"
              title="Close (Esc)"
            >
              <XIcon size={14} />
            </button>
          </div>
        </div>

        {confirmHighRisk && (
          <div className="approval-highrisk-confirm-banner mono" role="alert">
            <span>⚠ {highRiskTasks.length} active/destructive tool(s) require confirmation. Press <kbd>Shift+A</kbd> again or click Approve All.</span>
          </div>
        )}

        <div className="approval-inbox-body" ref={listRef}>
          {pendingTasks.length === 0 ? (
            <div className="approval-empty-state">
              <div className="approval-empty-icon-wrap">
                <ShieldIcon size={32} className="accent-icon" />
                <span className="approval-empty-check">✓</span>
              </div>
              <p className="approval-empty-title">All security gates cleared</p>
              <p className="approval-empty-sub">
                No high-risk actions are pending review. Agent workflows can execute unimpeded.
              </p>
              <button
                type="button"
                className="btn btn--primary"
                onClick={onClose}
                style={{ marginTop: 12, padding: "4px 16px" }}
              >
                Close (Esc)
              </button>
            </div>
          ) : (
            pendingTasks.map((t, idx) => {
              const isSelected = idx === selectedIndex;
              const meta = riskMeta(t.gateLevel);
              const payload = extractPayload(t.params);
              const isParamsOpen = Boolean(expandedParams[t.id]);

              return (
                <div
                  key={t.id}
                  className={`approval-inbox-card ${meta.cardClass} ${isSelected ? "is-selected" : ""}`}
                  onClick={() => setSelectedIndex(idx)}
                  role="button"
                  tabIndex={0}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      setSelectedIndex(idx);
                    }
                  }}
                >
                  <div className="approval-card-top">
                    <div className="approval-card-tool-group">
                      <ToolCategoryIcon tool={t.tool} />
                      <span className="approval-card-tool-name">{toolDisplayName(t.tool)}</span>
                      <span className={meta.badgeClass}>
                        {meta.icon} {meta.label}
                      </span>
                    </div>
                    <div className="approval-card-chips">
                      {t.workdir && (
                        <span className="approval-tag mono" title={`Working Directory: ${t.workdir}`}>
                          <FolderIcon size={11} />
                          {t.workdir.split("/").slice(-2).join("/") || t.workdir}
                        </span>
                      )}
                      <span className="mono approval-id-tag">ID: {t.id.slice(0, 8)}…</span>
                    </div>
                  </div>

                  <div className="approval-reason-box">
                    <span className="approval-reason-text">
                      {t.gateReason || "This action requires explicit user authorization before execution."}
                    </span>
                    {t.gateSubject && (
                      <div className="approval-subject-highlight mono">
                        Target: {t.gateSubject}
                      </div>
                    )}
                  </div>

                  {payload?.cmd && <CommandPreview command={payload.cmd} />}

                  {payload?.diff && <DiffPreview diff={payload.diff} />}

                  {!payload?.diff && payload?.content && (
                    <DiffPreview diff={payload.content} maxLines={6} />
                  )}

                  <div className="approval-meta-row">
                    <div className="approval-tags-row">
                      {payload?.path && (
                        <span className="approval-tag mono" title={payload.path}>
                          <FileTextIcon size={11} />
                          {payload.path}
                        </span>
                      )}
                      {payload?.targets && (
                        <span className="approval-tag mono" title={payload.targets}>
                          🎯 {payload.targets}
                        </span>
                      )}
                      {payload?.domain && (
                        <span className="approval-tag mono">🌐 {payload.domain}</span>
                      )}
                      {payload?.url && (
                        <span className="approval-tag mono">🌐 {payload.url}</span>
                      )}
                      {payload?.ports && (
                        <span className="approval-tag mono">🔌 ports: {payload.ports}</span>
                      )}
                    </div>

                    {t.params && Object.keys(t.params).length > 0 && (
                      <button
                        type="button"
                        className="approval-param-toggle"
                        onClick={(e) => toggleParams(t.id, e)}
                        title="Toggle raw parameter inspection"
                      >
                        {isParamsOpen ? <ChevronDownIcon size={12} /> : <ChevronRightIcon size={12} />}
                        <span>Parameters ({Object.keys(t.params).length})</span>
                      </button>
                    )}
                  </div>

                  {isParamsOpen && t.params && (
                    <pre className="approval-param-json mono">{JSON.stringify(t.params, null, 2)}</pre>
                  )}

                  <div className="approval-card-actions">
                    <button
                      type="button"
                      className="btn btn--ghost"
                      style={{ fontSize: "var(--text-xs)", padding: "2px 8px" }}
                      onClick={(e) => {
                        e.stopPropagation();
                        onOpenDetails(t.id);
                      }}
                    >
                      View full details ↗
                    </button>

                    <div style={{ display: "flex", gap: 8 }}>
                      <button
                        type="button"
                        className="btn btn--danger"
                        style={{ fontSize: "var(--text-xs)", padding: "3px 12px" }}
                        onClick={(e) => {
                          e.stopPropagation();
                          onDeny(t.id);
                        }}
                        title="Deny task [d]"
                      >
                        [d] Deny
                      </button>
                      <button
                        type="button"
                        className="btn btn--primary"
                        style={{ fontSize: "var(--text-xs)", padding: "3px 14px" }}
                        onClick={(e) => {
                          e.stopPropagation();
                          onApprove(t.id);
                        }}
                        title="Approve task [a]"
                      >
                        [a] Approve
                      </button>
                    </div>
                  </div>
                </div>
              );
            })
          )}
        </div>

        <div className="approval-inbox-foot mono">
          <div className="approval-keys-list">
            <span><kbd>↑/↓</kbd> navigate</span>
            <span><kbd style={{ color: "var(--ok)" }}>a</kbd> approve</span>
            <span><kbd style={{ color: "var(--error)" }}>d</kbd> deny</span>
            {pendingTasks.length > 1 && (
              <>
                <span>
                  <kbd style={{ color: "var(--ok)" }}>Shift+A</kbd>{" "}
                  {hasHighRisk
                    ? lowRiskTasks.length > 0
                      ? "safe only"
                      : confirmHighRisk
                      ? "confirm high-risk"
                      : "high-risk (2x)"
                    : "all"}
                </span>
                <span><kbd style={{ color: "var(--error)" }}>Shift+D</kbd> all</span>
              </>
            )}
            <span><kbd>Enter</kbd> details</span>
          </div>
          <button type="button" className="btn btn--ghost" style={{ fontSize: 11 }} onClick={onClose}>
            Esc to close
          </button>
        </div>
      </div>
    </div>
  );
}
