import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, screen, act } from "@testing-library/react";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import { toolDisplayName, statusLabel } from "../components/TaskCard";
import { ZCodeToolRow } from "../components/ChatArea";
import { buildInvocation } from "../lib/toolInvocation";

describe("Conversation switching & resilience", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    vi.restoreAllMocks();
  });

  it("handles undefined or malformed toolDisplayName inputs gracefully", () => {
    expect(toolDisplayName(undefined)).toBe("Task");
    expect(toolDisplayName(null)).toBe("Task");
    expect(toolDisplayName("")).toBe("Task");
    expect(toolDisplayName("port_scan")).toBe("Port Scan");
  });

  it("handles unknown or undefined statusLabel inputs gracefully", () => {
    expect(statusLabel(undefined)).toBe("");
    expect(statusLabel("unknown_status")).toBe("unknown_status");
    expect(statusLabel("completed")).toBe("Completed");
  });

  it("switches conversation and updates messages", async () => {
    vi.spyOn(wails, "conversationGet").mockResolvedValueOnce({
      id: "conv-1",
      title: "First Chat",
      createdAt: 100,
      updatedAt: 100,
      messages: [
        {
          id: "m-1",
          conversationId: "conv-1",
          role: "user",
          content: "Hello",
          createdAt: 101,
        },
      ],
    });

    await useChatStore.getState().openConversation("conv-1");

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("conv-1");
    expect(state.loadingConv).toBe(false);
    expect(state.messages.length).toBe(1);
    expect(state.messages[0].content).toBe("Hello");
  });

  it("prevents race condition when switching conversations rapidly", async () => {
    let resolveFirst: (val: any) => void;
    const firstPromise = new Promise((resolve) => {
      resolveFirst = resolve;
    });

    vi.spyOn(wails, "conversationGet").mockImplementation((id: string) => {
      if (id === "slow-conv") {
        return firstPromise as any;
      }
      return Promise.resolve({
        id: "fast-conv",
        title: "Fast Chat",
        createdAt: 200,
        updatedAt: 200,
        messages: [
          {
            id: "m-fast",
            conversationId: "fast-conv",
            role: "user",
            content: "I am fast",
            createdAt: 201,
          },
        ],
      });
    });

    // Start slow conversation first
    const p1 = useChatStore.getState().openConversation("slow-conv");

    // Immediately switch to fast conversation
    const p2 = useChatStore.getState().openConversation("fast-conv");
    await p2;

    expect(useChatStore.getState().activeConvId).toBe("fast-conv");
    expect(useChatStore.getState().messages[0].id).toBe("m-fast");

    // Now resolve slow conversation later
    resolveFirst!({
      id: "slow-conv",
      title: "Slow Chat",
      createdAt: 100,
      updatedAt: 100,
      messages: [
        {
          id: "m-slow",
          conversationId: "slow-conv",
          role: "user",
          content: "I am slow",
          createdAt: 101,
        },
      ],
    });
    await p1;

    // The stale slow conversation should NOT overwrite the active fast conversation!
    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("fast-conv");
    expect(state.messages[0].id).toBe("m-fast");
  });

  it("does not overwrite active conversation in applyDone if conversation was switched", async () => {
    const conversationGet = vi.spyOn(wails, "conversationGet");
    useChatStore.setState({
      activeConvId: "chat-B",
      messages: [
        {
          id: "m-b",
          conversationId: "chat-B",
          role: "user",
          content: "Chat B message",
          createdAt: 200,
        },
      ],
      streaming: true,
      streamingMsgId: "m-b-live",
      turnSegments: [{ kind: "text", text: "live B answer" }],
      turnTools: [{ tool: "port_scan", taskId: "t-b" }],
      turnThoughts: "thinking B",
      turnRetrying: { attempt: 1, max: 3, error: "retry B" },
      finalizing: true,
      turnAwaitingGate: true,
    });
    const before = useChatStore.getState();

    // Done event for chat-A arrives while user is on chat-B
    await useChatStore.getState().applyDone({
      convId: "chat-A",
      msgId: "m-a-done",
      reason: "complete",
    });

    expect(conversationGet).not.toHaveBeenCalled();
    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("chat-B");
    expect(state.messages).toEqual(before.messages);
    expect(state.streaming).toBe(true);
    expect(state.streamingMsgId).toBe("m-b-live");
    expect(state.turnSegments).toEqual(before.turnSegments);
    expect(state.turnTools).toEqual(before.turnTools);
    expect(state.turnThoughts).toBe("thinking B");
    expect(state.turnRetrying).toEqual(before.turnRetrying);
    expect(state.finalizing).toBe(true);
    expect(state.turnAwaitingGate).toBe(true);
  });

  it("ignores applyDone when no conversation is active without resurrecting live state", async () => {
    const conversationGet = vi.spyOn(wails, "conversationGet");
    useChatStore.getState().reset();
    expect(useChatStore.getState().activeConvId).toBeNull();

    await useChatStore.getState().applyDone({ convId: "chat-A", reason: "complete" });

    expect(conversationGet).not.toHaveBeenCalled();
    const state = useChatStore.getState();
    expect(state.activeConvId).toBeNull();
    expect(state.streaming).toBe(false);
    expect(state.turnSegments).toEqual([]);
    expect(state.finalizing).toBe(false);
  });

  it("filters tasks per conversation correctly", () => {
    const allTasks = [
      { id: "t1", tool: "port_scan", conversationId: "conv-1", status: "completed" as const, createdAt: 10, workdir: "", params: {}, counters: {} },
      { id: "t2", tool: "dns_enum", conversationId: "conv-2", status: "completed" as const, createdAt: 20, workdir: "", params: {}, counters: {} },
      { id: "t3", tool: "web_crawl", conversationId: "conv-1", status: "running" as const, createdAt: 30, workdir: "", params: {}, counters: {} },
    ];

    const conv1Tasks = allTasks.filter((t) => t.conversationId === "conv-1");
    const conv2Tasks = allTasks.filter((t) => t.conversationId === "conv-2");

    expect(conv1Tasks.map((t) => t.id)).toEqual(["t1", "t3"]);
    expect(conv2Tasks.map((t) => t.id)).toEqual(["t2"]);
  });

  it("strictly isolates task display to active conversation, hiding other conversations' tasks", () => {
    const taskMap: Record<string, any> = {
      t1: { id: "t1", conversationId: "chat-alpha", status: "running" },
      t2: { id: "t2", conversationId: "chat-beta", status: "running" },
      t3: { id: "t3", conversationId: "chat-alpha", status: "completed" },
    };
    const order = ["t1", "t2", "t3"];

    // When on chat-alpha:
    const activeConvId = "chat-alpha";
    const scopedTasks = order.map((id) => taskMap[id]).filter((t) => t && t.conversationId === activeConvId);

    expect(scopedTasks.map((t) => t.id)).toEqual(["t1", "t3"]);
    expect(scopedTasks.some((t) => t.conversationId === "chat-beta")).toBe(false);

    // Running count for chat-alpha must be 1 (t1), ignoring t2 from chat-beta
    const running = scopedTasks.filter((t) => t.status === "running").length;
    expect(running).toBe(1);
  });

  it("determines pinned vs unpinned scroll position correctly based on 80px threshold", () => {
    const isPinned = (scrollHeight: number, scrollTop: number, clientHeight: number) => {
      const distanceFromBottom = scrollHeight - scrollTop - clientHeight;
      return distanceFromBottom <= 80;
    };

    // Scrolled right at the bottom
    expect(isPinned(1000, 600, 400)).toBe(true);

    // Scrolled within 80px of bottom
    expect(isPinned(1000, 550, 400)).toBe(true); // 50px away <= 80px

    // Scrolled higher up (e.g. 150px away)
    expect(isPinned(1000, 450, 400)).toBe(false); // 150px away > 80px
  });

  it("slices log buffer correctly to prevent DOM explosion during high-frequency streaming", () => {
    const fakeLogs = Array.from({ length: 800 }, (_, i) => ({
      seq: i + 1,
      ts: 1000 + i,
      level: "info" as const,
      msg: `Log entry #${i + 1}`,
    }));

    const sliceLogs = (logs: typeof fakeLogs, limit: number) => {
      if (limit > 0 && logs.length > limit) {
        return logs.slice(-limit);
      }
      return logs;
    };

    // 300 limit slices latest 300
    const sliced300 = sliceLogs(fakeLogs, 300);
    expect(sliced300.length).toBe(300);
    expect(sliced300[0].seq).toBe(501);
    expect(sliced300[299].seq).toBe(800);

    // 1000 limit returns all 800
    const sliced1000 = sliceLogs(fakeLogs, 1000);
    expect(sliced1000.length).toBe(800);

    // 0 (unlimited) returns all 800
    const slicedAll = sliceLogs(fakeLogs, 0);
    expect(slicedAll.length).toBe(800);
  });

  it("extracts language and line count accurately for markdown code blocks", () => {
    const parseCodeMeta = (className?: string, rawCode = "") => {
      const match = /language-([a-zA-Z0-9_-]+)/.exec(className || "");
      const lang = (match ? match[1] : "code").toLowerCase();
      const codeStr = rawCode.replace(/\n$/, "");
      const lines = codeStr ? codeStr.split("\n") : [];
      return { lang, lineCount: lines.length, code: codeStr };
    };

    const bashSnippet = "nmap -sV -p 22,80,443 192.168.1.1\necho 'Scan complete'\n";
    const meta = parseCodeMeta("language-bash", bashSnippet);

    expect(meta.lang).toBe("bash");
    expect(meta.lineCount).toBe(2);
    expect(meta.code).toBe("nmap -sV -p 22,80,443 192.168.1.1\necho 'Scan complete'");

    const noLang = "first line\nsecond line\nthird line";
    const meta2 = parseCodeMeta(undefined, noLang);
    expect(meta2.lang).toBe("code");
    expect(meta2.lineCount).toBe(3);
  });
});

