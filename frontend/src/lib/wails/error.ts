// Keep the public code but never attach the underlying IPC exception or its
// cause. Callers may stringify these errors into notices and toasts.
export class DesktopError extends Error {
  constructor(readonly code: string, message: string) {
    super(message);
    this.name = "DesktopError";
  }
}

export function desktopError(reason: unknown): DesktopError {
  if (reason instanceof DesktopError) return reason;
  const err = reason instanceof Error ? reason : undefined;
  const cause = err?.cause;
  const code = cause && typeof cause === "object" && "code" in cause &&
    typeof cause.code === "string" && /^[a-z][a-z0-9_]{0,63}$/i.test(cause.code)
      ? cause.code : undefined;
  if (code === "turn_in_progress") {
    return new DesktopError(code, "Another turn is still in progress in this conversation.");
  }
  // Non-runtime errors include bad arguments and transport failures. Their
  // messages can contain the serialized request, including secrets.
  if (!code && err?.name !== "RuntimeError" && typeof reason !== "string") {
    return new DesktopError("transport", "The desktop request failed. Please retry.");
  }
  const raw = typeof reason === "string" ? reason : err?.message ?? "";
  const sensitive = /[\r\n]|panic:|goroutine \d|\bat \S+\s*\(|https?:\/\/|bearer\s|authorization\b|(?:api[ _-]?key|password|token|secret)["']?\s*[:=]|\bsk-[\w-]+|\{.*\}/i;
  const safe = raw.trim();
  return new DesktopError(code ?? "domain", safe && safe.length <= 400 && !sensitive.test(safe)
    ? safe : "The desktop operation could not be completed.");
}
