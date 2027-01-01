import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Composer } from "../components/Composer";
import { useChatStore } from "../stores/chatStore";
import { useProviderStore } from "../stores/providerStore";
import { useToastStore } from "../stores/toastStore";
import * as wails from "../lib/wails";
import type { ConversationDetail, MessageInput } from "../lib/wails";

/**
 * The Composer SUBMISSION contract, driven through the real component.
 *
 * ComposerAttachment.test.tsx pins the labels. This file goes one step
 * further: it mounts the real Composer, lets the user flip the real
 * checkboxes, presses Send, and captures the chatSubmit payload AT THE WAILS
 * BOUNDARY — the exact object the Go backend receives. The payload must match
 * the concrete shared fixture byte for byte: text, byte counts and the
 * truncated flag, not just the label.
 *
 * The Go integration test (chat_submit_integration_test.go) reads the same
 * fixture, submits the same bytes, and matches the DECODED provider text
 * exactly. Neither side re-derives the other's behaviour.
 */
import fixture from "./testdata/composer_submission.json";

type CaseName = keyof typeof fixture.cases;
// The JSON cases are heterogeneous; name the optional fields once here.
type Case = {
  filename: string;
  fileText?: string;
  approvedText?: string;
  fileBytes?: number;
  truncated?: boolean;
  expectedKind: "excerpt" | "reference" | "image";
  imageParts?: number;
  mustNotAppear?: string[];
  label?: string;
};
const cases = fixture.cases as unknown as Record<CaseName, Case>;

const bytes = (s: string) => new TextEncoder().encode(s).byteLength;

function conv(id: string): ConversationDetail {
  return { id, title: id, createdAt: 1, updatedAt: 1, messages: [] };
}

function textAttachment(c: Case): wails.AttachmentInfo {
  const text = c.fileText ?? "";
  const excerpt = c.truncated ? text.slice(0, fixture.maxExcerptBytes) : text;
  // The user starts with Include text OFF and turns it on with the real
  // checkbox, so the choice is made exactly as in the app.
  return {
    id: "a-1", filename: c.filename, path: `/synthetic/${c.filename}`, kind: "sample",
    sizeBytes: c.fileBytes ?? bytes(text), lineCount: 3,
    excerpt, excerptTruncated: c.truncated, referenceOnly: true,
  };
}

function imageAttachment(c: Case): wails.AttachmentInfo {
  return { id: "a-1", filename: c.filename, path: `/synthetic/${c.filename}`, kind: "image", sizeBytes: 64, lineCount: 0, referenceOnly: true };
}

/** The exact input the real Composer must hand to Go for this choice. */
function expectedInput(c: Case): MessageInput {
  const base: MessageInput = { id: "a-1", name: c.filename, kind: c.expectedKind };
  if (c.expectedKind === "excerpt") {
    const text = c.fileText ?? "";
    base.text = c.truncated ? text.slice(0, fixture.maxExcerptBytes) : text;
    // The real Composer always sends the flag — false for a whole file, not absent.
    base.truncated = Boolean(c.truncated);
  }
  return base;
}

