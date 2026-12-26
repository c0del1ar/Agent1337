import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { act, render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import { ProjectFindingsPanel } from "../components/ProjectFindingsPanel";
import * as wails from "../lib/wails";
import type { Finding, FindingDetailView, WorkspaceEntry } from "../lib/wails";

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/Projects/acme" };

const f1: Finding = {
  id: "f_1", projectId: project.id, conversationId: "c_1", taskSeq: 1,
  title: "SQL injection /login", severity: "critical", confidence: "medium",
  asset: "https://example.com/login", vrtId: "server_side_injection.sql_injection",
  cwe: "CWE-89", bodyMd: "## Steps\n1. Send payload", remediationMd: "Parameterize queries",
  evidence: '["task:t_1"]', sourceTool: "sql_inject", state: "draft", createdAt: 100, updatedAt: 200,
};

const f2: Finding = {
  id: "f_2", projectId: project.id, title: "TLS weak cipher", severity: "low", confidence: "",
  asset: "api.example.com", bodyMd: "body", evidence: "[]", sourceTool: "tls_audit",
  state: "triaged", createdAt: 50, updatedAt: 150,
};

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function detailFor(f: Finding): FindingDetailView {
  return {
    finding: f,
    asset: {
      id: "as_1", projectId: project.id, kind: "url", value: f.asset,
      host: "example.com", firstSeen: 10, lastSeen: 20,
    },
    assets: [{
      asset: {
        id: "as_1", projectId: project.id, kind: "url", value: f.asset,
        host: "example.com", firstSeen: 10, lastSeen: 20,
      },
      role: "primary", source: "finding",
    }],
    evidence: [
      {
        ref: "task:t_1", kind: "task", id: "t_1", found: true,
        summary: "sql_inject · completed", origin: "Task execution", timestamp: 100,
        taskId: "t_1", conversationId: "c_1",
      },
    ],
    events: [{ findingId: f.id, fromState: "draft", toState: "draft", at: 100 }],
    retests: [
      { id: "rt_1", findingId: f.id, projectId: project.id, taskId: "t_1", tool: "sql_inject", result: "verified", note: "still repro", at: 120 },
    ],
  };
}

describe("ProjectFindingsPanel", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(wails, "findingsList").mockResolvedValue([f1, f2]);
    vi.spyOn(wails, "assetsList").mockResolvedValue([
      {
        id: "as_1", projectId: project.id, kind: "url", value: "https://example.com/login",
        host: "example.com", firstSeen: 10, lastSeen: 20,
      },
      {
        id: "as_2", projectId: project.id, kind: "ip", value: "192.0.2.55",
        ip: "192.0.2.55", firstSeen: 10, lastSeen: 20,
      },
    ]);
    vi.spyOn(wails, "findingDetail").mockImplementation(async (_pid, id) => detailFor(id === "f_2" ? f2 : f1));
    vi.spyOn(wails, "findingSetState").mockResolvedValue({ ...f1, state: "submitted" });
    vi.spyOn(wails, "findingsSave").mockImplementation(async (_pid, f) => f);
    vi.spyOn(wails, "findingsDelete").mockResolvedValue(undefined);
    vi.spyOn(wails, "findingsExport").mockResolvedValue("/p/Reports/findings/f.md");
    vi.spyOn(wails, "findingsRender").mockResolvedValue("# md");
  });

  it("filters findings and shows investigation detail with separate severity/confidence and provenance", async () => {
    const onOpenAsset = vi.fn();
    const onOpenTask = vi.fn();
    const { container } = render(
      <ProjectFindingsPanel
        project={project}
        onOpenAsset={onOpenAsset}
        onOpenTask={onOpenTask}
      />,
    );
    await waitFor(() => expect(screen.getByText("SQL injection /login")).toBeTruthy());
    expect(screen.getByText("TLS weak cipher")).toBeTruthy();
    expect(container.querySelector(".project-findings-panel.pp-project-findings")).toBeTruthy();
    expect(container.querySelectorAll(".project-finding-row .pp-severity").length).toBe(2);
    expect(container.querySelectorAll(".project-finding-row .pp-confidence").length).toBe(2);
    await waitFor(() => expect(screen.getByText("Parameterize queries")).toBeTruthy());
    expect(screen.getAllByText(/confidence medium/i).length).toBeGreaterThan(0);
    expect(
      [...container.querySelectorAll(".project-finding-detail .section-label")].map((e) => e.textContent),
    ).toEqual([
      "Description",
      "Affected assets (1)",
      "Supporting evidence (1)",
      "Remediation",
      "Lifecycle",
      "Technical details",
    ]);
    expect(container.querySelector(".evidence-list.pp-evidence-list")).toBeTruthy();
    expect(screen.getByText("CWE-89")).toBeTruthy();
    expect(screen.getByText(/Task execution/)).toBeTruthy();
    expect(screen.getByText(/sql_inject · completed/)).toBeTruthy();

    const list = () => within(screen.getByRole("list", { name: "Findings list" }));
    fireEvent.change(screen.getByLabelText("Filter findings by severity"), { target: { value: "low" } });
    expect(list().queryByText("SQL injection /login")).toBeNull();
    expect(list().getByText("TLS weak cipher")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Filter findings by severity"), { target: { value: "" } });
    fireEvent.change(screen.getByLabelText("Filter findings by status"), { target: { value: "triaged" } });
    expect(list().queryByText("SQL injection /login")).toBeNull();
    expect(list().getByText("TLS weak cipher")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Filter findings by status"), { target: { value: "" } });
    fireEvent.change(screen.getByLabelText("Filter findings by affected asset"), { target: { value: "example.com/login" } });
    expect(list().getByText("SQL injection /login")).toBeTruthy();
    expect(list().queryByText("TLS weak cipher")).toBeNull();
    fireEvent.change(screen.getByLabelText("Filter findings by affected asset"), { target: { value: "" } });

    fireEvent.change(screen.getByLabelText("Filter findings by type or source"), { target: { value: "tls_audit" } });
    expect(list().getByText("TLS weak cipher")).toBeTruthy();
    expect(list().queryByText("SQL injection /login")).toBeNull();
    fireEvent.change(screen.getByLabelText("Filter findings by type or source"), { target: { value: "" } });

    fireEvent.click(screen.getByRole("button", { name: "https://example.com/login" }));
    expect(onOpenAsset).toHaveBeenCalledWith({ id: "as_1", value: "https://example.com/login" });
    fireEvent.click(screen.getByRole("button", { name: /Open originating task/ }));
    expect(onOpenTask).toHaveBeenCalledWith("t_1");
  });

  it("applies backend lifecycle transitions and exposes history", async () => {
    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("SQL injection /login")).toBeTruthy());
    await waitFor(() => expect(screen.getByLabelText("Move finding to status")).toBeTruthy());
    fireEvent.change(screen.getByLabelText("Move finding to status"), { target: { value: "submitted" } });
    fireEvent.click(screen.getByRole("button", { name: "Apply transition" }));
    await waitFor(() =>
      expect(wails.findingSetState).toHaveBeenCalledWith(
        project.id, "f_1", "submitted", "", "", 0, "USD",
      ),
    );
    expect(screen.getByText(/State history/)).toBeTruthy();
    expect(screen.getByText(/Retest history/)).toBeTruthy();
  });

  it("edits confidence separately from severity", async () => {
    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("SQL injection /login")).toBeTruthy());
    await waitFor(() => expect(screen.getByRole("button", { name: "Edit finding" })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    fireEvent.change(screen.getByLabelText("Confidence"), { target: { value: "high" } });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(wails.findingsSave).toHaveBeenCalled());
    const saved = vi.mocked(wails.findingsSave).mock.calls[0][1];
    expect(saved.severity).toBe("critical");
    expect(saved.confidence).toBe("high");
  });

  it("handles empty and retryable error states", async () => {
    vi.spyOn(wails, "findingsList").mockRejectedValueOnce(new Error("finding index unavailable")).mockResolvedValue([f1]);
    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() => expect(screen.getByText(/Could not load findings/)).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.getByText("SQL injection /login")).toBeTruthy());

    vi.spyOn(wails, "findingsList").mockResolvedValue([]);
    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() => expect(screen.getAllByText("No findings yet").length).toBeGreaterThan(0));
  });
});

