import { PlayIcon, RotateCcwIcon } from "../icons";
import { type ChatError } from "../../stores/chatStore";
import { ChatErrorCard, ERROR_KIND_TITLES } from "../ChatErrorCard";

/**
 * ChatErrorPanel — SATU kartu error untuk seluruh kegagalan yang terlihat
 * user. Sebelumnya kegagalan yang sama muncul dua kali dengan judul
 * berbeda (kartu "Message Delivery Failed" dari sendError, banner
 * "Network / Connection Error" dari turnFailed, plus baris system_error
 * hasil persist). Judul diambil dari klasifikasi backend, aksi lanjutan
 * dari `canContinue`.
 */
/** Judul kartu untuk error lokal yang tidak membawa kind backend. */
function errorTitle(error: ChatError): string {
  if (error.kind) return ERROR_KIND_TITLES[error.kind] ?? ERROR_KIND_TITLES.unknown;
  const msg = (error.message || "").toLowerCase();
  if (msg.includes("conversation") || msg.includes("percakapan")) return "Conversation Error";
  if (msg.includes("command") || msg.includes("slash") || msg.includes("unknown")) return "Command Error";
  if (msg.includes("connection") || msg.includes("network") || msg.includes("timeout")) return "Connection Lost";
  if (msg.includes("send") || msg.includes("message")) return "Message Not Sent";
  return ERROR_KIND_TITLES.unknown;
}

export function ChatErrorPanel({
  error,
  onDismiss,
  onContinue,
  onRetry,
}: {
  error: ChatError;
  onDismiss: () => void;
  onContinue: () => void;
  onRetry: (messageId: string) => void;
}) {
  const title = errorTitle(error);
  // Giliran yang putus mid-work sudah menyimpan partial work: Continue
  // melanjutkan dari titik terakhir. Kegagalan sebelum giliran berjalan
  // (kirim/muat gagal) tidak punya titik lanjut — tawarkan kirim ulang.
  const extraActions = error.canContinue ? (
    <button
      type="button"
      className="chat-error-btn chat-error-btn--retry"
      onClick={onContinue}
      title="Continue where it stopped"
      aria-label="Continue where it stopped"
    >
      <PlayIcon size={12} />
      <span>Continue</span>
    </button>
  ) : error.userMessageId ? (
    <button
      type="button"
      className="chat-error-btn chat-error-btn--retry"
      onClick={() => error.userMessageId && onRetry(error.userMessageId)}
      title="Retry this message"
      aria-label="Retry this message"
    >
      <RotateCcwIcon size={12} />
      <span>Retry</span>
    </button>
  ) : undefined;

  return (
    <div className="chat-error-dock">
      <ChatErrorCard
        title={title}
        message={error.message}
        extraActions={extraActions}
        onDismiss={onDismiss}
      />
    </div>
  );
}
