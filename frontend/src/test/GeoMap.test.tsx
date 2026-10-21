import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, act, waitFor } from "@testing-library/react";
import { GeoMap } from "../components/GeoMap";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import { clusterPoints, geoPoints } from "../lib/geo";
import type { ResultRow, TaskDTO } from "../lib/wails";

function row(partial: Partial<ResultRow>): ResultRow {
  return { seq: 1, target: "example.com", state: "located", ...partial };
}

const LONDON = JSON.stringify({
  latitude: 51.5072,
  longitude: -0.1276,
  city: "London",
  country: "United Kingdom",
});
const TOKYO = JSON.stringify({
  latitude: 35.6762,
  longitude: 139.6503,
  city: "Tokyo",
  country: "Japan",
});

describe("GeoMap", () => {
  it("draws one marker per location and a land path behind it", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a.example", extra: LONDON }),
      row({ seq: 2, target: "b.example", extra: TOKYO }),
    ]);
    const { container } = render(<GeoMap clusters={clusterPoints(points)} />);

    expect(container.querySelectorAll(".geo-point")).toHaveLength(2);
    expect(container.querySelector(".geo-land")).not.toBeNull();
    expect(container.querySelector(".geo-map-svg")?.getAttribute("viewBox")).toBe("0 0 720 360");
  });

  it("shows the place, coordinates and host on hover", async () => {
    const points = geoPoints([row({ target: "a.example", extra: LONDON })]);
    const { container } = render(<GeoMap clusters={clusterPoints(points)} />);

    expect(container.querySelector(".geo-readout")?.textContent).toContain("Hover a point");

    const marker = container.querySelector(".geo-point") as SVGGElement;
    await act(async () => {
      fireEvent.mouseEnter(marker);
    });

    const readout = container.querySelector(".geo-readout")!;
    expect(readout.textContent).toContain("London, United Kingdom");
    expect(readout.textContent).toContain("51.51°N 0.13°W");
    expect(readout.textContent).toContain("a.example");
  });

  it("labels a merged point with its host count", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a.example", extra: LONDON }),
      row({ seq: 2, target: "b.example", extra: LONDON }),
    ]);
    const { container } = render(<GeoMap clusters={clusterPoints(points)} />);

    expect(container.querySelectorAll(".geo-point")).toHaveLength(1);
    expect(container.querySelector(".geo-point-count")?.textContent).toBe("2");
    expect(container.querySelector(".geo-point")?.getAttribute("aria-label")).toContain("a.example");
  });

  it("scales the marker with the number of hosts behind it", () => {
    const points = geoPoints([
      row({ seq: 1, target: "a", extra: LONDON }),
      row({ seq: 2, target: "b", extra: LONDON }),
      row({ seq: 3, target: "c", extra: TOKYO }),
    ]);
    const { container } = render(<GeoMap clusters={clusterPoints(points)} />);
    const radii = Array.from(container.querySelectorAll(".geo-point-core")).map((el) =>
      Number(el.getAttribute("r")),
    );
    // Diurutkan menaik: titik satu host lebih kecil daripada titik dua host.
    expect(radii).toHaveLength(2);
    expect(radii[0]).toBeLessThan(radii[1]);
  });

  it("merges markers that would land on the same pixel", () => {
    // San Francisco dan Mountain View berjarak <1 px pada skala dunia.
    const SF = {
      latitude: 37.7749,
      longitude: -122.4194,
      city: "San Francisco",
      country: "United States",
    };
    const MV = {
      latitude: 37.386,
      longitude: -122.0838,
      city: "Mountain View",
      country: "United States",
    };
    const points = geoPoints([
      row({ seq: 1, target: "sf.example", extra: JSON.stringify(SF) }),
      row({ seq: 2, target: "mv.example", extra: JSON.stringify(MV) }),
    ]);
    const { container } = render(<GeoMap clusters={clusterPoints(points)} />);

    expect(container.querySelectorAll(".geo-point")).toHaveLength(1);
    expect(container.querySelector(".geo-point-count")?.textContent).toBe("2");
    // Klaster menyebut kedua kota, bukan hanya yang jadi jangkar.
    expect(container.querySelector(".geo-point")?.getAttribute("aria-label")).toContain(
      "San Francisco, United States +1 more",
    );
  });

  it("renders an empty map without throwing", () => {
    const { container } = render(<GeoMap clusters={[]} />);
    expect(container.querySelectorAll(".geo-point")).toHaveLength(0);
    expect(container.querySelector(".geo-land")).not.toBeNull();
  });
});

function task(over: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id: "t-geo",
    tool: "ip_geo",
    toolVersion: "1.0",
    status: "completed",
    workdir: "/tmp",
    createdAt: 1700000000,
    counters: {},
    params: {},
    ...over,
  };
}

