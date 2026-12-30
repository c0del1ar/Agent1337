import { describe, it, expect, beforeEach, vi } from "vitest";
import React from "react";
import { render, fireEvent, waitFor, within } from "@testing-library/react";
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
});
