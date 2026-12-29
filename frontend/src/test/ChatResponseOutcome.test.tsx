import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { ChatArea } from "../components/ChatArea";
import type { ChatMessageRow } from "../lib/wails";
import { useChatStore } from "../stores/chatStore";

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

beforeEach(() => useChatStore.getState().reset());

describe("saved chat outcomes", () => {
  it("shows older turn limits after reopening without offering to continue them", () => {
    mountConversation([
      response("capped", "iteration_cap", { content: "Old review draft" }),
      response("success", "complete", { content: "The updated notes are ready." }),
    ]);
    expect(screen.getByText("Iteration limit reached")).toBeInTheDocument();
    expect(screen.getByText("The partial response is saved below.")).toBeInTheDocument();
    expect(screen.getByText("Old review draft")).toBeInTheDocument();
    expect(screen.getByText("The updated notes are ready.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
  });

  it("distinguishes recorded results from background task acknowledgements", () => {
    mountConversation([response("capped", "iteration_cap", {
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
      response("older", "iteration_cap", { runId: "old" }),
      response("current", "iteration_cap", { runId: "current" }),
      { id: "queued", conversationId: "notes", role: "user", content: "Follow-up", submissionState: "queued", createdAt: 2 },
    ]);
    act(() => useChatStore.setState({ turnCapped: true, cappedRunId: "current" }));
    const current = container.querySelector<HTMLElement>('[data-nav-anchor="current"]')!;
    const older = container.querySelector<HTMLElement>('[data-nav-anchor="older"]')!;
    expect(within(older).queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Continue" })).toHaveLength(1);
    expect(within(current).getByText("Iteration limit reached")).toBeInTheDocument();
    expect(onContinue).not.toHaveBeenCalled();
    fireEvent.click(within(current).getByRole("button", { name: "Continue" }));
    expect(onContinue).toHaveBeenCalledOnce();

    act(() => useChatStore.getState().beginTurn("notes"));
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
    expect(screen.getAllByText("Iteration limit reached")).toHaveLength(2);
  });

  it("keeps output limits, interruption, and failed replies distinct in history", () => {
    mountConversation([
      response("model-limit", "output_limit"),
      response("interrupt", "interrupted"),
      response("provider", "provider_error"),
      response("empty", "incomplete_reply", { content: "" }),
    ]);
    expect(screen.getByText("Model output limit reached")).toBeInTheDocument();
    expect(screen.getByText("Response interrupted")).toBeInTheDocument();
    expect(screen.getByText("Provider error interrupted the response")).toBeInTheDocument();
    expect(screen.getByText("No complete text reply")).toBeInTheDocument();
    expect(screen.queryByText("Iteration limit reached")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Continue" })).not.toBeInTheDocument();
  });
});
