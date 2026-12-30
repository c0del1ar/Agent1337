import { beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import App from "../App";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { Conversation, ConversationDetail } from "../lib/wails";

const c1: Conversation = { id: "c1", title: "Chat 1", createdAt: 1, updatedAt: 2 };
const c2: Conversation = { id: "c2", title: "Chat 2", createdAt: 3, updatedAt: 4 };

function detail(id: string, messages: ConversationDetail["messages"] = []): ConversationDetail {
  return {
    id,
    title: id,
    createdAt: 1,
    updatedAt: 2,
    messages,
  };
}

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

function installBaseMocks(conversations: Conversation[] = [c1, c2]) {
  vi.spyOn(wails, "workspaceList").mockResolvedValue([]);
  vi.spyOn(wails, "conversationList").mockResolvedValue(conversations);
  vi.spyOn(wails, "conversationGet").mockImplementation(async (id) => detail(id));
  vi.spyOn(wails, "getWorkspaceInfo").mockResolvedValue({ path: "/w", dbSizeBytes: 0 });
  vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
    projectId: "ws_1",
    definition: { configured: false, loaded: false, included: 0, excluded: 0 },
    enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
  });
  vi.spyOn(wails, "projectReports").mockResolvedValue([]);
  vi.spyOn(wails, "taskList").mockResolvedValue([]);
  vi.spyOn(wails, "taskGet").mockResolvedValue(null);
  vi.spyOn(wails, "providerGet").mockResolvedValue(null);
  vi.spyOn(wails, "toolList").mockResolvedValue([]);
  vi.spyOn(wails, "toolAvailabilityAll").mockResolvedValue([]);
  vi.spyOn(wails, "playbookList").mockResolvedValue([]);
  vi.spyOn(wails, "runSearch").mockResolvedValue([]);
  vi.spyOn(wails, "findingsList").mockResolvedValue([]);
  vi.spyOn(wails, "desktopWindowState").mockResolvedValue(undefined);
  vi.spyOn(wails, "chatQueueList").mockResolvedValue([]);
  vi.spyOn(wails, "agentModeGet").mockResolvedValue("standard");
  vi.spyOn(wails, "agentModeSet").mockImplementation(async (_id, mode) => mode);
  vi.spyOn(wails, "chatSubmit").mockResolvedValue({ messageId: "m_sent", createdAt: 2 });
}

async function renderApp() {
  render(<App />);
  await screen.findByRole("navigation", { name: "Compositor navigation rail" });
}

beforeEach(() => {
  vi.restoreAllMocks();
  useChatStore.getState().reset();
  useChatStore.setState({
    activeConvId: null,
    conversations: [],
    drafts: {},
    providerConfigured: null,
    providerStatus: null,
    queue: [],
  });
  useTaskStore.setState({ tasks: {}, order: [], unread: {} });
  localStorage.clear();
});

