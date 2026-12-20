import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, waitFor, act } from "@testing-library/react";
import { SurfaceAssetsList, activeProjectId } from "../components/SurfaceAssetsList";
import { AssessmentSummaryCard } from "../components/chat/AssessmentSummaryCard";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { Asset, CoverageEntry, EngagementSummary } from "../lib/wails";

const sampleAssets: Asset[] = [
  {
    id: "as_1",
    projectId: "ws_1",
    kind: "host",
    value: "api.example.com",
    host: "api.example.com",
    tech: "nginx",
    firstSeen: 100,
    lastSeen: 200,
  },
  {
    id: "as_2",
    projectId: "ws_1",
    kind: "ip",
    value: "192.0.2.10",
    ip: "192.0.2.10",
    firstSeen: 100,
    lastSeen: 150,
  },
];

const sampleCoverage: CoverageEntry[] = [
  {
    id: "cv_1",
    projectId: "ws_1",
    asset: "api.example.com",
    technique: "sqli",
    status: "tested",
    createdAt: 100,
    updatedAt: 200,
  },
];

function mockSummary(over: Partial<EngagementSummary> = {}): EngagementSummary {
  return {
    tasks: 1,
    failed: 0,
    running: 0,
    targets: 4,
    openPorts: 8,
    rows: 16,
    findings: 2,
    severity: { high: 1, medium: 1 },
    topTargets: [],
    firstAt: 100,
    lastAt: 200,
    ...over,
  };
}

describe("SurfaceAssetsList: persisted asset graph + coverage ledger (P1 core-gaps)", () => {
  beforeEach(() => {
    act(() => {
      useChatStore.getState().reset();
      useTaskStore.setState({ tasks: {}, order: [] });
    });
    vi.restoreAllMocks();
  });

  it("derives project from active conversation workspace", () => {
    expect(
      activeProjectId({
        activeConvId: "c1",
        conversations: [{ id: "c1", workspaceId: "ws_1" }],
        pendingWorkspaceId: null,
      }),
    ).toBe("ws_1");
    expect(
      activeProjectId({
        activeConvId: null,
        conversations: [],
        pendingWorkspaceId: "ws_pending",
      }),
    ).toBe("ws_pending");
    expect(
      activeProjectId({ activeConvId: "c1", conversations: [{ id: "c1" }], pendingWorkspaceId: null }),
    ).toBe("");
  });

  it("renders DB asset rows, kind rollup, and coverage entries", async () => {
    vi.spyOn(wails, "assetsList").mockResolvedValue(sampleAssets);
    vi.spyOn(wails, "assetCounts").mockResolvedValue({ host: 1, ip: 1 });
    vi.spyOn(wails, "coverageList").mockResolvedValue(sampleCoverage);
    vi.spyOn(wails, "coverageCounts").mockResolvedValue({ tested: 3, finding: 1 });

    act(() => {
      useChatStore.setState({
        activeConvId: "c1",
        conversations: [
          {
            id: "c1",
            title: "surface",
            createdAt: 1,
            updatedAt: 1,
            workspaceId: "ws_1",
          },
        ],
      });
    });

    render(React.createElement(SurfaceAssetsList));

    await waitFor(() => {
      expect(screen.getAllByText("api.example.com").length).toBeGreaterThan(0);
    });
    expect(screen.getByText("192.0.2.10")).toBeTruthy();
    expect(screen.getByText("Asset Graph")).toBeTruthy();
    expect(screen.getByText("1 host")).toBeTruthy();
    expect(screen.getByText("Coverage Ledger")).toBeTruthy();
    expect(screen.getByText("sqli")).toBeTruthy();
    expect(wails.assetsList).toHaveBeenCalledWith("ws_1");
    expect(wails.coverageList).toHaveBeenCalledWith("ws_1");
  });

  it("shows empty-state guidance when no project is bound", () => {
    render(React.createElement(SurfaceAssetsList));
    expect(screen.getByTestId("surface-assets-empty").textContent).toContain(
      "Open a conversation inside a project",
    );
  });

  it("shows coverage ledger summary in AssessmentSummaryCard", async () => {
    vi.spyOn(wails, "engagementSummary").mockResolvedValue(mockSummary());
    vi.spyOn(wails, "coverageCounts").mockResolvedValue({ tested: 3, finding: 1 });

    act(() => {
      useChatStore.setState({
        activeConvId: "c1",
        conversations: [
          {
            id: "c1",
            title: "surface",
            createdAt: 1,
            updatedAt: 1,
            workspaceId: "ws_1",
          },
        ],
      });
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

    render(React.createElement(AssessmentSummaryCard, { conversationId: "c1" }));

    await waitFor(() => {
      expect(screen.getByTestId("assessment-coverage-summary")).toBeTruthy();
    });
    expect(screen.getByTestId("assessment-coverage-summary").textContent).toContain(
      "3 tested · 1 finding",
    );
    expect(screen.getByText("Assessment Completed")).toBeTruthy();
  });
});
