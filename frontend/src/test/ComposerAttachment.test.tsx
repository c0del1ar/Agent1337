import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ComposerAttachment } from "../components/composer/ComposerAttachment";
import { includedTextLabel } from "../lib/chatInputText";
import type { AttachmentInfo } from "../lib/wails";

/**
 * The Composer disclosure contract, pinned to the REAL component.
 *
 * The Go integration test (chat_submit_integration_test.go) proves that what
 * the provider receives and what a reopened conversation stores agree with
 * what the Composer showed the user before Send. It reads
 * testdata/composer_disclosure.json so it never re-implements this component
 * in Go. This file is the other half: it renders the real ComposerAttachment
 * for every choice a user can make, and fails if the committed fixture ever
 * drifts from what the component actually puts on screen.
 */
import fixture from "./testdata/composer_disclosure.json";

type Choice = keyof typeof fixture.cases;

/** Byte counts are locale-formatted: "65,536" in en_US, "65.536" in id_ID. */
const fmt = (n: number) => n.toLocaleString();

/** A fixture entry is a regex SOURCE: anchors and byte-count classes are part of the contract. */
function pattern(choice: Choice): RegExp {
  return new RegExp(fixture.cases[choice], "u");
}

function textAttachment(over: Partial<AttachmentInfo> = {}): AttachmentInfo {
  return {
    id: "a-text", filename: "notes.md", path: "/synthetic/notes.md", kind: "sample",
    sizeBytes: 48, lineCount: 4, excerpt: "# Notes\nCONFIRMED: ships Friday.\n", ...over,
  };
}

function imageAttachment(over: Partial<AttachmentInfo> = {}): AttachmentInfo {
  return {
    id: "a-image", filename: "figure.png", path: "/synthetic/figure.png", kind: "image",
    sizeBytes: 64, lineCount: 0, ...over,
  };
}

/** Render with the choice ALREADY made (referenceOnly is the stored choice). */
function disclosureFor(attachment: AttachmentInfo, imageInput: "supported" | "unsupported" = "supported") {
  const onChange = vi.fn();
  const view = render(
    <ComposerAttachment
      attachment={attachment}
      imageInput={imageInput}
      onChangeReference={onChange}
      onRemove={() => {}}
    />,
  );
  /** The visible status text: a status <span>, or the <summary> of the text disclosure. */
  const status = (): string => {
    const span = view.container.querySelector<HTMLElement>(".chat-submission-state");
    if (span) return span.textContent ?? "";
    const summary = view.container.querySelector<HTMLElement>("summary");
    return summary?.textContent ?? "";
  };
  return { onChange, status, container: view.container };
}

describe("Composer disclosure contract (real component)", () => {
  it("the fixture covers every choice and nothing else", () => {
    expect(Object.keys(fixture.cases).sort()).toEqual(
      ["excerpt_on", "full_text_on", "image_off", "image_on", "text_off"].sort(),
    );
  });

  it("text with Include text on and the whole file fits: Full text included with its byte count", () => {
    const a = textAttachment({ excerptTruncated: false, referenceOnly: false, sizeBytes: 30 });
    const { status } = disclosureFor(a);
    const bytes = new TextEncoder().encode(a.excerpt!).byteLength;
    // Byte counts come from the real label helper, not from a literal here.
    expect(status()).toBe(includedTextLabel(bytes, false, a.sizeBytes));
    expect(status()).toMatch(pattern("full_text_on"));
  });

  it("text with Include text on and a longer file: Excerpt included, labeled with bytes kept out", () => {
    const a = textAttachment({
      excerpt: "# Notes\nCONFIRMED".repeat(40),
      excerptTruncated: true,
      referenceOnly: false,
      sizeBytes: 64 * 1024,
    });
    const { status } = disclosureFor(a);
    const bytes = new TextEncoder().encode(a.excerpt!).byteLength;
    expect(status()).toBe(includedTextLabel(bytes, true, a.sizeBytes));
    expect(status()).toMatch(pattern("excerpt_on"));
    // A truncated file says how much of it is included.
    expect(status()).toBe(`Excerpt included · ${fmt(bytes)} of ${fmt(a.sizeBytes)} bytes`);
  });

  it("text with Include text off: Reference only and says why", () => {
    const { status } = disclosureFor(textAttachment({ referenceOnly: true }));
    expect(status()).toBe("Reference only · Text inclusion is off");
    expect(status()).toMatch(pattern("text_off"));
  });

  it("image with Send image on: selected for this message", () => {
    const { status } = disclosureFor(imageAttachment({ referenceOnly: false }));
    expect(status()).toBe("Image selected for this message.");
    expect(status()).toMatch(pattern("image_on"));
  });

  it("image with Send image off: Reference only and says why", () => {
    const { status } = disclosureFor(imageAttachment({ referenceOnly: true }));
    expect(status()).toBe("Reference only · Image sharing is off");
    expect(status()).toMatch(pattern("image_off"));
  });

  it("the Include text checkbox is the real control and asks to flip the choice", () => {
    const text = textAttachment({ referenceOnly: true, excerptTruncated: false });
    const { onChange, status } = disclosureFor(text);
    expect(screen.getByLabelText("Include text")).not.toBeChecked();
    expect(status()).toMatch(/Reference only/);
    fireEvent.click(screen.getByLabelText("Include text"));
    // onChangeReference(id, referenceOnly): unchecking "off" means include.
    expect(onChange).toHaveBeenCalledWith(text.id, false);
  });

  it("the Send image checkbox is the real control and asks to flip the choice", () => {
    const image = imageAttachment({ referenceOnly: false });
    const { onChange, status } = disclosureFor(image);
    expect(screen.getByLabelText("Send image")).toBeChecked();
    expect(status()).toMatch(/Image selected/);
    fireEvent.click(screen.getByLabelText("Send image"));
    expect(onChange).toHaveBeenCalledWith(image.id, true);
  });

  it("an image never shows an included-text receipt", () => {
    const { container } = disclosureFor(imageAttachment({ referenceOnly: true }));
    expect(container.querySelector("details.chat-input-receipt")).toBeNull();
  });

  it("a reference (Include text off) never shows an included-text receipt", () => {
    const { container } = disclosureFor(textAttachment({ referenceOnly: true }));
    expect(container.querySelector("details.chat-input-receipt")).toBeNull();
  });
});
