import { describe, expect, it, vi, afterEach } from "vitest";
import React from "react";
import { act, renderHook } from "@testing-library/react";
import {
  useRuntimeEvents,
  type RuntimeEventSubscribe,
  type UseRuntimeEventsDeps,
} from "../app/runtime/useRuntimeEvents";
import type { ConversationDetail, TaskDTO } from "../lib/wails";
import { useChatStore } from "../stores/chatStore";

const EXPECTED_EVENTS = [
  "task:created",
  "task:status",
  "task:progress",
  "task:counters",
  "task:log",
  "task:results",
  "task:gate_decision",
  "workspace:recovered",
  "chat:turn_start",
  "chat:context",
  "chat:delta",
  "chat:thought",
  "chat:done",
  "chat:tool",
  "chat:reset",
  "chat:retry",
  "mcp:elicit",
  "mcp:elicit_closed",
  "chat:ask",
  "chat:ask_closed",
  "provider:status",
  "chat:queue",
  "agent:update",
  "run:update",
  "run:event",
  "playbook:step",
];

type Subscription = {
  name: string;
  cb: (payload: unknown) => void;
  active: boolean;
  offCalls: number;
};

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

function createHarness() {
  const subscriptions: Subscription[] = [];
  const order: string[] = [];
  const onEvent: RuntimeEventSubscribe = <T>(name: string, cb: (payload: T) => void) => {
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
      order.push(`off:${name}`);
    };
  };

  const deps: UseRuntimeEventsDeps = {
    showThinkingRef: { current: true },
    onEvent,
    desktopSnapshot: vi.fn(async () => ({ recoveredTaskIds: [], asks: [], elicitations: [] })),
    taskList: vi.fn(async () => [] as TaskDTO[]),
    hydrateTasks: vi.fn(),
    conversationList: vi.fn(async () => []),
    setConversations: vi.fn(),
    applyCreated: vi.fn(),
    applyStatus: vi.fn(),
    applyProgress: vi.fn(),
    applyCounters: vi.fn(),
    applyLog: vi.fn(),
    applyResults: vi.fn(),
    applyGateDecision: vi.fn(),
    applyRecovered: vi.fn(),
    applyTurnStart: vi.fn(),
    applyDelta: vi.fn(),
    applyThought: vi.fn(),
    applyDone: vi.fn(async () => undefined),
    applyToolEvent: vi.fn(),
    applyReset: vi.fn(),
    applyRetry: vi.fn(),
    applyElicit: vi.fn(),
    applyElicitClosed: vi.fn(),
    applyAsk: vi.fn(),
    applyAskClosed: vi.fn(),
    applyProviderStatus: vi.fn(),
    applyQueueEvent: vi.fn(),
    onAgentUpdate: vi.fn(),
    onRunUpdate: vi.fn(),
    onRunEvent: vi.fn(),
    onPlaybookStep: vi.fn(),
  };

  const active = (name?: string) =>
    subscriptions.filter((s) => s.active && (name === undefined || s.name === name));

  const fire = (name: string, payload: unknown) => {
    const matches = active(name);
    if (matches.length === 0) throw new Error(`no active subscription for ${name}`);
    for (const sub of matches) sub.cb(payload);
    return matches.length;
  };

  return { deps, subscriptions, order, active, fire };
}

function stubAnimationFrames() {
  const frames: Array<() => void> = [];
  vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
    const run = () => cb(0);
    frames.push(run);
    return frames.length;
  });
  return {
    frames,
    run: () => {
      const pending = frames.splice(0);
      for (const fn of pending) fn();
    },
  };
}

afterEach(() => {
  vi.unstubAllGlobals();
  useChatStore.getState().reset();
});

