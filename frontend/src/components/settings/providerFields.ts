export const storageCopy =
  "Provider API keys are encrypted in local settings. The encryption key is stored in your operating system's keyring when available, with a local key-file fallback.";

export function endpointError(raw: string, protocol?: "anthropic") {
  const value = raw.trim();
  try {
    const url = new URL(value);
    if (!/^https?:\/\/[^/]/i.test(value) || !url.hostname || /[\\\s]/.test(value)) throw new Error();
    if (url.username || url.password || /[?#]/.test(value) || /^https?:\/\/[^/]*@/i.test(value))
      return "Remove credentials, query strings and fragments from the URL.";
    if (protocol === "anthropic" && /\/(messages|models|completions)\/*$/i.test(url.pathname))
      return "Use the API base URL, such as https://example.org/v1, without /messages, /models or /chat/completions.";
    if (/\/(chat\/completions|models)\/*$/i.test(url.pathname))
      return "Use the API base URL without /models or /chat/completions.";
    return "";
  } catch {
    return "Enter an HTTP or HTTPS URL with a host and the API version prefix.";
  }
}
