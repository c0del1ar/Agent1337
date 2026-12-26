import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { NavigationRail } from "../components/NavigationRail";
import { StatusBar } from "../components/StatusBar";
import { Sidebar } from "../components/Sidebar";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { Conversation } from "../lib/wails";

function railProps(over: Record<string, unknown> = {}) {
  return {
    onNewChat: vi.fn(),
    drawerOpen: true,
    onToggleDrawer: vi.fn(),
    tasksOpen: true,
    onToggleTasks: vi.fn(),
    pendingApprovalsCount: 2,
    onOpenApprovals: vi.fn(),
    runningTasksCount: 3,
    activeWorkspace: 2 as const,
    onSelectWorkspace: vi.fn(),
    theme: "dark" as const,
    onToggleTheme: vi.fn(),
    onOpenShortcuts: vi.fn(),
    onOpenSettings: vi.fn(),
    activeView: "operations" as const,
    onOpenHome: vi.fn(),
    onOpenProjects: vi.fn(),
    onOpenOperations: vi.fn(),
    onOpenLibrary: vi.fn(),
    ...over,
  };
}

function statusProps(over: Record<string, unknown> = {}) {
  return {
    activeWorkspace: 2 as const,
    onCycleWorkspace: vi.fn(),
    workspacePath: "/home/user/project",
    workspaceDbSize: 2048,
    focusedTile: "chat" as const,
    soloTile: "chat" as const,
    providerStatus: { ok: true, latencyMs: 142 },
    pendingApprovalsCount: 2,
    onOpenApprovals: vi.fn(),
    runningTasksCount: 3,
    onToggleTasks: vi.fn(),
    onOpenPalette: vi.fn(),
    bugHuntingStatus: { enabled: true, scopeLoaded: true, guardActive: true },
    ...over,
  };
}

describe("Stage C shell: navigation rail instrument", () => {
  it("groups destinations, exposes active page semantics and meaningful running badge", () => {
    const props = railProps();
    const { container } = render(<NavigationRail {...props} />);
    expect(container.querySelector(".rail-destinations")).toBeTruthy();
    expect(container.querySelector(".rail-workspaces")).toBeTruthy();
    expect(container.querySelectorAll(".rail-section-caption")).toHaveLength(2);
    const ops = screen.getByRole("button", { name: "Operations" });
    expect(ops.getAttribute("aria-current")).toBe("page");
    expect(ops.getAttribute("class")).toContain("is-active");
    expect(screen.getByRole("button", { name: "Home" }).getAttribute("aria-current")).toBeNull();

    const tasks = screen.getByRole("button", { name: /Toggle tasks tile, 3 running/ });
    expect(tasks.querySelector(".rail-badge-count")?.textContent).toBe("3");

    const ws2 = screen.getByRole("button", { name: "Workspace 2: Split View" });
    expect(ws2.getAttribute("aria-pressed")).toBe("true");
    expect(ws2.getAttribute("style")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Workspace 1: Chat Solo" }));
    expect(props.onSelectWorkspace).toHaveBeenCalledWith(1);
  });
});

describe("Stage C shell: StatusBar responsive details", () => {
  it("keeps critical posture inline and puts secondary state in an accessible disclosure", () => {
    const props = statusProps();
    const { container } = render(<StatusBar {...props} />);
    const toggle = screen.getByRole("button", { name: "Show workspace details" });
    const secondary = container.querySelector("#statusbar-secondary") as HTMLElement;
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
    expect(toggle.getAttribute("aria-controls")).toBe("statusbar-secondary");
    expect(secondary.getAttribute("role")).toBe("group");
    expect(screen.getByText("GUARD: ACTIVE")).toBeTruthy();
    expect(screen.getByText("WS 2: SPLIT")).toBeTruthy();
    expect(screen.getByText("/home/user/project")).toBeTruthy();
    expect(screen.getByText("142ms")).toBeTruthy();
    expect(screen.getByText("CHAT")).toBeTruthy();

    fireEvent.click(toggle);
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    expect(container.querySelector(".compositor-statusbar")?.classList.contains("is-details-open")).toBe(true);
    fireEvent.keyDown(container.querySelector(".compositor-statusbar")!, { key: "Escape" });
    expect(toggle.getAttribute("aria-expanded")).toBe("false");

    fireEvent.click(toggle);
    fireEvent.click(screen.getByRole("button", { name: "Command Palette" }));
    expect(props.onOpenPalette).toHaveBeenCalled();
    expect(toggle.getAttribute("aria-expanded")).toBe("false");
  });
});

describe("Stage C shell: Sidebar hierarchy semantics", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
  });

  it("marks the current project and conversation and exposes project-chat tree", async () => {
    const conv: Conversation = {
      id: "c1",
      title: "Authorized assessment",
      createdAt: 1,
      updatedAt: 2,
      workspaceId: "ws1",
    };
    useChatStore.setState({ conversations: [conv], activeConvId: "c1" });
    vi.spyOn(wails, "workspaceList").mockResolvedValue([
      { id: "ws1", name: "aryakun.site Review", path: "/lab/Projects/review" },
    ]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([]);
    vi.spyOn(wails, "conversationSearch").mockResolvedValue([]);

    let container!: HTMLElement;
    await act(async () => {
      ({ container } = render(
        <Sidebar open pinned width={280} onNewChat={vi.fn()} onOpenTask={vi.fn()} />,
      ));
      await Promise.resolve();
    });

    const project = await screen.findByRole("button", { name: /aryakun.site Review/ });
    fireEvent.click(project);
    await waitFor(() => expect(container.querySelector(".sidebar-project.is-current-project")).toBeTruthy());
    expect(container.querySelector(".project-chats")).toBeTruthy();
    expect(screen.getByText("More")).toBeTruthy();
    const activeConv = container.querySelector(".conv-active .conv-btn");
    expect(activeConv?.getAttribute("aria-current")).toBe("page");
  });
});

