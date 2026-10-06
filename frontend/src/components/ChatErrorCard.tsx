import React, { useState } from "react";
import { AlertTriangleIcon, CheckIcon, CopyIcon, RotateCcwIcon } from "./icons";

export interface ChatErrorCardProps {
  title?: string;
  message: string;
  onRetry?: () => void;
  retryLabel?: string;
  className?: string;
}

function detectErrorCategory(msg: string): string {
  const lower = (msg || "").toLowerCase();
  if (lower.includes("provider") || lower.includes("model") || lower.includes("api key") || lower.includes("quota") || lower.includes("rate limit") || lower.includes("unauthorized")) {
    return "Provider API Error";
  }
  if (lower.includes("network") || lower.includes("timeout") || lower.includes("connection") || lower.includes("econnrefused") || lower.includes("offline")) {
    return "Network / Connection Error";
  }
  if (lower.includes("denied") || lower.includes("permission") || lower.includes("forbidden") || lower.includes("unapproved")) {
    return "Permission / Access Denied";
  }
  if (lower.includes("task") || lower.includes("tool") || lower.includes("command") || lower.includes("exit status")) {
    return "Tool Execution Error";
  }
  return "System Error";
}

export function ChatErrorCard({
  title,
  message,
  onRetry,
  retryLabel = "Retry",
  className = "",
}: ChatErrorCardProps) {
  const [copied, setCopied] = useState(false);
  const displayTitle = title || detectErrorCategory(message);

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation();
    if (!message) return;
    navigator.clipboard?.writeText(message).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    });
  };

  return (
    <div
      className={`chat-error-card ${className}`}
      role="alert"
      aria-live="assertive"
      data-message-content={message}
      data-message-role="error"
    >
      <div className="chat-error-header">
        <div className="chat-error-title-wrap">
          <span className="chat-error-icon-box">
            <AlertTriangleIcon size={14} className="chat-error-icon" />
          </span>
          <span className="chat-error-title">{displayTitle}</span>
        </div>
        <div className="chat-error-actions">
          {onRetry && (
            <button
              type="button"
              className="chat-error-btn chat-error-btn--retry"
              onClick={onRetry}
              title={retryLabel}
              aria-label={retryLabel}
            >
              <RotateCcwIcon size={12} />
              <span>{retryLabel}</span>
            </button>
          )}
          <button
            type="button"
            className={`chat-error-btn chat-error-btn--copy ${copied ? "is-copied" : ""}`}
            onClick={handleCopy}
            title="Copy error message to clipboard"
            aria-label="Copy error message"
          >
            {copied ? (
              <>
                <CheckIcon size={12} className="text-ok" />
                <span>Copied</span>
              </>
            ) : (
              <>
                <CopyIcon size={12} />
                <span>Copy</span>
              </>
            )}
          </button>
        </div>
      </div>
      <div className="chat-error-body mono">{message}</div>
    </div>
  );
}
