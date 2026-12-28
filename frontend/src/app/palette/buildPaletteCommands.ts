import type { Command } from "../../components/CommandPalette";
import { statusLabel, statusPillClass, toolDisplayName } from "../../components/TaskCard";
import { modKeyLabel } from "../../lib/platform";
import type { Conversation } from "../../lib/wails/types/chat";
import type { TaskDTO } from "../../lib/wails/types/tasks";
import type { WorkspaceEntry } from "../../lib/wails/types/workspace";

export interface PaletteCommandActions {
  goHome: () => void;
  openOperations: (runId?: string | null) => void;
  openCreateProject: () => void;
  newChat: () => void;
  newPrivateChat: () => void | Promise<void>;
  focusComposer: () => void;
  selectWorkspace: (ws: 1 | 2 | 3) => void;
  switchTileFocus: (target?: "chat" | "tasks", focusElement?: boolean) => void;
  toggleSolo: (tile: "chat" | "tasks") => void;
  openApprovals: () => void;
  toggleTasks: () => void;
  toggleSidebar: () => void;
  openSettings: (tab?: "runtime" | "connections" | "skills" | "playbooks") => void;
  openShortcuts: () => void;
  openAttackMatrix: () => void;
  exportConversationReport: (convId: string) => void;
  notifyExportUnavailable: () => void;
  cancelActiveTask: () => void;
  openConversation: (id: string) => void | Promise<void>;
  openProjectWorkspace: (project: WorkspaceEntry) => void;
  newChatInProject: (projectId: string) => void;
  openTaskDrawer: (taskId: string) => void;
}

export interface BuildPaletteCommandsInput {
  conversations: Conversation[];
  projects: WorkspaceEntry[];
  tasks: Record<string, TaskDTO>;
  activeConvId: string | null;
  focusedTile: "chat" | "tasks";
  actions: PaletteCommandActions;
}

export function buildPaletteCommands({
  conversations,
  projects,
  tasks,
  activeConvId,
  focusedTile,
  actions,
}: BuildPaletteCommandsInput): Command[] {
  const actionCommands: Command[] = [
    { id: "home", label: "Home / Command Center", section: "Actions", run: actions.goHome },
    { id: "operations", label: "Operations workspace", section: "Actions", run: () => actions.openOperations(null) },
    { id: "create-project", label: "Create project", section: "Actions", run: () => actions.openCreateProject() },
    { id: "new-chat", label: "New chat", hint: modKeyLabel("N"), section: "Actions", run: actions.newChat },
    {
      id: "new-private-chat",
      label: "New private session",
      hint: `${modKeyLabel("Shift+N")}`,
      section: "Actions",
      run: () => void actions.newPrivateChat(),
    },
    { id: "focus-composer", label: "Focus composer prompt", hint: "Ctrl+I", section: "Actions", run: actions.focusComposer },
    { id: "ws-1", label: "Workspace 1: Chat Solo", hint: "Ctrl+1", section: "Actions", run: () => actions.selectWorkspace(1) },
    { id: "ws-2", label: "Workspace 2: Split View", hint: "Ctrl+2", section: "Actions", run: () => actions.selectWorkspace(2) },
    { id: "ws-3", label: "Workspace 3: Tasks Solo", hint: "Ctrl+3", section: "Actions", run: () => actions.selectWorkspace(3) },
    { id: "toggle-tile-focus", label: "Move focus between tiles", hint: "Ctrl+;", section: "Actions", run: () => actions.switchTileFocus(undefined, true) },
    { id: "solo-tile", label: "Solo / restore focused tile", hint: "Ctrl+\\", section: "Actions", run: () => actions.toggleSolo(focusedTile) },
    { id: "approval-inbox", label: "Security gate approvals inbox", hint: "Ctrl+G", section: "Actions", run: () => actions.openApprovals() },
    { id: "toggle-tasks", label: "Toggle tasks panel", hint: "Ctrl+Shift+T", section: "Actions", run: actions.toggleTasks },
    { id: "toggle-sidebar", label: "Toggle navigation sidebar", hint: "Ctrl+B", section: "Actions", run: actions.toggleSidebar },
    { id: "open-skills", label: "Open Library Skills", section: "Actions", run: () => actions.openSettings("skills") },
    { id: "open-playbooks", label: "Open Library Playbooks", section: "Actions", run: () => actions.openSettings("playbooks") },
    { id: "open-runtime", label: "Open AI Runtime", section: "Actions", run: () => actions.openSettings("runtime") },
    { id: "open-connections", label: "Open Connections", section: "Actions", run: () => actions.openSettings("connections") },
    { id: "open-settings", label: "Open settings", section: "Actions", run: () => actions.openSettings() },
    { id: "shortcuts", label: "Keyboard shortcuts & cheatsheet", hint: "Ctrl+/", section: "Actions", run: () => actions.openShortcuts() },
    { id: "attack-matrix", label: "ATT&CK coverage matrix", hint: "Ctrl+Shift+A", section: "Actions", run: () => actions.openAttackMatrix() },
    {
      id: "export-report",
      label: "Export conversation report (HTML)",
      section: "Actions",
      run: () => {
        if (!activeConvId) return;
        const conv = conversations.find((c) => c.id === activeConvId);
        if (conv?.ephemeral) {
          actions.notifyExportUnavailable();
          return;
        }
        actions.exportConversationReport(activeConvId);
      },
    },
    { id: "cancel-task", label: "Cancel active task", hint: "Ctrl+Shift+C", section: "Actions", run: actions.cancelActiveTask },
  ];

  const convCommands: Command[] = conversations
    .slice()
    .sort((a, b) => b.updatedAt - a.updatedAt)
    .slice(0, 20)
    .map((c) => ({
      id: `conv-${c.id}`,
      label: c.title || "Untitled chat",
      sublabel: c.id,
      section: "Conversations" as const,
      run: () => {
        actions.switchTileFocus("chat");
        void actions.openConversation(c.id);
      },
    }));

  const projectCommands: Command[] = projects.flatMap((ws) => [
    {
      id: `project-${ws.id}`,
      label: ws.name,
      sublabel: ws.path,
      hint: "Open workspace",
      section: "Projects" as const,
      run: () => actions.openProjectWorkspace(ws),
    },
    {
      id: `project-new-chat-${ws.id}`,
      label: `New chat in ${ws.name}`,
      sublabel: ws.path,
      section: "Projects" as const,
      run: () => actions.newChatInProject(ws.id),
    },
  ]);

  const taskCommands: Command[] = Object.values(tasks)
    .sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0))
    .slice(0, 30)
    .map((t) => {
      let sub = "";
      if (typeof t.params?.["command"] === "string") sub = t.params["command"];
      else if (Array.isArray(t.params?.["targets"]))
        sub = `${t.params["targets"].length} targets: ${t.params["targets"].slice(0, 3).join(", ")}`;
      else if (typeof t.params?.["targets"] === "string") sub = t.params["targets"];
      else if (typeof t.params?.["domain"] === "string") sub = t.params["domain"];
      else sub = t.id;

      return {
        id: `task-${t.id}`,
        label: toolDisplayName(t.tool),
        sublabel: sub,
        badge: statusLabel(t.status),
        badgeClass: statusPillClass(t.status),
        section: "Tasks" as const,
        run: () => {
          actions.openTaskDrawer(t.id);
        },
      };
    });

  return [...actionCommands, ...convCommands, ...projectCommands, ...taskCommands];
}
