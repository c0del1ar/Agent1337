import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, fireEvent } from "@testing-library/react";
import { ChatArea } from "../components/ChatArea";
import { ERROR_KIND_TITLES } from "../components/ChatErrorCard";
import { useChatStore } from "../stores/chatStore";
import type { ChatMessageRow } from "../lib/wails";

function msg(over: Partial<ChatMessageRow> & { id: string }): ChatMessageRow {
  return {
    conversationId: "c1",
    role: "user",
    content: "hello",
    createdAt: 1700000000,
    ...over,
  } as ChatMessageRow;
}

function resetStore(messages: ChatMessageRow[]) {
  useChatStore.setState({
    activeConvId: "c1",
    loadingConv: false,
    messages,
    streaming: false,
    streamingMsgId: null,
    turnTools: [],
    turnSegments: [],
    turnRetrying: null,
    turnThoughts: "",
    chatError: null,
    turnPartial: false,
    turnAwaitingGate: false,
    elicitations: [],
    asks: [],
    providerStatus: null,
    attachments: [],
    composerText: "",
    pendingWorkspaceId: null,
    queue: [],
  });
}

const TIMEOUT_TEXT =
  "llm: gagal setelah retry: llm: stream read: context deadline exceeded " +
  "(Client.Timeout or context cancellation while reading body)";
const EXPECTED_TIMEOUT_TEXT = TIMEOUT_TEXT.replace(
  /context deadline exceeded/gi,
  "the model provider did not respond in time",
);

