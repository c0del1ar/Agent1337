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
    tasks: 1,
    failed: 0,
    running: 0,
    targets: 2,
    openPorts: 0,
    rows: 3,
    findings: 3,
    severity: { high: 3 },
    topTargets: [{ target: "example.com", open: 0, findings: 3 }],
    firstAt: 100,
    lastAt: 200,
    ...over,
  };
}

describe("Vertical Slice: Template Scan End-to-End Lifecycle (ticket #70)", () => {
  beforeEach(() => {
    act(() => {
      useChatStore.getState().reset();
      useTaskStore.setState({ tasks: {}, order: [] });
    });
    vi.restoreAllMocks();
  });

  it("completes the template scan workflow across Idle -> Running -> Completed states", async () => {
    // ==========================================
    // 1. STATE 01 · IDLE (Mission Setup)
    // ==========================================
    const onOpenTask = vi.fn();

    const { rerender } = render(
      React.createElement("div", { className: "workbench-canvas" }, [
        React.createElement(EmptyState, { key: "main-idle" }),
        React.createElement(TaskSidebar, { key: "side-idle", embedded: true, onOpenTask }),
      ])
    );

    // Operator enters a target and clicks the "Template Scan" intent tile.
    const targetInput = screen.getByLabelText("Assessment Target") as HTMLInputElement;
    fireEvent.change(targetInput, { target: { value: "example.com" } });

    const tile = screen.getByText("Template Scan");
    fireEvent.click(tile);

    const composerText = useChatStore.getState().composerText;
    expect(composerText).toContain("example.com");
    expect(composerText.toLowerCase()).toContain("template scan");

    // ==========================================
    // 2. STATE 02 · RUNNING (Live Execution Stream)
    // ==========================================
    const convId = "conv-template-slice";
    act(() => {
      useChatStore.setState({ activeConvId: convId });
    });

    const scanTask: TaskDTO = {
      id: "task-template-scan",
      tool: "template_scan",
      toolVersion: "0.1",
      status: "running",
      workdir: "/tmp",
      createdAt: 100,
      counters: { matches: 1 },
      done: 1,
      total: 4,
      params: { targets: "example.com" },
      conversationId: convId,
    };

    act(() => {
      useTaskStore.setState({
        tasks: { [scanTask.id]: scanTask },
        order: [scanTask.id],
      });
    });

    rerender(
      React.createElement("div", { className: "workbench-canvas" }, [
        React.createElement(TaskSidebar, { key: "side-running", embedded: true, onOpenTask }),
      ])
    );

    // Side Tile: running template_scan card with the pretty tool name
    // and live progress (mirrors Surface Discovery's "128/256").
    expect(screen.getByText("Template Scan")).toBeTruthy();
    expect(screen.getByText("1/4")).toBeTruthy();

    // ==========================================
    // 3. STATE 03 · COMPLETED (Assessment Results)
    // ==========================================
    const done: TaskDTO = {
      ...scanTask,
      status: "completed",
      counters: { targets: 2, matches: 3, findings: 3, omitted: 1 },
    };

    act(() => {
      useTaskStore.setState({
        tasks: { [scanTask.id]: done },
        order: [scanTask.id],
      });
    });

    vi.spyOn(wails, "engagementSummary").mockResolvedValue(mockSummary());
    const exportSpy = vi.spyOn(wails, "conversationExportReport").mockResolvedValue("/tmp/report.html");

    rerender(
      React.createElement("div", { className: "workbench-canvas" }, [
        React.createElement(AssessmentSummaryCard, { key: "summary-done", conversationId: convId }),
        React.createElement(TaskSidebar, { key: "side-done", embedded: true, onOpenTask }),
      ])
    );

    await waitFor(() => {
      expect(screen.getByText("Assessment Completed")).toBeTruthy();
    });
    expect(screen.getAllByText("Findings").length).toBeGreaterThan(0);

    // Findings tab opens the engagement tile showing the scan's finding
    // count (mockSummary: findings 3, all high).
    fireEvent.click(screen.getByRole("tab", { name: "Findings" }));
    expect(screen.getByRole("tab", { name: "Findings" }).getAttribute("aria-selected")).toBe("true");
    expect(screen.getAllByText("3").length).toBeGreaterThan(0);

    // Report export wired for the completed scan.
    const exportBtn = screen.getByTitle("Export markdown report for this assessment");
    fireEvent.click(exportBtn);
    expect(exportSpy).toHaveBeenCalledWith(convId);

    // Side Tile still exposes the tasks surface for the scan's evidence.
    expect(screen.getByRole("tab", { name: /Tasks/ })).toBeTruthy();
  });
});