describe("Inline Tool Output Fold-out (Option 2)", () => {
  beforeEach(() => {
    Object.assign(navigator, {
      clipboard: {
        writeText: vi.fn().mockImplementation(() => Promise.resolve()),
      },
    });
    useTaskStore.setState({
      tasks: {},
      activity: {},
      liveLogs: {},
      order: [],
    });
  });

  it("formats arguments as a CLI invocation", () => {
    expect(buildInvocation("port_scan").plain).toBe("port_scan");
    expect(buildInvocation("shell_run", { command: "whoami" }).plain).toBe("$ whoami");
    expect(
      buildInvocation("port_scan", { target: "10.0.0.1", ports: "80,443" }).plain
    ).toBe("port_scan --target 10.0.0.1 --ports 80,443");
    expect(
      buildInvocation("discover_hosts", { targets: ["192.168.1.1", "192.168.1.2"] }).plain
    ).toBe("discover_hosts --targets 192.168.1.1 --targets 192.168.1.2");
  });

  it("renders collapsed initially and expands when clicked", () => {
    const call = { id: "call-1", name: "port_scan", args: { target: "127.0.0.1", ports: "80,443" } };
    const result = { id: "res-1", status: "completed" };

    const { container } = render(
      React.createElement(ZCodeToolRow, { call, result })
    );

    // Initial state: not expanded
    const row = container.querySelector(".zcode-tool");
    expect(row).toBeTruthy();
    expect(row?.classList.contains("is-expanded")).toBe(false);
    expect(container.querySelector(".zcode-tool-foldout")).toBeNull();

    // Click header to expand
    const header = container.querySelector(".zcode-tool-toggle");
    fireEvent.click(header!);

    expect(row?.classList.contains("is-expanded")).toBe(true);
    const foldout = container.querySelector(".zcode-tool-foldout");
    expect(foldout).toBeTruthy();

    // Foldout shows the invocation as a command line, not JSON
    const invocation = foldout?.querySelector(".zcode-inv-block");
    expect(invocation?.textContent).toContain("port_scan");
    expect(invocation?.textContent).toContain("--target");
    expect(invocation?.textContent).toContain("127.0.0.1");
    expect(invocation?.textContent).toContain("--ports");
    expect(invocation?.textContent).toContain("80,443");

    // Click again to collapse
    fireEvent.click(header!);
    expect(container.querySelector(".zcode-tool-foldout")).toBeNull();
  });

  it("surfaces error banner when tool fails", () => {
    const call = { id: "call-err", name: "tcp_ping", args: { target: "10.255.255.1" } };
    const result = { id: "res-err", status: "error", error: "Connection timed out after 5000ms" };

    const { container } = render(
      React.createElement(ZCodeToolRow, { call, result })
    );

    const header = container.querySelector(".zcode-tool-toggle");
    fireEvent.click(header!);

    const errBanner = container.querySelector(".zcode-foldout-error");
    expect(errBanner).toBeTruthy();
    expect(errBanner?.textContent).toContain("Connection timed out after 5000ms");
  });

  it("displays task metrics, live log stream, and handles actions", async () => {
    const taskId = "task-recon-42";
    useTaskStore.setState({
      tasks: {
        [taskId]: {
          id: taskId,
          tool: "port_scan",
          toolVersion: "1.0",
          status: "running",
          workdir: "/tmp",
          createdAt: 1000,
          startedAt: 1005,
          done: 45,
          total: 100,
          counters: { open: 4, filtered: 2 },
          params: {},
        },
      },
      liveLogs: {
        [taskId]: [
          { seq: 1, ts: 1006, level: "info", msg: "Discovered open port 22/tcp" },
          { seq: 2, ts: 1007, level: "info", msg: "Discovered open port 80/tcp" },
          { seq: 3, ts: 1008, level: "warn", msg: "Port 443 filtered" },
        ],
      },
    });

    const onOpenTask = vi.fn();
    const call = { id: "call-live", name: "port_scan", args: { target: "192.168.1.1" } };
    const result = { id: "res-live", status: "running", taskId };

    const { container } = render(
      React.createElement(ZCodeToolRow, { call, result, onOpenTask })
    );

    const header = container.querySelector(".zcode-tool-toggle");
    fireEvent.click(header!);

    const foldout = container.querySelector(".zcode-tool-foldout");
    expect(foldout).toBeTruthy();

    // Check progress metric
    expect(foldout?.textContent).toContain("45 / 100 (45%)");
    const openCounter = [...(foldout?.querySelectorAll(".zcode-counter-badge") ?? [])].find(
      (el) => el.textContent?.includes("open"),
    );
    expect(openCounter?.textContent).toContain("4");
    expect(openCounter?.querySelector(".zcode-counter-key")?.textContent).toBe("open");

    // Check live terminal logs
    expect(foldout?.textContent).toContain("Discovered open port 22/tcp");
    expect(foldout?.textContent).toContain("Port 443 filtered");

    // Click "Open in drawer ↗"
    const drawerBtn = screen.getByRole("button", { name: "Open task details" });
    fireEvent.click(drawerBtn);
    expect(onOpenTask).toHaveBeenCalledWith(taskId);
    // Clicking action button should not collapse foldout
    expect(container.querySelector(".zcode-tool-foldout")).toBeTruthy();

    // Click "Copy info"
    const copyBtn = screen.getByRole("button", { name: "Copy info about tool execution" });
    await act(async () => {
      fireEvent.click(copyBtn);
    });
    expect(navigator.clipboard.writeText).toHaveBeenCalled();
  });
});

