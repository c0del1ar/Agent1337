import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import React from "react";
import { act, render, fireEvent, waitFor, within } from "@testing-library/react";
import { ZCodeToolRow } from "../components/ChatArea";
import { resetLiveLogs, useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { LogRow, TaskDTO, TaskStatus } from "../lib/wails";

function task(id: string, status: TaskStatus = "completed"): TaskDTO {
  return {
    id,
    tool: "port_scan",
    toolVersion: "1.0",
    status,
    workdir: "/tmp",
    createdAt: 1700000000,
    counters: {},
    params: {},
  };
}

function row(seq: number, msg = `line ${seq}`): LogRow {
  return { seq, ts: 1700000000 + seq, level: "info", msg };
}

function renderRow(taskId: string, status = "completed") {
  return render(
    React.createElement(ZCodeToolRow, {
      call: { id: "call-1", name: "port_scan", args: { target: "10.0.0.1" } },
      result: { id: "res-1", status, taskId },
    }),
  );
}

function expand(container: HTMLElement) {
  fireEvent.click(container.querySelector(".zcode-tool-toggle")!);
}

beforeEach(() => {
  useTaskStore.setState({
    tasks: {},
    order: [],
    activity: {},
    liveLogs: {},
    recovered: null,
    hydrated: false,
  });
  vi.restoreAllMocks();
});

function mockClipboard() {
  const writeText = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", Object.create(navigator, { clipboard: { value: { writeText } } }));
  return writeText;
}

afterEach(() => vi.unstubAllGlobals());

describe("tool row live output", () => {
  it("fetches the log tail for a task loaded from conversation history", async () => {
    vi.spyOn(wails, "taskGet").mockResolvedValue(task("hist-1"));
    const tail = vi
      .spyOn(wails, "taskLogTail")
      .mockResolvedValue([row(1, "historical line one"), row(2, "historical line two")]);

    const { container } = renderRow("hist-1");
    const toggle = within(container).getByRole("button", { name: /Task Port Scan/ });
    expect(toggle).toHaveAccessibleDescription("Completed");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");

    await waitFor(() => {
      expect(container.textContent).toContain("historical line one");
    });
    expect(tail).toHaveBeenCalledWith("hist-1", 300);
    expect(container.textContent).toContain("historical line two");
    expect(container.textContent).toContain("2 lines");
    expect(container.textContent).not.toContain("Completed without additional stdout");
  });

  it("shows a loading placeholder instead of the empty state while the tail is fetched", async () => {
    vi.spyOn(wails, "taskGet").mockResolvedValue(task("hist-2"));
    let resolveTail: (lines: LogRow[]) => void = () => {};
    vi.spyOn(wails, "taskLogTail").mockReturnValue(
      new Promise<LogRow[]>((resolve) => {
        resolveTail = resolve;
      }) as never,
    );

    const { container } = renderRow("hist-2");
    expand(container);

    await waitFor(() => {
      expect(container.textContent).toContain("Loading output…");
    });
    expect(container.textContent).not.toContain("Completed without additional stdout");

    resolveTail([row(1, "arrived late")]);
    await waitFor(() => {
      expect(container.textContent).toContain("arrived late");
    });
  });

  it("distinguishes a failed history read from empty output and retries only the read", async () => {
    useTaskStore.getState().applyCreated(task("saved"));
    const tail = vi.spyOn(wails, "taskLogTail")
      .mockRejectedValueOnce(new Error("private database path"))
      .mockResolvedValueOnce([row(1, "Workshop notes")]);
    const { container } = renderRow("saved");
    const view = within(container);
    expand(container);
    expect(await view.findByRole("alert")).toHaveTextContent("Could not load saved output.");
    expect(container).not.toHaveTextContent(/private database path|Completed without additional stdout/);
    const retry = view.getByRole("button", { name: "Retry loading output" });
    retry.focus();
    fireEvent.click(retry);
    expect(await view.findByText("Workshop notes")).toBeVisible();
    expect(view.queryByRole("alert")).toBeNull();
    expect(tail).toHaveBeenCalledTimes(2);
    expect(tail).toHaveBeenLastCalledWith("saved", 300);
    expect(view.getByText("Live Output")).toHaveFocus();
  });

  it("ignores a closed row's late read and preserves live output during a retry", async () => {
    useTaskStore.getState().applyCreated(task("race", "running"));
    let oldRead!: (lines: LogRow[]) => void;
    let retryRead!: (lines: LogRow[]) => void;
    vi.spyOn(wails, "taskLogTail")
      .mockReturnValueOnce(new Promise(resolve => { oldRead = resolve; }))
      .mockRejectedValueOnce(new Error("unavailable"))
      .mockReturnValueOnce(new Promise(resolve => { retryRead = resolve; }));
    const { container } = renderRow("race", "running");
    const view = within(container);
    expand(container);
    expand(container);
    expand(container);
    await view.findByRole("alert");
    await act(async () => oldRead([row(1, "old read")]));
    fireEvent.click(view.getByRole("button", { name: "Retry loading output" }));
    expect(view.getByText("Loading output…")).toBeVisible();
    act(() => useTaskStore.getState().applyLog({ taskId: "race", lines: [row(3, "live line")] }));
    await act(async () => retryRead([row(2, "older snapshot")]));
    expect(view.getByText("live line")).toBeVisible();
    expect(container).not.toHaveTextContent(/older snapshot|old read|Could not load/);
  });

  it("reports an empty result only after a successful read", async () => {
    useTaskStore.getState().applyCreated(task("empty"));
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);
    const { container } = renderRow("empty");
    expand(container);
    expect(container).not.toHaveTextContent("Completed without additional stdout.");
    expect(await within(container).findByText("Completed without additional stdout.")).toBeVisible();
  });

  it("keeps live event logs and skips the DB fetch when the buffer is already filled", async () => {
    const tail = vi.spyOn(wails, "taskLogTail");
    vi.spyOn(wails, "taskGet").mockResolvedValue(task("live-1", "running"));
    useTaskStore.getState().applyCreated(task("live-1", "running"));
    useTaskStore
      .getState()
      .applyLog({ taskId: "live-1", lines: [row(1, "hello live")] });

    const { container } = renderRow("live-1", "running");
    expand(container);

    await waitFor(() => {
      expect(container.textContent).toContain("hello live");
    });
    expect(tail).not.toHaveBeenCalled();
  });

  it("renders only the newest lines of a long buffer and labels the window", async () => {
    vi.spyOn(wails, "taskGet").mockResolvedValue(task("long-1"));
    resetLiveLogs(
      "long-1",
      Array.from({ length: 260 }, (_, i) => row(i + 1)),
    );

    const { container } = renderRow("long-1");
    expand(container);

    await waitFor(() => {
      expect(container.textContent).toContain("line 260");
    });
    const lines = container.querySelectorAll(".chat-terminal-line");
    expect(lines).toHaveLength(200);
    expect(container.querySelector(".zcode-term-level")).toBeNull();
    expect(container.textContent).toContain("last 200 of 260");
    expect(lines[0].querySelector(".zcode-term-msg")?.textContent).toBe("line 61");
  });

  it("restores the pinned tail before a WebView scroll event from row recycling", () => {
    useTaskStore.getState().applyCreated(task("anchor", "running"));
    resetLiveLogs("anchor", Array.from({ length: 200 }, (_, i) => row(i + 1)));
    const { container } = renderRow("anchor", "running");
    expand(container);
    const view = within(container);
    const output = view.getByRole("region", { name: "Tool output" });
    Object.defineProperties(output, {
      scrollHeight: { value: 4000 },
      clientHeight: { value: 200 },
    });
    fireEvent.keyDown(output, { key: "End" });
    output.scrollTop -= 20;
    act(() => useTaskStore.getState().applyLog({ taskId: "anchor", lines: [row(201)] }));
    fireEvent.scroll(output);
    expect(output.scrollTop).toBe(3800);
    expect(view.queryByText("Output paused")).not.toBeInTheDocument();
    fireEvent.keyDown(output, { key: "PageUp" });
    act(() => useTaskStore.getState().applyLog({ taskId: "anchor", lines: [row(202)] }));
    expect(output.scrollTop).toBe(3600);
    expect(view.getByText("New output available")).toBeVisible();
  });

  it("keeps the displayed lines and copy scope stable while reading a rolling buffer", async () => {
    const writeText = mockClipboard();
    useTaskStore.getState().applyCreated(task("read", "running"));
    resetLiveLogs("read", Array.from({ length: 200 }, (_, i) => row(i + 1)));
    const { container } = renderRow("read", "running");
    expand(container);
    const output = within(container).getByRole("region", { name: "Tool output" });
    Object.defineProperties(output, {
      scrollHeight: { configurable: true, value: 200 },
      clientHeight: { configurable: true, value: 200 },
    });
    fireEvent.wheel(output, { deltaY: -20 });
    expect(within(container).queryByText("Output paused")).not.toBeInTheDocument();
    Object.defineProperties(output, {
      scrollHeight: { configurable: true, value: 4000 },
      clientHeight: { configurable: true, value: 200 },
    });
    fireEvent.keyDown(output, { key: "End" });
    expect(output.scrollTop).toBe(3800);
    expect(fireEvent.keyDown(output, { key: "PageUp" })).toBe(false);
    expect(output.scrollTop).toBe(3600);
    fireEvent.keyDown(output, { key: "End" });
    expect(output.scrollTop).toBe(3800);
    fireEvent.wheel(output, { deltaY: -20 });
    output.scrollTop = 40;
    fireEvent.scroll(output);
    act(() => useTaskStore.getState().applyLog({ taskId: "read", lines: [row(201), row(202)] }));

    expect(within(output).getByText("line 1", { exact: true })).toBeInTheDocument();
    expect(within(output).queryByText("line 202", { exact: true })).not.toBeInTheDocument();
    expect(output.scrollTop).toBe(40);
    expect(within(container).getByText("New output available")).toBeVisible();
    const copy = within(container).getByRole("button", { name: "Copy output" });
    fireEvent.click(copy);
    expect(writeText).toHaveBeenCalledWith(Array.from({ length: 200 }, (_, i) => row(i + 1).msg).join("\n"));
    expect(await within(container).findByText("Output copied")).toBeVisible();

    fireEvent.click(within(container).getByRole("button", { name: "Jump to latest" }));
    expect(await within(output).findByText("line 202", { exact: true })).toBeInTheDocument();
    expect(within(container).queryByText("New output available")).not.toBeInTheDocument();
    expect(output.scrollTop).toBe(3800);
  });

  it("shows clipboard failure and copies plain text on retry while log details are visible", async () => {
    const writeText = mockClipboard().mockRejectedValueOnce(new Error("Clipboard unavailable"));
    useTaskStore.getState().applyCreated(task("copy"));
    resetLiveLogs("copy", [row(1, "  agenda\n    printed notes"), row(2, "ready")]);
    const { container } = renderRow("copy");
    expand(container);
    const details = within(container).getByRole("button", { name: "Log details" });
    fireEvent.click(details);
    expect(within(container).getAllByText("INFO")).toHaveLength(2);
    const copy = within(container).getByRole("button", { name: "Copy output" });
    copy.focus();
    fireEvent.click(copy);
    expect(await within(container).findByText("Could not copy output. Try again.")).toBeVisible();
    expect(copy).toHaveFocus();
    fireEvent.click(copy);
    expect(await within(container).findByText("Output copied")).toBeVisible();
    expect(writeText).toHaveBeenLastCalledWith("  agenda\n    printed notes\nready");
  });
});
