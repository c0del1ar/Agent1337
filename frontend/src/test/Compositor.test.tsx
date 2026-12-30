import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, screen, act, within } from "@testing-library/react";
import { NavigationRail } from "../components/NavigationRail";
import { StatusBar } from "../components/StatusBar";
import { WhichKeyBar } from "../components/WhichKeyBar";
import { ApprovalInboxModal } from "../components/ApprovalInboxModal";
import { Tile } from "../components/Tile";
import { Sidebar } from "../components/Sidebar";
import { TaskSidebar } from "../components/TaskSidebar";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { CommandPalette, type Command } from "../components/CommandPalette";
import { TaskTrafficLights } from "../components/TaskCard";
import { ContextMenu } from "../components/ContextMenu";
import { SettingsPage } from "../components/SettingsPage";
import { Composer } from "../components/Composer";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { TaskDTO } from "../lib/wails";
import App from "../App";

function mockTask(partial: Partial<TaskDTO>): TaskDTO {
  return {
    id: "task-test-1",
    tool: "shell_run",
    toolVersion: "1.0",
    status: "pending_confirmation",
    params: { command: "rm -rf /tmp/test" },
    workdir: "/tmp",
    createdAt: 100,
    gateReason: "Destructive command requires confirmation",
    gateLevel: "high",
    counters: {},
    ...partial,
  };
}

describe("Compositor: NavigationRail (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §1)", () => {
  it("renders 48px rail and triggers new chat, drawer toggle, and workspace switching", () => {
    const onNewChat = vi.fn();
    const onToggleDrawer = vi.fn();
    const onToggleTasks = vi.fn();
    const onOpenApprovals = vi.fn();
    const onSelectWorkspace = vi.fn();
    const onToggleTheme = vi.fn();
    const onOpenShortcuts = vi.fn();
    const onOpenSettings = vi.fn();

    const { container } = render(
      React.createElement(NavigationRail, {
        onNewChat,
        drawerOpen: false,
        onToggleDrawer,
        tasksOpen: true,
        onToggleTasks,
        pendingApprovalsCount: 2,
        onOpenApprovals,
        runningTasksCount: 1,
        activeWorkspace: 2,
        onSelectWorkspace,
        theme: "dark",
        onToggleTheme,
        onOpenShortcuts,
        onOpenSettings,
      })
    );

    expect(container.querySelector(".compositor-rail")).toBeTruthy();

    // New chat button
    const newChatBtn = screen.getByRole("button", { name: "New chat" });
    fireEvent.click(newChatBtn);
    expect(onNewChat).toHaveBeenCalled();

    // Drawer toggle button
    const drawerBtn = screen.getByRole("button", { name: "Toggle projects drawer" });
    fireEvent.click(drawerBtn);
    expect(onToggleDrawer).toHaveBeenCalled();

    // Approvals warning badge
    const approvalsBtn = screen.getByRole("button", { name: "2 pending approvals" });
    fireEvent.click(approvalsBtn);
    expect(onOpenApprovals).toHaveBeenCalled();

    // Workspace buttons 1, 2, 3
    const ws1Btn = screen.getByRole("button", { name: "Workspace 1: Chat Solo" });
    fireEvent.click(ws1Btn);
    expect(onSelectWorkspace).toHaveBeenCalledWith(1);

    const ws3Btn = screen.getByRole("button", { name: "Workspace 3: Tasks Solo" });
    fireEvent.click(ws3Btn);
    expect(onSelectWorkspace).toHaveBeenCalledWith(3);
  });
});

describe("Compositor: StatusBar (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §1 & Waybar feel)", () => {
  it("displays mode pill, active project, tile focus, solo state, and provider heartbeat", () => {
    const onCycleWorkspace = vi.fn();
    const onOpenApprovals = vi.fn();
    const onToggleTasks = vi.fn();
    const onOpenPalette = vi.fn();

    const { container } = render(
      React.createElement(StatusBar, {
        activeWorkspace: 2,
        onCycleWorkspace,
        workspacePath: "/home/user/project",
        workspaceDbSize: 2048,
        focusedTile: "chat",
        soloTile: "chat",
        providerStatus: { ok: true, latencyMs: 142 },
        pendingApprovalsCount: 3,
        onOpenApprovals,
        runningTasksCount: 2,
        onToggleTasks,
        onOpenPalette,
      })
    );

    const statusbar = container.querySelector(".compositor-statusbar");
    expect(statusbar).toBeTruthy();

    // Mode pill
    expect(screen.getByText("WS 2: SPLIT")).toBeTruthy();
    fireEvent.click(screen.getByText("WS 2: SPLIT"));
    expect(onCycleWorkspace).toHaveBeenCalled();

    // Project chip
    expect(screen.getByText("/home/user/project")).toBeTruthy();
    expect(screen.getByText(/2.0 KB/)).toBeTruthy();

    // Tile indicator + solo badge
    expect(screen.getByText("CHAT")).toBeTruthy();
    expect(screen.getByText("SOLO [Ctrl+\\]")).toBeTruthy();

    // Approvals widget
    const apprvWidget = screen.getByRole("button", { name: "3 pending approvals" });
    fireEvent.click(apprvWidget);
    expect(onOpenApprovals).toHaveBeenCalled();

    // Provider latency
    expect(screen.getByText("142ms")).toBeTruthy();
  });

  it("renders ambient full-access safety indicator in StatusBar when full autonomy is active", () => {
    const { container } = render(
      React.createElement(StatusBar, {
        activeWorkspace: 2,
        onCycleWorkspace: vi.fn(),
        workspacePath: "/home/user/project",
        focusedTile: "chat",
        soloTile: null,
        pendingApprovalsCount: 0,
        onOpenApprovals: vi.fn(),
        runningTasksCount: 0,
        onToggleTasks: vi.fn(),
        onOpenPalette: vi.fn(),
        autonomyMode: "full",
      })
    );

    expect(screen.getByText("FULL ACCESS")).toBeTruthy();
    expect(container.querySelector(".compositor-statusbar--full-access")).toBeTruthy();
  });
});

