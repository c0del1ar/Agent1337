import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, act, waitFor } from "@testing-library/react";
import { EmptyState } from "../components/chat/EmptyState";
import { TaskSidebar } from "../components/TaskSidebar";
import { AssessmentSummaryCard } from "../components/chat/AssessmentSummaryCard";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { EngagementSummary, TaskDTO } from "../lib/wails";

function mockSummary(over: Partial<EngagementSummary> = {}): EngagementSummary {
  return {
    tasks: 2,
    failed: 0,
    running: 0,
    targets: 4,
    openPorts: 8,
    rows: 16,
    findings: 2,
    severity: { high: 1, medium: 1 },
    topTargets: [
      { target: "10.0.0.10", open: 5, findings: 1 },
      { target: "10.0.0.22", open: 3, findings: 1 },
    ],
    firstAt: 100,
    lastAt: 200,
    ...over,
  };
}

describe("Vertical Slice: Surface Discovery End-to-End Lifecycle (PLAN.md Phase 6)", () => {
  beforeEach(() => {
    act(() => {
      useChatStore.getState().reset();
      useTaskStore.setState({ tasks: {}, order: [] });
    });
    vi.restoreAllMocks();
  });

  it("completes full Surface Discovery workflow across Idle -> Running -> Completed states", async () => {
    // ==========================================
    // 1. STATE 01 · IDLE (Mission Setup)
    // ==========================================
    const onOpenTask = vi.fn();

    // Render Idle components
    const { rerender } = render(
      React.createElement("div", { className: "workbench-canvas" }, [
        React.createElement(EmptyState, { key: "main-idle" }),
        React.createElement(TaskSidebar, { key: "side-idle", embedded: true, onOpenTask }),
      ])
    );

    // Main Tile: New Mission title, target input, posture bar
    expect(screen.getByText("New Mission")).toBeTruthy();
    expect(screen.getByText(/AGENT1337 · Tactical Investigation Compositor/)).toBeTruthy();
    expect(screen.getAllByText("Scope enforced").length).toBeGreaterThan(0);

    // Side Tile: Shows real Workspace Context posture, zero fake charts
    expect(screen.getByText("Workspace Context")).toBeTruthy();
    expect(screen.getByText("SQLite Ready")).toBeTruthy();

    // Operator enters a specific target CIDR
    const targetInput = screen.getByLabelText("Target Scope") as HTMLInputElement;
    fireEvent.change(targetInput, { target: { value: "10.0.0.0/24" } });

    // Operator clicks "Host Discovery" workflow tile
    const hostDiscoveryTile = screen.getByText("Host Discovery");
    fireEvent.click(hostDiscoveryTile);

    // Verify composer received structured intent with specified target
    const composerText = useChatStore.getState().composerText;
    expect(composerText).toContain("10.0.0.0/24");
    expect(composerText).toContain("Discover live hosts");

    // ==========================================
    // 2. STATE 02 · RUNNING (Live Execution Stream)
    // ==========================================
    const convId = "conv-surface-slice";
    act(() => {
      useChatStore.setState({ activeConvId: convId });
    });

    const task1: TaskDTO = {
      id: "task-hosts",
      tool: "discover_hosts",
      toolVersion: "1.0",
      status: "running",
      workdir: "/tmp",
      createdAt: 100,
      counters: { live: 4 },
      done: 128,
      total: 256,
      params: { targets: "10.0.0.0/24" },
      conversationId: convId,
    };

    const task2: TaskDTO = {
      id: "task-ports",
      tool: "port_scan",
      toolVersion: "1.0",
      status: "queued",
      workdir: "/tmp",
      createdAt: 105,
      counters: {},
      params: { targets: "10.0.0.10, 10.0.0.22" },
      conversationId: convId,
    };

    act(() => {
      useTaskStore.setState({
        tasks: { [task1.id]: task1, [task2.id]: task2 },
        order: [task1.id, task2.id],
      });
    });

    // Re-render into Running state
    rerender(
      React.createElement("div", { className: "workbench-canvas" }, [
        React.createElement(AssessmentSummaryCard, { key: "summary", conversationId: convId }),
        React.createElement(TaskSidebar, { key: "side-running", embedded: true, onOpenTask }),
      ])
    );

    // Side Tile: Automatically switches into adaptive tabs
    const tasksTab = screen.getByRole("tab", { name: /Tasks/ });
    const surfaceTab = screen.getByRole("tab", { name: "Surface" });
    expect(tasksTab).toBeTruthy();
    expect(surfaceTab).toBeTruthy();
    expect(tasksTab.getAttribute("aria-selected")).toBe("true");

    // In State 02, AssessmentSummaryCard must NOT render while tasks are running
    expect(screen.queryByText("Assessment Completed")).toBeNull();

    // Side Tile renders running task cards with live progress
    expect(screen.getByText("128/256")).toBeTruthy();
    expect(screen.getByText("Discover Hosts")).toBeTruthy();

    // ==========================================
    // 3. STATE 03 · COMPLETED (Assessment Results)
    // ==========================================
    const completedTask1: TaskDTO = { ...task1, status: "completed" };
    const completedTask2: TaskDTO = { ...task2, status: "completed", counters: { open: 8 } };

    act(() => {
      useTaskStore.setState({
        tasks: { [task1.id]: completedTask1, [task2.id]: completedTask2 },
        order: [task1.id, task2.id],
      });
    });

    vi.spyOn(wails, "engagementSummary").mockResolvedValue(mockSummary());
    const exportSpy = vi.spyOn(wails, "conversationExportReport").mockResolvedValue("/tmp/report.md");

    // Re-render into Completed state
    rerender(
      React.createElement("div", { className: "workbench-canvas" }, [
        React.createElement(AssessmentSummaryCard, { key: "summary-done", conversationId: convId }),
        React.createElement(TaskSidebar, { key: "side-done", embedded: true, onOpenTask }),
      ])
    );

    // Main Tile: Assessment Summary Card mounts with real aggregate metrics
    await waitFor(() => {
      expect(screen.getByText("Assessment Completed")).toBeTruthy();
    });

    expect(screen.getByText("Hosts Mapped")).toBeTruthy();
    expect(screen.getByText("Open Ports")).toBeTruthy();
    expect(screen.getAllByText("Findings").length).toBeGreaterThan(0);

    // Operator clicks Export Markdown Report
    const exportBtn = screen.getByTitle("Export markdown report for this assessment");
    fireEvent.click(exportBtn);
    expect(exportSpy).toHaveBeenCalledWith(convId);

    // Side Tile: Operator switches to Surface tab to inspect mapped infrastructure
    fireEvent.click(screen.getByRole("tab", { name: "Surface" }));
    expect(screen.getByRole("tab", { name: "Surface" }).getAttribute("aria-selected")).toBe("true");
  });
});
