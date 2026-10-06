import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { AgentTree } from "../components/AgentTree";
import { useAgentStore } from "../stores/agentStore";
import * as wails from "../lib/wails";

describe("AgentTree (Multi-Agent DAG)", () => {
  beforeEach(() => {
    useAgentStore.getState().clear();
    vi.restoreAllMocks();
  });

  it("renders null when there are no agents", () => {
    const { container } = render(<AgentTree />);
    expect(container.firstChild).toBeNull();
  });

  it("renders orchestrator and child worker hierarchy", () => {
    act(() => {
      useAgentStore.setState({
        agents: {
          "orch-1": {
            id: "orch-1",
            conversationId: "conv-1",
            role: "orchestrator",
            objective: "Coordinate port scan and reconnaissance",
            status: "running",
            createdAt: 1000,
          },
          "w-1": {
            id: "w-1",
            conversationId: "conv-1",
            parentId: "orch-1",
            role: "worker",
            objective: "Perform TCP SYN probe",
            status: "done",
            createdAt: 1005,
            finishedAt: 1015,
            result: "Discovered ports 80, 443 open",
          },
        },
        order: ["orch-1", "w-1"],
        convId: "conv-1",
      });
    });

    render(<AgentTree />);

    // Check title and active counter
    expect(screen.getByText("Multi-Agent DAG")).toBeInTheDocument();
    expect(screen.getByText(/1 active/i)).toBeInTheDocument();

    // Check role badges
    expect(screen.getByText(/Orchestrator/i)).toBeInTheDocument();
    expect(screen.getByText(/🤖 worker/i)).toBeInTheDocument();

    // Check objectives
    expect(screen.getByText("Coordinate port scan and reconnaissance")).toBeInTheDocument();
    expect(screen.getByText("Perform TCP SYN probe")).toBeInTheDocument();

    // Check status pills
    expect(screen.getByText("Running")).toBeInTheDocument();
    expect(screen.getByText("Done")).toBeInTheDocument();
  });

  it("expands inspection drawer on card click", () => {
    act(() => {
      useAgentStore.setState({
        agents: {
          "orch-1": {
            id: "orch-1",
            conversationId: "conv-1",
            role: "orchestrator",
            objective: "Coordinate port scan and reconnaissance",
            status: "done",
            createdAt: 1000,
            finishedAt: 1020,
            result: "Summary of scan results",
          },
        },
        order: ["orch-1"],
        convId: "conv-1",
      });
    });

    render(<AgentTree />);

    const card = screen.getByLabelText(/Agent orchestrator orch-1/i);
    expect(card).toBeInTheDocument();

    // Drawer is closed initially
    expect(screen.queryByText("Execution Result")).not.toBeInTheDocument();

    // Click card to open drawer
    fireEvent.click(card);
    expect(screen.getByText("Execution Result")).toBeInTheDocument();
    expect(screen.getByText("Summary of scan results")).toBeInTheDocument();
  });

  it("calls agentCancel when cancel button is clicked", async () => {
    const cancelSpy = vi.spyOn(wails, "agentCancel").mockResolvedValueOnce();

    act(() => {
      useAgentStore.setState({
        agents: {
          "orch-1": {
            id: "orch-1",
            conversationId: "conv-1",
            role: "orchestrator",
            objective: "Active security task",
            status: "running",
            createdAt: 1000,
          },
        },
        order: ["orch-1"],
        convId: "conv-1",
      });
    });

    render(<AgentTree />);

    const cancelBtn = screen.getByLabelText("Cancel agent orch-1");
    expect(cancelBtn).toBeInTheDocument();

    await act(async () => {
      fireEvent.click(cancelBtn);
    });
    expect(cancelSpy).toHaveBeenCalledWith("orch-1");
  });
});