describe("Compositor: Tile Component (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §2)", () => {
  it("renders tile with focus glow, inactive dimming, and solo controls", () => {
    const onFocus = vi.fn();
    const onToggleSolo = vi.fn();

    const { container, rerender } = render(
      React.createElement(Tile, {
        id: "chat",
        title: "Chat Area",
        focused: true,
        onFocus,
        soloed: false,
        onToggleSolo,
        children: React.createElement("div", null, "Chat content"),
      })
    );

    const tile = container.querySelector(".compositor-tile");
    expect(tile?.classList.contains("compositor-tile--focused")).toBe(true);
    expect(tile?.classList.contains("compositor-tile--inactive")).toBe(false);

    // Solo button
    const soloBtn = screen.getByRole("button", { name: "Solo tile" });
    fireEvent.click(soloBtn);
    expect(onToggleSolo).toHaveBeenCalled();

    // Rerender as inactive and soloed
    rerender(
      React.createElement(Tile, {
        id: "chat",
        title: "Chat Area",
        focused: false,
        onFocus,
        soloed: true,
        onToggleSolo,
        children: React.createElement("div", null, "Chat content"),
      })
    );

    expect(tile?.classList.contains("compositor-tile--focused")).toBe(false);
    expect(tile?.classList.contains("compositor-tile--inactive")).toBe(true);
    expect(screen.getByRole("button", { name: "Restore split layout" })).toBeTruthy();
  });
});

describe("Compositor: WhichKeyBar (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)", () => {
  it("renders shortcuts continuations only when visible", () => {
    const { container, rerender } = render(
      React.createElement(WhichKeyBar, { visible: false })
    );

    expect(container.querySelector(".which-key-bar")).toBeNull();

    rerender(React.createElement(WhichKeyBar, { visible: true }));
    expect(container.querySelector(".which-key-bar")).toBeTruthy();
    expect(screen.getByText("Palette")).toBeTruthy();
    expect(screen.getByText("Workspaces")).toBeTruthy();
    expect(screen.getByText("Approvals")).toBeTruthy();
  });
});

describe("Compositor: ApprovalInboxModal (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3 & §4)", () => {
  it("handles keyboard navigation and quick approve/deny actions", () => {
    const onClose = vi.fn();
    const onApprove = vi.fn();
    const onDeny = vi.fn();
    const onOpenDetails = vi.fn();

    const tasks = [
      mockTask({ id: "gate-1", tool: "shell_run", params: { command: "npm run evil" } }),
      mockTask({ id: "gate-2", tool: "port_scan", gateReason: "Scanner confirmation" }),
    ];

    render(
      React.createElement(ApprovalInboxModal, {
        open: true,
        onClose,
        pendingTasks: tasks,
        onApprove,
        onDeny,
        onOpenDetails,
      })
    );

    expect(screen.getByText(/Security Gate Approvals \(2\)/)).toBeTruthy();
    expect(screen.getByText("$ npm run evil")).toBeTruthy();

    // Press 'a' key to approve selected item (first item)
    fireEvent.keyDown(window, { key: "a" });
    expect(onApprove).toHaveBeenCalledWith("gate-1");

    // Press ArrowDown to select second item
    fireEvent.keyDown(window, { key: "ArrowDown" });

    // Press 'd' key to deny second item
    fireEvent.keyDown(window, { key: "d" });
    expect(onDeny).toHaveBeenCalledWith("gate-2");
  });

  it("handles batch approval and denial via keyboard shortcuts (Shift+A, Shift+D) and buttons", () => {
    const onClose = vi.fn();
    const onApprove = vi.fn();
    const onDeny = vi.fn();
    const onApproveAll = vi.fn();
    const onDenyAll = vi.fn();
    const onOpenDetails = vi.fn();

    const tasks = [
      mockTask({ id: "g-1", tool: "shell_run", gateLevel: "high", params: { command: "rm -rf /tmp" } }),
      mockTask({ id: "g-2", tool: "port_scan", gateLevel: "medium", gateReason: "Medium network scan" }),
    ];

    const { rerender } = render(
      React.createElement(ApprovalInboxModal, {
        open: true,
        onClose,
        pendingTasks: tasks,
        onApprove,
        onDeny,
        onApproveAll,
        onDenyAll,
        onOpenDetails,
      })
    );

    // Verify batch buttons in header
    const approveAllBtn = screen.getByText(/✓ Approve All/);
    const denyAllBtn = screen.getByText(/✕ Deny All/);
    expect(approveAllBtn).toBeTruthy();
    expect(denyAllBtn).toBeTruthy();

    // Click Approve All
    fireEvent.click(approveAllBtn);
    expect(onApproveAll).toHaveBeenCalledTimes(1);

    // Shift+D triggers batch denial
    fireEvent.keyDown(window, { key: "D", shiftKey: true });
    expect(onDenyAll).toHaveBeenCalledTimes(1);

    // Rerender with empty tasks -> shows empty state
    rerender(
      React.createElement(ApprovalInboxModal, {
        open: true,
        onClose,
        pendingTasks: [],
        onApprove,
        onDeny,
        onApproveAll,
        onDenyAll,
        onOpenDetails,
      })
    );

    expect(screen.getByText("All security gates cleared")).toBeTruthy();
    expect(screen.getByText(/No high-risk actions are pending review/)).toBeTruthy();
  });

  it("risk-tiers Shift+A batch approval to protect active/destructive tools", () => {
    const onClose = vi.fn();
    const onApprove = vi.fn();
    const onDeny = vi.fn();
    const onOpenDetails = vi.fn();

    const tasks = [
      mockTask({ id: "safe-1", tool: "port_scan", gateLevel: "low", params: { target: "10.0.0.1" } }),
      mockTask({ id: "safe-2", tool: "dns_lookup", gateLevel: "medium", params: { host: "example.com" } }),
      mockTask({ id: "danger-1", tool: "shell_run", gateLevel: "high", params: { command: "rm -rf /" } }),
    ];

    const { rerender } = render(
      React.createElement(ApprovalInboxModal, {
        open: true,
        onClose,
        pendingTasks: tasks,
        onApprove,
        onDeny,
        onOpenDetails,
      })
    );

    // Initial press of Shift+A with mixed tasks approves only low-risk tasks
    fireEvent.keyDown(window, { key: "A", shiftKey: true });
    expect(onApprove).toHaveBeenCalledWith("safe-1");
    expect(onApprove).toHaveBeenCalledWith("safe-2");
    expect(onApprove).not.toHaveBeenCalledWith("danger-1");

    // Rerender with only the remaining high-risk task
    onApprove.mockClear();
    rerender(
      React.createElement(ApprovalInboxModal, {
        open: true,
        onClose,
        pendingTasks: [tasks[2]],
        onApprove,
        onDeny,
        onOpenDetails,
      })
    );

    // First Shift+A on high-risk asks for confirmation (does not approve yet)
    fireEvent.keyDown(window, { key: "A", shiftKey: true });
    expect(onApprove).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toBeTruthy();

    // Second Shift+A confirms and approves the high-risk action
    fireEvent.keyDown(window, { key: "A", shiftKey: true });
    expect(onApprove).toHaveBeenCalledWith("danger-1");
  });

  it("renders inline diff preview with additions/deletions and expandable raw parameters", () => {
    const taskWithDiff = mockTask({
      id: "g-diff-1",
      tool: "file_write",
      gateLevel: "high",
      params: {
        file: "/etc/hosts",
        diff: "--- a/etc/hosts\n+++ b/etc/hosts\n-127.0.0.1 localhost\n+127.0.0.1 target.corp",
      },
    });

    const { container } = render(
      React.createElement(ApprovalInboxModal, {
        open: true,
        onClose: vi.fn(),
        pendingTasks: [taskWithDiff],
        onApprove: vi.fn(),
        onDeny: vi.fn(),
        onOpenDetails: vi.fn(),
      })
    );

    // Verify Diff Preview is rendered
    expect(screen.getByText("DIFF PREVIEW")).toBeTruthy();
    expect(container.querySelector(".approval-diff-line--del")).toBeTruthy();
    expect(container.querySelector(".approval-diff-line--add")).toBeTruthy();
    expect(screen.getByText("-127.0.0.1 localhost")).toBeTruthy();
    expect(screen.getByText("+127.0.0.1 target.corp")).toBeTruthy();

    // Test parameter inspection toggle
    const paramToggle = screen.getByText(/Parameters \(2\)/);
    expect(paramToggle).toBeTruthy();
    expect(container.querySelector(".approval-param-json")).toBeNull();

    // Click toggle to unfold raw JSON
    fireEvent.click(paramToggle);
    expect(container.querySelector(".approval-param-json")).toBeTruthy();
  });
});

