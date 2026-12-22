import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { TaskDTO } from "../lib/wails";

const task: TaskDTO = {
  id: "t_run_link", tool: "port_scan", toolVersion: "1.0.0", status: "completed",
  workdir: "/tmp/t", createdAt: 100, startedAt: 100, finishedAt: 110, counters: {},
  params: {}, runId: "run_link_1", conversationId: "c1",
};

describe("TaskDetailDrawer Run navigation", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], unread: {} });
    vi.restoreAllMocks();
    vi.spyOn(wails, "taskGet").mockResolvedValue(task);
    vi.spyOn(wails, "taskList").mockResolvedValue([task]);
  });

  it("links a task to its execution Run in Operations", async () => {
    const onOpenRun = vi.fn();
    render(<TaskDetailDrawer taskId={task.id} onClose={vi.fn()} onOpenRun={onOpenRun} />);
    const btn = await screen.findByRole("button", { name: "Open execution Run in Operations" });
    expect(screen.getByText("run_link_1")).toBeTruthy();
    fireEvent.click(btn);
    await waitFor(() => expect(onOpenRun).toHaveBeenCalledWith("run_link_1"));
  });
});
