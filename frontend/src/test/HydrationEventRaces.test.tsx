import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, render, renderHook } from "@testing-library/react";
import {
  useRuntimeEvents,
  type RuntimeEventSubscribe,
  type UseRuntimeEventsDeps,
} from "../app/runtime/useRuntimeEvents";
import {
  refreshConversationList,
  useChatStore,
} from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import type {
  Conversation,
  ConversationDetail,
  LogRow,
  ResultRow,
  TaskDTO,
} from "../lib/wails";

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

type Subscription = {
  name: string;
  cb: (payload: unknown) => void;
  active: boolean;
  offCalls: number;
};

function createEventHub() {
  const subscriptions: Subscription[] = [];
  const onEvent: RuntimeEventSubscribe = <T,>(
    name: string,
    cb: (payload: T) => void,
  ) => {
    const sub: Subscription = {
      name,
      cb: cb as (payload: unknown) => void,
      active: true,
      offCalls: 0,
    };
    subscriptions.push(sub);
    return () => {
      sub.active = false;
      sub.offCalls += 1;
    };
  };
  const active = (name?: string) =>
    subscriptions.filter((s) => s.active && (name === undefined || s.name === name));
  const fire = (name: string, payload: unknown) => {
    const matches = active(name);
    if (matches.length === 0) throw new Error(`no active subscription for ${name}`);
    for (const sub of matches) sub.cb(payload);
    return matches.length;
  };
  return { onEvent, subscriptions, active, fire };
}

function makeDeps(
  hub: ReturnType<typeof createEventHub>,
  overrides: Partial<UseRuntimeEventsDeps> = {},
): UseRuntimeEventsDeps {
  const taskStore = useTaskStore.getState();
  const chatStore = useChatStore.getState();
  return {
    showThinkingRef: { current: true },
    onEvent: hub.onEvent,
    desktopSnapshot: vi.fn(async () => ({ recoveredTaskIds: [], asks: [], elicitations: [] })),
    taskList: vi.fn(async () => [] as TaskDTO[]),
    hydrateTasks: (tasks) => useTaskStore.getState().hydrate(tasks),
    conversationList: vi.fn(async () => [] as Conversation[]),
    setConversations: (list) => useChatStore.getState().setConversations(list),
    applyCreated: taskStore.applyCreated,
    applyStatus: taskStore.applyStatus,
    applyProgress: taskStore.applyProgress,
    applyCounters: taskStore.applyCounters,
    applyLog: taskStore.applyLog,
    applyResults: taskStore.applyResults,
    applyGateDecision: taskStore.applyGateDecision,
    applyRecovered: taskStore.applyRecovered,
    applyTurnStart: chatStore.applyTurnStart,
    applyDelta: chatStore.applyDelta,
    applyThought: chatStore.applyThought,
    applyDone: chatStore.applyDone,
    applyToolEvent: chatStore.applyToolEvent,
    applyReset: chatStore.applyReset,
    applyRetry: chatStore.applyRetry,
    applyElicit: chatStore.applyElicit,
    applyElicitClosed: chatStore.applyElicitClosed,
    applyAsk: chatStore.applyAsk,
    applyAskClosed: chatStore.applyAskClosed,
    applyProviderStatus: chatStore.applyProviderStatus,
    applyQueueEvent: chatStore.applyQueueEvent,
    onAgentUpdate: vi.fn(),
    onRunUpdate: vi.fn(),
    onRunEvent: vi.fn(),
    onPlaybookStep: vi.fn(),
    ...overrides,
  };
}

function createHarness(overrides: Partial<UseRuntimeEventsDeps> = {}) {
  const hub = createEventHub();
  return { hub, deps: makeDeps(hub, overrides) };
}

function renderRuntime(deps: UseRuntimeEventsDeps) {
  return renderHook(() => useRuntimeEvents(deps));
}

function fireEvent(hub: ReturnType<typeof createEventHub>, name: string, payload: unknown) {
  act(() => {
    hub.fire(name, payload);
  });
}

async function resolveAct<T>(d: Deferred<T>, value: T) {
  await act(async () => {
    d.resolve(value);
    await Promise.resolve();
  });
}

async function rejectAct<T>(d: Deferred<T>, reason: Error) {
  await act(async () => {
    d.reject(reason);
    await Promise.resolve();
  });
}

