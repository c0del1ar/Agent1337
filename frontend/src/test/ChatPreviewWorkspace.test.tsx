import { installDesktop } from "../lib/wails/transport";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Composer } from "../components/Composer";
import { MarkdownBody } from "../components/MarkdownBody";
import { MessageView } from "../components/chat/MessageView";
import { PreviewWorkspace } from "../components/chat/PreviewWorkspace";
import * as wails from "../lib/wails";
import { useChatStore } from "../stores/chatStore";

function activate(id: string) {
  useChatStore.getState().setActive({ id, title: id, createdAt: 1, updatedAt: 1, messages: [] });
}

function renderPreviewWorkspace(markdown: string) {
  return render(<PreviewWorkspace><MarkdownBody text={markdown} conversationId="notes" /></PreviewWorkspace>);
}

let resize: (width: number) => void;

beforeEach(() => {
  useChatStore.getState().reset();
  useChatStore.setState({ drafts: {} });
  activate("notes");
  vi.stubGlobal("ResizeObserver", class {
    constructor(callback: ResizeObserverCallback) {
      resize = (width) => callback([{ contentRect: { width } } as ResizeObserverEntry], this as unknown as ResizeObserver);
    }
    observe() {}
    disconnect() {}
  });
});

afterEach(() => {
  vi.restoreAllMocks();
  installDesktop();
  vi.unstubAllGlobals();
});

