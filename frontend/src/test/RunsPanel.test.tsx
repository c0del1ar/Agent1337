import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { RunsPanel } from "../components/RunsPanel";
import { useRunStore } from "../stores/runStore";
import * as wails from "../lib/wails";
import type { AgentRun, RunDetailView, RunSummary, WorkspaceEntry } from "../lib/wails";

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/acme" };

const parentRun: AgentRun = {
  id: "run_parent", projectId: "ws_1", trigger: "user_message", status: "completed",
  pendingGateCount: 0, createdAt: 90, startedAt: 90, finishedAt: 110, outcomeJson: "{}",
};
const childRun: RunSummary = {
  id: "run_child", conversationId: "c1", projectId: "ws_1", trigger: "gate_resume",
  parentRunId: "run_parent", resumedTaskId: "t1", status: "failed", pendingGateCount: 0,
  errorKind: "provider", createdAt: 100, startedAt: 100, finishedAt: 120,
  projectName: "Acme", conversationTitle: "Alpha recon",
  taskCount: 1, activeTaskCount: 1, agentCount: 1, activeAgentCount: 1,
};
const olderRun: RunSummary = {
  id: "run_old", projectId: "ws_1", trigger: "user_message", status: "completed",
  pendingGateCount: 0, createdAt: 80, startedAt: 80, finishedAt: 85,
  projectName: "Acme", taskCount: 0, activeTaskCount: 0, agentCount: 0, activeAgentCount: 0,
};

function detailFor(run: AgentRun): RunDetailView {
  const isChild = run.id === childRun.id;
  return {
    run,
    projectName: "Acme",
    conversationTitle: isChild ? "Alpha recon" : "",
    events: isChild
      ? [
          { id: 1, runId: run.id, kind: "created", label: "Run created", createdAt: 100 },
          { id: 2, runId: run.id, kind: "task.created", label: "Task created: port_scan", taskId: "t1", createdAt: 101 },
          { id: 3, runId: run.id, kind: "gate.approved", label: "Gate approved: shell_run", taskId: "t1", createdAt: 102 },
        ]
      : [],
    tasks: isChild
      ? [{
          id: "t1", tool: "port_scan", toolVersion: "1.0.0", status: "running",
          conversationId: "c1", runId: run.id, createdAt: 101, gateLevel: "high",
          gateReason: "needs approval", gateDecision: "approved",
        }]
      : [],
    agents: isChild
      ? [{
          id: "ag_1", conversationId: "c1", runId: run.id, role: "orchestrator",
          objective: "orchestrator", status: "running", createdAt: 100,
        }]
      : [],
    gates: isChild
      ? [{
          taskId: "t1", tool: "shell_run", level: "high", reason: "needs approval",
          subject: "echo ok", decision: "approved", status: "running",
        }]
      : [],
    parent: isChild ? parentRun : undefined,
    children: isChild ? [] : [{ ...parentRun, id: "run_next", trigger: "continuation", status: "executing" }],
    taskCount: isChild ? 1 : 0,
    activeTaskCount: isChild ? 1 : 0,
    agentCount: isChild ? 1 : 0,
    activeAgentCount: isChild ? 1 : 0,
  };
}

describe("RunsPanel", () => {
  beforeEach(() => {
    useRunStore.setState({ byId: {}, eventsByRun: {}, updateRevision: 0, agentRevision: 0 });
    vi.restoreAllMocks();
    vi.spyOn(wails, "workspaceList").mockResolvedValue([project]);
    vi.spyOn(wails, "runSearch").mockResolvedValue([childRun, olderRun]);
    vi.spyOn(wails, "runDetail").mockImplementation(async (_pid, id) => {
      const run = [childRun, olderRun, parentRun].find((r) => r.id === id);
      return run ? detailFor(run) : null;
    });
  });

  it("shows run inventory, filters, metadata, timeline, warnings, and contextual links", async () => {
    const search = vi.mocked(wails.runSearch);
    const detail = vi.mocked(wails.runDetail);
    const onOpenTask = vi.fn();
    const onOpenTab = vi.fn();
    const onOpenProject = vi.fn();
    const onFocus = vi.fn();

    render(
      <RunsPanel
        projectId={project.id}
        focusRunId={null}
        onFocusRun={onFocus}
        onOpenTask={onOpenTask}
        onOpenProject={onOpenProject}
        onOpenProjectTab={onOpenTab}
      />,
    );

    await waitFor(() => expect(search).toHaveBeenCalledWith(expect.objectContaining({ projectId: "ws_1" })));
    expect(await screen.findByText("run_child")).toBeTruthy();
    expect(screen.getByText("run_old")).toBeTruthy();
    await waitFor(() => expect(detail).toHaveBeenCalledWith("ws_1", "run_child"));
    expect(await screen.findByText(/This run is failed while 1 task and 1 agent are still active. Their real status is preserved; they were not canceled/)).toBeTruthy();
    expect(screen.getByText("Gate approved: shell_run")).toBeTruthy();
    expect(screen.getByText("needs approval")).toBeTruthy();
    expect(screen.getByText("echo ok")).toBeTruthy();
    expect(screen.getAllByText(/Alpha recon/).length).toBeGreaterThan(0);

    fireEvent.click(screen.getAllByRole("button", { name: "Open task" })[0]);
    expect(onOpenTask).toHaveBeenCalledWith("t1");

    // Parent navigation and project/asset/finding/evidence links.
    fireEvent.click(screen.getByRole("button", { name: /Parent run run_parent/ }));
    await waitFor(() => expect(onFocus).toHaveBeenCalledWith("run_parent"));
    fireEvent.click(screen.getByRole("button", { name: "Open project" }));
    expect(onOpenProject).toHaveBeenCalledWith("ws_1");
    fireEvent.click(screen.getByRole("button", { name: "Assets" }));
    expect(onOpenTab).toHaveBeenCalledWith("ws_1", "assets");
    fireEvent.click(screen.getByRole("button", { name: "Findings" }));
    expect(onOpenTab).toHaveBeenCalledWith("ws_1", "findings");
    fireEvent.click(screen.getByRole("button", { name: "Reports" }));
    expect(onOpenTab).toHaveBeenCalledWith("ws_1", "reports");

    // Bounded status filter re-queries the backend.
    fireEvent.change(screen.getByLabelText("Filter runs by status"), { target: { value: "failed" } });
    await waitFor(() => expect(search).toHaveBeenCalledWith(expect.objectContaining({ projectId: "ws_1", status: "failed" })));
  });

  it("shows a real empty state for a project without runs", async () => {
    vi.mocked(wails.runSearch).mockResolvedValue([]);
    render(<RunsPanel projectId={project.id} />);
    expect(await screen.findByText("No runs recorded yet")).toBeTruthy();
    expect(screen.queryByText("run_child")).toBeNull();
  });
});
