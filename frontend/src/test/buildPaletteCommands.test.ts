import { describe, it, expect, vi } from "vitest";
import {
  buildPaletteCommands,
  type BuildPaletteCommandsInput,
  type PaletteCommandActions,
} from "../app/palette/buildPaletteCommands";
import type { Command } from "../components/CommandPalette";
import { modKeyLabel } from "../lib/platform";
import type { Conversation, TaskDTO, WorkspaceEntry } from "../lib/wails";

function makeActions(): PaletteCommandActions {
  return {
    goHome: vi.fn(),
    openOperations: vi.fn(),
    openCreateProject: vi.fn(),
    newChat: vi.fn(),
    newPrivateChat: vi.fn(),
    focusComposer: vi.fn(),
    selectWorkspace: vi.fn(),
    switchTileFocus: vi.fn(),
    toggleSolo: vi.fn(),
    openApprovals: vi.fn(),
    toggleTasks: vi.fn(),
    toggleSidebar: vi.fn(),
    openSettings: vi.fn(),
    openShortcuts: vi.fn(),
    openAttackMatrix: vi.fn(),
    exportConversationReport: vi.fn(),
    notifyExportUnavailable: vi.fn(),
    cancelActiveTask: vi.fn(),
    openConversation: vi.fn(),
    openProjectWorkspace: vi.fn(),
    newChatInProject: vi.fn(),
    openTaskDrawer: vi.fn(),
  };
}

function conversation(id: string, updatedAt: number, overrides: Partial<Conversation> = {}): Conversation {
  return {
    id,
    title: `Chat ${id}`,
    createdAt: 1,
    updatedAt,
    ...overrides,
  };
}

function project(id: string, name: string, path: string): WorkspaceEntry {
  return { id, name, path };
}

function task(id: string, createdAt: number, overrides: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id,
    tool: "port_scan",
    toolVersion: "1.0.0",
    status: "running",
    workdir: "/tmp",
    createdAt,
    counters: {},
    params: {},
    ...overrides,
  };
}

function build(overrides: Partial<BuildPaletteCommandsInput> = {}) {
  const actions = overrides.actions ?? makeActions();
  const commands = buildPaletteCommands({
    conversations: [],
    projects: [],
    tasks: {},
    activeConvId: null,
    focusedTile: "chat",
    ...overrides,
    actions,
  });
  return { commands, actions };
}

function byId(commands: Command[], id: string): Command {
  const cmd = commands.find((c) => c.id === id);
  if (!cmd) throw new Error(`missing command ${id}`);
  return cmd;
}