describe("Stage C shell: Sidebar project refresh ordering", () => {
  type Deferred<T> = {
    promise: Promise<T>;
    resolve: (value: T) => void;
  };
  const deferred = <T,>(): Deferred<T> => {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((res) => {
      resolve = res;
    });
    return { promise, resolve };
  };
  const projectA = { id: "ws_a", name: "Alpha Project", path: "/w/alpha" };
  const projectB = { id: "ws_b", name: "Beta Project", path: "/w/beta" };

  beforeEach(() => {
    useChatStore.getState().reset();
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
    vi.spyOn(wails, "playbookList").mockResolvedValue([]);
    vi.spyOn(wails, "conversationSearch").mockResolvedValue([]);
  });

  it("keeps the latest Sidebar project response when an older request resolves later", async () => {
    const first = deferred<typeof projectA[]>();
    const second = deferred<typeof projectB[]>();
    const workspaceList = vi
      .spyOn(wails, "workspaceList")
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);

    let container!: HTMLElement;
    await act(async () => {
      ({ container } = render(
        <Sidebar open pinned width={280} onNewChat={vi.fn()} onOpenTask={vi.fn()} />,
      ));
    });
    expect(workspaceList).toHaveBeenCalledTimes(1);

    act(() => window.dispatchEvent(new Event("agent1337:projects-changed")));
    expect(workspaceList).toHaveBeenCalledTimes(2);

    await act(async () => {
      second.resolve([projectB]);
      await Promise.resolve();
    });
    expect(await screen.findByRole("button", { name: /Beta Project/ })).toBeTruthy();

    await act(async () => {
      first.resolve([projectA]);
      await Promise.resolve();
    });
    expect(screen.queryByRole("button", { name: /Alpha Project/ })).toBeNull();
    expect(container.querySelector(".sidebar-project")?.textContent).toContain("Beta Project");
  });

  it("ignores a pending Sidebar project response after unmount", async () => {
    const pending = deferred<typeof projectA[]>();
    const workspaceList = vi.spyOn(wails, "workspaceList").mockReturnValue(pending.promise);
    const addSpy = vi.spyOn(window, "addEventListener");
    const removeSpy = vi.spyOn(window, "removeEventListener");

    const { unmount } = render(
      <Sidebar open pinned width={280} onNewChat={vi.fn()} onOpenTask={vi.fn()} />,
    );
    expect(workspaceList).toHaveBeenCalledTimes(1);
    const addCall = addSpy.mock.calls.find(([type]) => type === "agent1337:projects-changed");
    expect(addCall).toBeTruthy();

    unmount();
    const removeCall = removeSpy.mock.calls.find(([type]) => type === "agent1337:projects-changed");
    expect(removeCall?.[1]).toBe(addCall?.[1]);

    await act(async () => {
      pending.resolve([projectA]);
      await Promise.resolve();
    });
    expect(document.body.textContent).not.toContain(projectA.name);
  });
});