describe("ProjectFindingsPanel multi-asset relationships", () => {
  it("links explicitly selected additional assets and displays all affected assets", async () => {
    const assetA = {
      id: "as_1", projectId: project.id, kind: "url", value: "https://example.com/login",
      host: "example.com", firstSeen: 10, lastSeen: 20,
    };
    const assetB = {
      id: "as_2", projectId: project.id, kind: "ip", value: "192.0.2.55",
      ip: "192.0.2.55", firstSeen: 10, lastSeen: 20,
    };
    const one = { ...f1, assetId: assetA.id };
    vi.spyOn(wails, "findingsList").mockResolvedValue([one]);
    vi.spyOn(wails, "assetsList").mockResolvedValue([assetA, assetB]);
    vi.spyOn(wails, "findingDetail").mockResolvedValue({
      finding: one,
      asset: assetA,
      assets: [
        { asset: assetA, role: "primary", source: "finding" },
        { asset: assetB, role: "affected", source: "manual" },
      ],
      evidence: [],
      events: [],
      retests: [],
    });
    const save = vi.spyOn(wails, "findingsSave").mockImplementation(async (_pid, f) => f);
    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() => expect(screen.getByText("Affected assets (2)")).toBeTruthy());
    expect(screen.getAllByText("192.0.2.55").length).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    expect(screen.getByText("Additional affected assets")).toBeTruthy();
    const checkbox = screen.getByRole("checkbox", { name: /192\.0\.2\.55/ }) as HTMLInputElement;
    expect(checkbox.checked).toBe(true);
    fireEvent.click(checkbox); // remove explicit link
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(save).toHaveBeenCalled());
    expect(vi.mocked(save).mock.calls[0][1].affectedAssetIds).toEqual([]);
  });
});

