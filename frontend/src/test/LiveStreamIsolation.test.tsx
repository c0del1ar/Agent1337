import { describe, it, expect, beforeEach } from "vitest";
import React from "react";
import { render, act } from "@testing-library/react";
import { ChatArea } from "../components/ChatArea";
import { useChatStore } from "../stores/chatStore";

/**
 * Blok jawaban yang sedang mengalir dipisah ke LiveTurn yang di-memo.
 * ChatArea sendiri tidak lagi berlangganan turnSegments/turnThoughts/
 * turnTools/turnRetrying — kalau langganan itu kembali ke ChatArea, setiap
 * fragmen stream (satu per frame) akan merender ulang seluruh daftar pesan
 * beserta error boundary-nya.
 *
 * Test ini menjaga kontrak yang terlihat: teks live tetap bertambah di
 * tempat, blok tool tetap muncul, dan pesan yang sudah selesai tidak
 * di-mount ulang (node DOM-nya identik) saat delta berikutnya tiba.
 */

function seedConversation() {
  useChatStore.setState({
    activeConvId: "conv-1",
    loadingConv: false,
    streaming: true,
    streamingMsgId: "m-live",
    turnThoughts: "",
    turnSegments: [{ kind: "text", text: "partial" }],
    messages: [
      {
        id: "m-1",
        conversationId: "conv-1",
        role: "user",
        content: "scan the subnet",
        createdAt: 1,
      },
      {
        id: "m-2",
        conversationId: "conv-1",
        role: "assistant",
        content: "**earlier** answer",
        createdAt: 2,
      },
    ],
  });
}

function renderChatArea() {
  return render(
    React.createElement(ChatArea, {
      busy: false,
      onRetry: () => undefined,
      onContinue: () => undefined,
      showThinking: true,
    }),
  );
}

describe("ChatArea — live stream isolation", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
  });

  // Live markdown di-throttle 150ms (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4.2): re-parse tumbuh
  // dibatasi, node TETAP yang sama. Helper ini memajukan waktu agar
  // nilai throttled ter-flush sebelum asersi konten.
  async function flushLiveMarkdown() {
    await act(async () => {
      await new Promise((r) => setTimeout(r, 170));
    });
  }

  it("appends streamed text in place instead of remounting the live block", async () => {
    seedConversation();
    const { container } = renderChatArea();

    // Blok live adalah yang terakhir; yang pertama milik riwayat tersimpan.
    const liveBody = container.querySelectorAll(".zcode-msg-body.md")[1];
    expect(liveBody?.textContent).toBe("partial");

    act(() => {
      useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-live", delta: " answer" });
    });

    // Node yang sama, teks bertambah — bukan blok baru.
    const after = container.querySelectorAll(".zcode-msg-body.md")[1];
    expect(after).toBe(liveBody);
    await flushLiveMarkdown();
    expect(after?.textContent).toBe("partial answer");
  });

  it("keeps finished messages mounted across stream updates", async () => {
    seedConversation();
    const { container } = renderChatArea();

    const finished = container.querySelectorAll(".zcode-msg-body.md");
    const persistedNode = finished[0];

    act(() => {
      useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-live", delta: " more" });
      useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m-live", tool: "port_scan" });
    });

    const after = container.querySelectorAll(".zcode-msg-body.md");
    expect(after[0]).toBe(persistedNode);
    expect(container.textContent).toContain("earlier");
    await flushLiveMarkdown();
    expect(container.textContent).toContain("partial more");
  });

  it("shows the tool row once the model starts calling tools mid-stream", () => {
    seedConversation();
    const { container } = renderChatArea();

    act(() => {
      useChatStore.getState().applyToolEvent({
        convId: "conv-1",
        msgId: "m-live",
        tool: "port_scan",
        taskId: "task-1",
      });
    });

    expect(container.textContent).toContain("Port Scan");
  });

  it("stops rendering the live block when the turn ends", () => {
    seedConversation();
    const { container } = renderChatArea();
    expect(container.querySelector(".zcode-msg-body.md")).toBeTruthy();

    act(() => {
      useChatStore.setState({ streaming: false, turnSegments: [] });
    });

    // Tidak ada blok live tersisa; riwayat yang sudah selesai tetap ada.
    expect(container.querySelector(".zcode-msg-body.md")?.textContent).toContain("earlier");
    expect(container.textContent).not.toContain("partial");
  });
});
