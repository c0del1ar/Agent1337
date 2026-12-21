import { AlertTriangleIcon, XIcon } from "./icons";

interface OffensiveScopeHintChipProps {
  onDismiss?: () => void;
}

/**
 * Chip butuh-scope kelas offensive (ADR 0001, ticket #63): satu rumah
 * untuk teks dan gaya hint, dipakai composer dan launcher — teks yang
 * menjanjikan "gateway akan menolak" tidak boleh berdua versi.
 * Mendukung tombol dismiss manual jika operator ingin menutup peringatan lebih cepat.
 */
export function OffensiveScopeHintChip({ onDismiss }: OffensiveScopeHintChipProps = {}) {
  return (
    <span
      className="attach-chip scope-hint-chip"
      role="status"
      title="Offensive-class tool calls are rejected by the gateway until this project loads Authorized Scope (ADR 0001)"
    >
      <AlertTriangleIcon size={12} />
      <span>Offensive tools need Authorized Scope — load it in the project Overview</span>
      {onDismiss && (
        <button
          type="button"
          className="attach-remove scope-hint-dismiss"
          onClick={(e) => {
            e.stopPropagation();
            onDismiss();
          }}
          aria-label="Dismiss scope warning"
          title="Dismiss warning"
        >
          <XIcon size={11} />
        </button>
      )}
    </span>
  );
}
