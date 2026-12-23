import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, act, waitFor } from "@testing-library/react";
import { EngagementTile } from "../components/EngagementTile";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { EngagementSummary } from "../lib/wails";

function summary(over: Partial<EngagementSummary> = {}): EngagementSummary {
  return {
    tasks: 2,
    failed: 0,
    running: 0,
    targets: 2,
    openPorts: 3,
    rows: 12,
    findings: 2,
    severity: { high: 1, medium: 1 },
    topTargets: [
      { target: "10.0.0.5", open: 2, findings: 1 },
      { target: "10.0.0.9", open: 1, findings: 1 },
    ],
    firstAt: 100,
    lastAt: 200,
    ...over,
  };
}

function seedTask(id: string, status: string, conversationId = "c1") {
  act(() => {
    useTaskStore.setState({
      tasks: {
        [id]: {
          id,
          tool: "port_scan",
          toolVersion: "1",
          status: status as never,
          workdir: "/tmp",
          createdAt: 1,
          counters: {},
          params: {},
          conversationId,
        },
      },
      order: [id],
    });
  });
}

describe("EngagementTile", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], liveLogs: {} });
    vi.restoreAllMocks();
  });

  it("renders the aggregate numbers the backend returned", async () => {
    vi.spyOn(wails, "engagementSummary").mockResolvedValue(summary());
    const { container } = render(<EngagementTile conversationId="c1" />);

    await waitFor(() => expect(container.querySelector(".engagement-tile")).not.toBeNull());
    const values = Array.from(container.querySelectorAll(".engagement-metric-value")).map(
      (el) => el.textContent,
    );
    // Urutan tile: hosts, open ports, findings, tasks.
    expect(values).toEqual(["2", "3", "2", "2"]);
    expect(container.textContent).toContain("2 hosts · 3 open ports");
    const labels = Array.from(container.querySelectorAll(".engagement-metric-label")).map(
      (el) => el.textContent,
    );
    // Backend `summary.tasks` is COUNT(*) FROM tasks — it is not a Run count.
    expect(labels).toEqual(["hosts", "open ports", "findings", "tasks"]);
    expect(labels).not.toContain("runs");
  });

  it("renders nothing when the conversation has no results", async () => {
    vi.spyOn(wails, "engagementSummary").mockResolvedValue(
      summary({ targets: 0, openPorts: 0, findings: 0, severity: {}, topTargets: [] }),
    );
    const { container } = render(<EngagementTile conversationId="c1" />);

    await act(async () => {
      await Promise.resolve();
    });
    expect(container.querySelector(".engagement-tile")).toBeNull();
  });

  it("collapses on click and keeps the headline visible", async () => {
    vi.spyOn(wails, "engagementSummary").mockResolvedValue(summary());
    const { container } = render(<EngagementTile conversationId="c1" />);
    await waitFor(() => expect(container.querySelector(".engagement-body")).not.toBeNull());

    const head = container.querySelector(".engagement-head") as HTMLElement;
    expect(head.getAttribute("aria-expanded")).toBe("true");

    await act(async () => {
      fireEvent.click(head);
    });
    expect(container.querySelector(".engagement-body")).toBeNull();
    expect(container.textContent).toContain("2 hosts · 3 open ports");
  });

  it("does not query the backend without a conversation", async () => {
    const spy = vi.spyOn(wails, "engagementSummary");
    const { container } = render(<EngagementTile conversationId={null} />);

    await act(async () => {
      await Promise.resolve();
    });
    expect(spy).not.toHaveBeenCalled();
    expect(container.querySelector(".engagement-tile")).toBeNull();
  });

  it("refetches when a task finishes but not while it is running", async () => {
    const spy = vi.spyOn(wails, "engagementSummary").mockResolvedValue(summary());

    seedTask("t1", "running");
    const { rerender } = render(<EngagementTile conversationId="c1" />);
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(1));

    // Masih berjalan: hanya counter/progress yang berubah, agregat belum
    // mungkin berubah, jadi query DB tidak perlu diulang.
    seedTask("t1", "running");
    rerender(<EngagementTile conversationId="c1" />);
    expect(spy).toHaveBeenCalledTimes(1);

    seedTask("t1", "completed");
    rerender(<EngagementTile conversationId="c1" />);
    await waitFor(() => expect(spy).toHaveBeenCalledTimes(2));
  });

  it("survives a backend failure without emptying the sidebar", async () => {
    vi.spyOn(wails, "engagementSummary").mockResolvedValue(null);
    const { container } = render(<EngagementTile conversationId="c1" />);

    await act(async () => {
      await Promise.resolve();
    });
    // Tile hilang, tetapi komponen tidak melempar error.
    expect(container.querySelector(".engagement-tile")).toBeNull();
  });
});