describe("conversation file preview", () => {
  it("previews a staged file in a new draft and restores the file name focus", async () => {
    useChatStore.getState().reset();
    const pick = vi.spyOn(wails, "attachmentPick").mockResolvedValue({
      id: "draft-file", filename: "agenda.md", path: "/tmp/agenda.md", sizeBytes: 42, lineCount: 2,
      excerpt: "The text selected when the file was attached.",
    });
    const preview = vi.spyOn(wails, "chatDraftAttachmentPreview").mockResolvedValue({
      name: "agenda.md", format: "markdown", text: "# Current agenda\n![Workshop diagram](https://example.test/diagram.png)",
    });
    const release = vi.spyOn(wails, "chatReleaseDraftAttachmentPreview").mockResolvedValue(undefined);
    const ensure = vi.fn().mockResolvedValue("notes");
    render(<PreviewWorkspace><Composer disabled={false} onEnsureConversation={ensure} /></PreviewWorkspace>);
    act(() => resize(1100));
    fireEvent.click(screen.getByRole("button", { name: "Attach file" }));
    const file = await screen.findByRole("button", { name: "Preview agenda.md" });
    expect(pick).toHaveBeenCalledExactlyOnceWith("auto", "");
    expect(screen.getByText(/Full text included/)).toBeVisible();

    fireEvent.click(file);
    const inspector = await screen.findByRole("complementary", { name: "agenda.md" });
    expect(await within(inspector).findByRole("heading", { name: "Current agenda" })).toBeInTheDocument();
    expect(within(inspector).getByText("Workshop diagram")).toBeInTheDocument();
    expect(within(inspector).queryByRole("img")).not.toBeInTheDocument();
    expect(ensure).not.toHaveBeenCalled();

    act(() => resize(740));
    const dialog = document.querySelector("dialog.chat-file-preview") as HTMLDialogElement;
    expect(within(dialog).getByText("Current agenda")).toBeInTheDocument();
    expect(preview).toHaveBeenCalledExactlyOnceWith("", "draft-file");
    fireEvent.keyDown(dialog, { key: "Escape" });
    expect(file).toHaveFocus();
    fireEvent.click(screen.getByRole("button", { name: "Remove agenda.md" }));
    expect(release).toHaveBeenCalledExactlyOnceWith("", "draft-file");
  });

  it("closes a draft preview on removal or a conversation switch", async () => {
    vi.spyOn(wails, "agentModeGet").mockResolvedValue("standard");
    vi.spyOn(wails, "chatQueueList").mockResolvedValue([]);
    vi.spyOn(wails, "chatReleaseDraftAttachmentPreview").mockResolvedValue(undefined);
    let resolvePreview!: (file: wails.ChatFilePreview) => void;
    const preview = vi.spyOn(wails, "chatDraftAttachmentPreview").mockReturnValue(
      new Promise((resolve) => { resolvePreview = resolve; }),
    );
    const attachment = { id: "draft-file", filename: "notes.txt", path: "/tmp/notes.txt", sizeBytes: 10,
      lineCount: 1, draftPreviewConversationId: "notes" };
    useChatStore.getState().addAttachment(attachment);
    render(<PreviewWorkspace><Composer disabled={false} onEnsureConversation={async () => "notes"} /></PreviewWorkspace>);
    act(() => resize(1100));

    fireEvent.click(screen.getByRole("button", { name: "Preview notes.txt" }));
    await waitFor(() => expect(preview).toHaveBeenCalledWith("notes", "draft-file"));
    fireEvent.click(screen.getByRole("button", { name: "Remove notes.txt" }));
    expect(screen.queryByRole("complementary", { name: "notes.txt" })).not.toBeInTheDocument();
    act(() => useChatStore.getState().addAttachment(attachment));
    fireEvent.click(screen.getByRole("button", { name: "Preview notes.txt" }));
    await waitFor(() => expect(preview).toHaveBeenCalledTimes(2));
    act(() => {
      activate("other");
      activate("notes");
    });
    await act(async () => { resolvePreview({ name: "notes.txt", format: "text", text: "Earlier draft only." }); });
    expect(screen.queryByText("Earlier draft only.")).not.toBeInTheDocument();
    expect(screen.queryByRole("complementary", { name: "notes.txt" })).not.toBeInTheDocument();
  });

  it("docks in a wide chat tile, keeps the same file after resize, and restores the link focus", async () => {
    const preview = vi.spyOn(wails, "chatPreview").mockResolvedValue({
      name: "agenda.md", format: "markdown", text: "First line\nReview the draft.",
    });
    const { container } = renderPreviewWorkspace("[Agenda](agenda.md#L2)");
    const link = screen.getByRole("button", { name: "Agenda" });
    act(() => resize(1100));
    fireEvent.click(link);
    const inspector = await screen.findByRole("complementary", { name: "agenda.md" });
    expect(container).toContainElement(inspector);
    expect(within(inspector).getByRole("button", { name: "Close file preview" })).toHaveFocus();
    expect(inspector.querySelector(".chat-preview-highlight")).toHaveTextContent("Review the draft.");
    expect(preview).toHaveBeenCalledWith("notes", "agenda.md");

    act(() => resize(740));
    expect(container.querySelector(".chat-file-inspector")).not.toBeInTheDocument();
    const dialog = document.querySelector("dialog.chat-file-preview") as HTMLDialogElement;
    expect(within(dialog).getByText(/Review the draft/)).toBeInTheDocument();
    const close = dialog.querySelector<HTMLButtonElement>('button[aria-label="Close file preview"]')!;
    const content = dialog.querySelector<HTMLElement>('[aria-label="File content"]')!;
    expect(close).toHaveFocus();
    fireEvent.keyDown(close, { key: "Tab", shiftKey: true });
    expect(content).toHaveFocus();
    fireEvent.keyDown(content, { key: "Tab" });
    expect(close).toHaveFocus();
    expect(preview).toHaveBeenCalledTimes(1);
    fireEvent.keyDown(dialog, { key: "Escape" });
    expect(dialog).not.toBeInTheDocument();
    expect(link).toHaveFocus();
  });

  it("keeps the preview picker available after cancel and focuses the chosen file on success", async () => {
    vi.spyOn(wails, "chatPreview").mockRejectedValue(new Error("Unregistered link"));
    let cancelPicker!: (file: null) => void;
    const picker = vi.spyOn(wails, "chatChoosePreview")
      .mockReturnValueOnce(new Promise((resolve) => { cancelPicker = resolve; }))
      .mockResolvedValueOnce({ name: "workshop.md", format: "text", text: "Workshop notes." });
    renderPreviewWorkspace("[Workshop](workshop.md)");
    act(() => resize(1100));
    const link = screen.getByRole("button", { name: "Workshop" });
    fireEvent.click(link);

    const chooseFile = await screen.findByRole("button", { name: "Choose file" });
    chooseFile.focus();
    fireEvent.click(chooseFile);
    expect(chooseFile).toHaveFocus();
    expect(chooseFile).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(chooseFile);
    expect(picker).toHaveBeenCalledExactlyOnceWith("notes");

    await act(async () => { cancelPicker(null); });
    expect(chooseFile).toHaveFocus();
    expect(chooseFile).toHaveAttribute("aria-disabled", "false");
    fireEvent.click(chooseFile);

    expect(await screen.findByText("Workshop notes.")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "File content" })).toHaveFocus();
    fireEvent.keyDown(screen.getByRole("complementary", { name: "workshop.md" }), { key: "Escape" });
    expect(link).toHaveFocus();
  });

  it("launches a registered PDF only on explicit action and closes when the conversation changes", async () => {
    vi.spyOn(wails, "chatPreview").mockResolvedValue({
      name: "agenda.pdf", format: "unsupported", sizeBytes: 128, externalOpen: true,
    });
    const openPDF = vi.spyOn(wails, "chatOpenPreview").mockResolvedValue(undefined);
    renderPreviewWorkspace("[Agenda PDF](agenda.pdf)");
    act(() => resize(1200));
    fireEvent.click(screen.getByRole("button", { name: "Agenda PDF" }));
    const inspector = await screen.findByRole("complementary", { name: "agenda.pdf" });
    expect(inspector).toHaveTextContent("128 bytes");
    expect(openPDF).not.toHaveBeenCalled();
    fireEvent.click(within(inspector).getByRole("button", { name: "Open PDF in system viewer" }));
    await waitFor(() => expect(openPDF).toHaveBeenCalledWith("notes", "agenda.pdf"));
    act(() => activate("other"));
    expect(inspector).not.toBeInTheDocument();
  });

  it("opens a restored legacy attachment by ID and reports a removed file without losing the receipt", async () => {
    installDesktop({ methods: { ConversationGet: async () => ({
      id: "notes", title: "Notes", createdAt: 1, updatedAt: 1,
      messages: [{
        id: "legacy", conversationId: "notes", role: "user", content: "Review these notes.", createdAt: 1,
        attachments: ["a_notes", "a_deleted"],
      }],
      attachmentReceipts: [{ id: "a_notes", name: "agenda.md", sizeBytes: 42 }],
    }) } });
    const restored = await wails.conversationGet("notes");
    expect(restored?.messages[0].attachmentReceipts).toEqual([{ id: "a_notes", name: "agenda.md", sizeBytes: 42 }]);
    const preview = vi.spyOn(wails, "chatPreview").mockResolvedValueOnce({
      name: "agenda.md", format: "text", text: "Workshop notes.",
    }).mockRejectedValueOnce(new Error("path details"));
    render(<PreviewWorkspace><MessageView m={restored!.messages[0]} showThinking={false} /></PreviewWorkspace>);
    act(() => resize(1100));

    const receipt = screen.getByRole("button", { name: "Preview agenda.md" });
    expect(receipt.closest(".chat-input-receipt")).toHaveTextContent("42 bytes");
    expect(screen.getByText("Attachment unavailable")).toBeInTheDocument();
    expect(screen.queryByText(/included|available by reference/i)).not.toBeInTheDocument();
    fireEvent.click(receipt);
    const inspector = await screen.findByRole("complementary", { name: "agenda.md" });
    expect(await within(inspector).findByText("Workshop notes.")).toBeInTheDocument();
    expect(preview).toHaveBeenCalledExactlyOnceWith("notes", "att:a_notes");
    fireEvent.keyDown(inspector, { key: "Escape" });
    expect(receipt).toHaveFocus();

    fireEvent.click(receipt);
    expect(await screen.findByRole("alert")).toHaveTextContent("This attachment is unavailable or cannot be previewed.");
    expect(screen.queryByRole("button", { name: "Choose file" })).not.toBeInTheDocument();
  });

  it("keeps a saved excerpt readable when its file record is gone", async () => {
    render(<MessageView showThinking={false} m={{
      id: "sent", conversationId: "notes", role: "user", content: "Review this.", createdAt: 1,
      attachments: ["a_missing"], attachmentReceipts: [],
      inputs: [{ id: "a_missing", name: "notes.md", kind: "excerpt", truncated: true, text: "The saved excerpt." }],
    }} />);
    expect(screen.getByText("notes.md")).toBeInTheDocument();
    expect(screen.getByText(/Excerpt included · 18 bytes/)).toBeInTheDocument();
    expect(screen.getByText(/File unavailable/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Preview notes.md" })).not.toBeInTheDocument();
    const disclosure = screen.getByRole("button", { name: "View included excerpt" });
    expect(disclosure).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(disclosure);
    await waitFor(() => expect(disclosure).toHaveAttribute("aria-expanded", "true"));
    const excerpt = screen.getByRole("region", { name: "View included excerpt" });
    expect(excerpt).toHaveTextContent("The saved excerpt.");
    expect(excerpt).toHaveAttribute("tabindex", "0");
  });

  it("restores the saved attachment inclusion labels without using the current file size as the amount sent", () => {
    render(<MessageView showThinking={false} m={{
      id: "sent", conversationId: "notes", role: "user", content: "Review these documents.", createdAt: 1,
      attachments: ["full", "short", "reference"],
      attachmentReceipts: [
        { id: "full", name: "README", sizeBytes: 5 },
        { id: "short", name: "draft.md", sizeBytes: 128 },
        { id: "reference", name: "outline.pdf", sizeBytes: 64 },
      ],
      inputs: [
        { id: "full", name: "README", kind: "excerpt", text: "Hello" },
        { id: "short", name: "draft.md", kind: "excerpt", text: "é🙂", truncated: true },
        { id: "reference", name: "outline.pdf", kind: "reference" },
      ],
    }} />);
    expect(screen.getByText(/Full text included · 5 bytes/)).toBeVisible();
    expect(screen.getByText(/Excerpt included · 6 of 128 bytes/)).toBeVisible();
    expect(screen.getByText(/Reference only/).closest(".chat-input-receipt")).toHaveTextContent("outline.pdf");
  });
});