describe("App chat async lifecycle ownership", () => {
  it("keeps an open file preview and its focus target when the split changes orientation", async () => {
    const narrow = Object.assign(new EventTarget(), { matches: false });
    const medium = Object.assign(new EventTarget(), { matches: false });
    vi.stubGlobal("matchMedia", (query: string) => query === "(max-width: 860px)" ? narrow : medium);
    try {
      installBaseMocks();
      useChatStore.getState().setActive(detail("c1", [
        { id: "m1", conversationId: "c1", role: "assistant", content: "[Workshop notes](notes.md#L2)", createdAt: 1 },
      ]));
      const preview = vi.spyOn(wails, "chatPreview").mockResolvedValue({
        name: "notes.md", format: "markdown", text: "First line\nReview the draft.",
      });

      await renderApp();
      const link = await screen.findByRole("button", { name: "Workshop notes" });
      expect(link.closest(".compositor-split-group--horizontal")).toBeInTheDocument();
      fireEvent.click(link);
      await screen.findByText(/Review the draft/);

      act(() => {
        narrow.matches = true;
        narrow.dispatchEvent(Object.assign(new Event("change"), { matches: true }));
      });
      expect(link.closest(".compositor-split-group--vertical")).toBeInTheDocument();
      const dialog = document.querySelector("dialog.chat-file-preview") as HTMLDialogElement;
      expect(dialog).toHaveTextContent("Review the draft.");
      expect(preview).toHaveBeenCalledExactlyOnceWith("c1", "notes.md");
      fireEvent.keyDown(dialog, { key: "Escape" });
      expect(dialog).not.toBeInTheDocument();
      expect(link).toHaveFocus();

      fireEvent.click(screen.getByRole("button", { name: "Toggle tasks tile" }));
      expect(document.querySelector(".sidebar-drawer-overlay")).toBeInTheDocument();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("ignores a stale retry failure after switching conversations", async () => {
    installBaseMocks();
    useChatStore.getState().setActive(detail("c1", [
      { id: "m1", conversationId: "c1", role: "user", content: "retry me", createdAt: 1 },
    ]));
    useChatStore.setState({ chatError: { message: "failed", canContinue: false, userMessageId: "m1" } });
    const retry = deferred<void>();
    const retrySpy = vi.spyOn(wails, "chatRetryMessage").mockReturnValue(retry.promise);

    await renderApp();
    fireEvent.click(await screen.findByRole("button", { name: "Retry this message" }));
    await waitFor(() => expect(retrySpy).toHaveBeenCalledWith("c1", "m1"));

    act(() => {
      useChatStore.getState().setActive(detail("c2"));
      useChatStore.getState().beginTurn("c2");
    });
    await act(async () => {
      retry.reject(new Error("retry failed"));
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.streaming).toBe(true);
    expect(state.chatError).toBeNull();
  });

  it("ignores a stale retry failure after a newer turn starts in the same conversation", async () => {
    installBaseMocks();
    useChatStore.getState().setActive(detail("c1", [
      { id: "m1", conversationId: "c1", role: "user", content: "retry me", createdAt: 1 },
    ]));
    useChatStore.setState({ chatError: { message: "failed", canContinue: false, userMessageId: "m1" } });
    const retry = deferred<void>();
    const retrySpy = vi.spyOn(wails, "chatRetryMessage").mockReturnValue(retry.promise);

    await renderApp();
    fireEvent.click(await screen.findByRole("button", { name: "Retry this message" }));
    await waitFor(() => expect(retrySpy).toHaveBeenCalledWith("c1", "m1"));

    act(() => {
      useChatStore.getState().beginTurn("c1");
    });
    await act(async () => {
      retry.reject(new Error("stale retry failed"));
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c1");
    expect(state.streaming).toBe(true);
    expect(state.chatError).toBeNull();
  });

  it("ignores a stale continue failure after switching conversations", async () => {
    installBaseMocks();
    useChatStore.getState().setActive(detail("c1", [
      { id: "m1", conversationId: "c1", role: "user", content: "continue me", createdAt: 1 },
    ]));
    useChatStore.setState({ turnPartial: "partial" });
    const cont = deferred<void>();
    const continueSpy = vi.spyOn(wails, "chatContinue").mockReturnValue(cont.promise);

    await renderApp();
    fireEvent.click(await screen.findByRole("button", { name: "Continue" }));
    await waitFor(() => expect(continueSpy).toHaveBeenCalledWith("c1"));

    act(() => {
      useChatStore.getState().setActive(detail("c2"));
      useChatStore.getState().beginTurn("c2");
    });
    await act(async () => {
      cont.reject(new Error("continue failed"));
      await Promise.resolve();
    });

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.streaming).toBe(true);
    expect(state.chatError).toBeNull();
  });

  it("does not let a late private-session creation hijack a newer conversation", async () => {
    installBaseMocks();
    useChatStore.getState().setActive(detail("c1"));
    const privateCreate = deferred<Conversation>();
    const createSpy = vi
      .spyOn(wails, "conversationCreatePrivate")
      .mockReturnValue(privateCreate.promise);

    await renderApp();
    fireEvent.click(screen.getByRole("button", { name: "New private session" }));
    await waitFor(() => expect(createSpy).toHaveBeenCalled());

    act(() => {
      useChatStore.getState().setActive(detail("c2"));
    });
    await act(async () => {
      privateCreate.resolve({
        id: "c_private", title: "Private", createdAt: 5, updatedAt: 5, ephemeral: true,
      });
      await Promise.resolve();
    });

    expect(useChatStore.getState().activeConvId).toBe("c2");
  });

  it("keeps a private conversation created while initial conversation hydration is pending", async () => {
    installBaseMocks([]);
    const privateConv: Conversation = {
      id: "c_private",
      title: "Private",
      createdAt: 5,
      updatedAt: 5,
      workspaceId: "",
      ephemeral: true,
    };
    const initialList = deferred<Conversation[]>();
    const postCreateList = deferred<Conversation[]>();
    const listSpy = vi
      .spyOn(wails, "conversationList")
      .mockReturnValueOnce(initialList.promise)
      .mockReturnValueOnce(postCreateList.promise);
    vi.spyOn(wails, "conversationCreatePrivate").mockResolvedValue(privateConv);
    vi.spyOn(wails, "conversationGet").mockResolvedValue({
      ...privateConv,
      messages: [],
    });

    await renderApp();
    fireEvent.click(screen.getByRole("button", { name: "New private session" }));
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      postCreateList.resolve([privateConv]);
      await Promise.resolve();
    });
    await waitFor(() => expect(useChatStore.getState().activeConvId).toBe("c_private"));

    await act(async () => {
      initialList.resolve([]);
      await Promise.resolve();
    });

    expect(useChatStore.getState().conversations).toEqual([privateConv]);
    expect(useChatStore.getState().activeConvId).toBe("c_private");
  });

  it("restores the Chat surface when New private session runs after soloing Tasks from the palette", async () => {
    installBaseMocks([]);
    const privateConv: Conversation = {
      id: "c_private",
      title: "Private",
      createdAt: 5,
      updatedAt: 5,
      workspaceId: "",
      ephemeral: true,
    };
    let created = false;
    const createSpy = vi
      .spyOn(wails, "conversationCreatePrivate")
      .mockImplementation(async () => {
        created = true;
        return privateConv;
      });
    vi.spyOn(wails, "conversationList").mockImplementation(async () =>
      created ? [privateConv] : [],
    );

    await renderApp();
    const tasksTile = document.querySelector<HTMLElement>(
      '.compositor-tile[data-tile-id="tasks"]',
    );
    expect(tasksTile).toBeTruthy();
    fireEvent.click(tasksTile!);
    await waitFor(() =>
      expect(
        document
          .querySelector('.compositor-tile[data-tile-id="tasks"]')
          ?.classList.contains("compositor-tile--focused"),
      ).toBe(true),
    );

    fireEvent.click(screen.getByRole("button", { name: "Command Palette" }));
    let search = await screen.findByLabelText("Search launcher");
    fireEvent.change(search, { target: { value: "Solo / restore focused tile" } });
    fireEvent.click(
      await screen.findByRole("option", { name: /Solo \/ restore focused tile/ }),
    );
    await waitFor(() =>
      expect(document.querySelector('.compositor-tile[data-tile-id="chat"]')).toBeNull(),
    );
    expect(screen.getByRole("button", { name: "Restore split layout" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Command Palette" }));
    search = await screen.findByLabelText("Search launcher");
    fireEvent.change(search, { target: { value: "New private session" } });
    fireEvent.click(await screen.findByRole("option", { name: /New private session/ }));

    await waitFor(() =>
      expect(useChatStore.getState().activeConvId).toBe("c_private"),
    );
    await waitFor(() =>
      expect(document.querySelector('.compositor-tile[data-tile-id="chat"]')).toBeTruthy(),
    );
    expect(screen.getByLabelText("Message")).toBeTruthy();
    expect(createSpy).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(
        useChatStore.getState().conversations.filter((c) => c.id === "c_private"),
      ).toHaveLength(1),
    );
  });

  it("does not hijack navigation when async playbook conversation creation completes", async () => {
    installBaseMocks();
    vi.spyOn(wails, "workspaceList").mockResolvedValue([
      { id: "ws_1", name: "Acme", path: "/w/Projects/acme" },
    ]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([
      { id: "pb_1", name: "Recon", steps: [], createdAt: 1 },
    ]);
    const created = deferred<Conversation>();
    const createSpy = vi.spyOn(wails, "conversationCreate").mockReturnValue(created.promise);
    const runSpy = vi.spyOn(wails, "playbookRun").mockResolvedValue({
      playbookId: "pb_1", projectId: "ws_1", convId: "c_pb", runId: "run_1", steps: 0,
    });
    useChatStore.getState().setActive(detail("c1"));

    await renderApp();
    fireEvent.click(await screen.findByRole("button", { name: /Acme/ }));
    fireEvent.click(await screen.findByText("More actions"));
    fireEvent.change(screen.getByLabelText("Run playbook in Acme"), {
      target: { value: "pb_1" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    await waitFor(() => expect(createSpy).toHaveBeenCalledWith("ws_1"));

    act(() => {
      useChatStore.getState().setActive(detail("c2"));
    });
    await act(async () => {
      created.resolve({ id: "c_pb", title: "Playbook", createdAt: 5, updatedAt: 5 });
      await Promise.resolve();
    });
    await waitFor(() => expect(runSpy).toHaveBeenCalledWith("pb_1", "ws_1", "c_pb"));
    expect(useChatStore.getState().activeConvId).toBe("c2");
  });

  it("does not let a late conversation creation hijack a newer conversation", async () => {
    installBaseMocks();
    const created = deferred<Conversation>();
    const createSpy = vi
      .spyOn(wails, "conversationCreate")
      .mockReturnValue(created.promise);
    const chatSend = vi.spyOn(wails, "chatSubmit").mockResolvedValue({ messageId: "m_sent", createdAt: 2 });

    await renderApp();
    const input = document.getElementById("chat-composer-input") as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: "hello new chat" } });
    fireEvent.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(createSpy).toHaveBeenCalled());

    act(() => {
      useChatStore.getState().setActive(detail("c2"));
    });
    await act(async () => {
      created.resolve({ id: "c_new", title: "New", createdAt: 5, updatedAt: 5 });
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(chatSend).toHaveBeenCalledWith(expect.objectContaining({ conversationId: "c_new", text: "hello new chat", attachmentIds: [] })),
    );

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("c2");
    expect(state.messages).toEqual([]);
    expect(state.streaming).toBe(false);
  });
});
