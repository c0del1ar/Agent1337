import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MessageInputs } from "../components/chat/MessageInputs";
import type { ChatMessageRow } from "../lib/wails";

/**
 * What a REOPENED conversation actually shows for sent inputs.
 *
 * The draft Composer labels are richer than what is stored: "Image selected
 * for this message." and "Reference only · Text inclusion is off" carry a
 * reason that is not persisted. Reopening renders MessageInputs from the
 * saved receipt instead — "Image requested · N bytes" and a bare "Reference
 * only · N bytes". This test pins the reopened rendering with data shaped
 * exactly like ConversationGet returns it (kind, name, text, truncated flag,
 * attachment receipts with sizeBytes), using the same concrete fixture the
 * Composer submission tests use.
 *
 * It also documents the difference so docs/user/DATA_PRIVACY_TROUBLESHOOTING
 * stays truthful about what is stored and what is displayed on reopen.
 */
import {
  composerCases as cases,
  composerFixture as fixture,
} from "./composerSubmissionFixture";

const fmt = (n: number) => n.toLocaleString();

function reopenedMessage(): ChatMessageRow {
  const full = cases.full_text_on;
  const excerpt = cases.excerpt_on;
  const off = cases.text_off;
  const imgOn = cases.image_on;
  const imgOff = cases.image_off;
  const excerptText = excerpt.fileText!.slice(0, fixture.maxExcerptBytes);
  return {
    id: "m1", conversationId: "c1", role: "user", content: "Use the attached file.",
    submissionState: "finished", createdAt: 1,
    // ConversationGet returns the stored inputs: Go omits truncated when it is
    // false, so the full-text input has no flag and the truncated one has true.
    inputs: [
      { id: "full", name: full.filename, kind: "excerpt", text: full.approvedText },
      { id: "excerpt", name: excerpt.filename, kind: "excerpt", text: excerptText, truncated: true },
      { id: "off", name: off.filename, kind: "reference" },
      { id: "img", name: imgOn.filename, kind: "image" },
      { id: "imgref", name: imgOff.filename, kind: "reference" },
    ],
    attachmentReceipts: [
      { id: "full", name: full.filename, sizeBytes: full.sizeBytes },
      { id: "excerpt", name: excerpt.filename, sizeBytes: excerpt.sizeBytes },
      { id: "off", name: off.filename, sizeBytes: off.sizeBytes },
      { id: "img", name: imgOn.filename, sizeBytes: imgOn.sizeBytes },
      { id: "imgref", name: imgOff.filename, sizeBytes: imgOff.sizeBytes },
    ],
  };
}

describe("reopened message inputs (ConversationGet shape)", () => {
  it("shows the stored excerpt labels, text and truncated flag", () => {
    const full = cases.full_text_on;
    const excerpt = cases.excerpt_on;
    const fullBytes = full.sizeBytes;

    const { container } = render(<MessageInputs message={reopenedMessage()} />);
    const receipts = [...container.querySelectorAll(".chat-input-receipt")];

    // Full text: exact label with its byte count, and the whole text is viewable.
    const fullReceipt = receipts.find((r) => r.textContent?.includes(full.filename) && r.textContent?.includes("Full text included"))!;
    expect(fullReceipt.textContent).toContain(`Full text included · ${fmt(fullBytes)} bytes`);
    const fullSummary = screen.getByText("View included text");
    fireEvent.click(fullSummary);
    const fullPre = fullSummary.closest(".chat-input-receipt")!.querySelector("pre")!;
    expect(fullPre.textContent).toBe(full.approvedText);

    // Truncated: "X of Y bytes" with the stored truncated flag, and the exact
    // stored excerpt is what the user can expand.
    const excerptReceipt = receipts.find((r) => r.textContent?.includes(excerpt.filename) && r.textContent?.includes("Excerpt included"))!;
    expect(excerptReceipt.textContent).toContain(`Excerpt included · ${fmt(fixture.maxExcerptBytes)} of ${fmt(excerpt.fileBytes!)} bytes`);
    const excerptSummary = screen.getByText("View included excerpt");
    fireEvent.click(excerptSummary);
    const excerptPre = excerptSummary.closest(".chat-input-receipt")!.querySelector("pre")!;
    expect(excerptPre.textContent).toBe(excerpt.fileText!.slice(0, fixture.maxExcerptBytes));
  });

  it("shows Image requested — NOT the draft label — for a sent image", () => {
    const { container } = render(<MessageInputs message={reopenedMessage()} />);
    // Draft said "Image selected for this message."; reopening only stores the
    // kind, so it says "Image requested · N bytes" with the shared image size.
    const receipts = [...container.querySelectorAll(".chat-input-receipt")];
    const imageReceipts = receipts.filter((r) => r.textContent?.includes("Image requested"));
    expect(imageReceipts.length).toBe(1);
    expect(imageReceipts[0].textContent).toContain("Image requested");
    expect(imageReceipts[0].textContent).toContain(`${fmt(cases.image_on.sizeBytes)} bytes`);
    expect(container.textContent).not.toContain("Image selected for this message");
  });

  it("shows a bare Reference only — the draft reason is not stored", () => {
    const { container } = render(<MessageInputs message={reopenedMessage()} />);
    const receipts = [...container.querySelectorAll(".chat-input-receipt")];
    const outline = receipts.find((r) => r.textContent?.includes(cases.text_off.filename));
    const imageRef = receipts.find((r) => r.textContent?.includes(cases.image_off.filename) && r.textContent?.includes("Reference only"));
    expect(outline).toHaveTextContent("Reference only");
    expect(outline).toHaveTextContent(`${fmt(cases.text_off.sizeBytes)} bytes`);
    expect(outline).not.toHaveTextContent("Text inclusion is off");
    expect(imageRef).toHaveTextContent("Reference only");
    expect(imageRef).not.toHaveTextContent("Image sharing is off");
  });

  it("a folder receipt reopens as Reference only with a Folder marker, not omitted", () => {
    const message: ChatMessageRow = {
      id: "m-folder", conversationId: "c1", role: "user", content: "Use the folder.",
      submissionState: "finished", createdAt: 2,
      inputs: [{ id: "folder-1", name: "proj", kind: "reference" }],
      attachmentReceipts: [{ id: "folder-1", name: "proj", sizeBytes: 0, folder: true }],
    };
    const { container } = render(<MessageInputs message={message} />);
    const receipts = [...container.querySelectorAll(".chat-input-receipt")];
    expect(receipts.length).toBe(1);
    const folder = receipts[0].textContent ?? "";
    expect(folder).toContain("proj");
    expect(folder).toContain("Reference only");
    expect(folder).toContain("Folder");
    // Folders have no byte count on reopen.
    expect(folder).not.toContain("bytes");
  });

  it("a reference or image input carries no stored text and no excerpt disclosure", () => {
    const { container } = render(<MessageInputs message={reopenedMessage()} />);
    const receipts = [...container.querySelectorAll(".chat-input-receipt")];
    const refs = receipts.filter((r) => r.textContent?.includes("Reference only") || r.textContent?.includes("Image requested"));
    expect(refs.length).toBe(3);
    for (const r of refs) {
      expect(r.querySelector("details")).toBeNull();
      expect(r.textContent).not.toContain("REFERENCE-ONLY-CONTENT");
    }
  });
});