describe("Compositor: Sidebar (Expandable, Resizable, Dockable)", () => {
  it("renders when open and supports pinning and resize handle drag", async () => {
    const onNewChat = vi.fn();
    const onOpenTask = vi.fn();
    const onTogglePin = vi.fn();
    const onClose = vi.fn();
    const onResizeWidth = vi.fn();

    let container: HTMLElement;
    let rerender: (ui: React.ReactElement) => void;

    await act(async () => {
      const res = render(
        React.createElement(Sidebar, {
          open: true,
          pinned: true,
          width: 320,
          onResizeWidth,
          onTogglePin,
          onClose,
          onNewChat,
          onOpenTask,
        })
      );
      container = res.container;
      rerender = res.rerender;
    });

    const sidebar = container!.querySelector(".sidebar");
    expect(sidebar).toBeTruthy();
    expect(sidebar?.classList.contains("sidebar-drawer-pinned")).toBe(true);
    expect((sidebar as HTMLElement).style.width).toBe("320px");

    // Pin toggle button
    const pinBtn = screen.getByRole("button", { name: "Unpin sidebar" });
    fireEvent.click(pinBtn);
    expect(onTogglePin).toHaveBeenCalled();

    // Collapse button
    const collapseBtn = screen.getByRole("button", { name: "Collapse sidebar" });
    fireEvent.click(collapseBtn);
    expect(onClose).toHaveBeenCalled();

    // Resize handle
    const resizeHandle = container!.querySelector(".sidebar-resize-handle");
    expect(resizeHandle).toBeTruthy();

    // Trigger drag resize on handle
    fireEvent.mouseDown(resizeHandle!, { clientX: 320 });
    fireEvent.mouseMove(window, { clientX: 370 });
    expect(onResizeWidth).toHaveBeenCalledWith(370);
    fireEvent.mouseUp(window);

    // Rerender as closed
    await act(async () => {
      rerender(
        React.createElement(Sidebar, {
          open: false,
          pinned: true,
          width: 320,
          onResizeWidth,
          onTogglePin,
          onClose,
          onNewChat,
          onOpenTask,
        })
      );
    });
    expect(container!.querySelector(".sidebar")).toBeNull();
  });

  it("renders as overlay drawer when pinned is false", async () => {
    let container: HTMLElement;
    await act(async () => {
      const res = render(
        React.createElement(Sidebar, {
          open: true,
          pinned: false,
          width: 280,
          onNewChat: vi.fn(),
          onOpenTask: vi.fn(),
        })
      );
      container = res.container;
    });

    const sidebar = container!.querySelector(".sidebar");
    expect(sidebar).toBeTruthy();
    expect(sidebar?.classList.contains("sidebar-drawer-overlay")).toBe(true);
    expect(container!.querySelector(".sidebar-backdrop")).toBeTruthy();
  });
});

describe("Compositor: CommandPalette Launcher (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)", () => {
  it("renders launcher with category tabs and executes commands", async () => {
    const onClose = vi.fn();
    const runNewChat = vi.fn();
    const runOpenTask = vi.fn();

    const commands: Command[] = [
      { id: "new-chat", label: "New chat", hint: "Ctrl+N", section: "Actions", run: runNewChat },
      { id: "proj-1", label: "Security Audit Corp", sublabel: "/home/user/corp", section: "Projects", run: vi.fn() },
      { id: "task-1", label: "Port Scan", sublabel: "127.0.0.1", badge: "Running", badgeClass: "pill--info", section: "Tasks", run: runOpenTask },
      { id: "conv-1", label: "Initial Discovery Discussion", section: "Conversations", run: vi.fn() },
    ];

    let container: HTMLElement;
    await act(async () => {
      const res = render(
        React.createElement(CommandPalette, {
          open: true,
          onClose,
          commands,
        })
      );
      container = res.container;
    });

    const palette = container!.querySelector(".palette");
    expect(palette).toBeTruthy();

    // Verify search input
    const input = screen.getByLabelText("Search launcher") as HTMLInputElement;
    expect(input).toBeTruthy();

    // Verify category tabs exist
    expect(screen.getByRole("tab", { name: /All/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Actions/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Tasks/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Projects/ })).toBeTruthy();

    // Search for "port"
    fireEvent.change(input, { target: { value: "port" } });
    expect(screen.getByText("Port Scan")).toBeTruthy();
    expect(screen.getByText("127.0.0.1")).toBeTruthy();
    expect(screen.getByText("Running")).toBeTruthy();

    // Click on Port Scan item to run it
    const taskItem = screen.getByText("Port Scan").closest("button");
    fireEvent.click(taskItem!);
    expect(runOpenTask).toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
  });
});

