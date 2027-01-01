import { describe, it, expect, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent } from "@testing-library/react";
import { ChatArea } from "../components/ChatArea";
import { useChatStore } from "../stores/chatStore";

/**
 * Thinking output adalah beban render terbesar saat giliran berjalan:
 * blok live diperbarui terus-menerus, dan blok riwayat memuat teks panjang
 * di dalam pane yang sama. Setting ui.show_thinking harus benar-benar
 * menyembunyikan keduanya — bukan hanya berhenti memperbarui.
 */

function seed(streaming: boolean) {
  useChatStore.setState({
    activeConvId: "conv-1",
    loadingConv: false,
    streaming,
    streamingMsgId: streaming ? "m-live" : null,
    turnThoughts: streaming ? "menimbang langkah berikutnya" : "",
    turnSegments: streaming ? [{ kind: "text", text: "partial answer" }] : [],
    messages: [
      {
        id: "m-1",
        conversationId: "conv-1",
        role: "assistant",
        content: "final answer",
        reasoning: "pikiran yang tersimpan",
        createdAt: 1,
      },
    ],
  });
}

describe("ChatArea — thinking output toggle", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
  });

  it("renders the live thought body and the stored thought block when enabled", async () => {
    seed(true);
    const { container } = render(
      React.createElement(ChatArea, {
        busy: false,
        onRetry: () => undefined,
        onContinue: () => undefined,
        showThinking: true,
      }),
    );

    // Live thinking collapsible dan tertutup default: label "Thought
    // process" terlihat, isi penuh muncul setelah di-expand.
    const toggle = container.querySelector<HTMLButtonElement>(".zcode-thinking-toggle");
    expect(toggle).toBeTruthy();
    expect(toggle?.textContent).toContain("Thought process");
    fireEvent.click(toggle!);
    expect(container.querySelector(".zcode-thoughts-body")).toBeTruthy();
    expect(toggle?.closest(".zcode-thinking")?.querySelector(".zcode-thoughts-body")?.textContent).toContain(
      "menimbang langkah berikutnya",
    );

    // Blok riwayat collapsed by default — expand it to see the stored text.
    const work = container.querySelector<HTMLDetailsElement>(".zcode-msg:has(.chat-response) .chat-work");
    expect(work?.open).toBe(false);
    fireEvent.click(work!.querySelector("summary")!);
    const head = work?.querySelector<HTMLElement>(".zcode-thoughts-head");
    expect(head).toBeTruthy();
    fireEvent.click(head!);
    expect(container.textContent).toContain("pikiran yang tersimpan");
  });

  it("hides both thought surfaces when disabled, while keeping the turn indicator", () => {
    seed(true);
    const { container } = render(
      React.createElement(ChatArea, {
        busy: false,
        onRetry: () => undefined,
        onContinue: () => undefined,
        showThinking: false,
      }),
    );

    expect(container.querySelector(".zcode-thinking-toggle")).toBeNull();
    expect(container.querySelector(".zcode-thoughts-body")).toBeNull();
    expect(container.querySelector(".zcode-thoughts")).toBeNull();
    expect(container.textContent).not.toContain("pikiran yang tersimpan");

    // Status giliran tetap terlihat: satu strip status di atas timeline.
    expect(container.querySelector(".zcode-turn-strip")).toBeTruthy();
    // Jawaban tetap dirender.
    expect(container.textContent).toContain("final answer");
  });

  it("defaults to showing thinking when the prop is omitted", () => {
    seed(true);
    const { container } = render(
      React.createElement(ChatArea, {
        busy: false,
        onRetry: () => undefined,
        onContinue: () => undefined,
      }),
    );
    expect(container.querySelector(".zcode-thinking-toggle")).toBeTruthy();
  });
});
