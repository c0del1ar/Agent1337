import { describe, it, expect, beforeEach } from "vitest";
import React from "react";
import { render, screen } from "@testing-library/react";
import { ChatArea } from "../components/ChatArea";
import { useChatStore } from "../stores/chatStore";

/**
 * Parser markdown dimuat lewat React.lazy (chunk terpisah) dan dirender di
 * dalam Suspense dengan fallback teks polos. Test ini memastikan jawaban
 * yang tersimpan tetap sampai ke DOM sebagai markdown — bukan berhenti di
 * fallback — dan bahwa isi jawaban tidak pernah hilang selama chunk dimuat.
 */

function seedWithMarkdown() {
  useChatStore.setState({
    activeConvId: "conv-1",
    loadingConv: false,
    streaming: false,
    turnSegments: [],
    messages: [
      {
        id: "m-1",
        conversationId: "conv-1",
        role: "assistant",
        content: "**bold** and `inline` text\n\n```bash\ncurl -I https://example.com\n```",
        createdAt: 1,
      },
    ],
  });
}

describe("ChatArea — lazy markdown chunk", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
  });

  it("renders stored answers as markdown once the chunk resolves", async () => {
    seedWithMarkdown();
    const { container } = render(
      React.createElement(ChatArea, {
        busy: false,
        onRetry: () => undefined,
        onContinue: () => undefined,
        showThinking: true,
      }),
    );

    // Chunk markdown dimuat async; tunggu sampai formatnya benar-benar ada.
    expect(await screen.findByText("bold")).toBeTruthy();
    expect(container.querySelector("strong")?.textContent).toBe("bold");
    expect(container.querySelector(".zcode-inline-code")?.textContent).toBe("inline");

    // Fenced block memakai renderer kode milik app, bukan <pre> mentah.
    expect(container.querySelector(".chat-code-block")).toBeTruthy();
    expect(container.querySelector(".chat-code-pre")?.textContent).toContain("curl -I");
  });

  it("keeps the answer text visible while the chunk is loading", () => {
    seedWithMarkdown();
    const { container } = render(
      React.createElement(ChatArea, {
        busy: false,
        onRetry: () => undefined,
        onContinue: () => undefined,
        showThinking: true,
      }),
    );

    // Fallback teks polos: isi jawaban sudah terbaca sejak frame pertama,
    // jadi tidak ada kekosongan saat chunk markdown diambil.
    expect(container.textContent).toContain("bold");
    expect(container.textContent).toContain("curl -I https://example.com");
  });
});
