import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, screen } from "@testing-library/react";
import { TaskSidebar } from "../components/TaskSidebar";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import type { TaskDTO } from "../lib/wails";

function mockTask(over: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id: "task-1",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "completed",
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    params: {},
    conversationId: "conv-1",
    ...over,
  };
}

describe("TaskSidebar: Adaptive Tabs (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4 Phase 3)", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
  });

  it("renders adaptive tabs when tasks exist in conversation", () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    const t1 = mockTask({ id: "t1", tool: "port_scan", conversationId: "conv-1" });
    useTaskStore.setState({ tasks: { t1 }, order: ["t1"] });

    render(React.createElement(TaskSidebar, { embedded: true, onOpenTask: vi.fn() }));

    const tasksTab = screen.getByRole("tab", { name: /Tasks/ });
    const surfaceTab = screen.getByRole("tab", { name: "Surface" });
    const findingsTab = screen.getByRole("tab", { name: "Findings" });

    expect(tasksTab).toBeTruthy();
    expect(surfaceTab).toBeTruthy();
    expect(findingsTab).toBeTruthy();
    expect(tasksTab.getAttribute("aria-selected")).toBe("true");
  });

  it("switches to Surface and Findings tabs on click", () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    const t1 = mockTask({ id: "t1", tool: "port_scan", conversationId: "conv-1" });
    useTaskStore.setState({ tasks: { t1 }, order: ["t1"] });

    const { container } = render(React.createElement(TaskSidebar, { embedded: true, onOpenTask: vi.fn() }));

    const surfaceTab = screen.getByRole("tab", { name: "Surface" });
    fireEvent.click(surfaceTab);
    expect(surfaceTab.getAttribute("aria-selected")).toBe("true");
    expect(container.querySelector(".task-sidebar-surface-panel")).toBeTruthy();

    const findingsTab = screen.getByRole("tab", { name: "Findings" });
    fireEvent.click(findingsTab);
    expect(findingsTab.getAttribute("aria-selected")).toBe("true");
    expect(container.querySelector(".task-sidebar-findings-panel")).toBeTruthy();

    const tasksTab = screen.getByRole("tab", { name: /Tasks/ });
    fireEvent.click(tasksTab);
    expect(tasksTab.getAttribute("aria-selected")).toBe("true");
    expect(container.querySelector("#tasks-tile-list")).toBeTruthy();
  });
});
