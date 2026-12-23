import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { ProjectAssetsPanel } from "../components/ProjectAssetsPanel";
import * as wails from "../lib/wails";
import type { Asset, AssetDetailView, WorkspaceEntry } from "../lib/wails";

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/Projects/acme" };

const assets: Asset[] = [
  {
    id: "as_host", projectId: project.id, kind: "host", value: "api.example.com",
    host: "api.example.com", service: "https", tech: "nginx", firstSeen: 100, lastSeen: 300,
  },
  {
    id: "as_ip", projectId: project.id, kind: "ip", value: "192.0.2.10",
    ip: "192.0.2.10", firstSeen: 100, lastSeen: 200,
  },
];

function detail(): AssetDetailView {
  return {
    asset: assets[0],
    relatedFindings: [
      {
        finding: {
          id: "f_1", projectId: project.id, title: "Exposed admin panel", severity: "high",
          asset: "api.example.com", bodyMd: "body", evidence: "[]", state: "draft",
          createdAt: 1, updatedAt: 2,
        },
        evidence: [
          { ref: "task:t_1", kind: "task", id: "t_1", found: true, summary: "http_probe · completed", origin: "Task execution", taskId: "t_1", timestamp: 100 },
        ],
      },
    ],
    coverage: [
      { id: "cv_1", projectId: project.id, asset: "api.example.com", technique: "tls", status: "tested", sourceTool: "tls_audit", taskId: "t_1", createdAt: 1, updatedAt: 2 },
    ],
    observations: [
      { id: "ao_1", projectId: project.id, assetId: "as_host", taskId: "t_1", conversationId: "c_1", sourceTool: "port_scan", observedAt: 200 },
    ],
    edges: [
      { relation: "resolves_to", direction: "outgoing", asset: assets[1] },
    ],
  };
}

describe("ProjectAssetsPanel", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(wails, "assetsList").mockResolvedValue(assets);
    vi.spyOn(wails, "assetDetail").mockResolvedValue(detail());
  });

  it("filters, sorts, and shows asset details with provenance and security distinction", async () => {
    const onOpenFinding = vi.fn();
    const onOpenTask = vi.fn();
    const { container } = render(
      <ProjectAssetsPanel
        project={project}
        onOpenFinding={onOpenFinding}
        onOpenTask={onOpenTask}
      />,
    );
    await waitFor(() => expect(screen.getByText("api.example.com")).toBeTruthy());
    expect(screen.getByText("192.0.2.10")).toBeTruthy();
    expect(container.querySelector(".project-assets-panel.pp-project-assets")).toBeTruthy();
    expect(container.querySelector(".project-asset-list-head")).toBeTruthy();
    expect(container.querySelectorAll(".project-asset-row-seen").length).toBe(2);
    await waitFor(() => expect(screen.getByText(/Observed asset only/)).toBeTruthy());
    expect(screen.getByText(/never automatically an authorized assessment target/)).toBeTruthy();
    expect(
      [...container.querySelectorAll(".project-asset-detail-body .section-label")].map((e) => e.textContent),
    ).toEqual(["Observation context", "Related findings (1)", "Related assets (1)", "Coverage and provenance"]);
    expect(screen.getByText(/port_scan/)).toBeTruthy();
    expect(screen.getByText(/Coverage · tls · tested/)).toBeTruthy();
    expect(wails.assetDetail).toHaveBeenCalledWith(project.id, "as_host");

    const inventory = () => within(screen.getByLabelText("Project asset inventory"));
    fireEvent.change(screen.getByLabelText("Filter assets by type"), { target: { value: "ip" } });
    expect(inventory().queryByText("api.example.com")).toBeNull();
    expect(inventory().getByText("192.0.2.10")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Filter assets by type"), { target: { value: "" } });
    fireEvent.change(screen.getByLabelText("Search assets"), { target: { value: "192.0.2" } });
    expect(inventory().queryByText("api.example.com")).toBeNull();
    expect(inventory().getByText("192.0.2.10")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Search assets"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: /api\.example\.com/ }));
    await waitFor(() => expect(screen.getByText("Exposed admin panel")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Exposed admin panel/ }));
    expect(onOpenFinding).toHaveBeenCalledWith("f_1");
    fireEvent.click(screen.getAllByRole("button", { name: /Task t_1/ })[0]);
    expect(onOpenTask).toHaveBeenCalledWith("t_1");
  });

  it("supports focus from a finding and related-asset navigation", async () => {
    const { rerender } = render(
      <ProjectAssetsPanel project={project} onOpenFinding={vi.fn()} />,
    );
    await waitFor(() => expect(screen.getByText("api.example.com")).toBeTruthy());
    rerender(
      <ProjectAssetsPanel
        project={project}
        focusAsset={{ id: "as_ip", value: "192.0.2.10" }}
        onOpenFinding={vi.fn()}
      />,
    );
    await waitFor(() => expect(wails.assetDetail).toHaveBeenCalledWith(project.id, "as_ip"));
  });

  it("shows a useful empty state and retryable error state", async () => {
    vi.spyOn(wails, "assetsList").mockResolvedValueOnce([]);
    const { unmount } = render(
      <ProjectAssetsPanel project={project} onOpenFinding={vi.fn()} />,
    );
    await waitFor(() => expect(screen.getByText("No assets observed yet")).toBeTruthy());
    unmount();

    vi.spyOn(wails, "assetsList")
      .mockRejectedValueOnce(new Error("asset index unavailable"))
      .mockResolvedValue(assets);
    render(<ProjectAssetsPanel project={project} onOpenFinding={vi.fn()} />);
    await waitFor(() => expect(screen.getByText(/Could not load assets/)).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.getByText("api.example.com")).toBeTruthy());
  });
});

describe("ProjectAssetsPanel stale async protection", () => {
  it("ignores a previous project's late asset response after switching projects", async () => {
    vi.restoreAllMocks();
    const projectB: WorkspaceEntry = { id: "ws_2", name: "Beta", path: "/w/Projects/beta" };
    let resolveA!: (v: Asset[]) => void;
    let resolveB!: (v: Asset[]) => void;
    const listA = new Promise<Asset[]>((r) => { resolveA = r; });
    const listB = new Promise<Asset[]>((r) => { resolveB = r; });
    vi.spyOn(wails, "assetsList").mockImplementation((id) => (id === project.id ? listA : listB));
    vi.spyOn(wails, "assetDetail").mockImplementation(async (pid, id) => ({
      ...detail(),
      asset: { ...assets[0], id, projectId: pid, value: pid === projectB.id ? "beta.example.com" : "alpha.example.com" },
    }));

    const { rerender } = render(
      <ProjectAssetsPanel project={project} onOpenFinding={vi.fn()} />,
    );
    rerender(<ProjectAssetsPanel project={projectB} onOpenFinding={vi.fn()} />);
    resolveB([{ ...assets[0], id: "as_b", projectId: projectB.id, value: "beta.example.com" }]);
    await waitFor(() => expect(screen.getAllByText("beta.example.com").length).toBeGreaterThan(0));

    resolveA([{ ...assets[0], id: "as_a", value: "alpha.example.com" }]);
    await new Promise((r) => setTimeout(r, 0));
    expect(screen.queryByText("alpha.example.com")).toBeNull();
    expect(screen.getAllByText("beta.example.com").length).toBeGreaterThan(0);
  });
});