describe("Compositor: TaskSidebar Keyboard Traversal & Quick Actions (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
  });

  it("renders quick scans launcher when empty and inserts prompt to composer", () => {
    useChatStore.setState({ activeConvId: "conv-123" });
    const onOpenTask = vi.fn();

    render(React.createElement(TaskSidebar, { embedded: true, onOpenTask }));

    expect(screen.getByText("Quick Scans")).toBeTruthy();
    const portScanBtn = screen.getByText("Port Scan");
    expect(portScanBtn).toBeTruthy();

    fireEvent.click(portScanBtn);
    expect(useChatStore.getState().composerText).toContain("open TCP ports");
  });

  it("supports keyboard arrow navigation, selection cursor, and task cancellation", async () => {
    useChatStore.setState({ activeConvId: "conv-123" });
    const cancelSpy = vi.spyOn(wails, "taskCancel").mockResolvedValue(undefined);

    const task1 = mockTask({ id: "t-1", tool: "host_discover", status: "completed", conversationId: "conv-123" });
    const task2 = mockTask({ id: "t-2", tool: "port_scan", status: "running", conversationId: "conv-123" });
    const task3 = mockTask({ id: "t-3", tool: "subdomain_enum", status: "completed", conversationId: "conv-123" });

    useTaskStore.setState({
      tasks: { [task1.id]: task1, [task2.id]: task2, [task3.id]: task3 },
      order: ["t-1", "t-2", "t-3"],
    });

    const onOpenTask = vi.fn();
    const { container } = render(React.createElement(TaskSidebar, { embedded: true, onOpenTask }));

    const listbox = screen.getByRole("listbox", { name: "Tasks list" });
    expect(listbox).toBeTruthy();

    const cards = container.querySelectorAll(".task-sidebar-card");
    expect(cards.length).toBe(3);

    // Initial item has cursor
    expect(cards[0].classList.contains("is-keyboard-cursor")).toBe(true);
    expect(cards[1].classList.contains("is-keyboard-cursor")).toBe(false);

    // Press ArrowDown -> moves cursor to index 1
    fireEvent.keyDown(listbox, { key: "ArrowDown" });
    expect(cards[0].classList.contains("is-keyboard-cursor")).toBe(false);
    expect(cards[1].classList.contains("is-keyboard-cursor")).toBe(true);

    // Press Enter -> opens details for task2
    fireEvent.keyDown(listbox, { key: "Enter" });
    expect(onOpenTask).toHaveBeenCalledWith("t-2");

    // Press 'c' -> cancels running task2
    fireEvent.keyDown(listbox, { key: "c" });
    expect(cancelSpy).toHaveBeenCalledWith("t-2");

    // Press End -> moves cursor to last item (index 2)
    fireEvent.keyDown(listbox, { key: "End" });
    expect(cards[2].classList.contains("is-keyboard-cursor")).toBe(true);

    // Press Home -> returns cursor to first item (index 0)
    fireEvent.keyDown(listbox, { key: "Home" });
    expect(cards[0].classList.contains("is-keyboard-cursor")).toBe(true);
  });
});

describe("Compositor: Sidebar Keyboard Traversal (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    vi.restoreAllMocks();
  });

  it("navigates from search input to conversation items using arrow keys", async () => {
    const convs: wails.Conversation[] = [
      { id: "c-1", title: "Alpha Chat", createdAt: 1, updatedAt: 1 },
      { id: "c-2", title: "Beta Chat", createdAt: 2, updatedAt: 2 },
    ];
    useChatStore.setState({ conversations: convs, activeConvId: "c-1" });

    let container: HTMLElement;
    await act(async () => {
      const res = render(
        React.createElement(Sidebar, {
          open: true,
          onNewChat: vi.fn(),
          onOpenTask: vi.fn(),
        })
      );
      container = res.container;
    });

    const searchInput = screen.getByLabelText("Search chats by title");
    const convButtons = container!.querySelectorAll<HTMLButtonElement>(".sidebar-nav .conv-btn");
    expect(convButtons.length).toBe(2);

    // ArrowDown in search input moves focus to first conv button
    await act(async () => {
      fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    });
    expect(document.activeElement).toBe(convButtons[0]);

    // ArrowDown on conv button moves to next conv button
    await act(async () => {
      fireEvent.keyDown(convButtons[0], { key: "ArrowDown" });
    });
    expect(document.activeElement).toBe(convButtons[1]);

    // ArrowUp on second button moves back to first
    await act(async () => {
      fireEvent.keyDown(convButtons[1], { key: "ArrowUp" });
    });
    expect(document.activeElement).toBe(convButtons[0]);

    // ArrowUp on first button returns focus to search input
    await act(async () => {
      fireEvent.keyDown(convButtons[0], { key: "ArrowUp" });
    });
    expect(document.activeElement).toBe(searchInput);
  });
});

describe("Compositor: Global Keyboard Focus Traversal (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
  });

  it("handles Ctrl+; and Ctrl+' to toggle tile focus between chat and tasks", async () => {
    let container: HTMLElement;
    await act(async () => {
      const res = render(React.createElement(App));
      container = res.container;
    });

    // Default focused tile is chat
    const chatTile = container!.querySelector('[data-tile-id="chat"]');
    const tasksTile = container!.querySelector('[data-tile-id="tasks"]');
    expect(chatTile?.classList.contains("compositor-tile--focused")).toBe(true);
    expect(tasksTile?.classList.contains("compositor-tile--focused")).toBe(false);

    // Press Ctrl+; -> switches to tasks
    await act(async () => {
      fireEvent.keyDown(window, { key: ";", ctrlKey: true });
    });

    expect(chatTile?.classList.contains("compositor-tile--focused")).toBe(false);
    expect(tasksTile?.classList.contains("compositor-tile--focused")).toBe(true);

    // Press Ctrl+' -> switches back to chat
    await act(async () => {
      fireEvent.keyDown(window, { key: "'", ctrlKey: true });
    });

    expect(chatTile?.classList.contains("compositor-tile--focused")).toBe(true);
    expect(tasksTile?.classList.contains("compositor-tile--focused")).toBe(false);
  });
});

