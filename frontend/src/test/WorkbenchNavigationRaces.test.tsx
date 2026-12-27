import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import App from "../App";
import { toolDisplayName } from "../components/TaskCard";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { useRunStore } from "../stores/runStore";
import { useToastStore } from "../stores/toastStore";
import { notifyProjectsChanged } from "../lib/projectEvents";
import * as wails from "../lib/wails";
import type {
  AgentRun,
  Conversation,
  ConversationDetail,
  TaskDTO,
  WorkspaceEntry,
} from "../lib/wails";

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/Projects/acme" };
const secondProject: WorkspaceEntry = { id: "ws_2", name: "Fallback Project", path: "/w/Projects/fallback" };

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function chatConversation(overrides: Partial<Conversation> = {}): Conversation {
  return {
    id: "c1",
    title: "Active chat",
    createdAt: 1,
    updatedAt: 2,
    ...overrides,
  };
}

function makeTask(overrides: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id: "t_task",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "completed",
    workdir: "/w",
    createdAt: 100,
    startedAt: 100,
    finishedAt: 110,
    counters: {},
    params: {},
    conversationId: "c1",
    ...overrides,
  };
}

function installBaseWailsMocks(conversations: Conversation[] = []) {
  vi.spyOn(wails, "workspaceList").mockResolvedValue([project]);
  vi.spyOn(wails, "conversationList").mockResolvedValue(conversations);
  vi.spyOn(wails, "getWorkspaceInfo").mockResolvedValue({ path: "/w", dbSizeBytes: 0 });
  vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
    projectId: project.id,
    definition: { configured: false, loaded: false, included: 0, excluded: 0 },
    enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
  });
  vi.spyOn(wails, "projectReports").mockResolvedValue([]);
  vi.spyOn(wails, "taskList").mockResolvedValue([]);
  vi.spyOn(wails, "taskGet").mockResolvedValue(makeTask());
  vi.spyOn(wails, "providerGet").mockResolvedValue(null);
  vi.spyOn(wails, "toolList").mockResolvedValue([]);
  vi.spyOn(wails, "toolAvailabilityAll").mockResolvedValue([]);
  vi.spyOn(wails, "playbookList").mockResolvedValue([]);
  vi.spyOn(wails, "runSearch").mockResolvedValue([]);
  vi.spyOn(wails, "runDetail").mockRejectedValue(new Error("no run detail"));
  vi.spyOn(wails, "findingsList").mockResolvedValue([]);
  vi.spyOn(wails, "workbenchFiles").mockResolvedValue({ projectId: project.id, path: "", entries: [] });
  vi.spyOn(wails, "workbenchTasks").mockResolvedValue([]);
  vi.spyOn(wails, "workbenchTask").mockResolvedValue({
    id: "t_task",
    tool: "port_scan",
    status: "completed",
    createdAt: 100,
    projectId: project.id,
    params: {},
  });
  vi.spyOn(wails, "workbenchTaskLogs").mockResolvedValue([]);
  vi.spyOn(wails, "desktopWindowState").mockResolvedValue(undefined);
}

function seedAppState(conversations: Conversation[], activeConvId: string | null, tasks: TaskDTO[]) {
  useChatStore.setState({
    activeConvId,
    conversations,
    providerConfigured: null,
    providerStatus: null,
  });
  useTaskStore.setState({
    tasks: Object.fromEntries(tasks.map((t) => [t.id, t])),
    order: tasks.map((t) => t.id),
    unread: {},
  });
}

async function waitForRail() {
  return screen.findByRole("navigation", { name: "Compositor navigation rail" });
}

function rail() {
  return screen.getByRole("navigation", { name: "Compositor navigation rail" });
}

async function openTaskDrawer(task: TaskDTO) {
  const openDetails = await screen.findByRole("button", {
    name: `Open ${toolDisplayName(task.tool)} details`,
  });
  fireEvent.click(openDetails);
  return screen.findByRole("dialog", { name: `Task detail ${task.tool}` });
}