async function flushPromises() {
  await act(async () => {
    await Promise.resolve();
  });
}

function task(id: string, overrides: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id,
    tool: "port_scan",
    toolVersion: "1.0",
    status: "running",
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    params: {},
    ...overrides,
  };
}

function conversation(
  id: string,
  overrides: Partial<Conversation> = {},
): Conversation {
  return {
    id,
    title: id,
    createdAt: 100,
    updatedAt: 100,
    ...overrides,
  };
}

function detail(
  id: string,
  messages: ConversationDetail["messages"] = [],
): ConversationDetail {
  return { ...conversation(id), messages };
}

const logLine = (seq: number): LogRow => ({
  seq,
  ts: 100 + seq,
  level: "info",
  msg: `line-${seq}`,
});

const resultRow = (seq: number): ResultRow => ({
  seq,
  target: "10.0.0.1",
  state: "open",
});

beforeEach(() => {
  vi.restoreAllMocks();
  useTaskStore.setState({
    tasks: {},
    order: [],
    activity: {},
    liveLogs: {},
    liveResults: {},
    recovered: null,
    unread: {},
    hydrated: false,
  });
  useChatStore.getState().reset();
  useChatStore.setState({
    conversations: [],
    activeConvId: null,
    messages: [],
    drafts: {},
    composerText: "",
    attachments: [],
  });
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("initial task hydration vs runtime events", () => {
  it("replays a status event received before taskList resolves", async () => {
    const snapshot = deferred<TaskDTO[]>();
    const h = createHarness({ taskList: () => snapshot.promise });
    renderRuntime(h.deps);

    fireEvent(h.hub, "task:status", { taskId: "t1", status: "completed" });
    expect(useTaskStore.getState().tasks.t1).toBeUndefined();

    await resolveAct(snapshot, [task("t1", { status: "running", done: 1, total: 5 })]);

    const stored = useTaskStore.getState().tasks.t1;
    expect(stored.status).toBe("completed");
    expect(stored.done).toBe(1);
    expect(stored.total).toBe(5);

    // After hydration finishes, events take the direct path.
    fireEvent(h.hub, "task:status", { taskId: "t1", status: "failed", failReason: "tool" });
    expect(useTaskStore.getState().tasks.t1.status).toBe("failed");
    expect(useTaskStore.getState().tasks.t1.failReason).toBe("tool");
  });

  it("replays a gate decision received before taskList resolves", async () => {
    const snapshot = deferred<TaskDTO[]>();
    const h = createHarness({ taskList: () => snapshot.promise });
    renderRuntime(h.deps);

    fireEvent(h.hub, "task:gate_decision", { taskId: "t1", decision: "approved" });
    await resolveAct(snapshot, [
      task("t1", { status: "pending_confirmation", gateDecision: "" }),
    ]);

    const stored = useTaskStore.getState().tasks.t1;
    expect(stored.gateDecision).toBe("approved");
    expect(stored.status).toBe("queued");
    expect(
      Object.values(useTaskStore.getState().tasks).filter(
        (t) => t.status === "pending_confirmation" && !t.gateDecision,
      ),
    ).toHaveLength(0);
  });

  it("preserves events for a task created while hydration is pending", async () => {
    const snapshot = deferred<TaskDTO[]>();
    const h = createHarness({ taskList: () => snapshot.promise });
    renderRuntime(h.deps);

    const created = task("t_new", { status: "queued", createdAt: 200 });
    fireEvent(h.hub, "task:created", created);
    fireEvent(h.hub, "task:status", { taskId: "t_new", status: "running" });
    fireEvent(h.hub, "task:progress", {
      taskId: "t_new",
      done: 3,
      total: 9,
      counters: { rows: 3 },
    });
    expect(useTaskStore.getState().tasks.t_new).toBeUndefined();

    await resolveAct(snapshot, [task("t_existing", { status: "completed" })]);

    const state = useTaskStore.getState();
    expect(state.tasks.t_new).toMatchObject({
      status: "running",
      done: 3,
      total: 9,
      counters: { rows: 3 },
    });
    expect(state.order).toContain("t_new");
    expect(state.tasks.t_existing.status).toBe("completed");
  });

  it("preserves progress, counters, logs, results, and recovery events during hydration", async () => {
    const snapshot = deferred<TaskDTO[]>();
    const h = createHarness({ taskList: () => snapshot.promise });
    renderRuntime(h.deps);

    fireEvent(h.hub, "task:progress", {
      taskId: "t1",
      done: 5,
      total: 10,
      counters: { found: 5 },
    });
    fireEvent(h.hub, "task:counters", { taskId: "t1", counters: { errors: 1 } });
    fireEvent(h.hub, "task:log", { taskId: "t1", lines: [logLine(1), logLine(2)] });
    fireEvent(h.hub, "task:results", { taskId: "t1", rows: [resultRow(1), resultRow(2)] });
    fireEvent(h.hub, "workspace:recovered", { taskIds: ["t1"] });

    await resolveAct(snapshot, [task("t1", { done: 0, total: 0, counters: { stale: 9 } })]);

    const state = useTaskStore.getState();
    expect(state.tasks.t1.done).toBe(5);
    expect(state.tasks.t1.total).toBe(10);
    expect(state.tasks.t1.counters).toEqual({ found: 5, errors: 1 });
    expect(state.liveLogs.t1.map((l) => l.seq)).toEqual([1, 2]);
    expect(state.activity.t1.map((l) => l.seq)).toEqual([1, 2]);
    expect(state.liveResults.t1.map((r) => r.seq)).toEqual([1, 2]);
    expect(state.recovered).toEqual(["t1"]);
  });

  it("replays multiple buffered events for the same task in arrival order", async () => {
    const snapshot = deferred<TaskDTO[]>();
    const h = createHarness({ taskList: () => snapshot.promise });
    renderRuntime(h.deps);

    fireEvent(h.hub, "task:status", { taskId: "t1", status: "running" });
    fireEvent(h.hub, "task:progress", {
      taskId: "t1",
      done: 1,
      total: 4,
      counters: { a: 1 },
    });
    fireEvent(h.hub, "task:counters", { taskId: "t1", counters: { a: 2 } });
    fireEvent(h.hub, "task:progress", {
      taskId: "t1",
      done: 2,
      total: 4,
      counters: { b: 2 },
    });
    fireEvent(h.hub, "task:status", { taskId: "t1", status: "completed" });

    await resolveAct(snapshot, [
      task("t1", { status: "queued", done: 0, total: 4, counters: {} }),
    ]);

    const stored = useTaskStore.getState().tasks.t1;
    expect(stored.status).toBe("completed");
    expect(stored.done).toBe(2);
    expect(stored.total).toBe(4);
    expect(stored.counters).toEqual({ b: 2 });
  });

  it("replays buffered events when initial hydration fails and resumes direct processing", async () => {
    const snapshot = deferred<TaskDTO[]>();
    const h = createHarness({ taskList: () => snapshot.promise });
    renderRuntime(h.deps);

    fireEvent(h.hub, "task:created", task("t_fail", { status: "queued", createdAt: 300 }));
    fireEvent(h.hub, "task:status", { taskId: "t_fail", status: "running" });
    fireEvent(h.hub, "task:progress", {
      taskId: "t_fail",
      done: 7,
      total: 9,
      counters: { rows: 7 },
    });
    fireEvent(h.hub, "task:log", { taskId: "t_fail", lines: [logLine(1)] });

    await rejectAct(snapshot, new Error("task list unavailable"));

    let state = useTaskStore.getState();
    expect(state.hydrated).toBe(false);
    expect(state.tasks.t_fail).toMatchObject({
      status: "running",
      done: 7,
      total: 9,
      counters: { rows: 7 },
    });
    expect(state.liveLogs.t_fail.map((l) => l.seq)).toEqual([1]);

    fireEvent(h.hub, "task:status", { taskId: "t_fail", status: "completed" });
    state = useTaskStore.getState();
    expect(state.tasks.t_fail.status).toBe("completed");
  });
});

describe("hydration lifecycle ownership", () => {
  it("ignores pending hydration responses after cleanup and releases buffered events", async () => {
    const tasks = deferred<TaskDTO[]>();
    const conversations = deferred<Conversation[]>();
    const h = createHarness({
      taskList: () => tasks.promise,
      conversationList: () => conversations.promise,
    });
    const view = renderRuntime(h.deps);

    fireEvent(h.hub, "task:created", task("t_old", { status: "queued" }));
    const staleTaskCallback = h.hub.subscriptions.find(
      (sub) => sub.name === "task:created",
    )!.cb;
    view.unmount();

    // A queued Wails callback from the old lifecycle must also be ignored.
    act(() => {
      staleTaskCallback(task("t_after_cleanup", { status: "queued" }));
    });
    await resolveAct(tasks, [task("t_snapshot", { status: "completed" })]);
    await resolveAct(conversations, [conversation("c_snapshot")]);

    const taskState = useTaskStore.getState();
    expect(taskState.tasks).toEqual({});
    expect(useChatStore.getState().conversations).toEqual([]);
  });

  it("lets only a newer effect instance apply its hydration result", async () => {
    const hub = createEventHub();
    const oldTasks = deferred<TaskDTO[]>();
    const oldConvs = deferred<Conversation[]>();
    const newTasks = deferred<TaskDTO[]>();
    const newConvs = deferred<Conversation[]>();
    const oldDeps = makeDeps(hub, {
      taskList: () => oldTasks.promise,
      conversationList: () => oldConvs.promise,
    });
    const newDeps = makeDeps(hub, {
      taskList: () => newTasks.promise,
      conversationList: () => newConvs.promise,
    });

    const view = renderHook(
      ({ deps }: { deps: UseRuntimeEventsDeps }) => useRuntimeEvents(deps),
      { initialProps: { deps: oldDeps } },
    );
    view.rerender({ deps: newDeps });

    await resolveAct(newTasks, [task("t1", { status: "completed" })]);
    await resolveAct(newConvs, [conversation("c1", { title: "New title" })]);
    expect(useTaskStore.getState().tasks.t1.status).toBe("completed");
    expect(useChatStore.getState().conversations[0].title).toBe("New title");

    await resolveAct(oldTasks, [task("t1", { status: "running" })]);
    await resolveAct(oldConvs, [conversation("c1", { title: "Old title" })]);

    expect(useTaskStore.getState().tasks.t1.status).toBe("completed");
    expect(useChatStore.getState().conversations[0].title).toBe("New title");
    expect(hub.active()).toHaveLength(26);
  });

  it("keeps only the remounted StrictMode hydration result", async () => {
    const hub = createEventHub();
    const taskCalls: Deferred<TaskDTO[]>[] = [];
    const convCalls: Deferred<Conversation[]>[] = [];
    const deps = makeDeps(hub, {
      taskList: () => {
        const d = deferred<TaskDTO[]>();
        taskCalls.push(d);
        return d.promise;
      },
      conversationList: () => {
        const d = deferred<Conversation[]>();
        convCalls.push(d);
        return d.promise;
      },
    });
    const Harness = ({ runtimeDeps }: { runtimeDeps: UseRuntimeEventsDeps }) => {
      useRuntimeEvents(runtimeDeps);
      return null;
    };
    const tree = (key: string) =>
      React.createElement(
        React.StrictMode,
        null,
        React.createElement(Harness, { key, runtimeDeps: deps }),
      );

    const view = render(tree("first"));
    // Simulate StrictMode's setup -> cleanup -> setup while the first
    // hydration requests are still pending.
    view.rerender(tree("second"));

    expect(taskCalls.length).toBeGreaterThanOrEqual(2);
    expect(convCalls.length).toBeGreaterThanOrEqual(2);
    expect(hub.active()).toHaveLength(26);

    const newestTask = taskCalls[taskCalls.length - 1];
    const newestConv = convCalls[convCalls.length - 1];
    await resolveAct(newestTask, [task("t1", { status: "completed" })]);
    await resolveAct(newestConv, [conversation("c1", { title: "Strict new" })]);

    for (let i = 0; i < taskCalls.length - 1; i++) {
      await resolveAct(taskCalls[i], [task("t1", { status: "running" })]);
    }
    for (let i = 0; i < convCalls.length - 1; i++) {
      await resolveAct(convCalls[i], [conversation("c1", { title: "Strict old" })]);
    }

    expect(useTaskStore.getState().tasks.t1.status).toBe("completed");
    expect(useChatStore.getState().conversations[0].title).toBe("Strict new");
    expect(hub.active()).toHaveLength(26);
  });

  it("has no duplicate listeners or stale handler processing after remount", async () => {
    const hub = createEventHub();
    const firstDeps = makeDeps(hub);
    const first = renderRuntime(firstDeps);
    await flushPromises();
    first.unmount();
    expect(hub.active()).toHaveLength(0);

    const secondDeps = makeDeps(hub);
    renderRuntime(secondDeps);
    await flushPromises();

    expect(hub.active()).toHaveLength(26);
    act(() => {
      useTaskStore.getState().applyCreated(task("t1", { status: "running" }));
    });
    expect(hub.fire("task:status", { taskId: "t1", status: "completed" })).toBe(1);
    expect(useTaskStore.getState().tasks.t1.status).toBe("completed");
  });
});

describe("conversation list hydration ownership", () => {
  it("retains a conversation created while initial conversation hydration is pending", async () => {
    const initial = deferred<Conversation[]>();
    const h = createHarness({ conversationList: () => initial.promise });
    renderRuntime(h.deps);

    const createdList = deferred<Conversation[]>();
    const refresh = refreshConversationList(() => createdList.promise);
    const created = conversation("c_new", { title: "Created", createdAt: 200, updatedAt: 200 });
    await resolveAct(createdList, [created]);
    await refresh;
    expect(useChatStore.getState().conversations).toEqual([created]);

    await resolveAct(initial, [conversation("c_old", { title: "Old" })]);
    expect(useChatStore.getState().conversations).toEqual([created]);
  });

  it("keeps newer renamed metadata when an older initial list resolves", async () => {
    const initial = deferred<Conversation[]>();
    const h = createHarness({ conversationList: () => initial.promise });
    renderRuntime(h.deps);

    act(() => {
      useChatStore.getState().setConversations([
        conversation("c1", { title: "Renamed", updatedAt: 200 }),
      ]);
    });

    await resolveAct(initial, [conversation("c1", { title: "Old", updatedAt: 100 })]);

    const conversations = useChatStore.getState().conversations;
    expect(conversations).toHaveLength(1);
    expect(conversations[0]).toMatchObject({
      id: "c1",
      title: "Renamed",
      updatedAt: 200,
    });
  });

  it("does not resurrect a conversation deleted while initial hydration is pending", async () => {
    const initial = deferred<Conversation[]>();
    const h = createHarness({ conversationList: () => initial.promise });
    renderRuntime(h.deps);

    act(() => {
      useChatStore.getState().setConversations([conversation("c2", { title: "Keep" })]);
    });

    await resolveAct(initial, [
      conversation("c1", { title: "Deleted" }),
      conversation("c2", { title: "Keep" }),
    ]);

    const ids = useChatStore.getState().conversations.map((c) => c.id);
    expect(ids).toEqual(["c2"]);
  });

  it("ignores an older conversation hydration after a newer request", async () => {
    const older = deferred<Conversation[]>();
    const h = createHarness({ conversationList: () => older.promise });
    renderRuntime(h.deps);

    const newer = deferred<Conversation[]>();
    const refresh = refreshConversationList(() => newer.promise);
    const newest = conversation("c_new", { title: "Newest", updatedAt: 300 });
    await resolveAct(newer, [newest]);
    await refresh;

    await resolveAct(older, [conversation("c_old", { title: "Older" })]);

    expect(useChatStore.getState().conversations).toEqual([newest]);
  });

  it("does not let stale hydration mutate active conversation state after cleanup", async () => {
    const initial = deferred<Conversation[]>();
    const active = conversation("c_active", { title: "Active" });
    const h = createHarness({ conversationList: () => initial.promise });
    useChatStore.getState().setConversations([active]);
    useChatStore.getState().setActive(detail("c_active", [
      { id: "m1", conversationId: "c_active", role: "user", content: "keep", createdAt: 1 },
    ]));
    useChatStore.getState().setComposerText("draft text");
    const view = renderRuntime(h.deps);
    view.unmount();

    await resolveAct(initial, [conversation("c_stale", { title: "Stale" })]);

    const state = useChatStore.getState();
    expect(state.conversations).toEqual([active]);
    expect(state.activeConvId).toBe("c_active");
    expect(state.messages.map((m) => m.content)).toEqual(["keep"]);
    expect(state.composerText).toBe("draft text");
  });
});
