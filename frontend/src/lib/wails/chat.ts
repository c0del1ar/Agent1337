// Conversation CRUD, chat turn, queue, and ask-user bindings.

import { DesktopError } from "./error";
import { asArray, callBinding, hasBackend } from "./core";
import type { ChatReceipt, ChatSubmission, Conversation, ConversationDetail, MessageAttachmentReceipt, QueuedMessage } from "./types/chat";

// ---- conversations & chat bindings ----

export async function conversationCreate(
  workspaceId = "",
): Promise<Conversation> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<Conversation>("ConversationCreate", workspaceId);
}

/** Buat percakapan Private/Ephemeral (state dibersihkan saat ditutup). */
export async function conversationCreatePrivate(
  workspaceId = "",
): Promise<Conversation> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<Conversation>("ConversationCreatePrivate", workspaceId);
}

export async function conversationList(): Promise<Conversation[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<Conversation[] | null>("ConversationList"));
}

export async function conversationGet(
  id: string,
): Promise<ConversationDetail | null> {
  if (!hasBackend()) return null;
  try {
    const detail = await callBinding<ConversationDetail & { attachmentReceipts?: MessageAttachmentReceipt[] | null }>("ConversationGet", id);
    if (!detail) return null;
    const { attachmentReceipts, messages, ...conversation } = detail;
    if (!Array.isArray(attachmentReceipts)) return { ...conversation, messages: asArray(messages) };
    const byId = new Map(attachmentReceipts.map((receipt) => [receipt.id, receipt]));
    return {
      ...conversation,
      messages: asArray(messages).map((message) => {
        if (message.role !== "user" || !message.attachments?.length) return message;
        const receipts = message.attachments.flatMap((id) => byId.get(id) ?? []);
        return { ...message, attachmentReceipts: receipts };
      }),
    };
  } catch {
    return null;
  }
}

/** Id percakapan yang isi pesannya cocok query (F29). */
export async function conversationSearch(query: string): Promise<string[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<string[] | null>("ConversationSearch", query));
}

export async function conversationDelete(id: string): Promise<void> {
  if (!hasBackend()) return;
  return callBinding<void>("ConversationDelete", id);
}

export async function chatSend(
  convId: string,
  text: string,
  attachmentIds: string[],
): Promise<void> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<void>("ChatSend", convId, text, attachmentIds);
}

export async function chatSubmit(input: ChatSubmission): Promise<ChatReceipt> {
  const receipt = await callBinding<ChatReceipt | null>("ChatSubmit", input);
  if (!receipt?.messageId) {
    throw new DesktopError("missing_receipt", "No submission receipt was received. Refresh history before retrying.");
  }
  return receipt;
}

export function chatRetrySave(convId: string, messageId: string): Promise<void> {
  return callBinding<void>("ChatRetrySave", convId, messageId);
}

export function chatRetryMessage(convId: string, messageId: string): Promise<void> {
  return callBinding<void>("ChatRetryMessage", convId, messageId);
}

/**
 * chatContinue melanjutkan giliran yang berhenti di tengah pekerjaan
 * tanpa menambah pesan user.
 */
export async function chatContinue(convId: string, runId?: string): Promise<void> {
  if (!hasBackend()) throw new Error("backend not running");
  if (runId) return callBinding<void>("ChatContinueRun", convId, runId);
  return callBinding<void>("ChatContinue", convId);
}

/** Retry a failed/stopped user turn as a new Run linked to the prior Run. */
export async function chatRetry(
  convId: string,
  text: string,
  attachmentIds: string[] = [],
): Promise<void> {
  if (!hasBackend()) throw new Error("backend not running");
  return callBinding<void>("ChatRetry", convId, text, attachmentIds);
}

export async function chatQueueList(): Promise<QueuedMessage[]> {
  if (!hasBackend()) return [];
  return asArray(await callBinding<QueuedMessage[] | null>("ChatQueueList"));
}

export async function chatQueueRemove(id: string): Promise<boolean> {
  if (!hasBackend()) return false;
  return callBinding<boolean>("ChatQueueRemove", id);
}

/** Stop membatalkan giliran aktif beserta seluruh worker yang masih hidup. */
export async function chatStop(convId: string, runId?: string | null): Promise<void> {
  if (!hasBackend()) return;
  if (runId) return callBinding<void>("ChatStopRun", convId, runId);
  return callBinding<void>("ChatStop", convId);
}

/** Jawab pertanyaan ask_user. Hanya jawaban pertama yang berlaku. */
export async function askUserRespond(
  id: string,
  answers: string[],
  declined: boolean,
): Promise<void> {
  return callBinding<void>("AskUserRespond", id, answers, declined);
}
