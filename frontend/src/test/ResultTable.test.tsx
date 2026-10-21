import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, act, waitFor } from "@testing-library/react";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { ResultRow, TaskDTO } from "../lib/wails";

function task(): TaskDTO {
  return {
    id: "t-results",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "completed",
    workdir: "/tmp",
    createdAt: 1700000000,
    counters: { open: 3 },
    params: {},
  };
}

function row(partial: Partial<ResultRow>): ResultRow {
  return { seq: 1, target: "10.0.0.1", state: "open", ...partial };
}

const ROWS: ResultRow[] = [
  row({ seq: 1, target: "10.0.0.5", port: 22, detail: "ssh", extra: '{"service":"ssh"}' }),
  row({ seq: 2, target: "10.0.0.5", port: 80, detail: "http", extra: '{"service":"http"}' }),
  row({
    seq: 3,
    target: "10.0.0.9",
    port: 443,
    state: "responded",
    detail: "200 OK",
    extra: '{"status":200,"server":"nginx","tech":["php"],"severity":"high"}',
  }),
];

async function openResults(container: HTMLElement) {
  // Drawer sempat merender status loading sebelum taskGet selesai.
  await waitFor(() => expect(container.querySelectorAll('[role="tab"]').length).toBeGreaterThan(0));
  const tab = Array.from(container.querySelectorAll('[role="tab"]')).find((el) =>
    el.textContent?.includes("Results"),
  ) as HTMLElement;
  await act(async () => {
    fireEvent.click(tab);
  });
}

describe("TaskDetailDrawer results: extra detail", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], liveLogs: {} });
    vi.restoreAllMocks();
  });

  it("expands a row into labelled facts instead of raw JSON", async () => {
    const t = task();
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: ROWS, total: ROWS.length });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container } = render(React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }));
    await openResults(container);
    await waitFor(() => expect(container.textContent).toContain("10.0.0.9"));

    // Baris 10.0.0.9 punya extra kaya; buka detailnya.
    const toggle = container.querySelector(
      '[aria-label="Show details for 10.0.0.9:443"]',
    ) as HTMLButtonElement;
    expect(toggle).toBeTruthy();
    await act(async () => {
      fireEvent.click(toggle);
    });

    const facts = container.querySelector(".result-facts")!;
    expect(facts.textContent).toContain("Severity");
    expect(facts.textContent).toContain("high");
    expect(facts.textContent).toContain("Server");
    expect(facts.textContent).toContain("nginx");
    expect(facts.textContent).toContain("Tech");
    expect(facts.textContent).toContain("php");

    // Severity tinggi diberi warna error, bukan teks biasa.
    expect(facts.querySelector(".is-error")?.textContent).toBe("high");

    // Raw JSON tersembunyi sampai diminta.
    expect(container.querySelector(".result-raw")).toBeNull();
    const rawBtn = container.querySelector(".result-raw-toggle") as HTMLButtonElement;
    await act(async () => {
      fireEvent.click(rawBtn);
    });
    expect(container.querySelector(".result-raw")?.textContent).toContain('"server"');
  });

  it("does not offer a details toggle for rows without extra", async () => {
    const t = task();
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({
      rows: [row({ seq: 9, target: "10.0.0.7", port: 8080, detail: "http" })],
      total: 1,
    });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container } = render(React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }));
    await openResults(container);
    await waitFor(() => expect(container.textContent).toContain("10.0.0.7"));

    expect(container.querySelector(".result-expand-btn")).toBeNull();
  });
});

describe("TaskDetailDrawer results: group by host", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], liveLogs: {} });
    vi.restoreAllMocks();
  });

  it("groups rows under their host and collapses per host", async () => {
    const t = task();
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    const results = vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: ROWS, total: ROWS.length });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);

    const { container } = render(React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }));
    await openResults(container);
    await waitFor(() => expect(container.textContent).toContain("10.0.0.5"));

    const hostBtn = Array.from(container.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("By host"),
    ) as HTMLButtonElement;
    await act(async () => {
      fireEvent.click(hostBtn);
    });

    await waitFor(() => expect(container.querySelectorAll(".result-group-head")).toHaveLength(2));

    // Mode per-host meminta sort target supaya baris satu host bersebelahan.
    expect(results).toHaveBeenLastCalledWith(
      t.id,
      0,
      500,
      expect.objectContaining({ sortBy: "target", sortDir: "asc" }),
    );

    expect(container.textContent).toContain("2 results");

    // Kolaps satu host: baris anaknya hilang, host lain tetap.
    const collapse = container.querySelector(
      '[aria-label="Collapse 10.0.0.5"]',
    ) as HTMLButtonElement;
    await act(async () => {
      fireEvent.click(collapse);
    });
    expect(container.querySelectorAll(".result-child")).toHaveLength(1);
  });
});
