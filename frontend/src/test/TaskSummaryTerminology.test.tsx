import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, waitFor } from "@testing-library/react";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { TaskDTO } from "../lib/wails";

const task: TaskDTO = {
  id: "t-summary",
  tool: "port_scan",
  toolVersion: "1.0.0",
  status: "completed",
  workdir: "/tmp",
  createdAt: 1700000000,
  startedAt: 1700000000,
  finishedAt: 1700000012,
  counters: { open: 3 },
  params: { targets: ["10.0.0.1"] },
};

describe("Task detail summary terminology", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], liveLogs: {} });
    vi.restoreAllMocks();
    vi.spyOn(wails, "taskGet").mockResolvedValue(task);
    vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: [], total: 0 });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);
  });

  it("describes the single-task drawer summary as Task summary, never Run summary", async () => {
    const { container } = render(
      <TaskDetailDrawer taskId={task.id} onClose={() => undefined} />,
    );
    await waitFor(() => expect(container.querySelector(".run-summary")).toBeTruthy());

    expect(container.querySelector(".run-summary")?.getAttribute("aria-label")).toBe("Task summary");
    expect(container.textContent).toContain("Task summary");
    expect(container.textContent).not.toContain("Run summary");
    expect(
      container.querySelector(".run-summary-copy-btn")?.getAttribute("title"),
    ).toBe("Copy a plain-text summary of this task");
  });
});
