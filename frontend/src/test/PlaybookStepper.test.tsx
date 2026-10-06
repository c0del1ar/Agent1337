import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { PlaybookStepper } from "../components/PlaybookStepper";
import { usePlaybookStore } from "../stores/playbookStore";
import { useChatStore } from "../stores/chatStore";

describe("PlaybookStepper", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    usePlaybookStore.setState({ activeRuns: {}, stepHistory: {} });
    vi.restoreAllMocks();
  });

  it("renders null when there is no active run", () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    const { container } = render(<PlaybookStepper />);
    expect(container.firstChild).toBeNull();
  });

  it("renders active step progress, title, and linked task button", () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    act(() => {
      usePlaybookStore.getState().applyStepEvent({
        playbookId: "pb-1",
        name: "Full Web Recon",
        convId: "conv-1",
        step: 2,
        total: 4,
        status: "running",
        taskId: "task-abc12345",
      });
    });

    const onOpenTask = vi.fn();
    render(<PlaybookStepper onOpenTask={onOpenTask} />);

    expect(screen.getByText("Full Web Recon")).toBeInTheDocument();
    expect(screen.getByText("Step 2/4")).toBeInTheDocument();
    expect(screen.getByText("running")).toBeInTheDocument();

    const taskBtn = screen.getByText("Task #task-a");
    expect(taskBtn).toBeInTheDocument();

    fireEvent.click(taskBtn);
    expect(onOpenTask).toHaveBeenCalledWith("task-abc12345");
  });

  it("allows dismissing completed runs", () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    act(() => {
      usePlaybookStore.getState().applyStepEvent({
        playbookId: "pb-1",
        name: "Host Discovery",
        convId: "conv-1",
        step: 3,
        total: 3,
        status: "done",
      });
    });

    const { container } = render(<PlaybookStepper />);
    expect(screen.getByText("done")).toBeInTheDocument();

    const dismissBtn = screen.getByLabelText("Dismiss playbook stepper");
    expect(dismissBtn).toBeInTheDocument();

    fireEvent.click(dismissBtn);
    expect(container.firstChild).toBeNull();
  });
});
