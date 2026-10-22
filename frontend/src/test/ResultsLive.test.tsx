import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, act, waitFor } from "@testing-library/react";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { ResultRow, TaskDTO } from "../lib/wails";

function task(over: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id: "t-live",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "running",
    workdir: "/tmp",
    createdAt: 1700000000,
    counters: {},
    params: {},
    ...over,
  };
}

function row(partial: Partial<ResultRow>): ResultRow {
  return { seq: 1, target: "10.0.0.1", state: "open", ...partial };
}

async function openResults(container: HTMLElement) {
  await waitFor(() => expect(container.querySelectorAll('[role="tab"]').length).toBeGreaterThan(0));
  const tab = Array.from(container.querySelectorAll('[role="tab"]')).find((el) =>
    el.textContent?.includes("Results"),
  ) as HTMLElement;
  await act(async () => {
    fireEvent.click(tab);
  });
}

/** Menaruh task di store supaya drawer memakai status live-nya. */
function seedRunningTask(t: TaskDTO) {
  act(() => {
    useTaskStore.setState({ tasks: { [t.id]: t }, order: [t.id], liveResults: {} });
  });
}

describe("TaskDetailDrawer results: live feed", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], liveLogs: {}, liveResults: {} });
    vi.restoreAllMocks();
  });

  it("shows the live badge and streams rows without waiting for the run to end", async () => {
    const t = task();
    seedRunningTask(t);
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: [], total: 0 });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container } = render(React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }));
    await openResults(container);

    await waitFor(() => expect(container.querySelector(".results-live")).not.toBeNull());

    act(() => {
      useTaskStore.getState().applyResults({
        taskId: t.id,
        rows: [
          row({ seq: 1, target: "10.0.0.4", port: 22, detail: "ssh" }),
          row({ seq: 2, target: "10.0.0.4", port: 80, detail: "http" }),
        ],
      });
    });

    await waitFor(() => expect(container.textContent).toContain("10.0.0.4"));
    expect(container.textContent).toContain("ssh");
    expect(container.textContent).toContain("http");
    // Total mengikuti seq tertinggi yang sudah dipancarkan.
    expect(container.textContent).toContain("2 rows");
  });

  it("tells the user it is waiting before the first row arrives", async () => {
    const t = task();
    seedRunningTask(t);
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: [], total: 0 });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container } = render(React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }));
    await openResults(container);

    await waitFor(() =>
      expect(container.textContent).toContain("Waiting for the first result"),
    );
    expect(container.textContent).not.toContain("This run did not record any rows");
  });

  it("seeds rows recorded before the drawer was opened", async () => {
    const t = task();
    seedRunningTask(t);
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    // Load biasa mengembalikan halaman kosong; hanya seed (seq desc) yang
    // membawa baris. Dengan begitu test ini benar-benar menguji seed, bukan
    // jalur DB yang kebetulan mengembalikan data yang sama.
    vi.spyOn(wails, "taskResults").mockImplementation(async (_id, _off, _lim, query = {}) => {
      if (query.sortBy === "seq" && query.sortDir === "desc") {
        return {
          rows: [row({ seq: 3, target: "10.0.0.8" }), row({ seq: 2, target: "10.0.0.8" })],
          total: 3,
        };
      }
      return { rows: [], total: 0 };
    });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container } = render(React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }));
    await openResults(container);

    await waitFor(() => expect(container.textContent).toContain("10.0.0.8"));
    expect(container.textContent).toContain("3 rows");
  });

  it("does not show the live badge once the run is finished", async () => {
    const t = task({ status: "completed" });
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({
      rows: [row({ seq: 1, target: "10.0.0.6", port: 443 })],
      total: 1,
    });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container } = render(React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }));
    await openResults(container);
    await waitFor(() => expect(container.textContent).toContain("10.0.0.6"));

    expect(container.querySelector(".results-live")).toBeNull();
    // Halaman DB yang dipakai, jadi pager tersedia lagi.
    expect(container.textContent).toContain("page 1 of");
  });

  it("drops the live buffer when the run finishes", async () => {
    const t = task();
    seedRunningTask(t);
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: [], total: 0 });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container, rerender } = render(
      React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }),
    );
    await openResults(container);
    act(() => {
      useTaskStore.getState().applyResults({
        taskId: t.id,
        rows: [row({ seq: 1, target: "10.0.0.3" })],
      });
    });
    await waitFor(() => expect(useTaskStore.getState().liveResults[t.id]).toHaveLength(1));

    // Task selesai: store menerima status baru, drawer harus membuang
    // buffer live dan kembali membaca DB.
    act(() => {
      useTaskStore.getState().applyStatus({ taskId: t.id, status: "completed" });
    });
    rerender(React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }));

    await waitFor(() => expect(useTaskStore.getState().liveResults[t.id]).toBeUndefined());
    expect(container.querySelector(".results-live")).toBeNull();
  });
});
