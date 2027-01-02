import { beforeEach, describe, expect, it, vi } from "vitest";
import * as wails from "../lib/wails";
import { useChatStore } from "../stores/chatStore";

const conversation = (id: string) => ({
  id, title: id, createdAt: 1, updatedAt: 1, messages: [],
});

describe("parallel chat turn state", () => {
  beforeEach(() => {
    useChatStore.setState(useChatStore.getInitialState(), true);
  });

  it("keeps interleaved streams and prompt state through navigation and an unrelated completion", async () => {
    const actions = useChatStore.getState();
    actions.setActive(conversation("a"));
    actions.applyTurnStart({ convId: "a", runId: "run-a", msgId: "answer-a" });
    actions.applyDelta({ convId: "a", msgId: "answer-a", delta: "A before. " });
    actions.applyTurnStart({ convId: "b", runId: "run-b", msgId: "answer-b" });
    actions.applyDelta({ convId: "b", msgId: "answer-b", delta: "Only B." });
    const fetch = vi.spyOn(wails, "conversationGet").mockImplementation(async (id) => conversation(id));
    try {
      await actions.openConversation("b");
      expect(useChatStore.getState()).toMatchObject({
        activeRunId: "run-b", turnSegments: [{ kind: "text", text: "Only B." }],
      });
      actions.applyDelta({ convId: "a", msgId: "answer-a", delta: "A while away." });
      actions.applyAsk({ id: "ask-a", convId: "a", question: "Choose", header: "Input", options: [], multiSelect: false });
      await actions.openConversation("a");
      expect(useChatStore.getState()).toMatchObject({
        activeRunId: "run-a",
        turnSegments: [{ kind: "text", text: "A before. A while away." }],
        asks: [{ id: "ask-a" }],
      });
      await actions.applyDone({ convId: "b", runId: "run-b", msgId: "answer-b", reason: "complete" });
      actions.applyDelta({ convId: "b", msgId: "answer-b", delta: "Late text" });
      expect(useChatStore.getState()).toMatchObject({
        activeConvId: "a", activeRunId: "run-a",
        backgroundTurns: { b: { streaming: false, turnSegments: [] } },
      });
      expect(fetch.mock.calls).toEqual([["b"], ["a"]]);
      actions.applyAskClosed({ id: "ask-a" });
      expect(useChatStore.getState().asks).toEqual([]);
    } finally {
      fetch.mockRestore();
    }
  });

  it("merges the backend playback with events delivered during reconnect", async () => {
    const actions = useChatStore.getState();
    const newer = { convId: "a", msgId: "answer", delta: "second", sequence: 2 };
    const fetch = vi.spyOn(wails, "conversationGet").mockImplementation(async () => {
      actions.applyDelta(newer);
      return {
        ...conversation("a"),
        activeTurn: {
          runId: "live", messageId: "answer", startedAt: 42,
          playback: [{ name: "chat:delta", sequence: 1, payload: {
            convId: "a", msgId: "answer", delta: "first ", sequence: 1,
          } }],
        },
      };
    });
    try {
      await actions.openConversation("a");
      actions.applyDelta(newer);
      actions.applyDelta({ ...newer, sequence: 3, delta: " third" });
      expect(useChatStore.getState()).toMatchObject({
        activeRunId: "live", turnStartedAt: 42,
        turnSegments: [{ kind: "text", text: "first second third" }],
      });
    } finally {
      fetch.mockRestore();
    }
  });

  it("renumbers only the conversation that lost an item", () => {
    const { applyQueueEvent } = useChatStore.getState();
    applyQueueEvent({ id: "a1", convId: "a", text: "a1", position: 1 });
    applyQueueEvent({ id: "b1", convId: "b", text: "b1", position: 1 });
    applyQueueEvent({ id: "a2", convId: "a", text: "a2", position: 2 });
    applyQueueEvent({ id: "a1", convId: "a", text: "a1", position: 0, state: "canceled" });
    expect(useChatStore.getState().queue).toMatchObject([
      { id: "b1", position: 1 }, { id: "a2", position: 1 },
    ]);
  });
});

it("keeps a newer Run when an older start, reset and completion arrive late", async () => {
  useChatStore.setState(useChatStore.getInitialState(), true);
  const state = useChatStore.getState();
  state.setActive(conversation("a"));
  state.applyTurnStart({ convId: "a", order: 8, msgId: "new", runId: "new-run" });
  state.applyDelta({ convId: "a", msgId: "new", delta: "kept", sequence: 1 });
  const stale = { convId: "a", order: 7, msgId: "old", runId: "old-run" };
  state.applyTurnStart(stale);
  state.applyReset(stale);
  await state.applyDone({ ...stale, reason: "error" });
  expect(useChatStore.getState()).toMatchObject({
    activeRunId: "new-run", streaming: true, turnSegments: [{ kind: "text", text: "kept" }],
  });
});

it("marks a bounded replay as partial and clears that notice for the next Run", async () => {
  useChatStore.setState(useChatStore.getInitialState(), true);
  const state = useChatStore.getState();
  const fetch = vi.spyOn(wails, "conversationGet").mockResolvedValue({
    ...conversation("a"), activeTurn: {
      order: 2, runId: "current", messageId: "new", startedAt: 123, playbackTruncated: true,
      playback: [{ name: "chat:delta", sequence: 5, payload: {
        convId: "a", msgId: "new", sequence: 5, delta: "Tail.",
      } }],
    },
  });
  try {
    await state.openConversation("a");
    state.applyDelta({ convId: "a", msgId: "new", sequence: 4, delta: "Stale prefix" });
    state.applyTurnStart({ convId: "a", order: 1, runId: "older", msgId: "old" });
    expect(useChatStore.getState()).toMatchObject({
      playbackTruncated: true, activeRunId: "current", turnSegments: [{ kind: "text", text: "Tail." }],
    });
    state.applyTurnStart({ convId: "a", order: 3, runId: "next", msgId: "next" });
    expect(useChatStore.getState().playbackTruncated).toBe(false);
  } finally {
    fetch.mockRestore();
  }
});