describe("Compositor: TaskDetailDrawer Live Output Streaming (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4 & §5)", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useTaskStore.setState({ tasks: {}, order: [], liveLogs: {} });
    vi.restoreAllMocks();
  });

  it("renders virtualized logs with zero layout thrashing, fast filtering, unread badge, and wrapping", async () => {
    const task = mockTask({ id: "drawer-task-1", tool: "port_scan", status: "running" });
    vi.spyOn(wails, "taskGet").mockResolvedValue(task);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([
      { seq: 1, ts: 100, level: "info", msg: "Initiating scan on 192.168.1.1" },
      { seq: 2, ts: 101, level: "warn", msg: "Host returned filtered on port 80" },
      { seq: 3, ts: 102, level: "error", msg: "Connection timed out on port 443" },
    ]);
    vi.spyOn(wails, "taskLogAfter").mockResolvedValue([]);

    useTaskStore.setState({
      tasks: { [task.id]: task },
      order: [task.id],
      liveLogs: {
        [task.id]: [
          { seq: 1, ts: 100, level: "info", msg: "Initiating scan on 192.168.1.1" },
          { seq: 2, ts: 101, level: "warn", msg: "Host returned filtered on port 80" },
          { seq: 3, ts: 102, level: "error", msg: "Connection timed out on port 443" },
        ],
      },
    });

    let container: HTMLElement;
    await act(async () => {
      const res = render(
        React.createElement(TaskDetailDrawer, {
          taskId: "drawer-task-1",
          onClose: vi.fn(),
        })
      );
      container = res.container;
    });

    // Switch to Logs tab
    const logsTabBtn = screen.getByRole("tab", { name: /logs/i });
    await act(async () => {
      fireEvent.click(logsTabBtn);
    });

    expect(screen.getByText("Initiating scan on 192.168.1.1")).toBeTruthy();
    expect(screen.getByText("Host returned filtered on port 80")).toBeTruthy();
    expect(screen.getByText("Connection timed out on port 443")).toBeTruthy();

    // Test level filter
    const levelSelect = screen.getByLabelText("Filter log level") as HTMLSelectElement;
    await act(async () => {
      fireEvent.change(levelSelect, { target: { value: "error" } });
    });

    expect(screen.queryByText("Initiating scan on 192.168.1.1")).toBeNull();
    expect(screen.getByText("Connection timed out on port 443")).toBeTruthy();

    // Reset level filter
    await act(async () => {
      fireEvent.change(levelSelect, { target: { value: "" } });
    });

    // Test text filter
    const searchInput = screen.getByLabelText("Filter log text") as HTMLInputElement;
    await act(async () => {
      fireEvent.change(searchInput, { target: { value: "port 80" } });
    });

    expect(screen.getByText("Host returned filtered on port 80")).toBeTruthy();
    expect(screen.queryByText("Initiating scan on 192.168.1.1")).toBeNull();

    // Test clear search
    const clearBtn = screen.getByTitle("Clear search");
    await act(async () => {
      fireEvent.click(clearBtn);
    });
    expect(screen.getByText("Initiating scan on 192.168.1.1")).toBeTruthy();

    // Test Wrap toggle
    const wrapCheckbox = screen.getByLabelText("Wrap") as HTMLInputElement;
    await act(async () => {
      fireEvent.click(wrapCheckbox);
    });
    expect(container!.querySelector(".log-line--virtual.is-wrapped")).toBeTruthy();
  });
});