describe("ProjectFindingsPanel stale async protection", () => {
  it("ignores a previous project's late findings response after switching projects", async () => {
    vi.restoreAllMocks();
    const projectB: WorkspaceEntry = { id: "ws_2", name: "Beta", path: "/w/Projects/beta" };
    let resolveA!: (v: Finding[]) => void;
    let resolveB!: (v: Finding[]) => void;
    const listA = new Promise<Finding[]>((r) => { resolveA = r; });
    const listB = new Promise<Finding[]>((r) => { resolveB = r; });
    vi.spyOn(wails, "findingsList").mockImplementation((id) => (id === project.id ? listA : listB));
    vi.spyOn(wails, "findingDetail").mockImplementation(async (_pid, id) => detailFor(id === "fb" ? { ...f1, id: "fb", title: "Beta finding" } : f1));
    vi.spyOn(wails, "assetsList").mockResolvedValue([]);

    const { rerender } = render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    rerender(<ProjectFindingsPanel project={projectB} onOpenAsset={vi.fn()} />);
    resolveB([{ ...f1, id: "fb", projectId: projectB.id, title: "Beta finding" }]);
    await waitFor(() => expect(screen.getAllByText("Beta finding").length).toBeGreaterThan(0));

    resolveA([{ ...f1, id: "fa", title: "Alpha stale finding" }]);
    await new Promise((r) => setTimeout(r, 0));
    expect(screen.queryByText("Alpha stale finding")).toBeNull();
    expect(screen.getAllByText("Beta finding").length).toBeGreaterThan(0);
  });
});

