import { beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Composer } from "../components/Composer";
import { useChatStore } from "../stores/chatStore";
import * as wails from "../lib/wails";
import type { ConversationDetail } from "../lib/wails";

function conv(id: string): ConversationDetail {
  return { id, title: id, createdAt: 1, updatedAt: 1, messages: [] };
}

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function renderComposer(onEnsureConversation: () => Promise<string | null>) {
  return render(
    <Composer
      disabled={false}
      onEnsureConversation={onEnsureConversation}
    />,
  );
}

beforeEach(() => {
  vi.restoreAllMocks();
  useChatStore.getState().reset();
  useChatStore.setState({ drafts: {} });
  vi.spyOn(wails, "chatQueueList").mockResolvedValue([]);
  vi.spyOn(wails, "agentModeGet").mockResolvedValue("standard");
  vi.spyOn(wails, "agentModeSet").mockImplementation(async (_id, mode) => mode);
});

describe("chat conversation ownership", () => {
  it("applyLocalUser ignores a conversation that is no longer active", () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().applyLocalUser("c2", "wrong conversation");
    expect(useChatStore.getState().messages).toEqual([]);

    useChatStore.getState().applyLocalUser("c1", "right conversation");
    expect(useChatStore.getState().messages).toHaveLength(1);
    expect(useChatStore.getState().messages[0].content).toBe("right conversation");
  });

  it("submits to c1 without mutating c2 when the user switches while mode setting is pending", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("from A");
    useChatStore.getState().addAttachment({
      id: "a1", filename: "a.txt", path: "/tmp/a.txt", sizeBytes: 1, lineCount: 1,
    });
    useChatStore.getState().setActive(conv("c2"));
    useChatStore.getState().setComposerText("keep B");
    useChatStore.getState().addAttachment({
      id: "b1", filename: "b.txt", path: "/tmp/b.txt", sizeBytes: 1, lineCount: 1,
    });
    useChatStore.getState().setActive(conv("c1"));

    const modeSet = deferred<"standard">();
    vi.spyOn(wails, "agentModeSet").mockReturnValue(modeSet.promise);
    const send = deferred<void>();
    const chatSend = vi.spyOn(wails, "chatSend").mockReturnValue(send.promise);
    const ensure = vi.fn(async () => "c1");
    renderComposer(ensure);

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.agentModeSet).toHaveBeenCalledWith("c1", "standard"));

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await act(async () => {
      modeSet.resolve("standard");
      await Promise.resolve();
    });
    await waitFor(() => expect(chatSend).toHaveBeenCalledWith("c1", "from A", ["a1"]));

    let state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.messages).toEqual([]);
    expect(state.streaming).toBe(false);
    expect(state.composerText).toBe("keep B");
    expect(state.attachments.map((a) => a.id)).toEqual(["b1"]);

    await act(async () => {
      send.resolve(undefined);
      await Promise.resolve();
    });
    state = useChatStore.getState();
    expect(state.composerText).toBe("keep B");
    expect(state.attachments.map((a) => a.id)).toEqual(["b1"]);
    expect(state.messages).toEqual([]);
    expect(state.drafts.c1).toEqual({ text: "", attachments: [] });
  });

  it("keeps the newer conversation turn untouched when an old chatSend rejects", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("fail in A");
    const send = deferred<void>();
    vi.spyOn(wails, "chatSend").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSend).toHaveBeenCalledWith("c1", "fail in A", []));

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
      useChatStore.getState().beginTurn("c2");
    });
    expect(useChatStore.getState().streaming).toBe(true);

    await act(async () => {
      send.reject(new Error("old send failed"));
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.streaming).toBe(true);
    expect(state.chatError).toBeNull();
  });

  it("keeps the current conversation mode when an old mode response resolves late", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const c1Mode = deferred<"standard" | "full">();
    vi.spyOn(wails, "agentModeGet").mockImplementation((id) =>
      id === "c1" ? c1Mode.promise : Promise.resolve("standard"),
    );
    renderComposer(async () => "c2");
    await waitFor(() => expect(wails.agentModeGet).toHaveBeenCalledWith("c1"));

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await waitFor(() => expect(wails.agentModeGet).toHaveBeenCalledWith("c2"));
    await act(async () => {
      c1Mode.resolve("full");
      await Promise.resolve();
    });

    expect(useChatStore.getState().activeConvId).toBe("c2");
    expect(useChatStore.getState().autonomyMode).toBe("standard");
  });

  it("does not apply a stale mode update to a newer conversation", async () => {
    useChatStore.getState().setActive(conv("c2"));
    useChatStore.getState().setAutonomyMode("standard");
    const setMode = deferred<"cautious">();
    vi.spyOn(wails, "agentModeSet").mockReturnValue(setMode.promise);
    renderComposer(async () => "c2");

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Cautious/i }));
    await waitFor(() => expect(wails.agentModeSet).toHaveBeenCalledWith("c2", "cautious"));

    act(() => {
      useChatStore.getState().setActive(conv("c3"));
    });
    await act(async () => {
      setMode.resolve("cautious");
      await Promise.resolve();
    });

    expect(useChatStore.getState().activeConvId).toBe("c3");
    expect(useChatStore.getState().autonomyMode).toBe("standard");
  });

  it("does not attach a late picked file to a different conversation", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const pick = deferred<Awaited<ReturnType<typeof wails.attachmentPick>>>();
    const pickSpy = vi.spyOn(wails, "attachmentPick").mockReturnValue(pick.promise);
    renderComposer(async () => "c2");

    fireEvent.click(screen.getByRole("button", { name: "Attach file" }));
    await waitFor(() => expect(pickSpy).toHaveBeenCalledWith("auto", "c1"));
    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await act(async () => {
      pick.resolve({
        id: "a1", filename: "targets.txt", path: "/tmp/targets.txt",
        sizeBytes: 10, lineCount: 2,
      });
      await Promise.resolve();
    });

    expect(useChatStore.getState().activeConvId).toBe("c2");
    expect(useChatStore.getState().attachments).toEqual([]);
  });

  it("does not let an old send failure cancel a newer turn in the same conversation", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("first turn");
    const first = deferred<void>();
    const second = deferred<void>();
    const chatSend = vi
      .spyOn(wails, "chatSend")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(chatSend).toHaveBeenCalledTimes(1));
    expect(chatSend).toHaveBeenNthCalledWith(1, "c1", "first turn", []);

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "second turn" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(chatSend).toHaveBeenCalledTimes(2));
    expect(chatSend).toHaveBeenNthCalledWith(2, "c1", "second turn", []);
    expect(useChatStore.getState().streaming).toBe(true);

    await act(async () => {
      first.reject(new Error("first send failed"));
      await Promise.resolve();
    });
    let state = useChatStore.getState();
    expect(state.activeConvId).toBe("c1");
    expect(state.streaming).toBe(true);
    expect(state.chatError).toBeNull();
    expect(state.messages.map((m) => m.content)).toEqual(["first turn", "second turn"]);

    await act(async () => {
      second.resolve(undefined);
      await Promise.resolve();
    });
    state = useChatStore.getState();
    expect(state.streaming).toBe(true);
  });

  it("keeps the normal successful send flow working", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("normal hello");
    useChatStore.getState().addAttachment({
      id: "a1", filename: "targets.txt", path: "/tmp/targets.txt",
      sizeBytes: 10, lineCount: 2,
    });
    const send = deferred<void>();
    vi.spyOn(wails, "chatSend").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() =>
      expect(wails.chatSend).toHaveBeenCalledWith("c1", "normal hello", ["a1"]),
    );
    let state = useChatStore.getState();
    expect(state.messages).toHaveLength(1);
    expect(state.messages[0].content).toBe("normal hello");
    expect(state.streaming).toBe(true);
    expect(state.composerText).toBe("normal hello");
    expect(state.attachments.map((a) => a.id)).toEqual(["a1"]);

    await act(async () => {
      send.resolve(undefined);
      await Promise.resolve();
    });
    state = useChatStore.getState();
    expect(state.composerText).toBe("");
    expect(state.attachments).toEqual([]);
    expect(state.drafts.c1).toEqual({ text: "", attachments: [] });
  });

  it("lets the latest same-conversation mode selection win when responses resolve in reverse", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const full = deferred<"full" | "standard">();
    const cautious = deferred<"cautious" | "standard">();
    const modeSet = vi
      .spyOn(wails, "agentModeSet")
      .mockImplementationOnce(() => full.promise)
      .mockImplementationOnce(() => cautious.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Full Access/i }));
    fireEvent.click(screen.getByRole("button", { name: "Confirm Full Access" }));
    await waitFor(() => expect(modeSet).toHaveBeenNthCalledWith(1, "c1", "full"));
    expect(useChatStore.getState().autonomyMode).toBe("full");

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Full Access/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Cautious/i }));
    await waitFor(() => expect(modeSet).toHaveBeenNthCalledWith(2, "c1", "cautious"));
    expect(useChatStore.getState().autonomyMode).toBe("cautious");

    // Newer response resolves first.
    await act(async () => {
      cautious.resolve("cautious");
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("cautious");

    // Older Full Access response resolves late and must not restore "full".
    await act(async () => {
      full.resolve("full");
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("cautious");
  });

  it("keeps the pending latest mode across A → B → A navigation", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const full = deferred<"full">();
    vi.spyOn(wails, "agentModeSet").mockReturnValue(full.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Full Access/i }));
    fireEvent.click(screen.getByRole("button", { name: "Confirm Full Access" }));
    await waitFor(() => expect(wails.agentModeSet).toHaveBeenCalledWith("c1", "full"));

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    act(() => {
      useChatStore.getState().setActive(conv("c1"));
    });
    await waitFor(() => expect(useChatStore.getState().autonomyMode).toBe("full"));

    await act(async () => {
      full.resolve("full");
      await Promise.resolve();
    });
    expect(useChatStore.getState().activeConvId).toBe("c1");
    expect(useChatStore.getState().autonomyMode).toBe("full");
  });

  it("reports a picker failure only while its originating conversation is still active", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const pick = deferred<Awaited<ReturnType<typeof wails.attachmentPick>>>();
    const pickSpy = vi.spyOn(wails, "attachmentPick").mockReturnValue(pick.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Attach file" }));
    await waitFor(() => expect(pickSpy).toHaveBeenCalledWith("auto", "c1"));
    await act(async () => {
      pick.reject(new Error("image is too large"));
      await Promise.resolve();
    });
    expect(screen.getByRole("alert").textContent).toContain("image is too large");
  });

  it("does not show a stale picker failure in another conversation or reopened session", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const pickB = deferred<Awaited<ReturnType<typeof wails.attachmentPick>>>();
    vi.spyOn(wails, "attachmentPick").mockReturnValueOnce(pickB.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Attach file" }));
    await waitFor(() => expect(wails.attachmentPick).toHaveBeenCalledWith("auto", "c1"));
    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await act(async () => {
      pickB.reject(new Error("stale picker failure B"));
      await Promise.resolve();
    });
    expect(screen.queryByText(/stale picker failure B/)).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();

    const pickReturn = deferred<Awaited<ReturnType<typeof wails.attachmentPick>>>();
    vi.spyOn(wails, "attachmentPick").mockReturnValueOnce(pickReturn.promise);
    act(() => {
      useChatStore.getState().setActive(conv("c1"));
    });
    fireEvent.click(screen.getByRole("button", { name: "Attach file" }));
    await waitFor(() => expect(wails.attachmentPick).toHaveBeenCalledWith("auto", "c1"));
    act(() => {
      useChatStore.getState().setActive(conv("c2"));
      useChatStore.getState().setActive(conv("c1"));
    });
    await act(async () => {
      pickReturn.reject(new Error("stale picker failure reopened"));
      await Promise.resolve();
    });
    expect(screen.queryByText(/stale picker failure reopened/)).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("preserves the original draft when sending fails", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("keep this draft");
    useChatStore.getState().addAttachment({
      id: "a1", filename: "a.txt", path: "/tmp/a.txt", sizeBytes: 1, lineCount: 1,
    });
    const send = deferred<void>();
    vi.spyOn(wails, "chatSend").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSend).toHaveBeenCalledWith("c1", "keep this draft", ["a1"]));
    await act(async () => {
      send.reject(new Error("send failed"));
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.composerText).toBe("keep this draft");
    expect(state.attachments.map((a) => a.id)).toEqual(["a1"]);
    expect(state.drafts.c1).toEqual({
      text: "keep this draft",
      attachments: [expect.objectContaining({ id: "a1" })],
    });
  });

  it("consumes the original draft after success while another conversation is active", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("pending in A");
    useChatStore.getState().addAttachment({
      id: "a1", filename: "a.txt", path: "/tmp/a.txt", sizeBytes: 1, lineCount: 1,
    });
    useChatStore.getState().setActive(conv("c2"));
    useChatStore.getState().setComposerText("keep B");
    useChatStore.getState().addAttachment({
      id: "b1", filename: "b.txt", path: "/tmp/b.txt", sizeBytes: 2, lineCount: 1,
    });
    useChatStore.getState().setActive(conv("c1"));

    const send = deferred<void>();
    vi.spyOn(wails, "chatSend").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSend).toHaveBeenCalledWith("c1", "pending in A", ["a1"]));
    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await act(async () => {
      send.resolve(undefined);
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.composerText).toBe("keep B");
    expect(state.attachments.map((a) => a.id)).toEqual(["b1"]);
    expect(state.drafts.c1).toEqual({ text: "", attachments: [] });
    expect(state.drafts.c2).toEqual({
      text: "keep B",
      attachments: [expect.objectContaining({ id: "b1" })],
    });
  });

  it("preserves newer draft text and attachments while consuming only the submitted snapshot", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("first message");
    useChatStore.getState().addAttachment({
      id: "old", filename: "old.txt", path: "/tmp/old.txt", sizeBytes: 1, lineCount: 1,
    });
    useChatStore.getState().setActive(conv("c2"));
    useChatStore.getState().setComposerText("other draft");
    useChatStore.getState().setActive(conv("c1"));

    const send = deferred<void>();
    vi.spyOn(wails, "chatSend").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSend).toHaveBeenCalledWith("c1", "first message", ["old"]));

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "newer message" },
    });
    act(() => {
      useChatStore.getState().addAttachment({
        id: "new", filename: "new.txt", path: "/tmp/new.txt", sizeBytes: 2, lineCount: 1,
      });
    });
    await act(async () => {
      send.resolve(undefined);
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.composerText).toBe("newer message");
    expect(state.attachments.map((a) => a.id)).toEqual(["new"]);
    expect(state.drafts.c1).toEqual({
      text: "newer message",
      attachments: [expect.objectContaining({ id: "new" })],
    });
    expect(state.drafts.c2?.text).toBe("other draft");
  });

  it("preserves the original draft when a send fails after navigation", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("failed offscreen");
    useChatStore.getState().addAttachment({
      id: "a1", filename: "a.txt", path: "/tmp/a.txt", sizeBytes: 1, lineCount: 1,
    });
    useChatStore.getState().setActive(conv("c2"));
    useChatStore.getState().setComposerText("keep B");
    useChatStore.getState().setActive(conv("c1"));

    const send = deferred<void>();
    vi.spyOn(wails, "chatSend").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSend).toHaveBeenCalledWith("c1", "failed offscreen", ["a1"]));
    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await act(async () => {
      send.reject(new Error("send failed after switch"));
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.composerText).toBe("keep B");
    expect(state.drafts.c1).toEqual({
      text: "failed offscreen",
      attachments: [expect.objectContaining({ id: "a1" })],
    });
  });


  it("consumes a new conversation's moved draft after switching away before chatSend", async () => {
    useChatStore.setState({ activeConvId: null });
    useChatStore.getState().setComposerText("new conversation message");
    useChatStore.getState().addAttachment({
      id: "n1", filename: "new.txt", path: "/tmp/new.txt", sizeBytes: 1, lineCount: 1,
    });
    const modeSet = deferred<"standard">();
    vi.spyOn(wails, "agentModeSet").mockReturnValue(modeSet.promise);
    const send = deferred<void>();
    const chatSend = vi.spyOn(wails, "chatSend").mockReturnValue(send.promise);
    renderComposer(async () => {
      useChatStore.getState().setActive(conv("c_new"));
      return "c_new";
    });

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.agentModeSet).toHaveBeenCalledWith("c_new", "standard"));
    expect(useChatStore.getState().activeConvId).toBe("c_new");

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
      useChatStore.getState().setComposerText("keep B");
    });
    await act(async () => {
      modeSet.resolve("standard");
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(chatSend).toHaveBeenCalledWith("c_new", "new conversation message", ["n1"]),
    );
    await act(async () => {
      send.resolve(undefined);
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.composerText).toBe("keep B");
    expect(state.drafts.c_new).toEqual({ text: "", attachments: [] });
    expect(state.drafts.c2?.text).toBe("keep B");
  });

});