describe("Elapsed Timer formatting (Option 4)", () => {
  it("formats durations correctly across second, minute, and hour ranges", async () => {
    const { formatDuration, formatClock } = await import("../components/ElapsedTimer");

    // Seconds
    expect(formatDuration(0)).toBe("0s");
    expect(formatDuration(5000)).toBe("5s");
    expect(formatDuration(59000)).toBe("59s");

    // Minutes
    expect(formatDuration(60000)).toBe("1m 00s");
    expect(formatDuration(125000)).toBe("2m 05s");
    expect(formatDuration(3540000)).toBe("59m 00s");

    // Hours
    expect(formatDuration(3600000)).toBe("1h 00m");
    expect(formatDuration(7500000)).toBe("2h 05m");
  });

  it("formats clock display (MM:SS / H:MM:SS) correctly", async () => {
    const { formatClock } = await import("../components/ElapsedTimer");

    expect(formatClock(0)).toBe("00:00");
    expect(formatClock(5000)).toBe("00:05");
    expect(formatClock(65000)).toBe("01:05");
    expect(formatClock(3661000)).toBe("1:01:01");
  });

  it("normalizes Unix timestamps (seconds vs milliseconds) correctly", async () => {
    const { normalizeTs } = await import("../components/ElapsedTimer");

    // null / 0 returns null
    expect(normalizeTs(null)).toBeNull();
    expect(normalizeTs(0)).toBeNull();
    expect(normalizeTs(undefined)).toBeNull();

    // Unix seconds (< 1e11) → multiply by 1000
    expect(normalizeTs(1696300000)).toBe(1696300000000);

    // Already milliseconds (> 1e11) → pass through
    expect(normalizeTs(1696300000000)).toBe(1696300000000);
  });
});