describe("buildPaletteCommands — application actions", () => {
  it("generates all action commands in their original order with labels and hints", () => {
    const { commands } = build();
    const expected: Array<{ id: string; label: string; hint?: string }> = [
      { id: "home", label: "Home / Command Center" },
      { id: "operations", label: "Operations workspace" },
      { id: "create-project", label: "Create project" },
      { id: "new-chat", label: "New chat", hint: modKeyLabel("N") },
      { id: "new-private-chat", label: "New private session", hint: modKeyLabel("Shift+N") },
      { id: "focus-composer", label: "Focus composer prompt", hint: "Ctrl+I" },
      { id: "ws-1", label: "Workspace 1: Chat Solo", hint: "Ctrl+1" },
      { id: "ws-2", label: "Workspace 2: Split View", hint: "Ctrl+2" },
      { id: "ws-3", label: "Workspace 3: Tasks Solo", hint: "Ctrl+3" },
      { id: "toggle-tile-focus", label: "Move focus between tiles", hint: "Ctrl+;" },
      { id: "solo-tile", label: "Solo / restore focused tile", hint: "Ctrl+\\" },
      { id: "approval-inbox", label: "Security gate approvals inbox", hint: "Ctrl+G" },
      { id: "toggle-tasks", label: "Toggle tasks panel", hint: "Ctrl+Shift+T" },
      { id: "toggle-sidebar", label: "Toggle navigation sidebar", hint: "Ctrl+B" },
      { id: "open-skills", label: "Open Library Skills" },
      { id: "open-playbooks", label: "Open Library Playbooks" },
      { id: "open-runtime", label: "Open AI Runtime" },
      { id: "open-connections", label: "Open Connections" },
      { id: "open-settings", label: "Open settings" },
      { id: "shortcuts", label: "Keyboard shortcuts & cheatsheet", hint: "Ctrl+/" },
      { id: "attack-matrix", label: "ATT&CK coverage matrix", hint: "Ctrl+Shift+A" },
      { id: "export-report", label: "Export conversation report (HTML)" },
      { id: "cancel-task", label: "Cancel active task", hint: "Ctrl+Shift+C" },
    ];

    expect(commands.map((c) => c.id)).toEqual(expected.map((e) => e.id));
    for (const want of expected) {
      const got = byId(commands, want.id);
      expect(got.label).toBe(want.label);
      expect(got.section).toBe("Actions");
      expect(got.hint).toBe(want.hint);
    }
  });

  it("invokes every supplied action callback for its command", () => {
    const actions = makeActions();
    const conv = conversation("c1", 10);
    const proj = project("p1", "Acme", "/w/acme");
    const t = task("t1", 100);
    const { commands } = build({
      actions,
      conversations: [conv],
      projects: [proj],
      tasks: { [t.id]: t },
      activeConvId: conv.id,
      focusedTile: "tasks",
    });

    byId(commands, "home").run();
    expect(actions.goHome).toHaveBeenCalledTimes(1);

    byId(commands, "operations").run();
    expect(actions.openOperations).toHaveBeenCalledWith(null);

    byId(commands, "create-project").run();
    expect(actions.openCreateProject).toHaveBeenCalledTimes(1);

    byId(commands, "new-chat").run();
    expect(actions.newChat).toHaveBeenCalledTimes(1);

    byId(commands, "new-private-chat").run();
    expect(actions.newPrivateChat).toHaveBeenCalledTimes(1);

    byId(commands, "focus-composer").run();
    expect(actions.focusComposer).toHaveBeenCalledTimes(1);

    byId(commands, "ws-1").run();
    byId(commands, "ws-2").run();
    byId(commands, "ws-3").run();
    expect(actions.selectWorkspace).toHaveBeenNthCalledWith(1, 1);
    expect(actions.selectWorkspace).toHaveBeenNthCalledWith(2, 2);
    expect(actions.selectWorkspace).toHaveBeenNthCalledWith(3, 3);

    byId(commands, "toggle-tile-focus").run();
    expect(actions.switchTileFocus).toHaveBeenCalledWith(undefined, true);

    byId(commands, "solo-tile").run();
    expect(actions.toggleSolo).toHaveBeenCalledWith("tasks");

    byId(commands, "approval-inbox").run();
    expect(actions.openApprovals).toHaveBeenCalledTimes(1);

    byId(commands, "toggle-tasks").run();
    expect(actions.toggleTasks).toHaveBeenCalledTimes(1);

    byId(commands, "toggle-sidebar").run();
    expect(actions.toggleSidebar).toHaveBeenCalledTimes(1);

    byId(commands, "open-settings").run();
    expect(actions.openSettings).toHaveBeenCalledTimes(1);

    byId(commands, "shortcuts").run();
    expect(actions.openShortcuts).toHaveBeenCalledTimes(1);

    byId(commands, "attack-matrix").run();
    expect(actions.openAttackMatrix).toHaveBeenCalledTimes(1);

    byId(commands, "export-report").run();
    expect(actions.exportConversationReport).toHaveBeenCalledWith("c1");

    byId(commands, "cancel-task").run();
    expect(actions.cancelActiveTask).toHaveBeenCalledTimes(1);

    const switchFocusMock = vi.mocked(actions.switchTileFocus);
    const openConversationMock = vi.mocked(actions.openConversation);
    switchFocusMock.mockClear();
    openConversationMock.mockClear();
    byId(commands, "conv-c1").run();
    expect(actions.switchTileFocus).toHaveBeenCalledWith("chat");
    expect(actions.openConversation).toHaveBeenCalledWith("c1");
    expect(switchFocusMock.mock.invocationCallOrder[0]).toBeLessThan(
      openConversationMock.mock.invocationCallOrder[0],
    );

    byId(commands, "project-p1").run();
    expect(actions.openProjectWorkspace).toHaveBeenCalledWith(proj);

    byId(commands, "project-new-chat-p1").run();
    expect(actions.newChatInProject).toHaveBeenCalledWith("p1");

    byId(commands, "task-t1").run();
    expect(actions.openTaskDrawer).toHaveBeenCalledWith("t1");
  });

  it("preserves export-report active-conversation and private-session restrictions", () => {
    const normal = conversation("c-normal", 10);
    const privateConv = conversation("c-private", 20, { ephemeral: true });

    const none = build({ conversations: [normal, privateConv], activeConvId: null });
    byId(none.commands, "export-report").run();
    expect(none.actions.exportConversationReport).not.toHaveBeenCalled();
    expect(none.actions.notifyExportUnavailable).not.toHaveBeenCalled();

    const privateRun = build({
      conversations: [normal, privateConv],
      activeConvId: privateConv.id,
    });
    byId(privateRun.commands, "export-report").run();
    expect(privateRun.actions.notifyExportUnavailable).toHaveBeenCalledTimes(1);
    expect(privateRun.actions.exportConversationReport).not.toHaveBeenCalled();

    const normalRun = build({
      conversations: [normal, privateConv],
      activeConvId: normal.id,
    });
    byId(normalRun.commands, "export-report").run();
    expect(normalRun.actions.exportConversationReport).toHaveBeenCalledWith(normal.id);
    expect(normalRun.actions.notifyExportUnavailable).not.toHaveBeenCalled();
  });
});

