import { describe, it, expect, vi } from "vitest";
import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import { computeCables, nodeRect, cablePath, PlaybookGraph } from "../components/PlaybookGraph";
import type { PlaybookStep, ToolInfo } from "../lib/wails";

/**
 * Editor graph playbook: kabel flow rantai berurutan, kabel data {{N}}
 * (1-based, sama dengan runner backend), dan interaksi tambah step lewat
 * palette (klik = append; drag memakai dataTransfer yang sulit diuji di
 * jsdom — jalur klik menangani logika yang sama).
 */

function step(tool: string, params: Record<string, unknown> = {}): PlaybookStep {
  return { tool, params };
}

const tools: ToolInfo[] = [
  { name: "http_probe", kind: "scanner", description: "probe", params: [] },
  { name: "web_vuln_probe", kind: "scanner", description: "vuln", params: [] },
] as unknown as ToolInfo[];

describe("computeCables", () => {
  it("draws a flow cable between consecutive steps", () => {
    const cables = computeCables([step("a"), step("b"), step("c")]);
    expect(cables.filter((c) => c.kind === "flow")).toEqual([
      { from: 0, to: 1, kind: "flow" },
      { from: 1, to: 2, kind: "flow" },
    ]);
  });

  it("maps {{N}} (1-based) to a data cable from step N-1, skipping flow-adjacent", () => {
    const steps = [
      step("a"),
      step("b", { targets: "{{1}}" }), // tetangga flow → tidak digambar ganda
      step("c", { targets: "{{1}}", q: "{{2}}" }), // lompat → data cable
    ];
    const data = computeCables(steps).filter((c) => c.kind === "data");
    expect(data).toEqual([{ from: 0, to: 2, kind: "data" }]);
  });

  it("ignores self, forward, and out-of-range references", () => {
    const steps = [
      step("a", { x: "{{1}}" }), // self (dari 0 ke 0)
      step("b", { x: "{{3}}" }), // depan
      step("c", { x: "{{9}}" }), // di luar rentang
    ];
    expect(computeCables(steps).filter((c) => c.kind === "data")).toEqual([]);
  });
});

describe("geometry", () => {
  it("lays nodes in a wrap grid and keeps paths inside canvas", () => {
    const r0 = nodeRect(0);
    const r4 = nodeRect(4); // baris kedua (PER_ROW=4)
    expect(r4.x).toBe(0);
    expect(r4.y).toBeGreaterThan(r0.y);
    for (let i = 0; i < 6; i++) {
      for (const c of computeCables(Array.from({ length: 6 }, (_, k) => step(`t${k}`)))) {
        expect(cablePath(c)).toMatch(/^M /);
      }
    }
  });
});

describe("PlaybookGraph interactions", () => {
  const base = [step("http_probe", { targets: "x" })];

  it("palette click appends a step", () => {
    const onChange = vi.fn();
    const onParamsChange = vi.fn();
    render(
      <PlaybookGraph
        steps={base}
        tools={tools}
        stepParams={['{"targets":"x"}']}
        onChange={onChange}
        onParamsChange={onParamsChange}
        onAddStep={() => undefined}
        onRemoveStep={() => undefined}
      />,
    );
    fireEvent.click(screen.getByText("web_vuln_probe"));
    expect(onChange).toHaveBeenCalledWith([
      base[0],
      { tool: "web_vuln_probe", params: {} },
    ]);
    expect(onParamsChange).toHaveBeenCalledWith(1, "{}");
  });

  it("node remove button calls onRemoveStep", () => {
    const onRemove = vi.fn();
    render(
      <PlaybookGraph
        steps={[step("http_probe"), step("web_vuln_probe")]}
        tools={tools}
        stepParams={["{}", "{}"]}
        onChange={() => undefined}
        onParamsChange={() => undefined}
        onAddStep={() => undefined}
        onRemoveStep={onRemove}
      />,
    );
    fireEvent.click(screen.getByLabelText("Remove step 2"));
    expect(onRemove).toHaveBeenCalledWith(1);
  });

  it("clicking a node opens the parameter side panel", () => {
    render(
      <PlaybookGraph
        steps={base}
        tools={tools}
        stepParams={['{"targets":"x"}']}
        onChange={() => undefined}
        onParamsChange={() => undefined}
        onAddStep={() => undefined}
        onRemoveStep={() => undefined}
      />,
    );
    expect(screen.queryByText("Parameters (JSON;")).toBeNull();
    fireEvent.click(screen.getAllByRole("button", { name: "http_probe" })[1]); // node (bukan palette)
    expect(screen.getByLabelText("Parameters for step 1")).toBeTruthy();
  });
});