describe("useRuntimeEvents", () => {
  it("registers all 26 central events once in the preserved order", () => {
    const h = createHarness();
    renderHook(() => useRuntimeEvents(h.deps));

    expect(h.subscriptions).toHaveLength(26);
    expect(h.active()).toHaveLength(26);
    expect(h.subscriptions.map((s) => s.name)).toEqual(EXPECTED_EVENTS);
    expect(new Set(h.subscriptions.map((s) => s.name)).size).toBe(26);
  });

  it("routes every direct event payload to the matching bound callback", async () => {
    const h = createHarness();
    renderHook(() => useRuntimeEvents(h.deps));
    await act(async () => {
      await Promise.resolve();
    });

    const cases: Array<[string, keyof UseRuntimeEventsDeps, unknown]> = [
      ["task:created", "applyCreated", { id: "t-created" }],
      ["task:status", "applyStatus", { taskId: "t1", status: "running" }],
      ["task:progress", "applyProgress", { taskId: "t1", done: 1, total: 2, counters: {} }],
      ["task:counters", "applyCounters", { taskId: "t1", counters: { rows: 1 } }],
      ["task:log", "applyLog", { taskId: "t1", lines: [] }],
      ["task:results", "applyResults", { taskId: "t1", rows: [] }],
      ["task:gate_decision", "applyGateDecision", { taskId: "t1", decision: "approved" }],
      ["workspace:recovered", "applyRecovered", { taskIds: ["t1"] }],
      ["chat:turn_start", "applyTurnStart", { convId: "c1" }],
      ["chat:done", "applyDone", { convId: "c1", reason: "complete" }],
      ["chat:tool", "applyToolEvent", { convId: "c1", msgId: "m1", tool: "port_scan" }],
      ["chat:reset", "applyReset", { convId: "c1", msgId: "m1" }],
      ["chat:retry", "applyRetry", { convId: "c1", attempt: 1, max: 3 }],
      ["mcp:elicit", "applyElicit", { id: "elicit-1" }],
      ["mcp:elicit_closed", "applyElicitClosed", { id: "elicit-1" }],
      ["chat:ask", "applyAsk", { id: "ask-1", convId: "c1", question: "?", header: "H", options: [], multiSelect: false }],
      ["chat:ask_closed", "applyAskClosed", { id: "ask-1" }],
      ["provider:status", "applyProviderStatus", { provider: "openai", configured: true }],
      ["chat:queue", "applyQueueEvent", { id: "q1", convId: "c1", text: "hi", position: 1 }],
      ["agent:update", "onAgentUpdate", { agent: { id: "a1" } }],
      ["run:update", "onRunUpdate", { id: "run-1" }],
      ["run:event", "onRunEvent", { runId: "run-1", event: { id: 1 } }],
      ["playbook:step", "onPlaybookStep", { convId: "c1", step: 1 }],
    ];

    for (const [event, prop, payload] of cases) {
      expect(h.fire(event, payload)).toBe(1);
      expect(h.deps[prop]).toHaveBeenCalledWith(payload);
    }
    expect(cases).toHaveLength(23);
    expect(h.deps.applyDelta).not.toHaveBeenCalled();
    expect(h.deps.applyThought).not.toHaveBeenCalled();
  });

  it("batches deltas and thoughts per frame and reads the latest thinking visibility", () => {
    const frames = stubAnimationFrames();
    const h = createHarness();
    renderHook(() => useRuntimeEvents(h.deps));

    expect(h.fire("chat:delta", { convId: "c1", msgId: "m1", delta: "Hel" })).toBe(1);
    expect(h.fire("chat:delta", { convId: "c1", msgId: "m1", delta: "lo" })).toBe(1);
    h.deps.showThinkingRef.current = false;
    h.fire("chat:thought", { convId: "c1", msgId: "m1", delta: "hidden" });
    expect(h.deps.applyDelta).not.toHaveBeenCalled();
    expect(h.deps.applyThought).not.toHaveBeenCalled();

    frames.run();

    expect(h.deps.applyDelta).toHaveBeenCalledTimes(1);
    expect(h.deps.applyDelta).toHaveBeenCalledWith({ convId: "c1", msgId: "m1", delta: "Hello" });
    expect(h.deps.applyThought).not.toHaveBeenCalled();

    // The ref is read at event-processing time, not captured at render time.
    h.deps.showThinkingRef.current = true;
    h.fire("chat:thought", { convId: "c1", msgId: "m1", delta: "visible" });
    frames.run();
    expect(h.deps.applyThought).toHaveBeenCalledWith({ convId: "c1", msgId: "m1", delta: "visible" });
  });

  it("flushes pending stream fragments before done, tool, elicitation, and ask events", () => {
    const frames = stubAnimationFrames();
    const h = createHarness();
    renderHook(() => useRuntimeEvents(h.deps));

    const triggers: Array<{
      event: string;
      prop: "applyDone" | "applyToolEvent" | "applyElicit" | "applyAsk";
      payload: unknown;
    }> = [
      { event: "chat:done", prop: "applyDone", payload: { convId: "c1", reason: "complete" } },
      { event: "chat:tool", prop: "applyToolEvent", payload: { convId: "c1", msgId: "m1", tool: "port_scan" } },
      { event: "mcp:elicit", prop: "applyElicit", payload: { id: "elicit-1" } },
      {
        event: "chat:ask",
        prop: "applyAsk",
        payload: { id: "ask-1", convId: "c1", question: "?", header: "H", options: [], multiSelect: false },
      },
    ];

    for (const { event, prop, payload } of triggers) {
      const seen: string[] = [];
      const propMock = h.deps[prop] as unknown as ReturnType<typeof vi.fn>;
      vi.mocked(h.deps.applyDelta).mockClear();
      propMock.mockClear();
      vi.mocked(h.deps.applyDelta).mockImplementation(() => seen.push("delta"));
      propMock.mockImplementation(() => {
        seen.push(prop);
        return prop === "applyDone" ? Promise.resolve() : undefined;
      });

      h.fire("chat:delta", { convId: "c1", msgId: "m1", delta: `before-${event}` });
      expect(h.deps.applyDelta).not.toHaveBeenCalled();

      h.fire(event, payload);

      expect(seen).toEqual(["delta", prop]);
      expect(h.deps[prop]).toHaveBeenCalledWith(payload);
      frames.frames.splice(0);
    }
  });

  it("drops only the reset conversation's pending stream data before applying reset", () => {
    const frames = stubAnimationFrames();
    const h = createHarness();
    renderHook(() => useRuntimeEvents(h.deps));
    const seen: string[] = [];
    vi.mocked(h.deps.applyReset).mockImplementation(() => seen.push("reset"));
    vi.mocked(h.deps.applyDelta).mockImplementation((e) => seen.push(`delta:${e.convId}:${e.delta}`));

    h.fire("chat:delta", { convId: "c1", msgId: "m1", delta: "dead" });
    h.fire("chat:delta", { convId: "c2", msgId: "m9", delta: "keep" });
    h.fire("chat:reset", { convId: "c1", msgId: "m1" });

    expect(seen).toEqual(["reset"]);
    frames.run();
    expect(seen).toEqual(["reset", "delta:c2:keep"]);
  });

  it("does not flush pending stream data for unrelated non-stream events", () => {
    const frames = stubAnimationFrames();
    const h = createHarness();
    renderHook(() => useRuntimeEvents(h.deps));

    h.fire("chat:delta", { convId: "c1", msgId: "m1", delta: "pending" });
    h.fire("provider:status", { provider: "openai", configured: true });
    expect(h.deps.applyDelta).not.toHaveBeenCalled();

    frames.run();
    expect(h.deps.applyDelta).toHaveBeenCalledWith({ convId: "c1", msgId: "m1", delta: "pending" });
  });

  it("flushes pending stream data before chat:retry and preserves retry state", () => {
    const frames = stubAnimationFrames();
    useChatStore.getState().setActive({
      id: "c1",
      title: "T",
      createdAt: 1,
      updatedAt: 1,
      messages: [],
    });
    const h = createHarness();
    h.deps.applyDelta = useChatStore.getState().applyDelta;
    h.deps.applyRetry = useChatStore.getState().applyRetry;
    renderHook(() => useRuntimeEvents(h.deps));

    h.fire("chat:delta", { convId: "c1", msgId: "m1", delta: "partial before retry" });
    expect(useChatStore.getState().turnSegments).toEqual([]);

    h.fire("chat:retry", { convId: "c1", attempt: 1, max: 3, error: "connection reset" });

    let state = useChatStore.getState();
    expect(state.turnSegments).toEqual([{ kind: "text", text: "partial before retry" }]);
    expect(state.turnRetrying).toEqual({ attempt: 1, max: 3, error: "connection reset" });

    frames.run();

    state = useChatStore.getState();
    expect(state.turnSegments).toEqual([{ kind: "text", text: "partial before retry" }]);
    expect(state.turnRetrying).toEqual({ attempt: 1, max: 3, error: "connection reset" });
  });

  it("flushes pending stream data before an in-turn chat:context notice", () => {
    const frames = stubAnimationFrames();
    useChatStore.getState().setActive({
      id: "c1",
      title: "T",
      createdAt: 1,
      updatedAt: 1,
      messages: [],
    });
    const h = createHarness();
    h.deps.applyDelta = useChatStore.getState().applyDelta;
    renderHook(() => useRuntimeEvents(h.deps));
    act(() => {
      useChatStore.getState().applyTurnStart({ convId: "c1", runId: "run-1", msgId: "m1" });
    });

    // Text streams first, then the loop compacts in-turn and reports it.
    h.fire("chat:delta", { convId: "c1", msgId: "m1", delta: "Checking the workspace. " });
    expect(useChatStore.getState().turnSegments).toEqual([]);
    h.fire("chat:context", {
      convId: "c1", runId: "run-1", estimatedTokens: 9000, inputBudget: 16000,
      omittedMessages: 0, compactedMessages: 0,
      inTurn: { revision: 1, exchanges: 2, disposition: "condensed", estimatedTokens: 9000, inputBudget: 16000 },
    });

    // The earlier text is in the timeline before the notice is applied.
    let state = useChatStore.getState();
    expect(state.turnSegments).toEqual([{ kind: "text", text: "Checking the workspace. " }]);
    expect(state.contextNotice?.inTurn).toMatchObject({ revision: 1, exchanges: 2, disposition: "condensed" });

    // A second in-turn update for the same run merges; a stale one is dropped.
    h.fire("chat:context", {
      convId: "c1", runId: "run-1", estimatedTokens: 9500, inputBudget: 16000,
      omittedMessages: 0, compactedMessages: 0,
      inTurn: { revision: 2, exchanges: 4, disposition: "summary", estimatedTokens: 9500, inputBudget: 16000 },
    });
    h.fire("chat:context", {
      convId: "c1", runId: "run-1", estimatedTokens: 8000, inputBudget: 16000,
      omittedMessages: 0, compactedMessages: 0,
      inTurn: { revision: 1, exchanges: 1, disposition: "omitted", estimatedTokens: 8000, inputBudget: 16000 },
    });
    state = useChatStore.getState();
    expect(state.contextNotice?.inTurn).toMatchObject({ revision: 2, exchanges: 4, disposition: "summary" });
    expect(state.contextNotice?.estimatedTokens).toBe(9500);

    frames.run();
    expect(useChatStore.getState().contextNotice?.inTurn).toMatchObject({ revision: 2 });
  });

  it("flushes pending stream data before unsubscribing and offs every subscription once", () => {
    stubAnimationFrames();
    const h = createHarness();
    vi.mocked(h.deps.applyDelta).mockImplementation(() => h.order.push("flush:delta"));
    const { unmount } = renderHook(() => useRuntimeEvents(h.deps));

    h.fire("chat:delta", { convId: "c1", msgId: "m1", delta: "pending at unmount" });
    unmount();

    expect(h.order[0]).toBe("flush:delta");
    expect(h.order.slice(1)).toEqual(EXPECTED_EVENTS.map((name) => `off:${name}`));
    expect(h.subscriptions.every((s) => !s.active && s.offCalls === 1)).toBe(true);
  });

  it("stays clean under StrictMode setup, cleanup, and remount without duplicate handlers", async () => {
    const h = createHarness();
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);
    const first = renderHook(() => useRuntimeEvents(h.deps), { wrapper });

    // StrictMode may run setup -> cleanup -> setup; only one active copy may remain.
    expect(h.active()).toHaveLength(26);
    expect(h.active().map((s) => s.name)).toEqual(EXPECTED_EVENTS);
    expect(h.subscriptions.every((s) => (s.active ? s.offCalls === 0 : s.offCalls === 1))).toBe(true);
    await act(async () => {
      await Promise.resolve();
    });

    h.fire("task:created", { id: "t-strict" });
    expect(h.deps.applyCreated).toHaveBeenCalledTimes(1);

    first.unmount();
    expect(h.active()).toHaveLength(0);
    expect(h.subscriptions.every((s) => !s.active && s.offCalls === 1)).toBe(true);

    // Remount after cleanup: old handlers stay removed, new set is not duplicated.
    const second = renderHook(() => useRuntimeEvents(h.deps), { wrapper });
    expect(h.active()).toHaveLength(26);
    expect(h.active().map((s) => s.name)).toEqual(EXPECTED_EVENTS);
    expect(h.subscriptions.every((s) => (s.active ? s.offCalls === 0 : s.offCalls === 1))).toBe(true);
    await act(async () => {
      await Promise.resolve();
    });

    h.fire("task:created", { id: "t-remount" });
    expect(h.deps.applyCreated).toHaveBeenCalledTimes(2);

    second.unmount();
    expect(h.active()).toHaveLength(0);
    expect(h.subscriptions.every((s) => !s.active && s.offCalls === 1)).toBe(true);
  });

  it("registers subscriptions before starting task then conversation hydration", async () => {
    const h = createHarness();
    const tasks = [{ id: "t1" }] as TaskDTO[];
    const conversations = [{ id: "c1" }] as ConversationDetail[];
    const taskHydration = deferred<TaskDTO[]>();
    const conversationHydration = deferred<ConversationDetail[]>();
    const starts: string[] = [];
    let subsAtTaskList = 0;
    let subsAtConversationList = 0;

    h.deps.taskList = vi.fn(() => {
      starts.push("taskList");
      subsAtTaskList = h.subscriptions.length;
      return taskHydration.promise;
    });
    h.deps.conversationList = vi.fn(() => {
      starts.push("conversationList");
      subsAtConversationList = h.subscriptions.length;
      return conversationHydration.promise;
    });

    renderHook(() => useRuntimeEvents(h.deps));

    expect(starts).toEqual(["taskList", "conversationList"]);
    expect(subsAtTaskList).toBe(26);
    expect(subsAtConversationList).toBe(26);
    expect(h.deps.hydrateTasks).not.toHaveBeenCalled();
    expect(h.deps.setConversations).not.toHaveBeenCalled();

    await act(async () => {
      taskHydration.resolve(tasks);
      conversationHydration.resolve(conversations);
      await Promise.resolve();
    });

    expect(h.deps.hydrateTasks).toHaveBeenCalledWith(tasks);
    expect(h.deps.setConversations).toHaveBeenCalledWith(conversations);
  });

  it("preserves independent hydration failure handling", async () => {
    const h1 = createHarness();
    h1.deps.taskList = vi.fn(() => Promise.reject(new Error("task hydration failed")));
    h1.deps.conversationList = vi.fn(async () => [{ id: "c1" }] as ConversationDetail[]);
    const r1 = renderHook(() => useRuntimeEvents(h1.deps));
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(h1.deps.hydrateTasks).not.toHaveBeenCalled();
    expect(h1.deps.setConversations).toHaveBeenCalledWith([{ id: "c1" }]);
    r1.unmount();

    const h2 = createHarness();
    h2.deps.taskList = vi.fn(async () => [{ id: "t1" }] as TaskDTO[]);
    h2.deps.conversationList = vi.fn(() => Promise.reject(new Error("conversation hydration failed")));
    const r2 = renderHook(() => useRuntimeEvents(h2.deps));
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(h2.deps.hydrateTasks).toHaveBeenCalledWith([{ id: "t1" }]);
    expect(h2.deps.setConversations).not.toHaveBeenCalled();
    r2.unmount();
  });

  it("does not resubscribe or rehydrate on rerender with stable dependencies", () => {
    const h = createHarness();
    const { rerender } = renderHook(() => useRuntimeEvents(h.deps));
    expect(h.subscriptions).toHaveLength(26);
    expect(h.deps.taskList).toHaveBeenCalledTimes(1);
    expect(h.deps.conversationList).toHaveBeenCalledTimes(1);

    rerender();

    expect(h.subscriptions).toHaveLength(26);
    expect(h.deps.taskList).toHaveBeenCalledTimes(1);
    expect(h.deps.conversationList).toHaveBeenCalledTimes(1);
  });
});

