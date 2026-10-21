import { PlayIcon, RotateCcwIcon } from "../icons";
import { useChatStore, type ChatError } from "../../stores/chatStore";
import { ChatErrorCard, ERROR_KIND_TITLES } from "../ChatErrorCard";

/**
 * ChatErrorPanel — SATU kartu error untuk seluruh kegagalan yang terlihat
 * user. Sebelumnya kegagalan yang sama muncul dua kali dengan judul
 * berbeda (kartu "Message Delivery Failed" dari sendError, banner
 * "Network / Connection Error" dari turnFailed, plus baris system_error
 * hasil persist). Judul diambil dari klasifikasi backend, aksi lanjutan
 * dari `canContinue`.
 */
export function ChatErrorPanel({
  error,
  onDismiss,
  onContinue,
  onRetry,
  hasUserMessage,
}: {
  error: ChatError;
  onDismiss: () => void;
  onContinue: () => void;
  onRetry: (text: string) => void;
  hasUserMessage: boolean;
}) {
  const title = ERROR_KIND_TITLES[error.kind ?? "unknown"] ?? ERROR_KIND_TITLES.unknown;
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
  ) : hasUserMessage ? (
    <button
      type="button"
      className="chat-error-btn chat-error-btn--retry"
      onClick={() => {
        const lastUser = [...useChatStore.getState().messages]
          .reverse()
          .find((m) => m.role === "user");
        if (lastUser) onRetry(lastUser.content);
      }}
      title="Retry last message"
      aria-label="Retry last message"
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
