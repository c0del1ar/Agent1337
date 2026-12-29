import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MarkdownBody } from "../components/MarkdownBody";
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
  vi.unstubAllGlobals();
});

describe("conversation file preview", () => {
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
    expect(inspector.querySelector(".chat-preview-highlight")).toHaveTextContent("Review the draft.");
    expect(preview).toHaveBeenCalledWith("notes", "agenda.md");

    act(() => resize(740));
    expect(container.querySelector(".chat-file-inspector")).not.toBeInTheDocument();
    const dialog = document.querySelector("dialog.chat-file-preview") as HTMLDialogElement;
    expect(within(dialog).getByText(/Review the draft/)).toBeInTheDocument();
    expect(preview).toHaveBeenCalledTimes(1);
    fireEvent.keyDown(dialog, { key: "Escape" });
    expect(dialog).not.toBeInTheDocument();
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
});
