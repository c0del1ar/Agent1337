import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ChatArea } from "../components/ChatArea";
import type { ChatMessageRow } from "../lib/wails";
import * as wails from "../lib/wails";
import { useChatStore } from "../stores/chatStore";
import { resetLiveLogs } from "../stores/taskStore";

function response(id: string, responseState: ChatMessageRow["responseState"], other: Partial<ChatMessageRow> = {}): ChatMessageRow {
  return { id, responseState, conversationId: "notes", role: "assistant", content: "Review draft", createdAt: 1, ...other };
}

function mountConversation(messages: ChatMessageRow[], onContinue = vi.fn()) {
  useChatStore.getState().setActive({
    id: "notes", title: "Workshop notes", createdAt: 1, updatedAt: 1, messages,
  });
  const view = render(<ChatArea busy={false} onRetry={vi.fn()} onContinue={onContinue} />);
  return { ...view, onContinue };
}

beforeEach(() => useChatStore.setState(useChatStore.getInitialState(), true));
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function mockClipboard() {
  const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", Object.create(navigator, { clipboard: { value: { writeText } } }));
  return writeText;
}

describe("saved chat outcomes", () => {
  it("pauses outer following while the keyboard reader is inside tool output", () => {
    resetLiveLogs("workshop-focus", [{ seq: 1, ts: 1, level: "info", msg: "Notes" }]);
    const { container } = mountConversation([response("reading", "complete", {
      toolCalls: [{ id: "read", name: "read_file" }],
      toolResults: [{ id: "read", status: "completed", taskId: "workshop-focus" }],
    })]);
    const transcript = container.querySelector(".chat-scroll")!;
    Object.defineProperties(transcript, {
      scrollHeight: { value: 1200 },
      clientHeight: { value: 180 },
    });
    fireEvent.click(screen.getByRole("button", { name: /Work · 1 step/ }));
    fireEvent.click(screen.getByRole("button", { name: /Task Read File/ }));
    const output = screen.getByRole("region", { name: "Tool output" });
    act(() => output.focus());
    fireEvent.keyDown(output, { key: "End" });
    const jump = screen.getByRole("button", { name: "Jump to latest messages" });
    expect(output).toHaveFocus();
    fireEvent.click(jump);
    expect(transcript.scrollTop).toBe(1020);
  });

  it("copies the saved work separately from the answer and retries failed clipboard writes", async () => {
    const writeText = mockClipboard().mockRejectedValueOnce(new Error("Clipboard unavailable"));
    const { container } = mountConversation([response("logged", "complete", {
      content: "The final answer.", reasoning: "Hidden reasoning",
      toolCalls: [{ id: "read", name: "read_file", leadText: "Reading the workshop notes.", args: { file: "private.txt" } }],
      toolResults: [{ id: "read", status: "failed", error: "Private diagnostic" }],
    })]);
    const work = container.querySelector(".chat-work")!;
    const disclosure = screen.getByRole("button", { name: /Work · 1 step/, expanded: false });
    fireEvent.click(disclosure);
    expect(disclosure).toHaveAttribute("aria-expanded", "true");
    const copy = within(work as HTMLElement).getByRole("button", { name: "Copy work log" });
    const status = within(work as HTMLElement).getByRole("status");
    copy.focus();
    fireEvent.click(copy);
    await screen.findByText("Could not copy the work log. Try again.");
    expect(copy).toHaveFocus();
    expect(copy).toHaveAccessibleDescription("Could not copy the work log. Try again.");
    fireEvent.click(copy);
    await screen.findByText("Work log copied");
    expect(status).toHaveTextContent("Work log copied");
    expect(copy).toHaveAccessibleDescription("Work log copied");
    expect(writeText).toHaveBeenLastCalledWith("Work log\n\nReading the workshop notes.\n\nRead File · Failed");

    fireEvent.click(screen.getByRole("button", { name: "Copy response" }));
    await waitFor(() => expect(writeText).toHaveBeenLastCalledWith("The final answer."));
  });

  it("reports failed message and response copies, then retries the correct text", async () => {
    const write = mockClipboard();
    mountConversation([
      { id: "prompt", role: "user", conversationId: "notes", content: "Review this.", createdAt: 1 },
      response("answer", "complete", { content: "Reviewed." }),
    ]);
    for (const [name, text] of [["Copy user message", "Review this."], ["Copy response", "Reviewed."]]) {
      const button = screen.getByRole("button", { name });
      button.focus();
      write.mockRejectedValueOnce(new Error("local clipboard error"));
      fireEvent.click(button);
      expect(await screen.findByText("Copy failed. Try again.")).toBeVisible();
      expect(button).toHaveAccessibleDescription("Copy failed. Try again.");
      expect(button).toHaveFocus();
      fireEvent.click(button);
      await waitFor(() => expect(screen.queryByText("Copy failed. Try again.")).toBeNull());
      expect(write).toHaveBeenLastCalledWith(text);
    }
    expect(await screen.findByText("Response copied")).toBeInTheDocument();
  });

  it("copies only the live work snapshot when the answer is still streaming", async () => {
    const writeText = mockClipboard();
    mountConversation([]);
    act(() => useChatStore.setState({ streaming: true, streamingMsgId: "live", turnThoughts: "Hidden reasoning",
      turnSegments: [
        { kind: "text", text: "Reading the workshop notes." },
        { kind: "tool", tool: "read_file", status: "running", args: { file: "private.txt" } },
        { kind: "text", text: "Draft answer" },
      ],
    }));
    const work = screen.getByRole("button", { name: "Work", expanded: true });
    fireEvent.click(work);
    expect(work).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(work);
    fireEvent.click(screen.getByRole("button", { name: "Copy work log" }));
    await screen.findByText("Work log copied");
    expect(writeText).toHaveBeenCalledWith("Work log\n\nReading the workshop notes.\n\nRead File · Running");
  });

  it("shows older partial responses after reopening without offering to continue them", () => {
    mountConversation([
      response("capped", "partial", { content: "Old review draft" }),
      response("success", "complete", { content: "The updated notes are ready." }),
    ]);
    expect(screen.getByText("Response ended early")).toBeInTheDocument();
    expect(screen.getByText("The partial response is saved below.")).toBeInTheDocument();
    expect(screen.getByText("Old review draft")).toBeInTheDocument();
    expect(screen.getByText("The updated notes are ready.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
  });

  it("distinguishes recorded results from background task acknowledgements", () => {
    mountConversation([response("capped", "partial", {
      content: "",
      toolResults: [
        { id: "one", status: "ok", summary: { status: "completed" } },
        { id: "two", status: "ok", taskId: "task-accept" },
        { id: "three", status: "ok", taskId: "task-error", summary: { status: "failed" } },
        { id: "four", status: "pending_confirmation" },
        { id: "five", status: "rejected" },
        { id: "six", status: "ok" },
      ],
    })]);
    expect(screen.getByText(/Recorded work/)).toHaveTextContent(
      "2 completed · 2 ended with issues · 1 awaiting approval · 1 without a confirmed result",
    );
    expect(screen.getByText("No final answer was saved for this turn.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Copy response" })).not.toBeInTheDocument();
  });

  it("attaches the existing Continue action to the active saved response once", () => {
    const { container, onContinue } = mountConversation([
      response("older", "partial", { runId: "old" }),
      response("current", "partial", { runId: "current" }),
      { id: "queued", conversationId: "notes", role: "user", content: "Follow-up", submissionState: "queued", createdAt: 2 },
    ]);
    act(() => useChatStore.setState({ turnPartial: "partial", partialRunId: "current" }));
    const current = container.querySelector<HTMLElement>('[data-nav-anchor="current"]')!;
    const older = container.querySelector<HTMLElement>('[data-nav-anchor="older"]')!;
    expect(within(older).queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Continue" })).toHaveLength(1);
    expect(within(current).getByText("Response ended early")).toBeInTheDocument();
    expect(onContinue).not.toHaveBeenCalled();
    fireEvent.click(within(current).getByRole("button", { name: "Continue" }));
    expect(onContinue).toHaveBeenCalledOnce();

    act(() => useChatStore.getState().beginTurn("notes"));
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
    expect(screen.getAllByText("Response ended early")).toHaveLength(2);
  });

  it("keeps output limits, interruption, and failed replies distinct in history", () => {
    mountConversation([
      response("model-limit", "output_limit"),
      response("interrupt", "interrupted"),
      response("provider", "provider_error"),
      response("empty", "incomplete_reply", { content: "" }),
      response("no-progress", "no_progress", { content: "" }),
    ]);
    expect(screen.getByText("Model output limit reached")).toBeInTheDocument();
    expect(screen.getByText("Response interrupted")).toBeInTheDocument();
    expect(screen.getByText("Provider error interrupted the response")).toBeInTheDocument();
    expect(screen.getByText("No complete text reply")).toBeInTheDocument();
    expect(screen.queryByText("Response ended early")).not.toBeInTheDocument();
    expect(screen.getByText("No answer received")).toBeInTheDocument();
    expect(screen.queryByText("Iteration limit reached")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
  });

  it("keeps a context-budget stop attached to the same run after reopening with a queued prompt", async () => {
    const { onContinue } = mountConversation([]);
    vi.spyOn(wails, "conversationGet").mockResolvedValue({
      id: "notes", title: "Workshop notes", createdAt: 1, updatedAt: 2,
      messages: [
        response("context", "context_limit", { runId: "limited", content: "",
          toolResults: [{ id: "read", status: "ok" }],
        }),
        { id: "next", role: "user", conversationId: "notes", content: "Next", submissionState: "queued", createdAt: 2 },
      ],
    });
    await act(() => useChatStore.getState().applyDone({
      convId: "notes", runId: "limited", msgId: "context", reason: "context_limit",
    }));
    expect(useChatStore.getState().partialRunId).toBe("limited");
    expect(screen.getAllByRole("button", { name: "Continue" })).toHaveLength(1);
    act(() => useChatStore.getState().reset());
    await act(() => useChatStore.getState().openConversation("notes"));
    expect(useChatStore.getState().partialRunId).toBe("limited");
    expect(screen.getByText("Context budget reached")).toBeInTheDocument();
    expect(screen.getByText(/next request would have exceeded/)).toBeInTheDocument();
    expect(screen.getByText(/Recorded work/)).toHaveTextContent("1 completed");
    expect(screen.queryByText("Iteration limit reached")).not.toBeInTheDocument();
    expect(onContinue).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    expect(onContinue).toHaveBeenCalledOnce();
  });
});
