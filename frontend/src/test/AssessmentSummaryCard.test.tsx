import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, act, screen, waitFor } from "@testing-library/react";
import { AssessmentSummaryCard } from "../components/chat/AssessmentSummaryCard";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { EngagementSummary } from "../lib/wails";

function mockSummary(over: Partial<EngagementSummary> = {}): EngagementSummary {
  return {
    tasks: 3,
    failed: 0,
    running: 0,
    targets: 4,
    openPorts: 8,
    rows: 24,
    findings: 2,
    severity: { high: 1, medium: 1 },
    topTargets: [
      { target: "192.168.1.10", open: 3, findings: 1 },
      { target: "192.168.1.25", open: 5, findings: 1 },
    ],
    firstAt: 100,
    lastAt: 200,
    ...over,
  };
}

describe("AssessmentSummaryCard: State 03 Completed (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4)", () => {
  beforeEach(() => {
    act(() => {
      useTaskStore.setState({ tasks: {}, order: [] });
    });
    vi.restoreAllMocks();
  });

  it("does not render when there are no tasks in the conversation", () => {
    vi.spyOn(wails, "engagementSummary").mockResolvedValue(mockSummary());
    const { container } = render(React.createElement(AssessmentSummaryCard, { conversationId: "c1" }));
    expect(container.firstChild).toBeNull();
  });

  it("does not render while a task is still running (State 02)", () => {
    act(() => {
      useTaskStore.setState({
        tasks: {
          t1: {
            id: "t1",
            tool: "port_scan",
            toolVersion: "1",
            status: "running",
            workdir: "/tmp",
            createdAt: 1,
            counters: {},
            params: {},
            conversationId: "c1",
          },
        },
        order: ["t1"],
      });
    });

    vi.spyOn(wails, "engagementSummary").mockResolvedValue(mockSummary({ running: 1 }));
    const { container } = render(React.createElement(AssessmentSummaryCard, { conversationId: "c1" }));
    expect(container.firstChild).toBeNull();
  });

  it("renders assessment summary outcome when all tasks have completed", async () => {
    act(() => {
      useTaskStore.setState({
        tasks: {
          t1: {
            id: "t1",
            tool: "port_scan",
            toolVersion: "1",
            status: "completed",
            workdir: "/tmp",
            createdAt: 1,
            counters: {},
            params: {},
            conversationId: "c1",
          },
        },
        order: ["t1"],
      });
    });

    vi.spyOn(wails, "engagementSummary").mockResolvedValue(mockSummary());
    render(React.createElement(AssessmentSummaryCard, { conversationId: "c1" }));

    await waitFor(() => {
      expect(screen.getByText("Assessment Completed")).toBeTruthy();
    });

    expect(screen.getByText("Hosts Mapped")).toBeTruthy();
    expect(screen.getByText("Open Ports")).toBeTruthy();
    expect(screen.getByText("Findings")).toBeTruthy();
    expect(screen.getByText("Total Tasks")).toBeTruthy();
  });

  it("triggers report export when Export Markdown Report is clicked", async () => {
    act(() => {
      useTaskStore.setState({
        tasks: {
          t1: {
            id: "t1",
            tool: "port_scan",
            toolVersion: "1",
            status: "completed",
            workdir: "/tmp",
            createdAt: 1,
            counters: {},
            params: {},
            conversationId: "c1",
          },
        },
        order: ["t1"],
      });
    });

    const exportSpy = vi.spyOn(wails, "conversationExportReport").mockResolvedValue("/tmp/report.md");
    vi.spyOn(wails, "engagementSummary").mockResolvedValue(mockSummary());

    render(React.createElement(AssessmentSummaryCard, { conversationId: "c1" }));

    await waitFor(() => {
      expect(screen.getByText("Export Markdown Report")).toBeTruthy();
    });

    const exportBtn = screen.getByTitle("Export markdown report for this assessment");
    fireEvent.click(exportBtn);

    expect(exportSpy).toHaveBeenCalledWith("c1");
  });
});
