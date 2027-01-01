import { beforeEach, describe, expect, it, vi } from "vitest";
import { useChatStore } from "../stores/chatStore";
import * as wails from "../lib/wails";
import type { ChatContextEvent, ChatMessageRow, ConversationDetail } from "../lib/wails";

/**
 * chatStore.applyContextNotice: penggabungan notice konteks. Notice riwayat
 * awal membawa batas riwayat dan tanda terima input; event in-turn membawa
 * metadata penyesuaian di tengah giliran. Keduanya datang sebagai event
 * chat:context yang sama dan tidak boleh saling menghapus.
 */
const historyNotice: ChatContextEvent = {
  convId: "c1", runId: "run-1", estimatedTokens: 2800, inputBudget: 16000,
  omittedMessages: 2, compactedMessages: 1, summaryThrough: "u0",
  omittedRange: { firstMessageId: "u0", lastMessageId: "a0" },
  currentInputs: [{ name: "notes.md", kind: "excerpt", truncated: true, bytes: 512 }],
  summaryRefresh: "failed",
};

function inTurn(revision: number, disposition: "summary" | "condensed" | "omitted", exchanges: number): ChatContextEvent {
  return {
    convId: "c1", runId: "run-1", estimatedTokens: 9000 + revision, inputBudget: 16000,
    omittedMessages: 0, compactedMessages: 0,
    inTurn: { revision, exchanges, disposition, estimatedTokens: 9000 + revision, inputBudget: 16000 },
  };
}

function startRun(runId: string) {
  useChatStore.getState().setActive({ id: "c1", title: "T", createdAt: 1, updatedAt: 1, messages: [] });
  useChatStore.getState().applyTurnStart({ convId: "c1", runId, msgId: "stream" });
}