async function openDrawerAndClickWorkbench(task: TaskDTO) {
  const drawer = await openTaskDrawer(task);
  fireEvent.click(within(drawer).getByRole("button", { name: "Workbench" }));
  return drawer;
}

function assertNoWorkbench() {
  expect(screen.queryByRole("region", { name: "Contextual Workbench" })).toBeNull();
}

describe("Workbench navigation and project registry races", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useChatStore.getState().reset();
    useChatStore.setState({
      activeConvId: null,
      conversations: [],
      providerConfigured: null,
      providerStatus: null,
    });
    useTaskStore.setState({ tasks: {}, order: [], unread: {} });
    useRunStore.setState({ byId: {}, eventsByRun: {}, updateRevision: 0, agentRevision: 0 });
    useToastStore.getState().clear();
    localStorage.clear();
  });

  describe("navigation invalidates pending task Workbench requests", () => {
    type NavCase = {
      name: string;
      navigate: () => Promise<void> | void;
      assertSurface: () => Promise<void> | void;
      prepare?: () => void;
    };

    async function setupPendingFallback() {
      const conversations = [
        chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id }),
        chatConversation({ id: "c2", title: "Second chat", createdAt: 3, updatedAt: 4 }),
      ];
      installBaseWailsMocks(conversations);
      let fallback: Deferred<WorkspaceEntry[]> | null = null;
      let holdNext = false;
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (holdNext) {
          holdNext = false;
          fallback = deferred<WorkspaceEntry[]>();
          return fallback.promise;
        }
        return Promise.resolve([project]);
      });
      vi.spyOn(wails, "conversationGet").mockImplementation(async (id) => {
        const conv =
          conversations.find((c) => c.id === id) ??
          chatConversation({
            id,
            title: id === "c_private" ? "Private chat" : id,
            ephemeral: id === "c_private",
          });
        return { ...conv, messages: [] } satisfies ConversationDetail;
      });
      vi.spyOn(wails, "conversationCreatePrivate").mockResolvedValue(
        chatConversation({ id: "c_private", title: "Private chat", ephemeral: true }),
      );

      const task = makeTask({ id: "t_nav", projectId: "ws_2", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);
      render(<App />);
      await waitForRail();
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());

      holdNext = true;
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(fallback).not.toBeNull());

      return {
        task,
        resolveFallback: () =>
          act(async () => {
            fallback!.resolve([project, secondProject]);
          }),
      };
    }

    const cases: NavCase[] = [
      {
        name: "project workspace",
        navigate: () => {
          fireEvent.click(within(rail()).getByRole("button", { name: "Projects workspace" }));
        },
        assertSurface: async () => {
          expect(await screen.findByRole("heading", { name: project.name })).toBeTruthy();
        },
      },
      {
        name: "project destination",
        navigate: async () => {
          fireEvent.click(await screen.findByRole("tab", { name: "Surface" }));
          fireEvent.click(
            await screen.findByRole("button", { name: "Open Assets in Project Workspace" }),
          );
        },
        assertSurface: async () => {
          expect(await screen.findByRole("tab", { name: "Assets", selected: true })).toBeTruthy();
        },
      },
      {
        name: "Operations",
        navigate: () => {
          fireEvent.click(within(rail()).getByRole("button", { name: "Operations" }));
        },
        assertSurface: async () => {
          expect(await screen.findByRole("heading", { name: "Runs & runtime activity" })).toBeTruthy();
        },
      },
      {
        name: "Library",
        navigate: () => {
          fireEvent.click(within(rail()).getByRole("button", { name: "Library" }));
        },
        assertSurface: async () => {
          expect(
            await screen.findByRole("heading", { name: "Capabilities, workflows & connections" }),
          ).toBeTruthy();
        },
      },
      {
        name: "Home",
        navigate: () => {
          fireEvent.click(within(rail()).getByRole("button", { name: "Home" }));
        },
        assertSurface: async () => {
          await waitFor(() => expect(useChatStore.getState().activeConvId).toBeNull());
          expect(within(rail()).getByRole("button", { name: "Home" }).getAttribute("aria-current")).toBe("page");
        },
      },
      {
        name: "new chat",
        navigate: () => {
          fireEvent.click(within(rail()).getByRole("button", { name: "New chat" }));
        },
        assertSurface: async () => {
          await waitFor(() => expect(useChatStore.getState().activeConvId).toBeNull());
        },
      },
      {
        name: "new private session",
        navigate: () => {
          fireEvent.click(screen.getByRole("button", { name: "New private session" }));
        },
        assertSurface: async () => {
          await waitFor(() => expect(useChatStore.getState().activeConvId).toBe("c_private"));
        },
      },
      {
        name: "opening another conversation",
        navigate: () => {
          fireEvent.click(screen.getByRole("button", { name: "Second chat" }));
        },
        assertSurface: async () => {
          await waitFor(() => expect(useChatStore.getState().activeConvId).toBe("c2"));
        },
      },
    ];

    it.each(cases)("keeps the new surface active after navigating via $name", async (nav) => {
      const { resolveFallback } = await setupPendingFallback();
      await nav.navigate();
      await nav.assertSurface();

      await resolveFallback();

      assertNoWorkbench();
      await nav.assertSurface();
    });

    it("invalidates pending task Workbench when opening a conversation from the palette", async () => {
      const conversations = [
        chatConversation({ id: "c1", title: "Active chat" }),
        chatConversation({ id: "c2", title: "Second chat", createdAt: 3, updatedAt: 4 }),
      ];
      installBaseWailsMocks(conversations);
      const pendingConversation = deferred<ConversationDetail>();
      vi.spyOn(wails, "conversationGet").mockImplementation((id) =>
        id === "c1"
          ? pendingConversation.promise
          : Promise.resolve({ ...conversations[1], messages: [] }),
      );
      const task = makeTask({ id: "t_palette", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(wails.conversationGet).toHaveBeenCalledWith("c1"));

      fireEvent.click(screen.getByRole("button", { name: "Command Palette" }));
      const input = await screen.findByLabelText("Search launcher");
      fireEvent.change(input, { target: { value: "Second chat" } });
      fireEvent.click(await screen.findByRole("option", { name: /Second chat/ }));
      await waitFor(() => expect(useChatStore.getState().activeConvId).toBe("c2"));

      await act(async () => {
        pendingConversation.resolve({
          ...conversations[0],
          workspaceId: project.id,
          messages: [],
        });
      });

      assertNoWorkbench();
      expect(useChatStore.getState().activeConvId).toBe("c2");
    });

    it("invalidates a pending conversationGet lookup", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat" })];
      installBaseWailsMocks(conversations);
      const pendingConversation = deferred<ConversationDetail>();
      vi.spyOn(wails, "conversationGet").mockReturnValue(pendingConversation.promise);
      const task = makeTask({ id: "t_conv", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(wails.conversationGet).toHaveBeenCalledWith("c1"));

      fireEvent.click(within(rail()).getByRole("button", { name: "Library" }));
      expect(
        await screen.findByRole("heading", { name: "Capabilities, workflows & connections" }),
      ).toBeTruthy();

      await act(async () => {
        pendingConversation.resolve({
          ...conversations[0],
          workspaceId: project.id,
          messages: [],
        });
      });

      assertNoWorkbench();
      expect(
        screen.getByRole("heading", { name: "Capabilities, workflows & connections" }),
      ).toBeTruthy();
    });

    it("invalidates a pending taskGet lookup", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const task = makeTask({ id: "t_get", projectId: project.id, conversationId: "c1" });
      const pendingTask = deferred<TaskDTO | null>();
      let taskGetCalls = 0;
      vi.spyOn(wails, "taskGet").mockImplementation(() => {
        taskGetCalls += 1;
        return taskGetCalls === 1 ? Promise.resolve(task) : pendingTask.promise;
      });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      const drawer = await openTaskDrawer(task);
      expect(within(drawer).getByRole("button", { name: "Workbench" })).toBeTruthy();

      // The drawer keeps its fetched task while the store copy is gone, so
      // clicking Workbench takes the taskGet fallback path.
      act(() => {
        useTaskStore.setState({ tasks: {}, order: [], unread: {} });
      });
      expect(await screen.findByRole("dialog", { name: `Task detail ${task.tool}` })).toBeTruthy();
      fireEvent.click(within(drawer).getByRole("button", { name: "Workbench" }));
      await waitFor(() => expect(wails.taskGet).toHaveBeenCalledTimes(2));

      fireEvent.click(within(rail()).getByRole("button", { name: "Projects workspace" }));
      expect(await screen.findByRole("heading", { name: project.name })).toBeTruthy();

      await act(async () => {
        pendingTask.resolve(task);
      });

      assertNoWorkbench();
      expect(screen.getByRole("heading", { name: project.name })).toBeTruthy();
    });

    it("invalidates a pending runGet lookup", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat" })];
      installBaseWailsMocks(conversations);
      const pendingRun = deferred<AgentRun | null>();
      vi.spyOn(wails, "conversationGet").mockResolvedValue({ ...conversations[0], messages: [] });
      vi.spyOn(wails, "runGet").mockReturnValue(pendingRun.promise);
      const task = makeTask({ id: "t_run", conversationId: "c1", runId: "run_1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(wails.runGet).toHaveBeenCalledWith("run_1"));

      fireEvent.click(within(rail()).getByRole("button", { name: "Operations" }));
      expect(await screen.findByRole("heading", { name: "Runs & runtime activity" })).toBeTruthy();

      await act(async () => {
        pendingRun.resolve({
          id: "run_1",
          projectId: project.id,
          trigger: "playbook",
          status: "completed",
          pendingGateCount: 0,
          createdAt: 100,
        });
      });

      assertNoWorkbench();
      expect(screen.getByRole("heading", { name: "Runs & runtime activity" })).toBeTruthy();
    });

    it("clears the return-to-task target when navigation supersedes a pending request", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      let fallback: Deferred<WorkspaceEntry[]> | null = null;
      let holdNext = false;
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (holdNext) {
          holdNext = false;
          fallback = deferred<WorkspaceEntry[]>();
          return fallback.promise;
        }
        return Promise.resolve([project]);
      });
      const task = makeTask({ id: "t_return", projectId: "ws_2", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      holdNext = true;
      const drawer = await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(fallback).not.toBeNull());

      fireEvent.click(within(rail()).getByRole("button", { name: "Projects workspace" }));
      const heading = await screen.findByRole("heading", { name: project.name });
      expect(heading).toBeTruthy();

      act(() => {
        fallback!.resolve([project, secondProject]);
      });
      assertNoWorkbench();

      fireEvent.click(within(drawer).getByRole("button", { name: "Close" }));
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

      fireEvent.click(screen.getByRole("button", { name: "Workbench" }));
      const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(wb).getByText(`Workbench · ${project.name}`)).toBeTruthy();

      fireEvent.click(within(wb).getByRole("button", { name: /Return/ }));
      await waitFor(() => expect(screen.queryByRole("region", { name: "Contextual Workbench" })).toBeNull());
      expect(screen.queryByRole("dialog", { name: /Task detail/ })).toBeNull();
      expect(screen.getByRole("heading", { name: project.name })).toBeTruthy();
    });
  });

  describe("closing Workbench invalidates pending task navigation", () => {
    it("does not reopen or toast when closing the current Workbench during a pending task request", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const task = makeTask({ id: "t_close", projectId: project.id, conversationId: "c1" });

      vi.spyOn(wails, "workbenchTasks").mockResolvedValue([
        {
          id: task.id,
          tool: task.tool,
          status: task.status,
          createdAt: task.createdAt,
        },
      ]);
      vi.spyOn(wails, "workbenchTask").mockResolvedValue({
        id: task.id,
        tool: task.tool,
        status: "completed",
        createdAt: task.createdAt,
        projectId: project.id,
        params: {},
      });
      const pendingLookup = deferred<TaskDTO | null>();
      let signalPendingLookup!: () => void;
      const pendingLookupCalled = new Promise<void>((resolve) => {
        signalPendingLookup = resolve;
      });
      let holdNextLookup = false;
      vi.spyOn(wails, "taskGet").mockImplementation(() => {
        if (holdNextLookup) {
          holdNextLookup = false;
          signalPendingLookup();
          return pendingLookup.promise;
        }
        return Promise.resolve(task);
      });

      seedAppState(conversations, "c1", [task]);
      render(<App />);
      await waitForRail();
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());

      // Existing Workbench opened from the task drawer (sets return-to-task target).
      await openDrawerAndClickWorkbench(task);
      const existingWb = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(existingWb).getByText(`Workbench · ${project.name}`)).toBeTruthy();
      expect(screen.queryByRole("dialog", { name: `Task detail ${task.tool}` })).toBeNull();

      // Open the task drawer from inside the existing Workbench, then start a
      // task-based Workbench lookup that remains pending.
      fireEvent.click(await within(existingWb).findByRole("button", { name: "Open task" }));
      const drawer = await screen.findByRole("dialog", { name: `Task detail ${task.tool}` });
      await waitFor(() => expect(wails.taskGet).toHaveBeenCalledTimes(2));
      await act(async () => {
        await Promise.resolve();
      });
      act(() => {
        useTaskStore.setState({ tasks: {}, order: [], unread: {} });
      });
      holdNextLookup = true;
      fireEvent.click(within(drawer).getByRole("button", { name: "Workbench" }));
      await pendingLookupCalled;
      expect(screen.getByRole("region", { name: "Contextual Workbench" })).toBeTruthy();

      // Close the drawer first so closing Workbench must actively restore it.
      fireEvent.click(within(drawer).getByRole("button", { name: "Close" }));
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

      fireEvent.click(within(existingWb).getByRole("button", { name: "Close Workbench" }));
      await waitFor(() => assertNoWorkbench());
      expect(screen.getByRole("dialog", { name: `Task detail ${task.tool}` })).toBeTruthy();

      await act(async () => {
        pendingLookup.resolve(task);
        await Promise.resolve();
      });

      assertNoWorkbench();
      expect(useToastStore.getState().toasts).toEqual([]);
      expect(screen.getByRole("dialog", { name: `Task detail ${task.tool}` })).toBeTruthy();

      // A fresh task-based request after the close still opens Workbench.
      fireEvent.click(
        within(screen.getByRole("dialog", { name: `Task detail ${task.tool}` })).getByRole("button", {
          name: "Workbench",
        }),
      );
      const reopened = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(reopened).getByText(/Task t_close · port_scan/)).toBeTruthy();
      expect(useToastStore.getState().toasts).toEqual([]);
    });
  });

  describe("project registry sequencing", () => {
    it("does not let an older reload overwrite a newer fallback commit or close Workbench", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const newerProject: WorkspaceEntry = { id: "ws_2", name: "Newer Project", path: "/w/Projects/newer" };
      const eventReloads: Deferred<WorkspaceEntry[]>[] = [];
      let fallback: Deferred<WorkspaceEntry[]> | null = null;
      let mode: "initial" | "event" | "fallback" = "initial";
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (mode === "event") {
          const pending = deferred<WorkspaceEntry[]>();
          eventReloads.push(pending);
          return pending.promise;
        }
        if (mode === "fallback") {
          mode = "initial";
          fallback = deferred<WorkspaceEntry[]>();
          return fallback.promise;
        }
        return Promise.resolve([project]);
      });
      const task = makeTask({ id: "t_reload_order", projectId: "ws_2", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await waitFor(() => expect(wails.workspaceList).toHaveBeenCalledTimes(2));
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());

      mode = "event";
      act(() => {
        notifyProjectsChanged();
      });
      await waitFor(() => expect(eventReloads).toHaveLength(2));

      mode = "fallback";
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(fallback).not.toBeNull());

      // Fallback response resolves first with the newer registry and opens Workbench.
      await act(async () => {
        fallback!.resolve([newerProject]);
      });
      const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(wb).getByText(`Workbench · ${newerProject.name}`)).toBeTruthy();

      // Older reload responses resolve afterward with a stale registry.
      await act(async () => {
        for (const reload of eventReloads) reload.resolve([project]);
      });

      expect(screen.getByRole("region", { name: "Contextual Workbench" })).toBeTruthy();
      expect(
        within(screen.getByRole("region", { name: "Contextual Workbench" })).getByText(
          `Workbench · ${newerProject.name}`,
        ),
      ).toBeTruthy();

      // The newer fallback registry must remain the App project registry.
      fireEvent.click(within(rail()).getByRole("button", { name: "Projects workspace" }));
      expect(await screen.findByRole("heading", { name: newerProject.name })).toBeTruthy();
    });

    it("ignores a stale fallback registry and resolves against the newer registry", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const newerProject: WorkspaceEntry = { id: "ws_2", name: "Newer Project", path: "/w/Projects/newer" };
      let currentRegistry: WorkspaceEntry[] = [project];
      let fallback: Deferred<WorkspaceEntry[]> | null = null;
      let holdNext = false;
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (holdNext) {
          holdNext = false;
          fallback = deferred<WorkspaceEntry[]>();
          return fallback.promise;
        }
        return Promise.resolve(currentRegistry);
      });
      const task = makeTask({ id: "t_stale", projectId: "ws_2", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());

      holdNext = true;
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(fallback).not.toBeNull());

      currentRegistry = [newerProject];
      act(() => {
        notifyProjectsChanged();
      });
      await waitFor(() => expect(screen.getByText(newerProject.name)).toBeTruthy());
      await act(async () => {
        await Promise.resolve();
      });

      await act(async () => {
        // Stale fallback response: older list that lacks ws_2.
        fallback!.resolve([project]);
      });

      const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(wb).getByText(`Workbench · ${newerProject.name}`)).toBeTruthy();
      expect(screen.getByText(newerProject.name)).toBeTruthy();
      expect(screen.queryByText(project.name)).toBeNull();
    });

    it("uses a normal fallback result when no newer registry request exists", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      let fallback: Deferred<WorkspaceEntry[]> | null = null;
      let holdNext = false;
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (holdNext) {
          holdNext = false;
          fallback = deferred<WorkspaceEntry[]>();
          return fallback.promise;
        }
        return Promise.resolve([project]);
      });
      const task = makeTask({ id: "t_normal", projectId: "ws_2", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());

      holdNext = true;
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(fallback).not.toBeNull());

      await act(async () => {
        fallback!.resolve([project, secondProject]);
      });

      const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(wb).getByText(`Workbench · ${secondProject.name}`)).toBeTruthy();
      expect(within(wb).getByText(/Task t_normal · port_scan/)).toBeTruthy();
    });

    it("aborts with the existing error when project removal supersedes a pending fallback", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      let currentRegistry: WorkspaceEntry[] = [project];
      let fallback: Deferred<WorkspaceEntry[]> | null = null;
      let holdNext = false;
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (holdNext) {
          holdNext = false;
          fallback = deferred<WorkspaceEntry[]>();
          return fallback.promise;
        }
        return Promise.resolve(currentRegistry);
      });
      const task = makeTask({ id: "t_removed", projectId: "ws_2", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());

      holdNext = true;
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(fallback).not.toBeNull());

      currentRegistry = [];
      act(() => {
        notifyProjectsChanged();
      });
      await waitFor(() => expect(screen.queryByText(project.name)).toBeNull());
      await act(async () => {
        await Promise.resolve();
      });

      await act(async () => {
        fallback!.resolve([secondProject]);
      });

      await waitFor(() =>
        expect(
          useToastStore.getState().toasts.some((t) => t.detail === "Project is no longer registered."),
        ).toBe(true),
      );
      assertNoWorkbench();
      expect(screen.queryByText(secondProject.name)).toBeNull();
    });

    it("keeps the latest of multiple overlapping reload requests", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const olderProject: WorkspaceEntry = { id: "ws_3", name: "Older Reload Project", path: "/w/Projects/older" };
      const latestProject: WorkspaceEntry = { id: "ws_2", name: "Latest Reload Project", path: "/w/Projects/latest" };
      const eventReloads: Deferred<WorkspaceEntry[]>[] = [];
      let mode: "initial" | "event" = "initial";
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (mode === "event") {
          const pending = deferred<WorkspaceEntry[]>();
          eventReloads.push(pending);
          return pending.promise;
        }
        return Promise.resolve([project]);
      });
      const task = makeTask({ id: "t_overlap", projectId: project.id, conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await waitFor(() => expect(wails.workspaceList).toHaveBeenCalledTimes(2));
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());

      mode = "event";
      act(() => {
        notifyProjectsChanged();
      });
      await waitFor(() => expect(eventReloads).toHaveLength(2));
      act(() => {
        notifyProjectsChanged();
      });
      await waitFor(() => expect(eventReloads).toHaveLength(4));

      // Newer reload resolves first.
      await act(async () => {
        eventReloads[2].resolve([latestProject]);
        eventReloads[3].resolve([latestProject]);
      });
      await waitFor(() => expect(screen.getByText(latestProject.name)).toBeTruthy());

      // Older reload resolves later with a stale registry and must not overwrite it.
      await act(async () => {
        eventReloads[0].resolve([olderProject]);
        eventReloads[1].resolve([olderProject]);
      });
      expect(screen.queryByText(olderProject.name)).toBeNull();
      expect(screen.getByText(latestProject.name)).toBeTruthy();

      fireEvent.click(within(rail()).getByRole("button", { name: "Projects workspace" }));
      expect(await screen.findByRole("heading", { name: latestProject.name })).toBeTruthy();
    });

    it("commits normal reload results and preserves the selected project", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const renamedProject: WorkspaceEntry = { id: project.id, name: "Acme Renamed", path: project.path };
      const eventReloads: Deferred<WorkspaceEntry[]>[] = [];
      let mode: "initial" | "event" = "initial";
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (mode === "event") {
          const pending = deferred<WorkspaceEntry[]>();
          eventReloads.push(pending);
          return pending.promise;
        }
        return Promise.resolve([project]);
      });
      const task = makeTask({ id: "t_normal_reload", projectId: project.id, conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());

      fireEvent.click(within(rail()).getByRole("button", { name: "Projects workspace" }));
      expect(await screen.findByRole("heading", { name: project.name })).toBeTruthy();

      mode = "event";
      act(() => {
        notifyProjectsChanged();
      });
      await waitFor(() => expect(eventReloads).toHaveLength(2));
      await act(async () => {
        for (const reload of eventReloads) reload.resolve([renamedProject]);
      });

      expect(await screen.findByRole("heading", { name: renamedProject.name })).toBeTruthy();
    });

    it("closes Workbench when a normal reload removes its project", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const eventReloads: Deferred<WorkspaceEntry[]>[] = [];
      let mode: "initial" | "event" = "initial";
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (mode === "event") {
          const pending = deferred<WorkspaceEntry[]>();
          eventReloads.push(pending);
          return pending.promise;
        }
        return Promise.resolve([project]);
      });
      const task = makeTask({ id: "t_remove_open", projectId: project.id, conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(<App />);
      await waitForRail();
      await waitFor(() => expect(screen.getByText(project.name)).toBeTruthy());
      await openDrawerAndClickWorkbench(task);
      const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(wb).getByText(`Workbench · ${project.name}`)).toBeTruthy();

      mode = "event";
      act(() => {
        notifyProjectsChanged();
      });
      await waitFor(() => expect(eventReloads).toHaveLength(2));
      await act(async () => {
        for (const reload of eventReloads) reload.resolve([]);
      });

      await waitFor(() => assertNoWorkbench());
      expect(screen.queryByText(project.name)).toBeNull();
    });

    it("keeps only the newest competing task Workbench request", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const fallbacks: Deferred<WorkspaceEntry[]>[] = [];
      let holdNext = false;
      vi.spyOn(wails, "workspaceList").mockImplementation(() => {
        if (holdNext) {
          holdNext = false;
          const pending = deferred<WorkspaceEntry[]>();
          fallbacks.push(pending);
          return pending.promise;
        }
        return Promise.resolve([project]);
      });
      const taskA = makeTask({ id: "t_a", projectId: "ws_2", conversationId: "c1" });
      const taskB = makeTask({ id: "t_b", tool: "discover_hosts", projectId: "ws_2", conversationId: "c1" });
      seedAppState(conversations, "c1", [taskA, taskB]);

      render(<App />);
      await waitForRail();
      holdNext = true;
      await openDrawerAndClickWorkbench(taskA);
      await waitFor(() => expect(fallbacks).toHaveLength(1));

      // Switch the open drawer to task B while task A's lookup is still pending.
      fireEvent.click(
        screen.getByRole("button", { name: `Open ${toolDisplayName(taskB.tool)} details` }),
      );
      const drawerB = await screen.findByRole("dialog", { name: `Task detail ${taskB.tool}` });
      holdNext = true;
      fireEvent.click(within(drawerB).getByRole("button", { name: "Workbench" }));
      await waitFor(() => expect(fallbacks).toHaveLength(2));

      // Newer request resolves first, then the stale request resolves.
      await act(async () => {
        fallbacks[1].resolve([project, secondProject]);
      });
      const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(wb).getByText(/Task t_b · discover_hosts/)).toBeTruthy();

      await act(async () => {
        fallbacks[0].resolve([project, secondProject]);
      });
      expect(screen.getByRole("region", { name: "Contextual Workbench" })).toBeTruthy();
      expect(within(screen.getByRole("region", { name: "Contextual Workbench" })).getByText(/Task t_b · discover_hosts/)).toBeTruthy();
    });
  });

  describe("unmount lifecycle", () => {
    it("still opens task Workbench after StrictMode initial cleanup and re-run", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat", workspaceId: project.id })];
      installBaseWailsMocks(conversations);
      const task = makeTask({ id: "t_strict", projectId: project.id, conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      render(
        <React.StrictMode>
          <App />
        </React.StrictMode>,
      );
      await waitForRail();

      await openDrawerAndClickWorkbench(task);

      const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
      expect(within(wb).getByText(/Task t_strict · port_scan/)).toBeTruthy();
    });

    it("invalidates a pending Workbench request when App unmounts", async () => {
      const conversations = [chatConversation({ id: "c1", title: "Active chat" })];
      installBaseWailsMocks(conversations);
      const pendingConversation = deferred<ConversationDetail>();
      vi.spyOn(wails, "conversationGet").mockReturnValue(pendingConversation.promise);
      const task = makeTask({ id: "t_unmount", conversationId: "c1" });
      seedAppState(conversations, "c1", [task]);

      const { unmount } = render(<App />);
      await waitForRail();
      await openDrawerAndClickWorkbench(task);
      await waitFor(() => expect(wails.conversationGet).toHaveBeenCalledWith("c1"));

      unmount();

      await act(async () => {
        pendingConversation.resolve({
          ...conversations[0],
          workspaceId: "ws_missing",
          messages: [],
        });
        await new Promise((resolve) => setTimeout(resolve, 0));
      });

      expect(useToastStore.getState().toasts).toEqual([]);
    });
  });
})
