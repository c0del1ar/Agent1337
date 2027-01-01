// File/folder attachment and mention bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { AttachmentInfo, ChatFilePreview, MentionInfo } from "./types/attachments";

export async function attachmentPick(
  // "auto": satu tombol attach global — backend mendeteksi jenis dari
  // isi file (image → vision, teks → targets, biner → sample).
  kind: "auto" | "targets" | "sample" | "image" | "reference",
  convId = "",
): Promise<AttachmentInfo | null> {
  if (!hasBackend()) return null;
  return callBinding<AttachmentInfo | null>("AttachmentPick", kind, convId);
}

/** Lampirkan folder kerja (CTF challenge / proyek) — file harness
 *  (list_files/read_file/write_file) bekerja di dalamnya, tanpa salinan. */
export async function attachmentPickFolder(
  convId = "",
): Promise<AttachmentInfo | null> {
  if (!hasBackend()) return null;
  return callBinding<AttachmentInfo | null>("AttachmentPickFolder", convId);
}

/**
 * Kandidat mention "@" untuk composer: attachment staged (yang sedang
 * dipegang composer) + seluruh attachment percakapan — himpunan tertutup
 * yang sama dengan yang di-resolve gateway. root kosong = level atas;
 * root "chal" / "chal/src" = isi folder (lazy, satu level).
 */
export async function conversationMentions(
  convId: string,
  root = "",
  stagedIds: string[] = [],
): Promise<MentionInfo[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<MentionInfo[] | null>("ConversationMentions", convId, root, stagedIds));
}


export function chatPreview(conversationId: string, reference: string): Promise<ChatFilePreview> {
  return callBinding<ChatFilePreview>("ChatPreview", conversationId, reference);
}

export function chatDraftAttachmentPreview(conversationId: string, attachmentId: string): Promise<ChatFilePreview> {
  return callBinding<ChatFilePreview>("ChatDraftAttachmentPreview", conversationId, attachmentId);
}

export function chatReleaseDraftAttachmentPreview(conversationId: string, attachmentId: string): Promise<void> {
  return callBinding<void>("ChatReleaseDraftAttachmentPreview", conversationId, attachmentId);
}

export function chatChoosePreview(conversationId: string): Promise<ChatFilePreview | null> {
  return callBinding<ChatFilePreview | null>("ChatChoosePreview", conversationId);
}

export function chatOpenPreview(conversationId: string, reference: string): Promise<void> {
  return callBinding<void>("ChatOpenPreview", conversationId, reference);
}
