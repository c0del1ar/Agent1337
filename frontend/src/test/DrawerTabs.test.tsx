import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, waitFor, act } from "@testing-library/react";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { TaskDTO } from "../lib/wails";

// Tablist drawer sebelumnya tidak bisa dinavigasi keyboard: tujuh tab
// berarti tujuh kali Tab sebelum sampai ke isi, dan screen reader tidak
// tahu panel mana milik tab mana. Pola ARIA untuk tablist: hanya tab
// aktif yang masuk urutan Tab, panah berpindah antar tab, dan panel
// terhubung ke tab lewat aria-controls/aria-labelledby.

function task(): TaskDTO {
  return {
    id: "t-tabs",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "completed",
    workdir: "/tmp",
    createdAt: 1700000000,
    counters: {},
    params: {},
  };
}

function tabs(container: HTMLElement): HTMLButtonElement[] {
  return Array.from(container.querySelectorAll<HTMLButtonElement>('[role="tab"]'));
}

/** Tekan tombol pada tab dan tunggu efek async dari panel yang baru. */
async function press(tab: HTMLElement, key: string) {
  await act(async () => {
    fireEvent.keyDown(tab, { key });
  });
}

describe("TaskDetailDrawer tablist", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], liveLogs: {} });
    vi.restoreAllMocks();
    vi.spyOn(wails, "taskGet").mockResolvedValue(task());
    vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: [], total: 0 });
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);
    vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);
  });

  async function mount() {
    const { container } = render(
      React.createElement(TaskDetailDrawer, { taskId: "t-tabs", onClose: () => {} }),
    );
    await waitFor(() => expect(tabs(container).length).toBeGreaterThan(0));
    return container;
  }

  it("keeps only the active tab in the tab order", async () => {
    const container = await mount();
    const all = tabs(container);
    const active = all.filter((t) => t.getAttribute("aria-selected") === "true");
    expect(active).toHaveLength(1);
    expect(active[0].tabIndex).toBe(0);
    expect(all.filter((t) => t !== active[0]).every((t) => t.tabIndex === -1)).toBe(true);
  });

  it("moves to the next tab with ArrowRight and wraps at the end", async () => {
    const container = await mount();
    const all = tabs(container);
    all[0].focus();

    await press(all[0], "ArrowRight");
    expect(document.activeElement).toBe(all[1]);
    expect(all[1].getAttribute("aria-selected")).toBe("true");

    // Mundur dari tab pertama membungkus ke tab terakhir.
    all[1].focus();
    await press(all[1], "ArrowLeft");
    expect(document.activeElement).toBe(all[0]);

    all[0].focus();
    await press(all[0], "ArrowLeft");
    expect(document.activeElement).toBe(all[all.length - 1]);
  });

  it("jumps to the first and last tab with Home and End", async () => {
    const container = await mount();
    const all = tabs(container);
    all[1].focus();

    await press(all[1], "End");
    expect(document.activeElement).toBe(all[all.length - 1]);

    await press(all[all.length - 1], "Home");
    expect(document.activeElement).toBe(all[0]);
  });

  it("links the panel to the active tab", async () => {
    const container = await mount();
    const all = tabs(container);
    const panel = container.querySelector('[role="tabpanel"]') as HTMLElement;
    expect(panel).toBeTruthy();
    expect(panel.getAttribute("aria-labelledby")).toBe(all[0].id);
    expect(all[0].getAttribute("aria-controls")).toBe(panel.id);

    // Pindah lewat keyboard: panah memilih tab sekaligus memindahkan fokus.
    // Handler sengaja mengabaikan panah kalau fokus tidak ada di tab,
    // jadi fokus dinyatakan dulu.
    all[0].focus();
    await press(all[0], "ArrowRight");
    const after = container.querySelector('[role="tabpanel"]') as HTMLElement;
    expect(after.getAttribute("aria-labelledby")).toBe(all[1].id);
    expect(all[1].getAttribute("aria-controls")).toBe(after.id);
  });

  it("ignores unrelated keys so typing still works", async () => {
    const container = await mount();
    const all = tabs(container);
    all[0].focus();
    fireEvent.keyDown(all[0], { key: "a" });
    expect(document.activeElement).toBe(all[0]);
  });
});