describe("ProjectFindingsPanel transition selection ownership", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(wails, "assetsList").mockResolvedValue([]);
  });

  const findingsList = () => within(screen.getByRole("list", { name: "Findings list" }));

  it("keeps B selected and visible when transition A resolves after selection changes", async () => {
    const bDetail = deferred<FindingDetailView>();
    const refresh = deferred<Finding[]>();
    const transition = deferred<Finding>();
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) =>
        id === "f_2" ? bDetail.promise : Promise.resolve(detailFor(f1)),
      );
    const setStateSpy = vi
      .spyOn(wails, "findingSetState")
      .mockReturnValue(transition.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );
    expect(detailSpy).toHaveBeenCalledTimes(1);

    fireEvent.change(screen.getByLabelText("Move finding to status"), {
      target: { value: "submitted" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Apply transition" }));
    await waitFor(() => expect(setStateSpy).toHaveBeenCalledTimes(1));
    expect(setStateSpy).toHaveBeenCalledWith(
      project.id,
      "f_1",
      "submitted",
      "",
      "",
      0,
      "USD",
    );

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    await waitFor(() => expect(detailSpy).toHaveBeenCalledWith(project.id, "f_2"));
    await act(async () => {
      bDetail.resolve(detailFor(f2));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /TLS weak cipher/ }).getAttribute("aria-pressed"),
    ).toBe("true");

    await act(async () => {
      transition.resolve({ ...f1, state: "submitted" });
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([{ ...f1, state: "submitted", updatedAt: 210 }, f2]);
      await Promise.resolve();
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(screen.getByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "SQL injection /login" })).toBeNull();
    expect(
      findingsList().getByRole("button", { name: /TLS weak cipher/ }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(detailSpy.mock.calls.filter(([, id]) => id === "f_1")).toHaveLength(1);
    expect(setStateSpy).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Apply transition" })).toBeTruthy();
  });

  it("does not display a failed transition A error while B is selected", async () => {
    const bDetail = deferred<FindingDetailView>();
    const transition = deferred<Finding>();
    const listSpy = vi.spyOn(wails, "findingsList").mockResolvedValue([f1, f2]);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) =>
        id === "f_2" ? bDetail.promise : Promise.resolve(detailFor(f1)),
      );
    vi.spyOn(wails, "findingSetState").mockReturnValue(transition.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.change(screen.getByLabelText("Move finding to status"), {
      target: { value: "submitted" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Apply transition" }));
    await waitFor(() => expect(wails.findingSetState).toHaveBeenCalledTimes(1));

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    await waitFor(() => expect(detailSpy).toHaveBeenCalledWith(project.id, "f_2"));
    await act(async () => {
      bDetail.resolve(detailFor(f2));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();

    await act(async () => {
      transition.reject(new Error("transition failed"));
      await Promise.resolve();
    });
    await waitFor(() => expect(screen.queryByText("Applying…")).toBeNull());

    expect(screen.getByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /TLS weak cipher/ }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(screen.queryByText(/transition failed/)).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.getByRole("button", { name: "Apply transition" })).toBeTruthy();
    expect(listSpy).toHaveBeenCalledTimes(1);
  });

  it("refreshes the findings list and current A detail after a normal transition", async () => {
    const transition = deferred<Finding>();
    const refresh = deferred<Finding[]>();
    const refreshedDetail = deferred<FindingDetailView>();
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockResolvedValueOnce(detailFor(f1))
      .mockImplementationOnce(() => refreshedDetail.promise);
    vi.spyOn(wails, "findingSetState").mockReturnValue(transition.promise);

    const { container } = render(
      <ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />,
    );
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.change(screen.getByLabelText("Move finding to status"), {
      target: { value: "submitted" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Apply transition" }));
    await waitFor(() => expect(wails.findingSetState).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("button", { name: "Applying…" })).toBeDisabled();

    await act(async () => {
      transition.resolve({ ...f1, state: "submitted" });
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([{ ...f1, state: "submitted", updatedAt: 210 }, f2]);
      await Promise.resolve();
    });
    await waitFor(() => expect(detailSpy).toHaveBeenCalledTimes(2));
    expect(detailSpy).toHaveBeenLastCalledWith(project.id, "f_1");

    await act(async () => {
      refreshedDetail.resolve(detailFor({ ...f1, state: "submitted", updatedAt: 210 }));
      await Promise.resolve();
    });
    await waitFor(() => expect(screen.queryByText("Loading finding detail…")).toBeNull());
    await waitFor(() => expect(screen.getByRole("button", { name: "Apply transition" })).toBeTruthy());

    expect(screen.queryByText("Applying…")).toBeNull();
    expect(container.querySelector(".project-finding-detail .finding-state-pill")?.textContent).toBe(
      "submitted",
    );
    const rowStates = [...container.querySelectorAll(".project-finding-row .finding-state-pill")]
      .map((el) => el.textContent);
    expect(rowStates).toContain("submitted");
  });
});