async function openTab(container: HTMLElement, label: string) {
  await waitFor(() =>
    expect(container.querySelectorAll('[role="tab"]').length).toBeGreaterThan(0),
  );
  const tab = Array.from(container.querySelectorAll('[role="tab"]')).find((el) =>
    el.textContent?.includes(label),
  ) as HTMLElement;
  await act(async () => {
    fireEvent.click(tab);
  });
}

describe("TaskDetailDrawer map tab", () => {
  beforeEach(() => {
    useTaskStore.setState({ tasks: {}, order: [], liveLogs: {}, liveResults: {} });
    vi.restoreAllMocks();
  });

  it("plots the coordinates recorded in this run", async () => {
    const t = task();
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({
      rows: [
        row({ seq: 1, target: "1.1.1.1", extra: LONDON }),
        row({ seq: 2, target: "2.2.2.2", extra: TOKYO }),
      ],
      total: 2,
    });

    const { container } = render(
      React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }),
    );
    await openTab(container, "Map");

    await waitFor(() => expect(container.querySelector(".geo-map")).not.toBeNull());
    expect(container.querySelectorAll(".geo-point")).toHaveLength(2);
    expect(container.textContent).toContain("2 hosts · 2 markers");
    // Ringkasan negara mengikuti urutan kemunculan poin: London dulu.
    expect(container.textContent).toContain("United Kingdom");
    expect(container.textContent).toContain("Japan");
  });

  it("explains that private addresses have no location instead of faking one", async () => {
    const t = task();
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({
      rows: [
        row({
          seq: 1,
          target: "10.0.0.5",
          state: "private",
          extra: JSON.stringify({ state: "private", detail: "RFC1918" }),
        }),
      ],
      total: 1,
    });

    const { container } = render(
      React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }),
    );
    await openTab(container, "Map");

    await waitFor(() => expect(container.textContent).toContain("No coordinates in this run"));
    expect(container.querySelector(".geo-map")).toBeNull();
    expect(container.querySelectorAll(".geo-point")).toHaveLength(0);
  });

  it("hides the map tab for tools that do not record coordinates", async () => {
    const t = task({ tool: "port_scan" });
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: [], total: 0 });

    const { container } = render(
      React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }),
    );
    await waitFor(() =>
      expect(container.querySelectorAll('[role="tab"]').length).toBeGreaterThan(0),
    );
    const labels = Array.from(container.querySelectorAll('[role="tab"]')).map((el) => el.textContent);
    expect(labels.some((l) => l?.includes("Map"))).toBe(false);
  });

  it("merges rows already in the database with rows that arrive live", async () => {
    const t = task({ status: "running" });
    act(() => {
      useTaskStore.setState({ tasks: { [t.id]: t }, order: [t.id], liveResults: {} });
    });
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    // Baris yang sudah tertulis sebelum drawer dibuka.
    vi.spyOn(wails, "taskResults").mockResolvedValue({
      rows: [row({ seq: 1, target: "1.1.1.1", extra: LONDON })],
      total: 1,
    });

    const { container } = render(
      React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }),
    );
    await openTab(container, "Map");
    await waitFor(() => expect(container.querySelectorAll(".geo-point")).toHaveLength(1));

    act(() => {
      useTaskStore.getState().applyResults({
        taskId: t.id,
        rows: [row({ seq: 2, target: "2.2.2.2", extra: TOKYO })],
      });
    });

    // Peta menampilkan keduanya, bukan hanya yang datang lewat event.
    await waitFor(() => expect(container.querySelectorAll(".geo-point")).toHaveLength(2));
    expect(container.textContent).toContain("2 hosts · 2 markers");
  });

  it("streams live coordinates while the run is still going", async () => {
    const t = task({ status: "running" });
    act(() => {
      useTaskStore.setState({ tasks: { [t.id]: t }, order: [t.id], liveResults: {} });
    });
    vi.spyOn(wails, "taskGet").mockResolvedValue(t);
    vi.spyOn(wails, "taskResults").mockResolvedValue({ rows: [], total: 0 });

    const { container } = render(
      React.createElement(TaskDetailDrawer, { taskId: t.id, onClose: () => {} }),
    );
    await openTab(container, "Map");
    await waitFor(() => expect(container.textContent).toContain("No coordinates in this run"));

    act(() => {
      useTaskStore.getState().applyResults({
        taskId: t.id,
        rows: [row({ seq: 1, target: "1.1.1.1", extra: LONDON })],
      });
    });

    await waitFor(() => expect(container.querySelectorAll(".geo-point")).toHaveLength(1));
    expect(container.textContent).toContain("London, United Kingdom");
  });
});
