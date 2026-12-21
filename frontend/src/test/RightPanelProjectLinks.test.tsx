import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { TaskSidebar } from "../components/TaskSidebar";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { TaskDTO } from "../lib/wails";

function task(): TaskDTO {
  return {
    id: "t1", tool: "port_scan", toolVersion: "1.0", status: "completed",
    workdir: "/tmp", createdAt: 1, counters: {}, params: {}, conversationId: "c1",
  };
}

describe("Right Panel project workspace links", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({
      activeConvId: "c1",
      conversations: [{ id: "c1", title: "chat", createdAt: 1, updatedAt: 1, workspaceId: "ws_1" }],
    });
    useTaskStore.setState({ tasks: { t1: task() }, order: ["t1"] });
    vi.restoreAllMocks();
    vi.spyOn(wails, "findingsList").mockResolvedValue([
      {
        id: "f1", projectId: "ws_1", title: "Preview finding", severity: "high",
        asset: "api.example.com", bodyMd: "body", evidence: "[]", state: "draft",
        createdAt: 1, updatedAt: 2,
      },
    ]);
  });

  it("links Surface and Findings tabs into the full Project Workspace without duplicating inventory", async () => {
    const onOpen = vi.fn();
    render(
      <TaskSidebar embedded onOpenTask={vi.fn()} onOpenProjectDestination={onOpen} />,
    );
    fireEvent.click(screen.getByRole("tab", { name: "Surface" }));
    fireEvent.click(screen.getByRole("button", { name: /Open Assets in Project Workspace/ }));
    expect(onOpen).toHaveBeenCalledWith("ws_1", "assets");

    fireEvent.click(screen.getByRole("tab", { name: "Findings" }));
    await waitFor(() => expect(screen.getByText("Preview finding")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Preview finding/ }));
    expect(onOpen).toHaveBeenCalledWith("ws_1", "findings", "f1");
    fireEvent.click(screen.getByRole("button", { name: /Open Findings in Project Workspace/ }));
    expect(onOpen).toHaveBeenCalledWith("ws_1", "findings");
  });
});
