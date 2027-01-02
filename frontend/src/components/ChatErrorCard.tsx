import React, { useState } from "react";
import {
  AlertTriangleIcon,
  CheckIcon,
  CopyIcon,
  RotateCcwIcon,
  XIcon,
} from "./icons";

export interface ChatErrorCardProps {
  title?: string;
  message: string;
  onRetry?: () => void;
  retryLabel?: string;
  /** Tombol tambahan (mis. Continue) yang dirender sebelum Retry. */
  extraActions?: React.ReactNode;
  /** Menampilkan tombol tutup; tanpa ini kartu bersifat permanen. */
  onDismiss?: () => void;
  className?: string;
  /** true untuk error aktif (sticky/live); false untuk riwayat agar tidak
      re-announce assertive saat percakapan dibuka ulang. */
  live?: boolean;
}

/**
 * ERROR_KIND_TITLES memetakan klasifikasi error dari backend (donePayload
 * kind) ke judul kartu. Backend sudah tahu penyebabnya, jadi UI tidak
 * perlu menebak dari potongan teks pesan — dua jalur tebak-menebak
 * menghasilkan judul berbeda untuk kegagalan yang sama.
 */
export const ERROR_KIND_TITLES: Record<string, string> = {
  auth: "API Key Rejected",
  quota: "Credits Exhausted",
  rate_limit: "Rate Limited",
  timeout: "Provider Timed Out",
  network: "Connection Lost",
  stopped: "Turn Stopped",
  interrupted: "Response Interrupted",
  provider: "Provider Error",
  unknown: "Turn Failed",
};

export function detectErrorCategory(msg: string): string {
  const lower = (msg || "").toLowerCase();
  // Connection/timeout language wins over the word "provider": a provider
  // timeout is a network failure, not an API-key/provider policy error.
  if (
    lower.includes("network") ||
    lower.includes("timeout") ||
    lower.includes("connection") ||
    lower.includes("deadline") ||
    lower.includes("econnrefused") ||
    lower.includes("offline") ||
    lower.includes("terputus") // Indonesian "disconnected" (provider message)
  ) {
    return "Network / Connection Error";
  }
  if (
    lower.includes("provider") ||
    lower.includes("model") ||
    lower.includes("api key") ||
    lower.includes("quota") ||
    lower.includes("rate limit") ||
    lower.includes("unauthorized")
  ) {
    return "Provider API Error";
  }
  if (
    lower.includes("denied") ||
    lower.includes("permission") ||
    lower.includes("forbidden") ||
    lower.includes("unapproved")
  ) {
    return "Permission / Access Denied";
  }
  if (
    lower.includes("task") ||
    lower.includes("tool") ||
    lower.includes("command") ||
    lower.includes("exit status")
  ) {
    return "Tool Execution Error";
  }
  return "System Error";
}

export function ChatErrorCard({
  title,
  message,
  onRetry,
  retryLabel = "Retry",
  extraActions,
  onDismiss,
  className = "",
  live = true,
}: ChatErrorCardProps) {
  const [copied, setCopied] = useState(false);
  const displayTitle = title || detectErrorCategory(message);
  // Raw Go/transport jargon in historical errors → plain language while
  // keeping the actionable remainder intact.
  const displayMessage = (message || "").replace(
    /context deadline exceeded/gi,
    "the model provider did not respond in time",
  );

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
      role={live ? "alert" : "group"}
      aria-live={live ? "assertive" : undefined}
      aria-label={live ? undefined : displayTitle}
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
          {extraActions}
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
          {onDismiss && (
            <button
              type="button"
              className="chat-error-btn chat-error-btn--dismiss"
              onClick={onDismiss}
              title="Dismiss"
              aria-label="Dismiss error"
            >
              <XIcon size={12} />
            </button>
          )}
        </div>
      </div>
      <div className="chat-error-body mono">{displayMessage}</div>
    </div>
  );
}
