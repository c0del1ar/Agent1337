const encoder = new TextEncoder();

export function chatInputBytes(text: string): number {
  return encoder.encode(text).byteLength;
}

export function includedTextLabel(bytes: number | undefined, truncated?: boolean, fileBytes?: number): string {
  const label = truncated ? "Excerpt included" : "Full text included";
  if (bytes === undefined) return label;
  if (truncated && fileBytes !== undefined && fileBytes > bytes) {
    return `${label} · ${bytes.toLocaleString()} of ${fileBytes.toLocaleString()} bytes`;
  }
  return `${label} · ${bytes.toLocaleString()} ${bytes === 1 ? "byte" : "bytes"}`;
}