describe("buildPaletteCommands — conversations, projects, and tasks", () => {
  it("sorts conversations by updatedAt descending and caps at 20", () => {
    const conversations = Array.from({ length: 25 }, (_, i) =>
      conversation(String(i + 1).padStart(2, "0"), i + 1, {
        title: i === 0 ? "" : `Conversation ${i + 1}`,
      }),
    );
    const { commands } = build({ conversations });
    const convCommands = commands.filter((c) => c.section === "Conversations");

    expect(convCommands).toHaveLength(20);
    expect(convCommands.map((c) => c.id)).toEqual(
      Array.from({ length: 20 }, (_, i) => `conv-${String(25 - i).padStart(2, "0")}`),
    );
    expect(convCommands[0]).toMatchObject({
      label: "Conversation 25",
      sublabel: "25",
      section: "Conversations",
    });
    expect(convCommands[19]).toMatchObject({
      id: "conv-06",
      label: "Conversation 6",
      sublabel: "06",
    });

    const untitled = build({ conversations: [conversations[0]] });
    expect(byId(untitled.commands, "conv-01").label).toBe("Untitled chat");
  });

  it("generates open and new-chat commands for every project in order", () => {
    const projects = [
      project("p1", "Acme", "/w/acme"),
      project("p2", "Beta", "/w/beta"),
    ];
    const { commands } = build({ projects });
    const projectCommands = commands.filter((c) => c.section === "Projects");

    expect(projectCommands).toHaveLength(4);
    expect(projectCommands.map((c) => c.id)).toEqual([
      "project-p1",
      "project-new-chat-p1",
      "project-p2",
      "project-new-chat-p2",
    ]);
    expect(projectCommands[0]).toMatchObject({
      label: "Acme",
      sublabel: "/w/acme",
      hint: "Open workspace",
    });
    expect(projectCommands[1]).toMatchObject({
      label: "New chat in Acme",
      sublabel: "/w/acme",
    });
  });

  it("sorts tasks by createdAt descending, caps at 30, and preserves display fields", () => {
    const tasks: Record<string, TaskDTO> = {};
    for (let i = 1; i <= 35; i++) {
      const id = `t${String(i).padStart(2, "0")}`;
      tasks[id] = task(id, i, {
        tool: i === 35 ? "mcp_burp__burp_scan" : "port_scan",
        status: i === 35 ? "failed" : "running",
      });
    }
    const { commands } = build({ tasks });
    const taskCommands = commands.filter((c) => c.section === "Tasks");

    expect(taskCommands).toHaveLength(30);
    expect(taskCommands.map((c) => c.id)).toEqual(
      Array.from({ length: 30 }, (_, i) => `task-t${String(35 - i).padStart(2, "0")}`),
    );
    expect(taskCommands[0]).toMatchObject({
      id: "task-t35",
      label: "Burp Scan",
      badge: "Failed",
      badgeClass: "pill pill--error",
      section: "Tasks",
    });
    expect(taskCommands[29]?.id).toBe("task-t06");
  });

  it("preserves task subtitle fallback order", () => {
    const tasks: Record<string, TaskDTO> = {
      t_cmd: task("t_cmd", 1, { params: { command: "nmap -sV host" } }),
      t_targets_array: task("t_targets_array", 2, {
        params: { targets: ["10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4"] },
      }),
      t_targets_string: task("t_targets_string", 3, { params: { targets: "example.com" } }),
      t_domain: task("t_domain", 4, { params: { domain: "example.internal" } }),
      t_fallback: task("t_fallback", 5, { params: {} }),
    };
    const { commands } = build({ tasks });
    expect(byId(commands, "task-t_cmd").sublabel).toBe("nmap -sV host");
    expect(byId(commands, "task-t_targets_array").sublabel).toBe(
      "4 targets: 10.0.0.1, 10.0.0.2, 10.0.0.3",
    );
    expect(byId(commands, "task-t_targets_string").sublabel).toBe("example.com");
    expect(byId(commands, "task-t_domain").sublabel).toBe("example.internal");
    expect(byId(commands, "task-t_fallback").sublabel).toBe("t_fallback");
  });

  it("does not mutate caller-provided lists or task maps", () => {
    const conversations = [conversation("a", 1), conversation("b", 2)];
    const projects = [project("p1", "Acme", "/w/acme")];
    const tasks: Record<string, TaskDTO> = {
      t1: task("t1", 1),
      t2: task("t2", 2),
    };
    const conversationOrder = conversations.map((c) => c.id);
    const taskIds = Object.keys(tasks);

    build({ conversations, projects, tasks });

    expect(conversations.map((c) => c.id)).toEqual(conversationOrder);
    expect(projects).toHaveLength(1);
    expect(Object.keys(tasks)).toEqual(taskIds);
  });
});
