import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { EmptyState } from "../components/chat/EmptyState";
import { NavigationRail } from "../components/NavigationRail";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { TaskDTO, WorkspaceEntry } from "../lib/wails";

function task(partial: Partial<TaskDTO>): TaskDTO {
  return {
    id: "t1",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "running",
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    params: {},
    ...partial,
  };
}

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/Projects/acme" };

describe("Home / Command Center", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [], providerConfigured: null, providerStatus: null });
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
    vi.spyOn(wails, "getWorkspaceInfo").mockResolvedValue({ path: "/w", dbSizeBytes: 1024 });
  });

  it("shows first-time setup with real setup steps and core concept distinctions", async () => {
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: "",
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    const onCreateProject = vi.fn();
    const onOpenSettings = vi.fn();
    render(
      <EmptyState
        projects={[]}
        onCreateProject={onCreateProject}
        onOpenSettings={onOpenSettings}
      />,
    );

    expect(screen.getByText("Set up your workstation")).toBeTruthy();
    expect(screen.getByText("Not created")).toBeTruthy();
    expect(screen.getByText("No project selected")).toBeTruthy();
    expect(screen.getAllByText("Assessment Target").length).toBeGreaterThan(0);
    expect(screen.getAllByText("Authorized Scope").length).toBeGreaterThan(0);
    expect(screen.getByText("Discovered Asset")).toBeTruthy();
    expect(screen.getByText(/never automatically authorized/i)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /Create first project/ }));
    expect(onCreateProject).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: /Open AI Runtime/ }));
    expect(onOpenSettings).toHaveBeenCalledTimes(1);
  });

  it("shows return-to-work context with real projects, chats, active and completed tasks", async () => {
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: project.id,
      definition: {
        configured: true,
        loaded: true,
        included: 2,
        excluded: 1,
        name: "Acme",
      },
      enforcement: { modeEnabled: true, active: true, reason: "active" },
    });
    const onOpenProject = vi.fn();
    const onOpenConversation = vi.fn();
    const onOpenTask = vi.fn();
    useChatStore.setState({
      conversations: [
        {
          id: "c1",
          title: "Initial recon",
          createdAt: 10,
          updatedAt: 200,
          workspaceId: project.id,
        },
      ],
      providerConfigured: true,
    });
    const active = task({ id: "active-1", tool: "port_scan", status: "running", createdAt: 300 });
    const done = task({ id: "done-1", tool: "discover_hosts", status: "completed", createdAt: 250 });
    useTaskStore.setState({
      tasks: { [active.id]: active, [done.id]: done },
      order: [active.id, done.id],
    });

    render(
      <EmptyState
        projects={[project]}
        onOpenProject={onOpenProject}
        onOpenConversation={onOpenConversation}
        onOpenTask={onOpenTask}
      />,
    );

    expect(screen.getByText("Continue work")).toBeTruthy();
    expect(screen.getByText(/1 chat/)).toBeTruthy();
    fireEvent.click(screen.getAllByRole("button", { name: /Acme/ })[0]);
    expect(onOpenProject).toHaveBeenCalledWith(project);

    fireEvent.click(screen.getByRole("button", { name: /Initial recon/ }));
    expect(onOpenConversation).toHaveBeenCalledWith("c1");

    fireEvent.click(screen.getAllByRole("button", { name: /Port Scan/ })[0]);
    expect(onOpenTask).toHaveBeenCalledWith("active-1");
    expect(screen.getByText("Recently completed")).toBeTruthy();
    expect(screen.getAllByText("Discover Hosts").length).toBeGreaterThan(0);
  });

  it("exposes Home, Projects, and Operations destinations on the rail without removing workspaces", () => {
    const onOpenHome = vi.fn();
    const onOpenProjects = vi.fn();
    const onOpenOperations = vi.fn();
    render(
      <NavigationRail
        onNewChat={vi.fn()}
        drawerOpen
        onToggleDrawer={vi.fn()}
        tasksOpen
        onToggleTasks={vi.fn()}
        pendingApprovalsCount={0}
        onOpenApprovals={vi.fn()}
        runningTasksCount={0}
        activeWorkspace={2}
        onSelectWorkspace={vi.fn()}
        theme="dark"
        onToggleTheme={vi.fn()}
        onOpenShortcuts={vi.fn()}
        onOpenSettings={vi.fn()}
        activeView="home"
        onOpenHome={onOpenHome}
        onOpenProjects={onOpenProjects}
        onOpenOperations={onOpenOperations}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Home" }));
    expect(onOpenHome).toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Projects workspace" }));
    expect(onOpenProjects).toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Operations" }));
    expect(onOpenOperations).toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Workspace 2: Split View" })).toBeTruthy();
  });
});