describe("Compositor: Traffic Lights, Window Chrome & Responsive Canvas (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §1 & §4)", () => {
  it("renders 3-dot window traffic lights with correct glowing and active states", () => {
    // 1. Running state: green dot pulses
    const { container: cRun } = render(React.createElement(TaskTrafficLights, { status: "running" }));
    const dotsRun = cRun.querySelectorAll(".traffic-dot");
    expect(dotsRun.length).toBe(3);
    expect(dotsRun[0].classList.contains("traffic-dot--red")).toBe(true);
    expect(dotsRun[1].classList.contains("traffic-dot--amber")).toBe(true);
    expect(dotsRun[2].classList.contains("traffic-dot--green")).toBe(true);
    expect(dotsRun[2].classList.contains("is-pulsing")).toBe(true);
    expect(dotsRun[2].classList.contains("traffic-dot--info")).toBe(true);

    // 2. Completed state: green dot solid ok
    const { container: cOk } = render(React.createElement(TaskTrafficLights, { status: "completed" }));
    const dotsOk = cOk.querySelectorAll(".traffic-dot");
    expect(dotsOk[2].classList.contains("traffic-dot--ok")).toBe(true);
    expect(dotsOk[2].classList.contains("is-active")).toBe(true);
    expect(dotsOk[2].classList.contains("is-pulsing")).toBe(false);

    // 3. Paused / Warning state: amber dot active
    const { container: cWarn } = render(React.createElement(TaskTrafficLights, { status: "paused" }));
    const dotsWarn = cWarn.querySelectorAll(".traffic-dot");
    expect(dotsWarn[1].classList.contains("traffic-dot--warn")).toBe(true);
    expect(dotsWarn[1].classList.contains("is-active")).toBe(true);

    // 4. Failed state: red dot active error
    const { container: cErr } = render(React.createElement(TaskTrafficLights, { status: "failed" }));
    const dotsErr = cErr.querySelectorAll(".traffic-dot");
    expect(dotsErr[0].classList.contains("traffic-dot--err")).toBe(true);
    expect(dotsErr[0].classList.contains("is-active")).toBe(true);
  });

  it("Tile header renders window titlebar indicator dot reflecting focus state", () => {
    // Focused tile
    const { container: cFocused } = render(
      React.createElement(Tile, {
        id: "chat",
        title: "Chat",
        focused: true,
        onFocus: vi.fn(),
        soloed: false,
      })
    );
    const dotFocused = cFocused.querySelector(".tile-traffic-dot");
    expect(dotFocused).toBeTruthy();
    expect(dotFocused?.classList.contains("is-focused")).toBe(true);

    // Inactive tile
    const { container: cInactive } = render(
      React.createElement(Tile, {
        id: "tasks",
        title: "Tasks",
        focused: false,
        onFocus: vi.fn(),
        soloed: false,
      })
    );
    const dotInactive = cInactive.querySelector(".tile-traffic-dot");
    expect(dotInactive).toBeTruthy();
    expect(dotInactive?.classList.contains("is-focused")).toBe(false);
  });

  it("StatusBar exposes responsive elements for graceful viewport collapsing", () => {
    const { container } = render(
      React.createElement(StatusBar, {
        activeWorkspace: 1,
        onCycleWorkspace: vi.fn(),
        workspacePath: "/test/project",
        workspaceDbSize: 1048576,
        focusedTile: "chat",
        soloTile: null,
        providerStatus: { ok: true, latencyMs: 12, error: undefined },
        pendingApprovalsCount: 2,
        onOpenApprovals: vi.fn(),
        runningTasksCount: 1,
        onToggleTasks: vi.fn(),
        onOpenPalette: vi.fn(),
      })
    );

    expect(container.querySelector(".statusbar-project-name")?.textContent).toBe("/test/project");
    expect(container.querySelector(".statusbar-project-size")).toBeTruthy();
    expect(container.querySelector(".statusbar-widget--palette")).toBeTruthy();
    expect(container.querySelector(".statusbar-widget--warn")).toBeTruthy();
  });

  describe("Compositor: ContextMenu Desktop Behavior", () => {
    it("suppresses default browser context menu and renders desktop menu on text inputs", () => {
      const { container } = render(
        React.createElement("div", null,
          React.createElement("input", { "data-testid": "test-input", defaultValue: "hello world" }),
          React.createElement(ContextMenu, {})
        )
      );

      const input = screen.getByTestId("test-input") as HTMLInputElement;

      // Simulate right click on input
      const event = new MouseEvent("contextmenu", {
        bubbles: true,
        cancelable: true,
        clientX: 100,
        clientY: 150,
      });

      act(() => {
        input.dispatchEvent(event);
      });

      // Default browser menu must be prevented
      expect(event.defaultPrevented).toBe(true);

      // Desktop menu should be open
      const menu = container.querySelector(".compositor-context-menu");
      expect(menu).toBeTruthy();
      expect(menu?.textContent).toContain("Cut");
      expect(menu?.textContent).toContain("Copy");
      expect(menu?.textContent).toContain("Paste");
      expect(menu?.textContent).toContain("Select All");

      // Pressing Escape closes it
      act(() => {
        window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
      });
      expect(container.querySelector(".compositor-context-menu")).toBeNull();
    });

    it("renders task-specific options when right clicking a task card", () => {
      const onOpenTask = vi.fn();
      const { container } = render(
        React.createElement("div", null,
          React.createElement("div", {
            "data-testid": "task-test-456",
            className: "task-sidebar-card",
          },
            React.createElement("span", { className: "task-sidebar-tool-name" }, "shell_exec")
          ),
          React.createElement(ContextMenu, { onOpenTask })
        )
      );

      const card = screen.getByTestId("task-test-456");
      const event = new MouseEvent("contextmenu", {
        bubbles: true,
        cancelable: true,
        clientX: 200,
        clientY: 200,
      });

      act(() => {
        card.dispatchEvent(event);
      });

      expect(event.defaultPrevented).toBe(true);

      const menu = container.querySelector(".compositor-context-menu");
      expect(menu).toBeTruthy();
      expect(menu?.textContent).toContain("Open Task Details");
      expect(menu?.textContent).toContain("Copy Task ID");

      // Clicking Open Task Details
      const openBtn = screen.getByRole("menuitem", { name: /Open Task Details/i });
      act(() => {
        fireEvent.click(openBtn);
      });

      expect(onOpenTask).toHaveBeenCalledWith("test-456");
      expect(container.querySelector(".compositor-context-menu")).toBeNull();
    });
  });

  describe("Compositor: SettingsPage Full-Window View", () => {
    it("renders full-window settings page with 'Back to workspace' button and responds to click & Escape", () => {
      const onClose = vi.fn();
      const onToggleTheme = vi.fn();
      const onToggleNativeBypass = vi.fn();
      const onToggleShowThinking = vi.fn();
      const onToggleSmartAgent = vi.fn();

      const { container } = render(
        React.createElement(SettingsPage, {
          open: true,
          theme: "dark",
          nativeBypass: false,
          showThinking: true,
          smartAgent: false,
          onClose,
          onToggleTheme,
          onToggleNativeBypass,
          onToggleShowThinking,
          onToggleSmartAgent,
        })
      );

      // Verify full-window root class exists
      const page = container.querySelector(".settings-page");
      expect(page).toBeTruthy();

      // Verify 'Back to workspace' button is present
      const backBtn = screen.getByRole("button", { name: /Back to workspace/i });
      expect(backBtn).toBeTruthy();
      expect(backBtn.textContent).toContain("Back to workspace");
      expect(backBtn).toHaveAttribute("aria-keyshortcuts", "Escape");

      // Clicking 'Back to workspace' calls onClose
      fireEvent.click(backBtn);
      expect(onClose).toHaveBeenCalledTimes(1);

      // Pressing Escape calls onClose
      act(() => {
        window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
      });
      expect(onClose).toHaveBeenCalledTimes(2);

      // Verify Category navigation: pure category tabs, General is the default
      expect(screen.getByText("Application")).toBeTruthy();
      const basicTab = screen.getByRole("button", { name: /General/i });
      expect(basicTab.classList.contains("is-active")).toBe(true);
      expect(screen.getByRole("button", { name: /AI Runtime/i })).toBeTruthy();
      expect(screen.getByRole("button", { name: /Execution/i })).toBeTruthy();
      expect(screen.getByRole("button", { name: /^Platforms$/i })).toBeTruthy();
      expect(screen.getByRole("button", { name: /Connections/i })).toBeTruthy();
      expect(screen.getByRole("button", { name: /Security & Privacy/i })).toBeTruthy();

      // General carries the appearance basics (theme + font scale)
      expect(screen.getByText("Zoom")).toBeTruthy();
      // …and the model-thinking performance switch.
      expect(screen.getByText("Show thought process")).toBeTruthy();

      // Switching category shows only that category's settings
      const privacyTab = screen.getByRole("button", { name: /Security & Privacy/i });
      fireEvent.click(privacyTab);
      expect(privacyTab.classList.contains("is-active")).toBe(true);
      expect(basicTab.classList.contains("is-active")).toBe(false);
      expect(screen.getByRole("heading", { name: "Audit trail and data" })).toBeVisible();
      expect(screen.getByRole("button", { name: "Export audit log (JSONL)" })).toBeEnabled();
      expect(screen.queryByText("Zoom")).toBeNull();
    });

    it("returns null when open is false", () => {
      const { container } = render(
        React.createElement(SettingsPage, {
          open: false,
          theme: "dark",
          nativeBypass: false,
          showThinking: true,
          smartAgent: false,
          onClose: vi.fn(),
          onToggleTheme: vi.fn(),
          onToggleNativeBypass: vi.fn(),
          onToggleShowThinking: vi.fn(),
          onToggleSmartAgent: vi.fn(),
        })
      );
      expect(container.firstChild).toBeNull();
    });
  });

  describe("Compositor: Composer Input Form & Approval Mode", () => {
    it("renders textarea at base compact height on first render without auto-expansion", async () => {
      useChatStore.setState({ composerText: "" });
      let container: HTMLElement;
      await act(async () => {
        const res = render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
        container = res.container;
      });

      const textarea = container!.querySelector<HTMLTextAreaElement>("#chat-composer-input");
      expect(textarea).toBeTruthy();
      // Should not be expanded to large scrollHeight
      expect(textarea?.style.height).toBe("28px");
    });

    it("keeps the prompt textarea on its own row above the control row", async () => {
      useChatStore.setState({ composerText: "" });
      let container: HTMLElement;
      await act(async () => {
        const res = render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
        container = res.container;
      });

      const composer = container!.querySelector<HTMLElement>(".composer");
      const inputRow = composer!.querySelector<HTMLElement>(".composer-input-wrap");
      const controls = composer!.querySelector<HTMLElement>(".composer-controls");

      // The composer deck stacks: prompt row first, controls row second.
      expect(composer!.children[0]).toBe(inputRow);
      expect(composer!.children[1]).toBe(controls);

      // Textarea lives in the top row; mode/attach/send in the bottom row.
      expect(inputRow!.contains(composer!.querySelector("#chat-composer-input"))).toBe(true);
      expect(inputRow!.querySelector(".btn-send")).toBeNull();
      expect(controls!.querySelector(".mode-trigger")).toBeTruthy();
      expect(controls!.querySelector(".btn-send")).toBeTruthy();
      const toolbar = within(controls!);
      expect(toolbar.getByRole("button", { name: /^Attach file$/ })).toBeInTheDocument();
      expect(toolbar.getByRole("button", { name: "Attach working folder" })).toBeInTheDocument();
      expect(toolbar.getByRole("button", { name: "Attach file as reference" })).toBeInTheDocument();
    });

    it("allows clicking approval mode button, selecting mode, and dismissing via click outside / Escape", async () => {
      useChatStore.setState({ activeConvId: null }); // Test without active conversation!
      let container: HTMLElement;
      await act(async () => {
        const res = render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
        container = res.container;
      });

      const modeBtn = screen.getByRole("button", { name: /Agent mode:/i });
      expect(modeBtn).toBeTruthy();
      expect(modeBtn.textContent).toContain("Standard");

      // Click to open approval mode menu
      await act(async () => {
        fireEvent.click(modeBtn);
      });
      expect(screen.getByRole("menu", { name: "Agent mode" })).toBeTruthy();

      // Premium dropdown structure: header, icon tiles, radio semantics
      expect(screen.getByText("Approval mode")).toBeTruthy();
      expect(screen.getByText("What the agent may do without asking")).toBeTruthy();
      const radios = screen.getAllByRole("menuitemradio");
      expect(radios.length).toBe(4);
      expect(container!.querySelectorAll(".mode-item-icon").length).toBe(4);
      // Active item is checked; hints are English
      const standardRadio = screen.getByRole("menuitemradio", { name: /Standard/i });
      expect(standardRadio.getAttribute("aria-checked")).toBe("true");
      expect(screen.getByText("High-risk commands ask for approval")).toBeTruthy();
      expect(container!.querySelector(".mode-item-check")).toBeTruthy();

      // Click Cautious mode
      const cautiousItem = screen.getByRole("menuitemradio", { name: /Cautious/i });
      await act(async () => {
        fireEvent.click(cautiousItem);
      });

      // Mode menu should close and mode button should update to Cautious
      expect(container!.querySelector(".mode-menu")).toBeNull();
      expect(modeBtn.textContent).toContain("Cautious");

      // Re-open menu
      await act(async () => {
        fireEvent.click(modeBtn);
      });
      expect(screen.getByRole("menu", { name: "Agent mode" })).toBeTruthy();

      // Dismiss via Escape
      await act(async () => {
        window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
      });
      expect(container!.querySelector(".mode-menu")).toBeNull();
    });

    it("navigates the mode menu with arrow keys (roving focus)", async () => {
      useChatStore.setState({ activeConvId: null, autonomyMode: "standard" });
      let container: HTMLElement;
      await act(async () => {
        const res = render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
        container = res.container;
      });

      const modeBtn = screen.getByRole("button", { name: /Agent mode:/i });
      await act(async () => {
        fireEvent.click(modeBtn);
      });

      const menu = screen.getByRole("menu", { name: "Agent mode" });
      const items = screen.getAllByRole("menuitemradio") as HTMLButtonElement[];
      expect(items.length).toBe(4);

      expect(document.activeElement).toBe(items[2]);
      fireEvent.keyDown(menu, { key: "ArrowDown" });
      expect(document.activeElement).toBe(items[3]);
      fireEvent.keyDown(menu, { key: "ArrowDown" });
      expect(document.activeElement).toBe(items[0]);
      fireEvent.keyDown(menu, { key: "ArrowUp" });
      expect(document.activeElement).toBe(items[3]);
      fireEvent.keyDown(menu, { key: "Home" });
      expect(document.activeElement).toBe(items[0]);
      fireEvent.keyDown(menu, { key: "End" });
      expect(document.activeElement).toBe(items[3]);

      // Clean up the open menu
      await act(async () => {
        window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
      });
      expect(container!.querySelector(".mode-menu")).toBeNull();
    });
  });

  describe("Compositor: Composer @ Mention Picker", () => {
    const mentionItems = [
      { ref: "chal", kind: "folder", sizeBytes: 0, dir: true },
      { ref: "targets.txt", kind: "targets", sizeBytes: 30, dir: false },
      { ref: "flag.png", kind: "sample", sizeBytes: 10, dir: false },
    ];

    it("opens on @, lists conversation files, inserts the exact ref", async () => {
      useChatStore.setState({ composerText: "@", activeConvId: null, attachments: [] });
      const spy = vi.spyOn(wails, "conversationMentions").mockResolvedValue(mentionItems);
      let container: HTMLElement;
      await act(async () => {
        const res = render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
        container = res.container;
      });
      // Fetch resolved → picker with all three items
      await act(async () => {});
      const menu = screen.getByRole("listbox", { name: "Mention files" });
      expect(menu).toBeTruthy();
      expect(screen.getByText("Files in this conversation")).toBeTruthy();
      const options = screen.getAllByRole("option");
      expect(options.length).toBe(3);
      // Folders sort first
      expect(options[0].textContent).toContain("@chal");

      // Enter accepts the active item → textarea gets "@chal/"
      const textarea = container!.querySelector<HTMLTextAreaElement>("#chat-composer-input")!;
      await act(async () => {
        fireEvent.keyDown(textarea, { key: "Enter" });
      });
      expect(useChatStore.getState().composerText).toBe("@chal/");
      // Folder drill-in keeps the picker open and fetches that root
      expect(spy).toHaveBeenCalledWith("", "chal", []);
      spy.mockRestore();
    });

    it("filters as you type and completes a file with a trailing space", async () => {
      useChatStore.setState({ composerText: "@fla", activeConvId: null, attachments: [] });
      const spy = vi.spyOn(wails, "conversationMentions").mockResolvedValue(mentionItems);
      let container: HTMLElement;
      await act(async () => {
        const res = render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
        container = res.container;
      });
      await act(async () => {});
      const options = screen.getAllByRole("option");
      expect(options.length).toBe(1);
      expect(options[0].textContent).toContain("@flag.png");

      const textarea = container!.querySelector<HTMLTextAreaElement>("#chat-composer-input")!;
      await act(async () => {
        fireEvent.keyDown(textarea, { key: "Enter" });
      });
      expect(useChatStore.getState().composerText).toBe("@flag.png ");
      expect(container!.querySelector(".mention-menu")).toBeNull();
      spy.mockRestore();
    });

    it("navigates with arrow keys and closes with Escape without clearing text", async () => {
      useChatStore.setState({ composerText: "@", activeConvId: null, attachments: [] });
      const spy = vi.spyOn(wails, "conversationMentions").mockResolvedValue(mentionItems);
      let container: HTMLElement;
      await act(async () => {
        const res = render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
        container = res.container;
      });
      await act(async () => {});
      const textarea = container!.querySelector<HTMLTextAreaElement>("#chat-composer-input")!;

      // ArrowDown moves the highlight; ArrowUp wraps
      await act(async () => {
        fireEvent.keyDown(textarea, { key: "ArrowDown" });
      });
      expect(container!.querySelectorAll(".mention-item")[1].className).toContain("is-active");
      await act(async () => {
        fireEvent.keyDown(textarea, { key: "ArrowDown" });
      });
      await act(async () => {
        fireEvent.keyDown(textarea, { key: "ArrowDown" });
      });
      // 3 items: index wrapped back to 0
      expect(container!.querySelectorAll(".mention-item")[0].className).toContain("is-active");

      // Escape closes the picker but keeps the typed text
      await act(async () => {
        fireEvent.keyDown(textarea, { key: "Escape" });
      });
      expect(container!.querySelector(".mention-menu")).toBeNull();
      expect(useChatStore.getState().composerText).toBe("@");
      spy.mockRestore();
    });

    it("keeps the active file suggestion stable during composition and allows reverse Tab", async () => {
      useChatStore.setState({ composerText: "@", activeConvId: null, attachments: [] });
      const mentions = vi.spyOn(wails, "conversationMentions").mockResolvedValue(mentionItems);
      render(React.createElement(Composer, { disabled: false, onEnsureConversation: vi.fn() }));
      const menu = await screen.findByRole("listbox", { name: "Mention files" });
      const editor = screen.getByRole("textbox", { name: "Message" });
      const [first, second] = screen.getAllByRole("option");
      const shortcut = vi.fn();
      window.addEventListener("keydown", shortcut);
      try {
        fireEvent.compositionStart(editor);
        for (const key of ["ArrowDown", "ArrowUp", "Enter", "Tab", "Escape"]) {
          expect(fireEvent.keyDown(editor, { key })).toBe(true);
        }
        expect(shortcut).not.toHaveBeenCalled();
        expect(editor).toHaveValue("@");
        expect(first).toHaveAttribute("aria-selected", "true");
        expect(editor).toHaveAttribute("aria-controls", menu.id);
        expect(editor).toHaveAttribute("aria-activedescendant", first.id);

        fireEvent.compositionEnd(editor);
        expect(fireEvent.keyDown(editor, { key: "Tab", shiftKey: true })).toBe(true);
        expect(editor).toHaveValue("@");
        fireEvent.keyDown(editor, { key: "ArrowDown" });
        expect(second).toHaveAttribute("aria-selected", "true");
        expect(editor).toHaveAttribute("aria-activedescendant", second.id);
        fireEvent.keyDown(editor, { key: "Enter" });
        expect(editor).toHaveValue("@flag.png ");
        expect(editor).not.toHaveAttribute("aria-activedescendant");
      } finally {
        window.removeEventListener("keydown", shortcut);
        mentions.mockRestore();
      }
    });

    it("passes staged attachment ids so a just-attached file is mentionable", async () => {
      useChatStore.setState({
        composerText: "@",
        activeConvId: "conv-1",
        attachments: [
          { id: "a_1", filename: "fresh.bin", path: "/tmp/fresh.bin", sizeBytes: 5, lineCount: 0, kind: "sample" },
        ],
      });
      const spy = vi
        .spyOn(wails, "conversationMentions")
        .mockResolvedValue([{ ref: "fresh.bin", kind: "sample", sizeBytes: 5, dir: false }]);
      await act(async () => {
        render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
      });
      await act(async () => {});
      expect(spy).toHaveBeenCalledWith("conv-1", "", ["a_1"]);
      expect(screen.getByText("@fresh.bin")).toBeTruthy();
      spy.mockRestore();
    });

    it("does not open on an email address (@ in the middle of a word)", async () => {
      useChatStore.setState({ composerText: "user@host", activeConvId: null, attachments: [] });
      const spy = vi.spyOn(wails, "conversationMentions").mockResolvedValue(mentionItems);
      let container: HTMLElement;
      await act(async () => {
        const res = render(
          React.createElement(Composer, {
            disabled: false,
            onEnsureConversation: vi.fn(),
          })
        );
        container = res.container;
      });
      await act(async () => {});
      expect(container!.querySelector(".mention-menu")).toBeNull();
      expect(spy).not.toHaveBeenCalled();
      spy.mockRestore();
    });
  });
});








