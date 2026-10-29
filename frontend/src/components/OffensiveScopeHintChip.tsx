import { AlertTriangleIcon } from "./icons";

/**
 * Chip butuh-scope kelas offensive (ADR 0001, ticket #63): satu rumah
 * untuk teks dan gaya hint, dipakai composer dan launcher — teks yang
 * menjanjikan "gateway akan menolak" tidak boleh berdua versi.
 */
export function OffensiveScopeHintChip() {
  return (
    <span
      className="attach-chip scope-hint-chip"
      role="status"
      title="Offensive-class tool calls are rejected by the gateway until this project loads program scope (ADR 0001)"
    >
      <AlertTriangleIcon size={12} />
      <span>Offensive tools need program scope — load it in the project's Scope panel</span>
    </span>
  );
}
