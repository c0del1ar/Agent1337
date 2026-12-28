export function mcpErrorSummary(error: unknown, fallback = "Server failed its last connection probe."): string {
  const text = String(error).toLowerCase();
  if (
    text.includes("unauthorized") ||
    text.includes("forbidden") ||
    text.includes("401") ||
    text.includes("403")
  ) {
    return "Server rejected authentication or authorization.";
  }
  if (text.includes("timeout") || text.includes("timed out") || text.includes("deadline")) {
    return "Server did not respond before the timeout.";
  }
  if (
    text.includes("executable file not found") ||
    text.includes("binary not found") ||
    text.includes("gagal menjalankan") ||
    text.includes("no such file") ||
    text.includes("enoent")
  ) {
    return "Configured command or prerequisite could not be started.";
  }
  if (
    text.includes("connection refused") ||
    text.includes("dial tcp") ||
    text.includes("connect gagal") ||
    text.includes("server_down") ||
    text.includes("connection closed")
  ) {
    return "Endpoint refused the connection or did not respond.";
  }
  return fallback;
}