async function submitAndCapture(c: Case, attachment: wails.AttachmentInfo) {
  useChatStore.getState().setActive(conv("c1"));
  useChatStore.getState().setComposerText("Use the attached file");
  useChatStore.getState().addAttachment(attachment);
  let captured: wails.ChatSubmission | undefined;
  // Intercept at the Wails boundary itself — window.go.main.App.ChatSubmit —
  // so the real wails.chatSubmit wrapper and callBinding are exercised.
  const backend = {
    ChatSubmit: vi.fn(async (input: wails.ChatSubmission) => {
      captured = input;
      return { messageId: "sent", createdAt: 2 };
    }),
    ChatSkills: vi.fn(async () => []),
    ConversationMentions: vi.fn(async () => []),
    GetSettings: vi.fn(async () => ({})),
  };
  (window as unknown as Record<string, unknown>).go = { main: { App: backend } };
  vi.spyOn(wails, "chatReleaseDraftAttachmentPreview").mockResolvedValue(undefined);
  render(<Composer disabled={false} onEnsureConversation={async () => "c1"} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Send message" })).toBeEnabled());
  // The user makes the choice with the REAL control.
  const wantOn = c.expectedKind === "excerpt" || c.expectedKind === "image";
  const box = screen.getByRole("checkbox", { name: attachment.kind === "image" ? "Send image" : "Include text" }) as HTMLInputElement;
  if (box.checked !== wantOn) fireEvent.click(box);
  // What the user sees with the choice made, BEFORE pressing Send. (After
  // Send the draft is cleared, so the label can no longer be read.) Scope to
  // THIS attachment's block: the composer footer also carries a byte status.
  const block = screen.getByRole("group", { name: c.filename });
  const status = block.querySelector(".chat-submission-state");
  const summary = block.querySelector("details.chat-input-receipt > summary");
  const labelBeforeSend = (status?.textContent ?? summary?.textContent ?? "").trim();
  fireEvent.click(screen.getByRole("button", { name: "Send message" }));
  await waitFor(() => expect(captured).toBeDefined());
  return { captured: captured!, labelBeforeSend };
}

afterEach(() => {
  delete (window as unknown as Record<string, unknown>).go;
  cleanup();
});

beforeEach(() => {
  vi.restoreAllMocks();
  useChatStore.getState().reset();
  useProviderStore.getState().reset();
  useChatStore.setState({ drafts: {} });
  useToastStore.getState().clear();
  vi.spyOn(wails, "chatQueueList").mockResolvedValue([]);
  vi.spyOn(wails, "agentModeGet").mockResolvedValue("standard");
  vi.spyOn(wails, "agentModeSet").mockImplementation(async (_id, mode) => mode);
  // The real ModelFlyout calls loadIdentity -> providerGet on mount. A
  // configured provider whose model reports image support is the realistic
  // state for a user sending an image; without it the label carries an
  // "unknown capability" caveat (correct, but not this contract).
  vi.spyOn(wails, "providerGet").mockResolvedValue({
    baseUrl: "https://provider.test/v1", model: "model-a", hasKey: true, imageInput: "supported", models: ["model-a"],
  } as wails.ProviderInfo);
  vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
});

describe("Composer submission contract (real component, Wails boundary)", () => {
  it("the fixture covers every choice and nothing else", () => {
    expect(Object.keys(fixture.cases).sort()).toEqual(["excerpt_on", "full_text_on", "image_off", "image_on", "text_off"].sort());
  });

  it("full text on: the WHOLE approved text is submitted, with its exact bytes", async () => {
    const c = cases.full_text_on;
    const { captured, labelBeforeSend } = await submitAndCapture(c, textAttachment(c));
    expect(captured.inputs).toEqual([expectedInput(c)]);
    expect(captured.inputs![0].text).toBe(c.approvedText);
    expect(bytes(captured.inputs![0].text!)).toBe(bytes(c.approvedText!));
    expect(captured.inputs![0].truncated).toBe(false);
    expect(labelBeforeSend).toBe(`Full text included · ${bytes(c.approvedText!).toLocaleString()} bytes`);
  });

  it("truncated excerpt: EXACTLY the first maxExcerptBytes are submitted, flagged truncated", async () => {
    const c = cases.excerpt_on;
    const { captured, labelBeforeSend } = await submitAndCapture(c, textAttachment(c));
    expect(captured.inputs).toEqual([expectedInput(c)]);
    const text = captured.inputs![0].text!;
    expect(bytes(text)).toBe(fixture.maxExcerptBytes);
    // The excerpt is the head of the file — and the marker after the cut is not in it.
    expect(text).toBe(c.fileText!.slice(0, fixture.maxExcerptBytes));
    expect(text).not.toContain("CONFIRMED");
    expect(captured.inputs![0].truncated).toBe(true);
    expect(labelBeforeSend).toBe(`Excerpt included · ${fixture.maxExcerptBytes.toLocaleString()} of ${c.fileBytes!.toLocaleString()} bytes`);
  });

  it("text off: an explicit reference input — the text is NOT submitted", async () => {
    const c = cases.text_off;
    const { captured, labelBeforeSend } = await submitAndCapture(c, textAttachment(c));
    // The real Composer sends an explicit reference, it does not omit the input.
    expect(captured.inputs).toEqual([{ id: "a-1", name: c.filename, kind: "reference" }]);
    expect(JSON.stringify(captured)).not.toContain("REFERENCE-ONLY-CONTENT");
    expect(labelBeforeSend).toBe("Reference only · Text inclusion is off");
  });

  it("image on: an image input, no text", async () => {
    const c = cases.image_on;
    const { captured, labelBeforeSend } = await submitAndCapture(c, imageAttachment(c));
    expect(captured.inputs).toEqual([{ id: "a-1", name: c.filename, kind: "image" }]);
    expect(captured.inputs![0].text).toBeUndefined();
    expect(labelBeforeSend).toBe("Image selected for this message.");
  });

  it("image off: a reference, not an image", async () => {
    const c = cases.image_off;
    const { captured, labelBeforeSend } = await submitAndCapture(c, imageAttachment(c));
    expect(captured.inputs).toEqual([{ id: "a-1", name: c.filename, kind: "reference" }]);
    expect(labelBeforeSend).toBe("Reference only · Image sharing is off");
  });

  it("every payload goes through the real chatSubmit binding with the attachment attached", async () => {
    for (const name of Object.keys(cases) as CaseName[]) {
      // One mounted Composer at a time: unmount the previous iteration's tree.
      cleanup();
      useChatStore.getState().reset();
      useChatStore.setState({ drafts: {} });
      const c = cases[name];
      const { captured } = await submitAndCapture(c, name.startsWith("image") ? imageAttachment(c) : textAttachment(c));
      expect(captured.conversationId).toBe("c1");
      expect(captured.attachmentIds).toEqual(["a-1"]);
      expect(captured.text).toBe("Use the attached file");
      expect(captured.inputs).toEqual([expectedInput(c)]);
    }
  });
});