describe("context notice merge", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useChatStore.setState(useChatStore.getInitialState(), true);
  });

  it("merges an in-turn update into the initial notice without erasing history or receipts", () => {
    startRun("run-1");
    useChatStore.getState().applyContextNotice(historyNotice);
    useChatStore.getState().applyContextNotice(inTurn(1, "summary", 2));
    const notice = useChatStore.getState().contextNotice!;
    expect(notice.inTurn).toMatchObject({ revision: 1, exchanges: 2, disposition: "summary" });
    // History boundaries, saved-summary status and input receipts survive.
    expect(notice.omittedRange).toEqual(historyNotice.omittedRange);
    expect(notice.summaryThrough).toBe("u0");
    expect(notice.compactedMessages).toBe(1);
    expect(notice.summaryRefresh).toBe("failed");
    expect(notice.currentInputs).toEqual(historyNotice.currentInputs);
    // The estimate describes the latest request actually sent.
    expect(notice.estimatedTokens).toBe(9001);
  });

  it("handles a first in-turn adjustment with no initial notice", () => {
    startRun("run-1");
    useChatStore.getState().applyContextNotice(inTurn(1, "condensed", 1));
    const notice = useChatStore.getState().contextNotice!;
    expect(notice.inTurn).toMatchObject({ revision: 1, disposition: "condensed" });
    expect(notice.omittedMessages).toBe(0);
    expect(notice.compactedMessages).toBe(0);
    expect(notice.inputBudget).toBe(16000);
  });

  it("keeps a late initial notice from erasing an earlier in-turn adjustment", () => {
    // Reordered delivery: the in-turn event arrives before the history notice.
    startRun("run-1");
    useChatStore.getState().applyContextNotice(inTurn(2, "summary", 3));
    useChatStore.getState().applyContextNotice(historyNotice);
    const notice = useChatStore.getState().contextNotice!;
    expect(notice.inTurn).toMatchObject({ revision: 2, exchanges: 3 });
    expect(notice.omittedRange).toEqual(historyNotice.omittedRange);
    expect(notice.currentInputs).toEqual(historyNotice.currentInputs);
    // The newer in-turn estimate wins over the initial request's estimate.
    expect(notice.estimatedTokens).toBe(9002);
  });

  it("ignores duplicate and stale revisions", () => {
    startRun("run-1");
    const apply = useChatStore.getState().applyContextNotice;
    apply(inTurn(2, "summary", 4));
    apply(inTurn(2, "omitted", 9)); // duplicate revision, different content
    apply(inTurn(1, "condensed", 1)); // stale
    const notice = useChatStore.getState().contextNotice!;
    expect(notice.inTurn).toMatchObject({ revision: 2, exchanges: 4, disposition: "summary" });
    expect(notice.estimatedTokens).toBe(9002);
  });

  it("accepts repeated updates in order and keeps the latest estimate", () => {
    startRun("run-1");
    const apply = useChatStore.getState().applyContextNotice;
    apply(inTurn(1, "condensed", 1));
    apply(inTurn(2, "condensed", 2));
    apply(inTurn(3, "summary", 4));
    const notice = useChatStore.getState().contextNotice!;
    expect(notice.inTurn).toMatchObject({ revision: 3, exchanges: 4, disposition: "summary" });
    expect(notice.estimatedTokens).toBe(9003);
  });

  it("ignores events from other runs or conversations", () => {
    startRun("run-1");
    const apply = useChatStore.getState().applyContextNotice;
    apply({ ...historyNotice, runId: "other-run" });
    apply({ ...inTurn(5, "summary", 9), runId: "other-run" });
    apply({ ...inTurn(6, "summary", 9), convId: "c2" });
    expect(useChatStore.getState().contextNotice).toBeNull();
  });

  it("keeps old event payloads without inTurn usable", () => {
    startRun("run-1");
    useChatStore.getState().applyContextNotice(historyNotice);
    const notice = useChatStore.getState().contextNotice!;
    expect(notice.inTurn).toBeUndefined();
    expect(notice.omittedMessages).toBe(2);
  });

  it("retains the notice through queue acknowledgement and completion until the next run", () => {
    startRun("run-1");
    const store = useChatStore.getState();
    store.applyContextNotice(historyNotice);
    store.applyContextNotice(inTurn(1, "summary", 2));
    // Queue acknowledgement for a later prompt does not start a new turn.
    store.applyQueueEvent({ id: "q1", convId: "c1", text: "next", position: 1, messageId: "queued-user" });
    expect(useChatStore.getState().contextNotice?.inTurn).toMatchObject({ revision: 1 });
    // Completion keeps the notice visible for review.
    store.applyDone({
      convId: "c1", runId: "run-1", msgId: "stream", reason: "complete",
    } as Parameters<typeof store.applyDone>[0]);
    expect(useChatStore.getState().contextNotice?.inTurn).toMatchObject({ revision: 1 });
    expect(useChatStore.getState().contextNotice?.currentInputs).toEqual(historyNotice.currentInputs);
    // A new run in the same chat clears it.
    useChatStore.getState().applyTurnStart({ convId: "c1", runId: "run-2", msgId: "stream-2" });
    expect(useChatStore.getState().contextNotice).toBeNull();
  });

  it("keeps a live notice scoped to its conversation when switching chats", async () => {
    startRun("run-1");
    useChatStore.getState().applyContextNotice(historyNotice);
    useChatStore.getState().applyContextNotice(inTurn(1, "summary", 2));
    await useChatStore.getState().openConversation("c2");
    expect(useChatStore.getState().contextNotice).toBeNull();
    // The first conversation is still working and owns its in-turn notice.
    await useChatStore.getState().openConversation("c1");
    expect(useChatStore.getState().contextNotice?.inTurn).toMatchObject({ revision: 1 });
  });

  it("keeps the active run so Continue stays attached to the saved response", () => {
    startRun("run-1");
    useChatStore.getState().applyContextNotice(inTurn(1, "omitted", 3));
    expect(useChatStore.getState().activeRunId).toBe("run-1");
    expect(useChatStore.getState().contextNotice?.inTurn).toMatchObject({ disposition: "omitted", exchanges: 3 });
  });

  it("reopens a chat with a queued prompt and attaches Continue to the saved response, not a fabricated notice", async () => {
    // A finished turn that stopped at the context budget, followed by a prompt
    // still waiting in the queue. This is what the backend returns on reopen.
    const rows = [
      { id: "u1", conversationId: "c1", role: "user", content: "Review the notes", createdAt: 1 },
      {
        id: "a1", conversationId: "c1", role: "assistant", runId: "run-saved", responseState: "context_limit",
        content: "I reviewed part of the notes.", createdAt: 2,
      },
      { id: "u2", conversationId: "c1", role: "user", content: "Then draft the summary", submissionState: "queued", createdAt: 3 },
    ];
    const detail = {
      id: "c1", title: "T", createdAt: 1, updatedAt: 1,
      messages: rows as unknown as ChatMessageRow[],
    } as unknown as ConversationDetail;
    vi.spyOn(wails, "conversationGet").mockResolvedValue(detail);
    // Leave, then reopen through the real load path.
    useChatStore.getState().setActive({ id: "c2", title: "Other", createdAt: 1, updatedAt: 1, messages: [] });
    await useChatStore.getState().openConversation("c1");
    const state = useChatStore.getState();
    // Continue is rebuilt from the saved row and bound to that run.
    expect(state.turnPartial).toBe("context_limit");
    expect(state.partialRunId).toBe("run-saved");
    // The acknowledged queued prompt has not started a new turn.
    expect(state.messages[2]?.submissionState).toBe("queued");
    expect(state.streaming).toBe(false);
    // No past adjustment is invented for the reopened chat.
    expect(state.contextNotice).toBeNull();
  });
});