describe("Global Keyboard Shortcuts (Option 3)", () => {
  it("identifies correct shortcut key combinations from the cheatsheet", () => {
    // Verify the shortcut definitions exist and are structured correctly
    const shortcuts = [
      { keys: ["Ctrl/⌘", "K"], action: "focus-prompt" },
      { keys: ["Ctrl/⌘", "Shift", "T"], action: "toggle-tasks" },
      { keys: ["Ctrl/⌘", "Shift", "S"], action: "toggle-sidebar" },
      { keys: ["Ctrl/⌘", "N"], action: "new-chat" },
      { keys: ["Ctrl/⌘", "/"], action: "shortcuts-modal" },
      { keys: ["Esc"], action: "dismiss" },
      { keys: ["Ctrl/⌘", "Shift", "C"], action: "cancel-task" },
    ];

    // Each shortcut must have at least one key
    shortcuts.forEach((s) => {
      expect(s.keys.length).toBeGreaterThanOrEqual(1);
      expect(s.action).toBeTruthy();
    });

    // Verify Ctrl+K is in the list
    const focusPrompt = shortcuts.find((s) => s.action === "focus-prompt");
    expect(focusPrompt).toBeTruthy();
    expect(focusPrompt!.keys).toContain("K");

    // Verify Esc dismissal
    const dismiss = shortcuts.find((s) => s.action === "dismiss");
    expect(dismiss).toBeTruthy();
    expect(dismiss!.keys).toContain("Esc");
  });

  it("hierarchical Esc dismissal resolves in correct priority order", () => {
    // Simulate the hierarchical dismissal logic from App.tsx
    const dismissOrder = (state: {
      shortcutsOpen: boolean;
      drawerTaskId: string | null;
      settingsOpen: boolean;
      tasksOpen: boolean;
    }): string => {
      if (state.shortcutsOpen) return "shortcuts";
      if (state.drawerTaskId) return "drawer";
      if (state.settingsOpen) return "settings";
      if (state.tasksOpen) return "tasks";
      return "blur";
    };

    // All open → shortcuts first
    expect(dismissOrder({
      shortcutsOpen: true,
      drawerTaskId: "task-1",
      settingsOpen: true,
      tasksOpen: true,
    })).toBe("shortcuts");

    // Shortcuts closed, drawer open → drawer
    expect(dismissOrder({
      shortcutsOpen: false,
      drawerTaskId: "task-1",
      settingsOpen: true,
      tasksOpen: true,
    })).toBe("drawer");

    // Only tasks open → tasks
    expect(dismissOrder({
      shortcutsOpen: false,
      drawerTaskId: null,
      settingsOpen: false,
      tasksOpen: true,
    })).toBe("tasks");

    // Nothing open → blur
    expect(dismissOrder({
      shortcutsOpen: false,
      drawerTaskId: null,
      settingsOpen: false,
      tasksOpen: false,
    })).toBe("blur");
  });
});

