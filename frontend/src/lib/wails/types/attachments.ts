// Domain types for attachments — re-exported by lib/wails.ts.

export interface AttachmentInfo {
  id: string;
  filename: string;
  /** Path asli file/folder (live-reference — tidak disalin ke workspace). */
  path: string;
  sizeBytes: number;
  lineCount: number;
  excerpt?: string;
  excerptTruncated?: boolean;
  referenceOnly?: boolean;
  /** Picker scope retained when a new chat draft moves into its saved conversation. */
  draftPreviewConversationId?: string;
  /**
   * "targets" (daftar host/URL), "sample" (file untuk tool berbasis file,
   * M-A), "image" (vision, PLAN/13 §5 #4 — image part ke model DAN bisa
   * dipakai file tool), atau "folder" (root kerja harness: list_files /
   * read_file / write_file bekerja di bawahnya).
   */
  kind?: "targets" | "sample" | "image" | "folder" | "paste";
}

/**
 * Kandidat mention "@" (mirror main.MentionInfo). Ref adalah bentuk yang
 * diketik user di chat — persis yang di-resolve gateway.
 */
export interface MentionInfo {
  ref: string;
  kind: string;
  sizeBytes: number;
  dir: boolean;
}


export interface ChatFilePreview {
  name: string;
  format: "image" | "markdown" | "text" | "unsupported";
  text?: string;
  image?: string;
  truncated?: boolean;
  sizeBytes?: number;
  externalOpen?: boolean;
}