it("restores missed prompts after subscription without reviving closed or superseded requests", async () => {
  const h = createHarness();
  const pending = deferred<Awaited<ReturnType<UseRuntimeEventsDeps["desktopSnapshot"]>>>();
  h.deps.desktopSnapshot = () => {
    expect(h.active()).toHaveLength(26);
    return pending.promise;
  };
  renderHook(() => useRuntimeEvents(h.deps));
  const ask = { id: "one", convId: "a", question: "Choose", header: "", multiSelect: false, options: [] };
  const form = { id: "two", convId: "b", message: "Enter a name", server: "local" };
  h.fire("chat:ask_closed", { id: "closed" });
  h.fire("mcp:elicit_closed", { id: "answered" });
  h.fire("chat:done", { convId: "c", reason: "complete" });
  await act(async () => {
    pending.resolve({
      recoveredTaskIds: ["recovered"],
      asks: [ask, { ...ask, id: "closed" }, { ...ask, id: "old", convId: "c" }],
      elicitations: [form, { ...form, id: "answered" }],
    });
  });
  expect(h.deps.applyAsk).toHaveBeenCalledExactlyOnceWith(ask);
  expect(h.deps.applyElicit).toHaveBeenCalledExactlyOnceWith(form);
  expect(h.deps.applyRecovered).toHaveBeenCalledExactlyOnceWith({ taskIds: ["recovered"] });
});

it("drops only the reset attempt and leaves other chats and newer messages queued", () => {
  const frames = stubAnimationFrames();
  const h = createHarness();
  renderHook(() => useRuntimeEvents(h.deps));
  const a = { convId: "a", msgId: "new", delta: "A" };
  const b = { convId: "b", msgId: "other", delta: "B" };
  h.fire("chat:delta", { ...a, msgId: "old" });
  h.fire("chat:delta", b);
  h.fire("chat:delta", a);
  h.fire("chat:reset", { convId: "a", msgId: "old" });
  h.fire("chat:delta", { ...b, msgId: "reply", delta: "discard", sequence: 1 });
  const later = { ...b, msgId: "reply", delta: "keep", sequence: 3 };
  h.fire("chat:delta", later);
  h.fire("chat:reset", { convId: "b", msgId: "reply", sequence: 2 });
  frames.run();
  expect(vi.mocked(h.deps.applyDelta).mock.calls).toEqual([[b], [a], [later]]);
});
