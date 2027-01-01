import { describe, it, expect, vi } from "vitest";
import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { ChatErrorCard } from "../components/ChatErrorCard";
import { ZCodeToolRow } from "../components/ChatArea";

describe("ChatErrorCard (Actionable Error Diagnostic)", () => {
  it("auto-detects provider error category and allows copying error", async () => {
    const writeTextMock = vi.fn().mockResolvedValue(undefined);
    Object.assign(navigator, {
      clipboard: {
        writeText: writeTextMock,
      },
    });

    render(
      <ChatErrorCard message="Rate limit exceeded: 429 Too Many Requests from OpenAI provider model" />
    );

    expect(screen.getByText("Provider API Error")).toBeInTheDocument();
    expect(
      screen.getByText(/Rate limit exceeded: 429 Too Many Requests/i)
    ).toBeInTheDocument();

    const copyBtn = screen.getByRole("button", { name: /Copy error message/i });
    expect(copyBtn).toBeInTheDocument();

    await act(async () => {
      fireEvent.click(copyBtn);
    });
    expect(writeTextMock).toHaveBeenCalledWith(
      "Rate limit exceeded: 429 Too Many Requests from OpenAI provider model"
    );
  });

  it("renders retry button and calls onRetry callback when clicked", () => {
    const retryMock = vi.fn();
    render(
      <ChatErrorCard
        title="Delivery Failed"
        message="WebSocket disconnected abruptly"
        onRetry={retryMock}
        retryLabel="Retry message"
      />
    );

    expect(screen.getByText("Delivery Failed")).toBeInTheDocument();
    const retryBtn = screen.getByRole("button", { name: /Retry message/i });
    expect(retryBtn).toBeInTheDocument();

    fireEvent.click(retryBtn);
    expect(retryMock).toHaveBeenCalledTimes(1);
  });
});

describe("ZCodeToolRow Pipeline Mode", () => {
  it("renders pipeline step badge and timeline class when in pipeline mode", () => {
    const call = { id: "call-1", name: "tcp_ping", args: { target: "192.168.1.1" } };
    const result = { id: "res-1", status: "completed" };

    const { container } = render(
      <ZCodeToolRow
        call={call}
        result={result}
        isPipeline={true}
        stepIndex={2}
        isLastStep={false}
      />
    );

    const row = container.querySelector(".zcode-tool--pipeline");
    expect(row).toBeInTheDocument();

    const stepBadge = container.querySelector(".zcode-pipeline-step-badge");
    expect(stepBadge).toBeInTheDocument();
    expect(stepBadge?.textContent).toBe("2");
    expect(stepBadge).toHaveClass("badge--done");
  });
});

describe("ZCodeToolRow Approval Non-Stuck Gate Lifecycle", () => {
  it("removes Allow/Deny buttons and transitions status when approved from task menu", async () => {
    const { useTaskStore } = await import("../stores/taskStore");
    const taskId = "task-gate-1";

    // Seed task in store as pending_confirmation
    act(() => {
      useTaskStore.getState().applyCreated({
        id: taskId,
        tool: "shell_run",
        toolVersion: "1.0",
        status: "pending_confirmation",
        workdir: "/tmp",
        createdAt: 1000,
        counters: {},
        params: { command: "rm -rf /tmp/test" },
      });
    });

    const call = { id: "call-gate", name: "shell_run", args: { command: "rm -rf /tmp/test" } };
    const result = { id: "res-gate", status: "pending_confirmation", taskId };

    const { container, rerender } = render(<ZCodeToolRow call={call} result={result} />);

    // Initially should show Needs approval and Allow / Deny buttons
    expect(screen.getByText("Needs approval")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Allow" })).toBeInTheDocument();
    const allow = screen.getByRole("button", { name: "Allow" });
    const deny = screen.getByRole("button", { name: "Deny" });
    expect(container.querySelector(".chat-gate-approval")).toContainElement(allow);
    expect(container.querySelector(".chat-gate-approval")).toContainElement(deny);
    expect(container.querySelector(".zcode-tool-header")).not.toContainElement(allow);

    // User approves the task from the task menu!
    act(() => {
      useTaskStore.getState().applyGateDecision({ taskId, decision: "approved" });
    });

    rerender(<ZCodeToolRow call={call} result={result} />);

    // Allow and Deny buttons MUST NOT be displayed anymore!
    expect(screen.queryByRole("button", { name: "Allow" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Deny" })).not.toBeInTheDocument();
    expect(screen.queryByText("Needs approval")).not.toBeInTheDocument();

    // Status tag should reflect queued / approved
    expect(screen.getByText("Approved · Queued")).toBeInTheDocument();

    // Task transitions to running, then completed
    act(() => {
      useTaskStore.getState().applyStatus({ taskId, status: "completed" });
    });

    rerender(<ZCodeToolRow call={call} result={result} />);

    // Done state
    expect(screen.getByText("Completed")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Allow" })).not.toBeInTheDocument();
  });
});