describe("single error surface", () => {
  beforeEach(() =>
    resetStore([msg({ id: "m1", role: "user", content: "scan please" })]),
  );

  it("shows a turn failure exactly once, in the sticky panel", () => {
    act(() => {
      useChatStore.setState({
        chatError: {
          message: TIMEOUT_TEXT,
          kind: "network",
          canContinue: true,
        },
      });
    });
    const { container } = render(
      <ChatArea
        busy={false}
        onRetry={() => undefined}
        onContinue={() => undefined}
      />,
    );

    expect(container.querySelectorAll(".chat-error-card")).toHaveLength(1);
    expect(container.querySelectorAll(".chat-error-dock")).toHaveLength(1);
    // Judul dari kind backend, bukan tebakan dari teks pesan.
    expect(screen.getByText(ERROR_KIND_TITLES.network)).toBeInTheDocument();
    expect(screen.getByText(EXPECTED_TIMEOUT_TEXT)).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Continue where it stopped/i }),
    ).toBeInTheDocument();
  });

  it("hides the persisted system_error row that duplicates the active error", () => {
    act(() => {
      useChatStore.setState({
        messages: [
          msg({ id: "m1", role: "user", content: "scan please" }),
          msg({ id: "m2", role: "system_error", content: TIMEOUT_TEXT }),
        ],
        chatError: {
          message: TIMEOUT_TEXT,
          kind: "network",
          canContinue: true,
        },
      });
    });
    const { container } = render(
      <ChatArea
        busy={false}
        onRetry={() => undefined}
        onContinue={() => undefined}
      />,
    );

    expect(container.querySelectorAll(".chat-error-card")).toHaveLength(1);
    expect(screen.getAllByText(EXPECTED_TIMEOUT_TEXT)).toHaveLength(1);
  });

  it("keeps older, unrelated error rows visible as history", () => {
    const old = "llm: HTTP 500 dari provider";
    act(() => {
      useChatStore.setState({
        messages: [
          msg({ id: "m1", role: "user", content: "first" }),
          msg({ id: "m2", role: "system_error", content: old }),
          msg({ id: "m3", role: "user", content: "second" }),
        ],
        chatError: {
          message: TIMEOUT_TEXT,
          kind: "network",
          canContinue: true,
        },
      });
    });
    const { container } = render(
      <ChatArea
        busy={false}
        onRetry={() => undefined}
        onContinue={() => undefined}
      />,
    );

    expect(container.querySelectorAll(".chat-error-card")).toHaveLength(2);
    expect(screen.getByText(old)).toBeInTheDocument();
  });

  it("renders the sticky panel even when the conversation is empty", () => {
    act(() => {
      useChatStore.setState({
        messages: [],
        chatError: { message: "Gagal membuat percakapan", canContinue: false },
      });
    });
    const { container } = render(
      <ChatArea
        busy={false}
        onRetry={() => undefined}
        onContinue={() => undefined}
      />,
    );

    expect(container.querySelectorAll(".chat-error-dock")).toHaveLength(1);
    expect(screen.getByText("Gagal membuat percakapan")).toBeInTheDocument();
    // Tidak ada pesan user untuk diulang → tanpa tombol Retry.
    expect(
      screen.queryByRole("button", { name: /Retry last message/i }),
    ).not.toBeInTheDocument();
  });

  it("dismisses the panel and keeps the dismissed persisted row hidden", () => {
    act(() => {
      useChatStore.setState({
        messages: [
          msg({ id: "m1", role: "user", content: "scan please" }),
          msg({ id: "m2", role: "system_error", content: TIMEOUT_TEXT }),
        ],
        chatError: {
          message: TIMEOUT_TEXT,
          kind: "network",
          canContinue: true,
        },
      });
    });
    const { container } = render(
      <ChatArea
        busy={false}
        onRetry={() => undefined}
        onContinue={() => undefined}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: /Dismiss error/i }));

    expect(container.querySelectorAll(".chat-error-dock")).toHaveLength(0);
    // Dismiss menutup panel DAN tidak memindahkan error yang sama ke timeline.
    expect(container.querySelectorAll(".chat-error-card")).toHaveLength(0);
    expect(useChatStore.getState().chatError).toBeNull();
  });

  it("gives live and saved provider timeouts the same specific title", () => {
    const message = "The provider did not respond in time.";
    const onRetry = vi.fn();
    resetStore([msg({ id: "m1", content: "/reply Summarize my notes" })]);
    useChatStore.setState({
      chatError: { kind: "timeout", message, canContinue: false, userMessageId: "m1" },
    });
    render(<ChatArea busy={false} onRetry={onRetry} onContinue={() => undefined} />);

    expect(screen.getByRole("alert")).toHaveTextContent("Provider Timed Out");
    fireEvent.click(screen.getByRole("button", { name: "Retry this message" }));
    expect(onRetry).toHaveBeenCalledWith("m1");

    act(() => {
      useChatStore.setState({
        chatError: null,
        messages: [
          msg({ id: "m2", role: "system_error", errorKind: "timeout", content: message }),
        ],
      });
    });
    expect(screen.getByRole("group", { name: "Provider Timed Out" })).toHaveTextContent(message);
  });

  it("distinguishes a stopped turn from a provider failure and keeps retry available", () => {
    resetStore([msg({ id: "m1", submissionState: "interrupted" })]);
    useChatStore.setState({
      chatError: { kind: "stopped", message: "Turn stopped.", canContinue: false, userMessageId: "m1" },
    });
    render(<ChatArea busy={false} onRetry={() => undefined} onContinue={() => undefined} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Turn Stopped");
    expect(screen.queryByText(/Turn failed/i)).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry this message" })).toBeEnabled();
  });

  it("maps every backend error kind to a card title", () => {
    for (const kind of [
      "auth",
      "quota",
      "rate_limit",
      "timeout",
      "network",
      "interrupted",
      "stopped",
      "provider",
      "unknown",
    ]) {
      expect(ERROR_KIND_TITLES[kind]).toBeTruthy();
    }
    // Judul unik: dua jenis error berbeda tidak boleh tampil sama.
    expect(new Set(Object.values(ERROR_KIND_TITLES)).size).toBe(
      Object.keys(ERROR_KIND_TITLES).length,
    );
  });
});
