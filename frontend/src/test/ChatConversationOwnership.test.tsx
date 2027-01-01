import { beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { Composer } from "../components/Composer";
import { useChatStore } from "../stores/chatStore";
import { useProviderStore } from "../stores/providerStore";
import { useToastStore } from "../stores/toastStore";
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

async function waitForModeReady(name: RegExp = /Agent mode: Standard/i) {
  await waitFor(() => {
    expect(screen.getByRole("button", { name })).toBeEnabled();
  });
}

beforeEach(() => {
  vi.restoreAllMocks();
  useChatStore.setState(useChatStore.getInitialState(), true);
  useProviderStore.getState().reset();
  useChatStore.setState({ drafts: {} });
  useToastStore.getState().clear();
  vi.spyOn(wails, "chatQueueList").mockResolvedValue([]);
  vi.spyOn(wails, "agentModeGet").mockResolvedValue("standard");
  vi.spyOn(wails, "agentModeSet").mockImplementation(async (_id, mode) => mode);
});

describe("chat conversation ownership", () => {
  it("clears the previous transcript during a failed switch and retries the destination", async () => {
    const previous = conv("c1");
    previous.messages = [{ id: "old", conversationId: "c1", role: "user", content: "Earlier conversation only", createdAt: 1 }];
    useChatStore.getState().setActive(previous);
    const failed = deferred<ConversationDetail | null>();
    const fetch = vi.spyOn(wails, "conversationGet").mockReturnValueOnce(failed.promise).mockResolvedValueOnce(conv("c2"));

    const opening = useChatStore.getState().openConversation("c2");
    expect(useChatStore.getState().messages).toEqual([]);
    failed.resolve(null);
    await opening;
    expect(useChatStore.getState().historyError).toBe("load");

    await useChatStore.getState().refreshHistory();
    expect(fetch).toHaveBeenNthCalledWith(2, "c2");
    expect(useChatStore.getState().historyError).toBeNull();
  });

  it("keeps the streamed response readable after a failed history refresh", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const done = { convId: "c1", msgId: "reply", runId: "run", reason: "complete" as const };
    useChatStore.getState().applyTurnStart(done);
    useChatStore.getState().applyDelta({ ...done, msgId: "reply", delta: "Your notes are ready." });
    const destination = conv("c1");
    destination.messages = [{ id: "reply", conversationId: "c1", role: "assistant", content: "Your notes are ready.", createdAt: 1 }];
    vi.spyOn(wails, "conversationGet").mockResolvedValueOnce(null).mockResolvedValueOnce(destination);
    await useChatStore.getState().applyDone(done);
    expect(useChatStore.getState()).toMatchObject({
      historyError: "refresh", streaming: false, finalizing: true,
      turnSegments: [{ kind: "text", text: "Your notes are ready." }],
    });
    await useChatStore.getState().refreshHistory();
    expect(useChatStore.getState().messages).toEqual(destination.messages);
    expect(useChatStore.getState().turnSegments).toEqual([]);
  });

  it("sends an approved excerpt once without requiring an @ mention", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("Summarize this file");
    useChatStore.getState().addAttachment({
      id: "file", filename: "notes.md", path: "/tmp/notes.md", sizeBytes: 18, lineCount: 1,
      excerpt: "Review the outline", draftPreviewConversationId: "c1",
    });
    const receipt = deferred<wails.ChatReceipt>();
    const submit = vi.spyOn(wails, "chatSubmit").mockReturnValue(receipt.promise);
    const release = vi.spyOn(wails, "chatReleaseDraftAttachmentPreview").mockResolvedValue(undefined);
    renderComposer(async () => "c1");
    expect(screen.getByRole("checkbox", { name: "Include text" })).toBeChecked();
    expect(screen.getByText("Full text included · 18 bytes")).toBeVisible();
    const editor = screen.getByRole("textbox", { name: "Message" });
    fireEvent.keyDown(editor, { key: "Enter", isComposing: true });
    fireEvent.keyDown(editor, { key: "Enter", keyCode: 229 });
    fireEvent.compositionStart(editor);
    expect(fireEvent.keyDown(editor, { key: "Enter" })).toBe(true);
    expect(submit).not.toHaveBeenCalled();
    fireEvent.compositionEnd(editor);
    fireEvent.keyDown(editor, { key: "Enter" });
    fireEvent.keyDown(editor, { key: "Enter" });
    await waitFor(() => expect(submit).toHaveBeenCalledTimes(1));
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({
      text: "Summarize this file",
      inputs: [expect.objectContaining({ kind: "excerpt", text: "Review the outline", id: "file" })],
    }));
    act(() => {
      useChatStore.getState().applyTurnStart({ convId: "c1", msgId: "active", runId: "run" });
      useChatStore.getState().applyDelta({ convId: "c1", msgId: "active", delta: "Answer in progress" });
    });
    await act(async () => receipt.resolve({ messageId: "sent", createdAt: 2 }));
    expect(useChatStore.getState().turnSegments).toEqual([{ kind: "text", text: "Answer in progress" }]);
    expect(useChatStore.getState().messages.find((message) => message.id === "sent")?.attachmentReceipts)
      .toEqual([{ id: "file", name: "notes.md", sizeBytes: 18, folder: false }]);
    expect(release).toHaveBeenCalledExactlyOnceWith("c1", "file");
  });

  it("shows the exact excerpt size and explains reference-only attachments", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("Review these documents");
    useChatStore.getState().addAttachment({
      id: "draft", filename: "draft.md", path: "/tmp/draft.md", sizeBytes: 128, lineCount: 10,
      excerpt: "é🙂", excerptTruncated: true,
    });
    useChatStore.getState().addAttachment({
      id: "outline", filename: "outline.pdf", path: "/tmp/outline.pdf", sizeBytes: 64, lineCount: 0,
    });
    const submit = vi.spyOn(wails, "chatSubmit").mockResolvedValue({ messageId: "sent", createdAt: 2 });
    renderComposer(async () => "c1");
    await waitForModeReady();

    const draft = within(screen.getByRole("group", { name: "draft.md" }));
    const include = draft.getByRole("checkbox", { name: "Include text" });
    const disclosureLabel = "Excerpt included · 6 of 128 bytes";
    expect(include).toHaveAccessibleDescription(disclosureLabel);
    const disclosure = draft.getByRole("button", { name: disclosureLabel });
    expect(disclosure).toHaveAttribute("aria-expanded", "false");
    expect(draft.getByText("é🙂")).not.toBeVisible();
    fireEvent.click(disclosure);
    await waitFor(() => expect(disclosure).toHaveAttribute("aria-expanded", "true"));
    const excerpt = draft.getByRole("region", { name: disclosureLabel });
    expect(excerpt).toHaveTextContent("é🙂");
    expect(excerpt).toHaveAttribute("tabindex", "0");
    fireEvent.click(disclosure);
    await waitFor(() => expect(disclosure).toHaveAttribute("aria-expanded", "false"));
    fireEvent.click(include);
    expect(include).toHaveAccessibleDescription("Reference only · Text inclusion is off");
    expect(screen.getByText(`File excerpts · 0 of ${(24 * 1024).toLocaleString()} bytes`)).toBeVisible();
    expect(draft.queryByText("é🙂")).not.toBeInTheDocument();
    fireEvent.click(include);
    expect(include).toHaveAccessibleDescription("Excerpt included · 6 of 128 bytes");

    const outline = within(screen.getByRole("group", { name: "outline.pdf" }));
    expect(outline.getByText("Reference only · No text excerpt available")).toBeVisible();
    expect(outline.queryByRole("checkbox", { name: "Include text" })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(submit).toHaveBeenCalledWith(expect.objectContaining({
      inputs: [
        { id: "draft", name: "draft.md", kind: "excerpt", text: "é🙂", truncated: true },
        { id: "outline", name: "outline.pdf", kind: "reference" },
      ],
    })));
  });

  it("counts only selected file text and lets the user recover from the byte limit", async () => {
    const store = useChatStore.getState();
    store.setActive(conv("c1"));
    store.setComposerText("Review these documents");
    const excerpt = "a".repeat(8 * 1024);
    const limit = (24 * 1024).toLocaleString();
    for (const name of ["agenda", "outline", "schedule"]) {
      store.addAttachment({ id: name, filename: `${name}.md`, path: `/tmp/${name}.md`,
        sizeBytes: 10 * 1024, lineCount: 20, excerpt, excerptTruncated: true });
    }
    store.addAttachment({ id: "paste", filename: "Pasted text", kind: "paste", path: "",
      sizeBytes: 12, lineCount: 1, excerpt: "Workshop day" });
    const submit = vi.spyOn(wails, "chatSubmit").mockResolvedValue({ messageId: "sent", createdAt: 2 });
    renderComposer(async () => "c1");
    await waitForModeReady();

    const send = screen.getByRole("button", { name: "Send message" });
    expect(screen.getByText(`File excerpts · ${limit} of ${limit} bytes`)).toBeVisible();
    expect(send).toBeEnabled();

    act(() => store.addAttachment({ id: "notes", filename: "notes.txt", path: "/tmp/notes.txt",
      sizeBytes: 6, lineCount: 1, excerpt: "é🙂" }));
    expect(screen.getByRole("alert")).toHaveTextContent("6 bytes over. Turn off Include text.");
    expect(send).toBeDisabled();
    const editor = screen.getByRole("textbox", { name: "Message" });
    expect(editor).toHaveAccessibleDescription(/6 bytes over/);
    fireEvent.keyDown(editor, { key: "Enter" });
    expect(submit).not.toHaveBeenCalled();

    const notes = within(screen.getByRole("group", { name: "notes.txt" }));
    fireEvent.click(notes.getByRole("checkbox", { name: "Include text" }));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(send).toBeEnabled();
    fireEvent.click(send);
    await waitFor(() => expect(submit).toHaveBeenCalledTimes(1));
    expect(submit.mock.calls[0]?.[0].inputs?.map(({ id, kind }) => [id, kind])).toEqual([
      ["agenda", "excerpt"], ["outline", "excerpt"], ["schedule", "excerpt"], ["paste", "paste"], ["notes", "reference"],
    ]);
  });

  it("preserves an image draft if the selected model changes to text-only", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("Describe the diagram");
    useChatStore.getState().addAttachment({
      id: "image", filename: "diagram.png", path: "/tmp/diagram.png",
      sizeBytes: 18, lineCount: 0, kind: "image", referenceOnly: false,
    });
    const submit = vi.spyOn(wails, "chatSubmit").mockResolvedValue({ messageId: "sent", createdAt: 2 });
    renderComposer(async () => "c1");
    const editor = screen.getByRole("textbox", { name: "Message" });
    const sendImage = screen.getByRole("checkbox", { name: "Send image" });
    expect(sendImage).toBeChecked();
    expect(screen.getByText(/has not reported image support/)).toBeInTheDocument();

    act(() => useProviderStore.getState().applyInfo({
      baseUrl: "https://provider.example/v1", hasKey: true, model: "text-only", imageInput: "unsupported",
    }));
    fireEvent.keyDown(editor, { key: "Enter" });
    expect(submit).not.toHaveBeenCalled();
    expect(editor).toHaveValue("Describe the diagram");
    expect(sendImage).toBeEnabled();
    expect(sendImage).toBeChecked();

    fireEvent.click(sendImage);
    expect(sendImage).toBeDisabled();
    fireEvent.keyDown(editor, { key: "Enter" });
    await waitFor(() => expect(submit).toHaveBeenCalledWith(expect.objectContaining({
      inputs: [expect.objectContaining({ id: "image", kind: "reference" })],
    })));
  });

  it("selects a conversation skill and preserves the draft if the skill is disabled before send", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const catalog = vi.spyOn(wails, "chatSkills")
      .mockResolvedValueOnce([{ name: "notes", description: "Summarize meeting notes" }])
      .mockResolvedValueOnce([])
      .mockResolvedValueOnce([{ name: "notes", description: "Summarize meeting notes" }]);
    const submit = vi.spyOn(wails, "chatSubmit").mockResolvedValue({ messageId: "sent", createdAt: 2 });
    renderComposer(async () => "c1");
    const editor = screen.getByRole("textbox", { name: "Message" });
    fireEvent.change(editor, { target: { value: "$no" } });
    expect(await screen.findByRole("option", { name: /notes/ })).toBeInTheDocument();
    fireEvent.compositionStart(editor);
    expect(fireEvent.keyDown(editor, { key: "Escape" })).toBe(true);
    expect(fireEvent.keyDown(editor, { key: "Enter" })).toBe(true);
    expect(editor).toHaveValue("$no");
    fireEvent.compositionEnd(editor);
    fireEvent.keyDown(editor, { key: "Tab" });
    expect(editor).toHaveValue("$notes ");
    fireEvent.change(editor, { target: { value: "$notes Summarize the agenda" } });
    fireEvent.keyDown(editor, { key: "Enter" });
    await waitFor(() => expect(useChatStore.getState().chatError?.message).toMatch(/selected skill is unavailable/i));
    expect(submit).not.toHaveBeenCalled();
    expect(editor).toHaveValue("$notes Summarize the agenda");
    fireEvent.keyDown(editor, { key: "Enter" });
    await waitFor(() => expect(submit).toHaveBeenCalledWith(expect.objectContaining({ skill: "notes" })));
    expect(catalog).toHaveBeenLastCalledWith("c1");
    await waitFor(() => expect(useChatStore.getState().messages[0]?.inputs).toEqual([
      { id: "skill:notes", name: "notes", kind: "skill" },
    ]));
  });

  it("recognizes a fully typed skill and leaves dollar amounts as text", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const catalog = vi.spyOn(wails, "chatSkills").mockResolvedValue([{ name: "notes", description: "Take notes" }]);
    const submit = vi.spyOn(wails, "chatSubmit")
      .mockResolvedValueOnce({ messageId: "skill", createdAt: 2 })
      .mockResolvedValueOnce({ messageId: "currency", createdAt: 3 });
    renderComposer(async () => "c1");
    const editor = screen.getByRole("textbox", { name: "Message" });
    fireEvent.change(editor, { target: { value: "$notes Summarize the agenda" } });
    fireEvent.keyDown(editor, { key: "Enter" });
    await waitFor(() => expect(editor).toHaveValue(""));
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ skill: "notes" }));
    fireEvent.change(editor, { target: { value: "$25 budget" } });
    fireEvent.keyDown(editor, { key: "Enter" });
    await waitFor(() => expect(editor).toHaveValue(""));
    expect(catalog).toHaveBeenCalledTimes(1);
    expect(submit.mock.calls[1]?.[0]).toMatchObject({ text: "$25 budget" });
    expect(submit.mock.calls[1]?.[0]).not.toHaveProperty("skill");
  });

  it("dismisses slash suggestions without editing and sends an explicit text reply", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const submit = vi.spyOn(wails, "chatSubmit").mockResolvedValue({ messageId: "sent", createdAt: 2 });
    renderComposer(async () => "c1");
    const editor = screen.getByRole("textbox", { name: "Message" });
    fireEvent.change(editor, { target: { value: "/rep" } });
    expect(screen.getByRole("listbox", { name: "Slash commands" })).toBeInTheDocument();
    fireEvent.compositionStart(editor);
    expect(fireEvent.keyDown(editor, { key: "Enter" })).toBe(true);
    expect(editor).toHaveValue("/rep");
    fireEvent.compositionEnd(editor);
    fireEvent.keyDown(editor, { key: "Escape" });
    expect(screen.queryByRole("listbox", { name: "Slash commands" })).not.toBeInTheDocument();
    expect(editor).toHaveValue("/rep");
    fireEvent.change(editor, { target: { value: "/repl" } });
    fireEvent.keyDown(editor, { key: "Tab" });
    expect(editor).toHaveValue("/reply ");
    expect(screen.queryByRole("listbox", { name: "Slash commands" })).not.toBeInTheDocument();
    fireEvent.change(editor, { target: { value: "/reply Explain this note" } });
    fireEvent.keyDown(editor, { key: "Enter" });
    await waitFor(() => expect(submit).toHaveBeenCalledWith(expect.objectContaining({ text: "/reply Explain this note" })));
  });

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
    const send = deferred<wails.ChatReceipt>();
    const chatSubmit = vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
    const ensure = vi.fn(async () => "c1");
    renderComposer(ensure);
    await waitForModeReady();

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.agentModeSet).toHaveBeenCalledWith("c1", "standard"));

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await act(async () => {
      modeSet.resolve("standard");
      await Promise.resolve();
    });
    await waitFor(() => expect(chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c1", text: "from A", attachmentIds: ["a1"] })));

    let state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.messages).toEqual([]);
    expect(state.streaming).toBe(false);
    expect(state.composerText).toBe("keep B");
    expect(state.attachments.map((a) => a.id)).toEqual(["b1"]);

    await act(async () => {
      send.resolve({ messageId: "m_sent", createdAt: 2 });
      await Promise.resolve();
    });
    state = useChatStore.getState();
    expect(state.composerText).toBe("keep B");
    expect(state.attachments.map((a) => a.id)).toEqual(["b1"]);
    expect(state.messages).toEqual([]);
    expect(state.drafts.c1).toEqual({ text: "", attachments: [] });
  });

  it("keeps the newer conversation turn untouched when an old chatSubmit rejects", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("fail in A");
    const send = deferred<wails.ChatReceipt>();
    vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c1", text: "fail in A", attachmentIds: [] })));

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
    await waitForModeReady();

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

  it("restores the draft caret after attaching and opens only one native picker", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("Workshop draft");
    const pick = deferred<Awaited<ReturnType<typeof wails.attachmentPick>>>();
    const filePicker = vi.spyOn(wails, "attachmentPick").mockReturnValue(pick.promise);
    const folderPicker = vi.spyOn(wails, "attachmentPickFolder").mockResolvedValue(null);
    renderComposer(async () => "c1");
    await waitForModeReady();

    const editor = screen.getByRole<HTMLTextAreaElement>("textbox");
    editor.focus();
    editor.setSelectionRange(3, 8);
    const attachFile = screen.getByRole("button", { name: "Attach file" });
    const attachFolder = screen.getByRole("button", { name: "Attach working folder" });
    attachFile.focus();
    fireEvent.click(attachFile);
    fireEvent.click(attachFile);
    fireEvent.click(attachFolder);
    expect(filePicker).toHaveBeenCalledExactlyOnceWith("auto", "c1");
    expect(folderPicker).not.toHaveBeenCalled();

    await act(async () => {
      pick.resolve({ id: "a1", filename: "workshop.md", path: "/tmp/workshop.md", sizeBytes: 10, lineCount: 2 });
    });
    expect(useChatStore.getState().attachments.map((attachment) => attachment.id)).toEqual(["a1"]);
    expect(editor).toHaveValue("Workshop draft");
    expect(editor).toHaveFocus();
    expect(editor.selectionStart).toBe(3);
    expect(editor.selectionEnd).toBe(8);

    attachFolder.focus();
    await act(async () => { fireEvent.click(attachFolder); });
    expect(folderPicker).toHaveBeenCalledExactlyOnceWith("c1");
    expect(attachFolder).toHaveFocus();
    expect(useChatStore.getState().attachments.map((attachment) => attachment.id)).toEqual(["a1"]);
  });

  it("keeps focus on a different control when an attachment picker returns", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const pick = deferred<Awaited<ReturnType<typeof wails.attachmentPick>>>();
    vi.spyOn(wails, "attachmentPick").mockReturnValue(pick.promise);
    renderComposer(async () => "c1");
    await waitForModeReady();

    const attachFile = screen.getByRole("button", { name: "Attach file" });
    const mode = screen.getByRole("button", { name: /Agent mode: Standard/i });
    attachFile.focus();
    fireEvent.click(attachFile);
    mode.focus();
    await act(async () => {
      pick.resolve({ id: "a1", filename: "workshop.md", path: "/tmp/workshop.md", sizeBytes: 10, lineCount: 2 });
    });

    expect(useChatStore.getState().attachments.map((attachment) => attachment.id)).toEqual(["a1"]);
    expect(mode).toHaveFocus();
  });

  it("stages an explicit reference without selecting text or image content", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("Review the workshop outline");
    const pick = vi.spyOn(wails, "attachmentPick").mockResolvedValueOnce(null).mockResolvedValueOnce({
      id: "reference", filename: "README", path: "/tmp/README", kind: "sample", sizeBytes: 10, lineCount: 0,
      excerpt: "Unexpected text from an older picker",
    });
    const submit = vi.spyOn(wails, "chatSubmit").mockResolvedValue({ messageId: "sent", createdAt: 2 });
    vi.spyOn(wails, "chatReleaseDraftAttachmentPreview").mockResolvedValue(undefined);
    renderComposer(async () => "c1");
    await waitForModeReady();

    const reference = screen.getByRole("button", { name: "Attach file as reference" });
    reference.focus();
    await act(async () => { fireEvent.click(reference); });
    expect(reference).toHaveFocus();
    expect(screen.queryByRole("group", { name: "README" })).not.toBeInTheDocument();

    fireEvent.click(reference);
    const file = within(await screen.findByRole("group", { name: "README" }));
    expect(file.getByText("Reference only · Text inclusion is off")).toBeVisible();
    expect(file.queryByRole("checkbox")).not.toBeInTheDocument();
    expect(screen.queryByText(/File excerpts/)).not.toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Message" })).toHaveFocus();
    expect(pick.mock.calls).toEqual([["reference", "c1"], ["reference", "c1"]]);

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(submit).toHaveBeenCalledWith(expect.objectContaining({
      attachmentIds: ["reference"], inputs: [{ id: "reference", name: "README", kind: "reference" }],
    })));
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
    const first = deferred<wails.ChatReceipt>();
    const second = deferred<wails.ChatReceipt>();
    const chatSubmit = vi
      .spyOn(wails, "chatSubmit")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(chatSubmit).toHaveBeenCalledTimes(1));
    expect(chatSubmit).toHaveBeenNthCalledWith(1, expect.objectContaining({ conversationId: "c1", text: "first turn", attachmentIds: [] }));

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "second turn" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(chatSubmit).toHaveBeenCalledTimes(2));
    expect(chatSubmit).toHaveBeenNthCalledWith(2, expect.objectContaining({ conversationId: "c1", text: "second turn", attachmentIds: [] }));
    act(() => useChatStore.getState().applyTurnStart({ convId: "c1", msgId: "reply_second", runId: "run_second" }));
    expect(useChatStore.getState().streaming).toBe(true);

    await act(async () => {
      first.reject(new Error("first send failed"));
      await Promise.resolve();
    });
    let state = useChatStore.getState();
    expect(state.activeConvId).toBe("c1");
    expect(state.streaming).toBe(true);
    expect(state.chatError).toBeNull();
    expect(state.messages).toEqual([]);

    await act(async () => {
      second.resolve({ messageId: "m_second", createdAt: 2 });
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
    const send = deferred<wails.ChatReceipt>();
    vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() =>
      expect(wails.chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c1", text: "normal hello", attachmentIds: ["a1"] })),
    );
    let state = useChatStore.getState();
    expect(state.messages).toHaveLength(0);
    expect(state.streaming).toBe(false);
    expect(state.composerText).toBe("normal hello");
    expect(state.attachments.map((a) => a.id)).toEqual(["a1"]);

    await act(async () => {
      send.resolve({ messageId: "m_sent", createdAt: 2 });
      await Promise.resolve();
    });
    state = useChatStore.getState();
    expect(state.messages[0]).toMatchObject({ id: "m_sent", content: "normal hello" });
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
    await waitForModeReady();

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
    await waitForModeReady();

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

  it("reconciles the authoritative mode and reports failure when the latest mode write fails", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const initial = deferred<"standard">();
    const reconcile = deferred<"cautious" | "full" | "standard">();
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockImplementationOnce(() => initial.promise)
      .mockImplementationOnce(() => reconcile.promise);
    const full = deferred<"full">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(full.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1));
    await act(async () => {
      initial.resolve("standard");
      await Promise.resolve();
    });
    await waitForModeReady();

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Full Access/i }));
    fireEvent.click(screen.getByRole("button", { name: "Confirm Full Access" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "full"));
    expect(useChatStore.getState().autonomyMode).toBe("full");

    await act(async () => {
      full.reject(new Error("disk full"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("Could not change approval mode");
    expect(alert.textContent).toContain("disk full");
    expect(
      useToastStore
        .getState()
        .toasts.some(
          (t) =>
            t.kind === "error" &&
            t.message === "Could not change approval mode" &&
            t.detail === "disk full",
        ),
    ).toBe(true);

    await act(async () => {
      reconcile.resolve("cautious");
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("cautious");
    expect(screen.getByRole("alert").textContent).toContain("Could not change approval mode");
  });

  it("ignores an older mode failure after a newer write already succeeded", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const getSpy = vi.spyOn(wails, "agentModeGet").mockResolvedValue("standard");
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1));
    await waitForModeReady();

    const first = deferred<"cautious" | "plan">();
    const second = deferred<"cautious" | "plan">();
    const setSpy = vi
      .spyOn(wails, "agentModeSet")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Cautious/i }));
    await waitFor(() => expect(setSpy).toHaveBeenNthCalledWith(1, "c1", "cautious"));

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Cautious/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Plan/i }));
    await waitFor(() => expect(setSpy).toHaveBeenNthCalledWith(2, "c1", "plan"));

    await act(async () => {
      second.resolve("plan");
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("plan");

    await act(async () => {
      first.reject(new Error("older failure"));
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("plan");
    expect(getSpy).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("alert")).toBeNull();
    expect(useToastStore.getState().toasts).toEqual([]);
  });

  it("does not let a reconciliation response overwrite a newer mode selection", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const initial = deferred<"standard">();
    const reconcile = deferred<"full" | "standard">();
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockImplementationOnce(() => initial.promise)
      .mockImplementationOnce(() => reconcile.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1));
    await act(async () => {
      initial.resolve("standard");
      await Promise.resolve();
    });

    const first = deferred<"cautious">();
    const second = deferred<"plan">();
    const setSpy = vi
      .spyOn(wails, "agentModeSet")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Cautious/i }));
    await waitFor(() => expect(setSpy).toHaveBeenNthCalledWith(1, "c1", "cautious"));
    await act(async () => {
      first.reject(new Error("write failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));

    // Pilihan baru terjadi selagi rekonsiliasi request lama masih in-flight.
    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Cautious/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Plan/i }));
    await waitFor(() => expect(setSpy).toHaveBeenNthCalledWith(2, "c1", "plan"));
    await act(async () => {
      second.resolve("plan");
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("plan");

    await act(async () => {
      reconcile.resolve("full");
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("plan");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("does not let a failed reconciliation overwrite a newer mode selection", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const initial = deferred<"standard">();
    const reconcile = deferred<"full" | "standard">();
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockImplementationOnce(() => initial.promise)
      .mockImplementationOnce(() => reconcile.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1));
    await act(async () => {
      initial.resolve("standard");
      await Promise.resolve();
    });

    const first = deferred<"cautious">();
    const second = deferred<"plan">();
    const setSpy = vi
      .spyOn(wails, "agentModeSet")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Cautious/i }));
    await waitFor(() => expect(setSpy).toHaveBeenNthCalledWith(1, "c1", "cautious"));
    await act(async () => {
      first.reject(new Error("write failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Cautious/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Plan/i }));
    await waitFor(() => expect(setSpy).toHaveBeenNthCalledWith(2, "c1", "plan"));
    await act(async () => {
      second.resolve("plan");
      await Promise.resolve();
    });

    await act(async () => {
      reconcile.reject(new Error("reconciliation read failed"));
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("plan");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("keeps another conversation's mode when a failed write reconciles across A -> B -> A", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const initialC1 = deferred<"standard">();
    const reconcileC1 = deferred<"full" | "standard">();
    const c2Mode = deferred<"cautious">();
    const returnC1 = deferred<"full" | "standard">();
    let c1Gets = 0;
    const getSpy = vi.spyOn(wails, "agentModeGet").mockImplementation((id) => {
      if (id === "c2") return c2Mode.promise;
      const call = c1Gets++;
      if (call === 0) return initialC1.promise;
      if (call === 1) return reconcileC1.promise;
      return returnC1.promise;
    });
    const write = deferred<"full">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    await act(async () => {
      initialC1.resolve("standard");
      await Promise.resolve();
    });
    await waitForModeReady();

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Full Access/i }));
    fireEvent.click(screen.getByRole("button", { name: "Confirm Full Access" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "full"));
    await act(async () => {
      write.reject(new Error("write failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c2"));
    await act(async () => {
      c2Mode.resolve("cautious");
      await Promise.resolve();
    });
    expect(useChatStore.getState().activeConvId).toBe("c2");
    expect(useChatStore.getState().autonomyMode).toBe("cautious");

    // Rekonsiliasi c1 selesai saat c2 aktif — mode c2 tidak boleh tertimpa.
    await act(async () => {
      reconcileC1.resolve("full");
      await Promise.resolve();
    });
    expect(useChatStore.getState().activeConvId).toBe("c2");
    expect(useChatStore.getState().autonomyMode).toBe("cautious");

    act(() => {
      useChatStore.getState().setActive(conv("c1"));
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(4));
    await act(async () => {
      returnC1.resolve("full");
      await Promise.resolve();
    });
    expect(useChatStore.getState().activeConvId).toBe("c1");
    expect(useChatStore.getState().autonomyMode).toBe("full");
  });

  it("reverts to the last known persisted mode when reconciliation also fails", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const initial = deferred<"cautious">();
    const reconcile = deferred<"standard" | "full" | "cautious">();
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockImplementationOnce(() => initial.promise)
      .mockImplementationOnce(() => reconcile.promise);
    const write = deferred<"full">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1));
    await act(async () => {
      initial.resolve("cautious");
      await Promise.resolve();
    });
    await waitFor(() => expect(useChatStore.getState().autonomyMode).toBe("cautious"));
    await waitForModeReady(/Agent mode: Cautious/i);

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Cautious/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Full Access/i }));
    fireEvent.click(screen.getByRole("button", { name: "Confirm Full Access" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "full"));
    expect(useChatStore.getState().autonomyMode).toBe("full");

    await act(async () => {
      write.reject(new Error("write failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      reconcile.reject(new Error("read failed"));
      await Promise.resolve();
    });

    expect(useChatStore.getState().autonomyMode).toBe("cautious");
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("Could not change approval mode");
    expect(alert.textContent).toContain("could not be confirmed");
    expect(alert.textContent).toContain("read failed");
  });

  it("keeps the normal Full Access confirmation and success flow", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const getSpy = vi.spyOn(wails, "agentModeGet").mockResolvedValue("standard");
    const write = deferred<"full">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1));
    await waitForModeReady();

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Full Access/i }));
    expect(
      screen.getByRole("alertdialog", { name: "Confirm full access" }),
    ).toBeTruthy();
    expect(setSpy).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Confirm Full Access" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "full"));
    expect(useChatStore.getState().autonomyMode).toBe("full");

    await act(async () => {
      write.resolve("full");
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("full");
    expect(
      screen.getByRole("button", { name: /Agent mode: Full Access/i }),
    ).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(useToastStore.getState().toasts).toEqual([]);
    expect(getSpy).toHaveBeenCalledTimes(1);
  });

  it("loads and displays the persisted Full Access mode on initial read", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const read = deferred<"full">();
    const getSpy = vi.spyOn(wails, "agentModeGet").mockReturnValue(read.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));

    expect(screen.getByText(/Checking approval mode/i)).toBeTruthy();
    expect(screen.queryByRole("button", { name: /Agent mode: Standard/i })).toBeNull();
    expect(screen.queryByRole("button", { name: /Agent mode: Full Access/i })).toBeNull();

    await act(async () => {
      read.resolve("full");
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /Agent mode: Full Access/i })).toBeEnabled(),
    );
    expect(useChatStore.getState().autonomyMode).toBe("full");
    expect(screen.queryByText(/Checking approval mode/i)).toBeNull();
  });

  it("does not present Standard as confirmed when the initial mode read fails", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockRejectedValue(new Error("backend offline"));
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Could not verify approval mode");
    expect(alert.textContent).toContain("backend offline");
    expect(alert.textContent).toContain("disabled");
    expect(screen.queryByRole("button", { name: /Agent mode: Standard/i })).toBeNull();
    expect(screen.queryByRole("button", { name: /Agent mode: Full Access/i })).toBeNull();
    expect(screen.queryByText(/^Standard$/)).toBeNull();
    expect(screen.getByRole("button", { name: "Agent mode unavailable" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });

  it("restores the persisted mode when retrying a failed initial read", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockRejectedValueOnce(new Error("temporary failure"))
      .mockResolvedValueOnce("full");
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1));
    await screen.findByRole("alert");

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /Agent mode: Full Access/i })).toBeEnabled(),
    );
    expect(useChatStore.getState().autonomyMode).toBe("full");
    expect(screen.queryByText(/Could not verify approval mode/i)).toBeNull();
  });

  it("does not let a stale initial read from A affect B after navigation", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const c1Read = deferred<"full">();
    const c2Read = deferred<"cautious">();
    const getSpy = vi.spyOn(wails, "agentModeGet").mockImplementation((id) =>
      id === "c1" ? c1Read.promise : c2Read.promise,
    );
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c2"));
    await act(async () => {
      c2Read.resolve("cautious");
      await Promise.resolve();
    });
    await waitForModeReady(/Agent mode: Cautious/i);
    expect(useChatStore.getState().autonomyMode).toBe("cautious");

    await act(async () => {
      c1Read.resolve("full");
      await Promise.resolve();
    });
    expect(useChatStore.getState().activeConvId).toBe("c2");
    expect(useChatStore.getState().autonomyMode).toBe("cautious");
    expect(screen.getByRole("button", { name: /Agent mode: Cautious/i })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /Agent mode: Full Access/i })).toBeNull();
  });

  it("does not let a stale initial read overwrite a newer mode selection", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const initial = deferred<"standard" | "full" | "plan">();
    const getSpy = vi.spyOn(wails, "agentModeGet").mockReturnValue(initial.promise);
    const setSpy = vi.spyOn(wails, "agentModeSet").mockResolvedValue("plan");
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    expect(screen.getByRole("button", { name: "Checking agent mode" })).toBeDisabled();

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "/mode plan" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "plan"));
    await waitForModeReady(/Agent mode: Plan/i);

    await act(async () => {
      initial.resolve("full");
      await Promise.resolve();
    });
    expect(useChatStore.getState().autonomyMode).toBe("plan");
    expect(screen.getByRole("button", { name: /Agent mode: Plan/i })).toBeEnabled();
    expect(screen.queryByText(/Could not verify approval mode/i)).toBeNull();
  });

  it("keeps mode changes functional after successful initialization", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const getSpy = vi.spyOn(wails, "agentModeGet").mockResolvedValue("standard");
    const write = deferred<"cautious">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1));
    await waitForModeReady();

    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Standard/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Cautious/i }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "cautious"));
    await act(async () => {
      write.resolve("cautious");
      await Promise.resolve();
    });
    await waitForModeReady(/Agent mode: Cautious/i);
    expect(useChatStore.getState().autonomyMode).toBe("cautious");
    expect(screen.queryByText(/Could not verify approval mode/i)).toBeNull();
  });

  it("keeps mode unverified when slash write and reconciliation both fail after initial read failure", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockRejectedValueOnce(new Error("initial offline"))
      .mockImplementationOnce(() => reconcile.promise);
    const reconcile = deferred<"standard" | "full" | "plan" | "cautious">();
    const write = deferred<"plan">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    await screen.findByRole("alert");

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "/mode plan" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "plan"));
    expect(screen.getByRole("button", { name: "Checking agent mode" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: /Agent mode: Standard/i })).toBeNull();

    await act(async () => {
      write.reject(new Error("write failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      reconcile.reject(new Error("read failed"));
      await Promise.resolve();
    });

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not verify approval mode"),
    );
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("write failed");
    expect(alert.textContent).toContain("read failed");
    expect(screen.queryByText(/Checking approval mode/i)).toBeNull();
    expect(screen.queryByRole("button", { name: /Agent mode: Standard/i })).toBeNull();
    expect(screen.queryByText(/^Standard$/)).toBeNull();
    expect(screen.getByRole("button", { name: "Agent mode unavailable" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });

  it("verifies the persisted mode when reconciliation succeeds after an unverified write failure", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const reconcile = deferred<"standard" | "full" | "plan" | "cautious">();
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockRejectedValueOnce(new Error("initial offline"))
      .mockImplementationOnce(() => reconcile.promise);
    const write = deferred<"plan">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    await screen.findByRole("alert");

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "/mode plan" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "plan"));
    await act(async () => {
      write.reject(new Error("write failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));

    await act(async () => {
      reconcile.resolve("cautious");
      await Promise.resolve();
    });
    await waitForModeReady(/Agent mode: Cautious/i);
    expect(useChatStore.getState().autonomyMode).toBe("cautious");
    expect(screen.queryByText(/Could not verify approval mode/i)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Agent mode: Cautious/i }));
    expect(screen.getByRole("menu", { name: "Agent mode" })).toBeTruthy();
  });

  it("ends in an error state when a pending initial read and failed write reconciliation both fail", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const initial = deferred<"standard" | "full" | "plan" | "cautious">();
    const reconcile = deferred<"standard" | "full" | "plan" | "cautious">();
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockImplementationOnce(() => initial.promise)
      .mockImplementationOnce(() => reconcile.promise);
    const write = deferred<"plan">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    expect(screen.getByRole("button", { name: "Checking agent mode" })).toBeDisabled();

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "/mode plan" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "plan"));
    expect(screen.getByRole("button", { name: "Checking agent mode" })).toBeDisabled();
    await act(async () => {
      write.reject(new Error("write failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      reconcile.reject(new Error("reconcile read failed"));
      await Promise.resolve();
    });

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not verify approval mode"),
    );
    expect(screen.queryByText(/Checking approval mode/i)).toBeNull();
    expect(screen.getByRole("button", { name: "Agent mode unavailable" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: /Agent mode: Standard/i })).toBeNull();

    await act(async () => {
      initial.resolve("full");
      await Promise.resolve();
    });
    expect(screen.getByRole("button", { name: "Agent mode unavailable" })).toBeDisabled();
    expect(screen.getByRole("alert").textContent).toContain("Could not verify approval mode");
  });

  it("keeps a previously confirmed mode stale and disabled after later write reconciliation fails", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const initialC1 = deferred<"full">();
    const refreshC1 = deferred<"standard" | "full" | "cautious">();
    const reconcileC1 = deferred<"standard" | "full" | "cautious">();
    let c1Reads = 0;
    const getSpy = vi.spyOn(wails, "agentModeGet").mockImplementation((id) => {
      if (id === "c2") return Promise.resolve("cautious");
      const call = c1Reads++;
      if (call === 0) return initialC1.promise;
      if (call === 1) return refreshC1.promise;
      return reconcileC1.promise;
    });
    const write = deferred<"plan">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    await act(async () => {
      initialC1.resolve("full");
      await Promise.resolve();
    });
    await waitForModeReady(/Agent mode: Full Access/i);

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await waitForModeReady(/Agent mode: Cautious/i);
    act(() => {
      useChatStore.getState().setActive(conv("c1"));
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(3));
    await act(async () => {
      refreshC1.reject(new Error("refresh failed"));
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not verify approval mode"),
    );
    expect(screen.getByRole("button", { name: /Agent mode: Full Access/i })).toBeDisabled();

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "/mode plan" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "plan"));
    expect(screen.getByRole("button", { name: /Agent mode: Full Access/i })).toBeDisabled();
    await act(async () => {
      write.reject(new Error("write failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(4));
    await act(async () => {
      reconcileC1.reject(new Error("reconcile failed"));
      await Promise.resolve();
    });

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not verify approval mode"),
    );
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("last confirmed mode");
    expect(alert.textContent).toContain("stale");
    expect(screen.getByRole("button", { name: /Agent mode: Full Access/i })).toBeDisabled();
    expect(screen.queryByRole("button", { name: /Agent mode: Standard/i })).toBeNull();
    expect(useChatStore.getState().autonomyMode).toBe("full");
    expect(screen.getByRole("button", { name: "Retry" })).toBeEnabled();
  });

  it("verifies mode only after an explicit write succeeds on an unverified conversation", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockRejectedValueOnce(new Error("initial offline"));
    const write = deferred<"plan">();
    const setSpy = vi.spyOn(wails, "agentModeSet").mockReturnValue(write.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    await screen.findByRole("alert");

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "/mode plan" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(setSpy).toHaveBeenCalledWith("c1", "plan"));
    expect(screen.getByRole("button", { name: "Checking agent mode" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: /Agent mode: Plan/i })).toBeNull();

    await act(async () => {
      write.resolve("plan");
      await Promise.resolve();
    });
    await waitForModeReady(/Agent mode: Plan/i);
    expect(useChatStore.getState().autonomyMode).toBe("plan");
    expect(getSpy).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(/Could not verify approval mode/i)).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("does not write the default mode while the persisted mode is unverified", async () => {
    useChatStore.getState().setActive(conv("c1"));
    useChatStore.getState().setComposerText("send while mode read failed");
    const getSpy = vi
      .spyOn(wails, "agentModeGet")
      .mockRejectedValue(new Error("backend offline"));
    const setSpy = vi.spyOn(wails, "agentModeSet").mockResolvedValue("standard");
    const send = deferred<wails.ChatReceipt>();
    const chatSubmit = vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    await screen.findByRole("alert");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() =>
      expect(chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c1", text: "send while mode read failed", attachmentIds: [] })),
    );
    expect(setSpy).not.toHaveBeenCalled();
    await act(async () => {
      send.resolve({ messageId: "m_sent", createdAt: 2 });
      await Promise.resolve();
    });
  });

  it("preserves the last confirmed mode as stale when a refresh read fails", async () => {
    useChatStore.getState().setActive(conv("c1"));
    const firstC1 = deferred<"full">();
    const c2Read = deferred<"cautious">();
    const refreshC1 = deferred<"standard" | "full" | "cautious">();
    const retryC1 = deferred<"standard" | "full" | "cautious">();
    let c1Reads = 0;
    const getSpy = vi.spyOn(wails, "agentModeGet").mockImplementation((id) => {
      if (id === "c2") return c2Read.promise;
      const call = c1Reads++;
      if (call === 0) return firstC1.promise;
      if (call === 1) return refreshC1.promise;
      return retryC1.promise;
    });
    renderComposer(async () => "c1");
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c1"));
    await act(async () => {
      firstC1.resolve("full");
      await Promise.resolve();
    });
    await waitForModeReady(/Agent mode: Full Access/i);

    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledWith("c2"));
    await act(async () => {
      c2Read.resolve("cautious");
      await Promise.resolve();
    });
    await waitForModeReady(/Agent mode: Cautious/i);

    act(() => {
      useChatStore.getState().setActive(conv("c1"));
    });
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(3));
    expect(screen.getByRole("button", { name: /Agent mode: Full Access/i })).toBeDisabled();
    expect(screen.getByText(/Checking approval mode/i)).toBeTruthy();

    await act(async () => {
      refreshC1.reject(new Error("network down"));
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not verify approval mode"),
    );
    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("network down");
    expect(alert.textContent).toContain("last confirmed mode");
    expect(alert.textContent).toContain("stale");
    expect(screen.getByRole("button", { name: /Agent mode: Full Access/i })).toBeDisabled();
    expect(useChatStore.getState().autonomyMode).toBe("full");

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(4));
    await act(async () => {
      retryC1.resolve("cautious");
      await Promise.resolve();
    });
    await waitForModeReady(/Agent mode: Cautious/i);
    expect(useChatStore.getState().autonomyMode).toBe("cautious");
    expect(screen.queryByText(/Could not verify approval mode/i)).toBeNull();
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
    const send = deferred<wails.ChatReceipt>();
    vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c1", text: "keep this draft", attachmentIds: ["a1"] })));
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

    const send = deferred<wails.ChatReceipt>();
    vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c1", text: "pending in A", attachmentIds: ["a1"] })));
    act(() => {
      useChatStore.getState().setActive(conv("c2"));
    });
    await act(async () => {
      send.resolve({ messageId: "m_sent", createdAt: 2 });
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

    const send = deferred<wails.ChatReceipt>();
    vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c1", text: "first message", attachmentIds: ["old"] })));

    fireEvent.change(screen.getByLabelText("Message"), {
      target: { value: "newer message" },
    });
    act(() => {
      useChatStore.getState().addAttachment({
        id: "new", filename: "new.txt", path: "/tmp/new.txt", sizeBytes: 2, lineCount: 1,
      });
    });
    await act(async () => {
      send.resolve({ messageId: "m_sent", createdAt: 2 });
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

    const send = deferred<wails.ChatReceipt>();
    vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
    renderComposer(async () => "c1");

    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(wails.chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c1", text: "failed offscreen", attachmentIds: ["a1"] })));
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


  it("consumes a new conversation's moved draft after switching away before chatSubmit", async () => {
    useChatStore.setState({ activeConvId: null });
    useChatStore.getState().setComposerText("new conversation message");
    useChatStore.getState().addAttachment({
      id: "n1", filename: "new.txt", path: "/tmp/new.txt", sizeBytes: 1, lineCount: 1,
    });
    const modeSet = deferred<"standard">();
    vi.spyOn(wails, "agentModeSet").mockReturnValue(modeSet.promise);
    const send = deferred<wails.ChatReceipt>();
    const chatSubmit = vi.spyOn(wails, "chatSubmit").mockReturnValue(send.promise);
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
      expect(chatSubmit).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c_new", text: "new conversation message", attachmentIds: ["n1"] })),
    );
    await act(async () => {
      send.resolve({ messageId: "m_sent", createdAt: 2 });
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.composerText).toBe("keep B");
    expect(state.drafts.c_new).toEqual({ text: "", attachments: [] });
    expect(state.drafts.c2?.text).toBe("keep B");
  });

});
