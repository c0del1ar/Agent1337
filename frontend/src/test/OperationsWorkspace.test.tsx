import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { OperationsWorkspace } from "../components/OperationsWorkspace";
import { useTaskStore } from "../stores/taskStore";
import { useRunStore } from "../stores/runStore";
import * as wails from "../lib/wails";
import type { AgentInfo, TaskDTO } from "../lib/wails";

function task(partial: Partial<TaskDTO>): TaskDTO {
  return {
    id: "t1", tool: "shell_run", toolVersion: "1.0.0", status: "pending_confirmation",
    workdir: "/tmp", createdAt: 100, counters: {}, params: {},
    gateLevel: "high", gateReason: "needs approval", gateSubject: "echo safe",
    ...partial,
  };
}

const agent: AgentInfo = {
  id: "ag_9", conversationId: "c1", runId: "run_9", role: "orchestrator",
  objective: "Coordinate assessment", status: "done", createdAt: 100, finishedAt: 120,
};

describe("OperationsWorkspace", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], unread: {} });
    useRunStore.setState({ byId: {}, eventsByRun: {}, updateRevision: 0, agentRevision: 0 });
    vi.restoreAllMocks();
    vi.spyOn(wails, "runSearch").mockResolvedValue([]);
    vi.spyOn(wails, "agentListRecent").mockResolvedValue([agent]);
    vi.spyOn(wails, "workspaceList").mockResolvedValue([]);
    vi.spyOn(wails, "taskList").mockResolvedValue([]);
    vi.spyOn(wails, "taskApprove").mockResolvedValue(undefined);
    vi.spyOn(wails, "taskDeny").mockResolvedValue(undefined);
  });

  it("exposes Runs, Tasks, Agents, and independent Approvals destinations", async () => {
    const g1 = task({ id: "t_gate_1", tool: "shell_run" });
    const g2 = task({ id: "t_gate_2", tool: "write_file", gateReason: "edit file" });
    const running = task({
      id: "t_run_task", tool: "port_scan", status: "running", runId: "run_9",
      conversationId: "c1", gateLevel: undefined, gateReason: "", gateSubject: "",
    });
    useTaskStore.setState({
      tasks: { [g1.id]: g1, [g2.id]: g2, [running.id]: running },
      order: [g1.id, g2.id, running.id],
    });
    const onOpenTask = vi.fn();
    const onOpenConversation = vi.fn();
    const onFocusRun = vi.fn();

    render(
      <OperationsWorkspace
        onOpenTask={onOpenTask}
        onOpenConversation={onOpenConversation}
        onFocusRun={onFocusRun}
      />,
    );
    expect(screen.getByRole("tab", { name: /Runs/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Tasks/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Agents/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Approvals/ })).toBeTruthy();

    // Tasks destination opens the existing task drawer and links to Run detail.
    fireEvent.click(screen.getByRole("tab", { name: /Tasks/ }));
    expect(screen.getByText("Port Scan")).toBeTruthy();
    fireEvent.click(screen.getAllByRole("button", { name: "Open task" })[0]);
    expect(onOpenTask).toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Open run" }));
    expect(onFocusRun).toHaveBeenCalledWith("run_9");

    // Agents destination reads persisted agents and links back to their Run.
    fireEvent.click(screen.getByRole("tab", { name: /Agents/ }));
    expect(await screen.findByText("Coordinate assessment")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Open chat" }));
    expect(onOpenConversation).toHaveBeenCalledWith("c1");
    fireEvent.click(screen.getByRole("button", { name: "Open run" }));
    expect(onFocusRun).toHaveBeenCalledWith("run_9");

    // Approvals destination decides each gate independently, with no batch-all control.
    fireEvent.click(screen.getByRole("tab", { name: /Approvals/ }));
    expect(screen.queryByText(/Approve All/)).toBeNull();
    expect(screen.queryByText(/Deny All/)).toBeNull();
    expect(screen.getAllByText("needs approval").length).toBe(1);
    expect(screen.getByText("edit file")).toBeTruthy();
    fireEvent.click(screen.getAllByRole("button", { name: "Approve" })[0]);
    await waitFor(() => expect(wails.taskApprove).toHaveBeenCalledWith("t_gate_1"));
    expect(wails.taskDeny).not.toHaveBeenCalled();
    // The second gate is still pending and can be denied independently.
    expect(screen.getByText("edit file")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Deny" }));
    await waitFor(() => expect(wails.taskDeny).toHaveBeenCalledWith("t_gate_2", "denied_by_user"));
  });

  it("filters conversationless Run tasks by their derived project", async () => {
    vi.spyOn(wails, "workspaceList").mockResolvedValue([
      { id: "ws_1", name: "Acme", path: "/w/Projects/acme" },
      { id: "ws_2", name: "Beta", path: "/w/Projects/beta" },
    ]);
    const acmeTask = task({
      id: "t_run_acme", tool: "port_scan", status: "completed", runId: "run_1",
      projectId: "ws_1", gateLevel: undefined, gateReason: "", gateSubject: "",
    });
    const betaTask = task({
      id: "t_run_beta", tool: "discover_hosts", status: "completed", runId: "run_2",
      projectId: "ws_2", gateLevel: undefined, gateReason: "", gateSubject: "",
    });
    useTaskStore.setState({
      tasks: { [acmeTask.id]: acmeTask, [betaTask.id]: betaTask },
      order: [acmeTask.id, betaTask.id],
    });
    render(
      <OperationsWorkspace
        onOpenTask={vi.fn()}
        onOpenConversation={vi.fn()}
        onFocusRun={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /Tasks/ }));
    const filter = screen.getByLabelText("Filter tasks by project");
    await waitFor(() => expect(screen.getByRole("option", { name: "Acme" })).toBeTruthy());
    expect(screen.getByText("Port Scan")).toBeTruthy();
    expect(screen.getByText("Discover Hosts")).toBeTruthy();
    fireEvent.change(filter, { target: { value: "ws_1" } });
    expect(screen.getByText("Port Scan")).toBeTruthy();
    expect(screen.queryByText("Discover Hosts")).toBeNull();
    expect(screen.getAllByText(/Acme/).length).toBeGreaterThan(0);
  });
});
