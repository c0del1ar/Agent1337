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

const f3: Finding = {
  id: "f_3", projectId: project.id, title: "SSRF metadata", severity: "high", confidence: "medium",
  asset: "169.254.169.254", bodyMd: "ssrf body", evidence: "[]", sourceTool: "ssrf_probe",
  state: "draft", createdAt: 75, updatedAt: 400,
};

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

  it("refreshes A authoritative detail after A → B → A and transition completion", async () => {
    const transition = deferred<Finding>();
    const refresh = deferred<Finding[]>();
    const returnedADetail = deferred<FindingDetailView>();
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    let f1Calls = 0;
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) => {
        if (id === "f_2") return Promise.resolve(detailFor(f2));
        f1Calls += 1;
        if (f1Calls === 1) return Promise.resolve(detailFor(f1));
        if (f1Calls === 2) return returnedADetail.promise;
        return Promise.resolve(detailFor({ ...f1, state: "submitted", updatedAt: 210 }));
      });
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

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();

    fireEvent.click(findingsList().getByRole("button", { name: /SQL injection \/login/ }));
    await waitFor(() =>
      expect(detailSpy.mock.calls.filter(([, id]) => id === "f_1")).toHaveLength(2),
    );
    await act(async () => {
      returnedADetail.resolve(detailFor(f1));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: "SQL injection /login" })).toBeTruthy();
    expect(container.querySelector(".project-finding-detail .finding-state-pill")?.textContent).toBe(
      "draft",
    );

    await act(async () => {
      transition.resolve({ ...f1, state: "submitted" });
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([{ ...f1, state: "submitted", updatedAt: 210 }, f2]);
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(detailSpy.mock.calls.filter(([, id]) => id === "f_1")).toHaveLength(3),
    );
    await waitFor(() =>
      expect(container.querySelector(".project-finding-detail .finding-state-pill")?.textContent).toBe(
        "submitted",
      ),
    );
  });

  it("does not let an older A detail response overwrite the transition refresh", async () => {
    const transition = deferred<Finding>();
    const refresh = deferred<Finding[]>();
    const staleADetail = deferred<FindingDetailView>();
    const freshADetail = deferred<FindingDetailView>();
    vi.spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    let f1Calls = 0;
    vi.spyOn(wails, "findingDetail").mockImplementation((_pid, id) => {
      if (id === "f_2") return Promise.resolve(detailFor(f2));
      f1Calls += 1;
      if (f1Calls === 1) return Promise.resolve(detailFor(f1));
      if (f1Calls === 2) return staleADetail.promise;
      return freshADetail.promise;
    });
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

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    fireEvent.click(findingsList().getByRole("button", { name: /SQL injection \/login/ }));
    await waitFor(() => expect(f1Calls).toBe(2));

    await act(async () => {
      transition.resolve({ ...f1, state: "submitted" });
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(
        vi.mocked(wails.findingsList).mock.calls.length,
      ).toBe(2),
    );
    await act(async () => {
      refresh.resolve([{ ...f1, state: "submitted", updatedAt: 210 }, f2]);
      await Promise.resolve();
    });
    await waitFor(() => expect(f1Calls).toBe(3));
    await act(async () => {
      freshADetail.resolve(detailFor({ ...f1, state: "submitted", updatedAt: 210 }));
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(container.querySelector(".project-finding-detail .finding-state-pill")?.textContent).toBe(
        "submitted",
      ),
    );

    await act(async () => {
      staleADetail.resolve(detailFor(f1));
      await Promise.resolve();
    });
    expect(container.querySelector(".project-finding-detail .finding-state-pill")?.textContent).toBe(
      "submitted",
    );
  });
});

describe("ProjectFindingsPanel save/delete selection ownership", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(wails, "assetsList").mockResolvedValue([]);
  });

  const findingsList = () => within(screen.getByRole("list", { name: "Findings list" }));

  it("keeps B selected when edit A save resolves after selecting B", async () => {
    const bDetail = deferred<FindingDetailView>();
    const refresh = deferred<Finding[]>();
    const saveDeferred = deferred<Finding>();
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) =>
        id === "f_2" ? bDetail.promise : Promise.resolve(detailFor(f1)),
      );
    const saveSpy = vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    const savedA = { ...f1, title: "SQL injection /login saved", updatedAt: 250 };
    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: savedA.title },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(saveSpy).toHaveBeenCalledTimes(1));
    expect(saveSpy.mock.calls[0][1].title).toBe(savedA.title);

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    await waitFor(() => expect(detailSpy).toHaveBeenCalledWith(project.id, "f_2"));
    await act(async () => {
      bDetail.resolve(detailFor(f2));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();

    await act(async () => {
      saveDeferred.resolve(savedA);
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([savedA, f2]);
      await Promise.resolve();
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(screen.getByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    expect(screen.queryByRole("heading", { name: savedA.title })).toBeNull();
    expect(
      findingsList().getByRole("button", { name: /TLS weak cipher/ }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(findingsList().getByRole("button", { name: /SQL injection \/login saved/ })).toBeTruthy();
    expect(detailSpy.mock.calls.filter(([, id]) => id === "f_1")).toHaveLength(1);
    expect(saveSpy).toHaveBeenCalledTimes(1);
  });

  it("does not show save A failure in B editor and releases saving state", async () => {
    const bDetail = deferred<FindingDetailView>();
    const saveDeferred = deferred<Finding>();
    const listSpy = vi.spyOn(wails, "findingsList").mockResolvedValue([f1, f2]);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) =>
        id === "f_2" ? bDetail.promise : Promise.resolve(detailFor(f1)),
      );
    vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: "SQL injection /login edited" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(wails.findingsSave).toHaveBeenCalledTimes(1));

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    await waitFor(() => expect(detailSpy).toHaveBeenCalledWith(project.id, "f_2"));
    await act(async () => {
      bDetail.resolve(detailFor(f2));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    expect((screen.getByLabelText("Finding title") as HTMLInputElement).value).toBe("TLS weak cipher");
    expect(screen.getByRole("button", { name: "Saving…" })).toBeDisabled();

    await act(async () => {
      saveDeferred.reject(new Error("save A failed"));
      await Promise.resolve();
    });

    expect(screen.queryByText(/save A failed/)).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save finding" })).not.toBeDisabled(),
    );
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /TLS weak cipher/ }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(listSpy).toHaveBeenCalledTimes(1);
  });

  it("refreshes current A after a normal edit save", async () => {
    const saveDeferred = deferred<Finding>();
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
    vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    const savedA = { ...f1, title: "SQL injection /login authoritative", updatedAt: 260 };
    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: savedA.title },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(wails.findingsSave).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("button", { name: "Saving…" })).toBeDisabled();

    await act(async () => {
      saveDeferred.resolve(savedA);
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([savedA, f2]);
      await Promise.resolve();
    });
    await waitFor(() => expect(detailSpy).toHaveBeenCalledTimes(2));
    expect(detailSpy).toHaveBeenLastCalledWith(project.id, "f_1");

    await act(async () => {
      refreshedDetail.resolve(detailFor(savedA));
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: savedA.title })).toBeTruthy(),
    );
    expect(screen.queryByText("Saving…")).toBeNull();
    expect(findingsList().getByRole("button", { name: /SQL injection \/login authoritative/ })).toBeTruthy();
    expect(
      findingsList()
        .getByRole("button", { name: /SQL injection \/login authoritative/ })
        .getAttribute("aria-pressed"),
    ).toBe("true");
    expect(screen.getByRole("button", { name: "Edit finding" })).toBeTruthy();
  });

  it("keeps B selected when delete A resolves after selecting B", async () => {
    const deleteDeferred = deferred<void>();
    const refresh = deferred<Finding[]>();
    const bDetail = deferred<FindingDetailView>();
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2, f3])
      .mockImplementationOnce(() => refresh.promise);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) =>
        id === "f_2" ? bDetail.promise : Promise.resolve(detailFor(id === "f_3" ? f3 : f1)),
      );
    const deleteSpy = vi.spyOn(wails, "findingsDelete").mockReturnValue(deleteDeferred.promise);
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(deleteSpy).toHaveBeenCalledWith(project.id, "f_1"));
    expect(confirmSpy).toHaveBeenCalledTimes(1);

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    await waitFor(() => expect(detailSpy).toHaveBeenCalledWith(project.id, "f_2"));
    await act(async () => {
      bDetail.resolve(detailFor(f2));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();

    await act(async () => {
      deleteDeferred.resolve(undefined);
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([f3, f2]);
      await Promise.resolve();
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(screen.getByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /TLS weak cipher/ }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(findingsList().queryByRole("button", { name: /SQL injection \/login/ })).toBeNull();
    expect(findingsList().getByRole("button", { name: /SSRF metadata/ })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /SSRF metadata/ }).getAttribute("aria-pressed"),
    ).toBe("false");
    expect(detailSpy.mock.calls.filter(([, id]) => id === "f_1")).toHaveLength(1);
    expect(deleteSpy).toHaveBeenCalledTimes(1);
  });

  it("moves selection to a valid remaining finding when deleting the selected finding", async () => {
    const deleteDeferred = deferred<void>();
    const refresh = deferred<Finding[]>();
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    vi.spyOn(wails, "findingDetail").mockImplementation(async (_pid, id) =>
      detailFor(id === "f_2" ? f2 : f1),
    );
    const deleteSpy = vi.spyOn(wails, "findingsDelete").mockReturnValue(deleteDeferred.promise);
    vi.spyOn(window, "confirm").mockReturnValue(true);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(deleteSpy).toHaveBeenCalledWith(project.id, "f_1"));

    await act(async () => {
      deleteDeferred.resolve(undefined);
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([f2]);
      await Promise.resolve();
    });

    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    expect(screen.queryByRole("heading", { name: "SQL injection /login" })).toBeNull();
    expect(
      findingsList().getByRole("button", { name: /TLS weak cipher/ }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(findingsList().queryByRole("button", { name: /SQL injection \/login/ })).toBeNull();
  });

  it("does not let an A save completion override selection after navigating A → B → A", async () => {
    const saveDeferred = deferred<Finding>();
    const refresh = deferred<Finding[]>();
    const bDetail = deferred<FindingDetailView>();
    const aDetailAfterReturn = deferred<FindingDetailView>();
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    let f1DetailCalls = 0;
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) => {
        if (id === "f_2") return bDetail.promise;
        f1DetailCalls += 1;
        return f1DetailCalls === 1
          ? Promise.resolve(detailFor(f1))
          : aDetailAfterReturn.promise;
      });
    vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: "SQL injection /login saved" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(wails.findingsSave).toHaveBeenCalledTimes(1));

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    await waitFor(() => expect(detailSpy).toHaveBeenCalledWith(project.id, "f_2"));
    await act(async () => {
      bDetail.resolve(detailFor(f2));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();

    fireEvent.click(findingsList().getByRole("button", { name: /SQL injection \/login/ }));
    await waitFor(() =>
      expect(detailSpy.mock.calls.filter(([, id]) => id === "f_1")).toHaveLength(2),
    );

    const savedA = { ...f1, title: "SQL injection /login saved", updatedAt: 260 };
    await act(async () => {
      saveDeferred.resolve(savedA);
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([savedA, f2]);
      await Promise.resolve();
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(detailSpy.mock.calls.filter(([, id]) => id === "f_1")).toHaveLength(2);
    await act(async () => {
      aDetailAfterReturn.resolve(detailFor(savedA));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: savedA.title })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /SQL injection \/login saved/ }).getAttribute("aria-pressed"),
    ).toBe("true");
  });

  it("does not select a newly created finding after the user navigates to B", async () => {
    const saveDeferred = deferred<Finding>();
    const refresh = deferred<Finding[]>();
    const bDetail = deferred<FindingDetailView>();
    const savedNew: Finding = {
      id: "f_new", projectId: project.id, title: "Created finding", severity: "medium",
      confidence: "", asset: "new.example", bodyMd: "created body", evidence: "[]",
      state: "draft", createdAt: 200, updatedAt: 300,
    };
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) =>
        id === "f_2" ? bDetail.promise : Promise.resolve(detailFor(id === "f_new" ? savedNew : f1)),
      );
    vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: /New finding/ }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: savedNew.title },
    });
    fireEvent.change(screen.getByLabelText("Affected asset"), {
      target: { value: savedNew.asset },
    });
    fireEvent.change(screen.getByLabelText("Finding description markdown"), {
      target: { value: savedNew.bodyMd },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(wails.findingsSave).toHaveBeenCalledTimes(1));

    fireEvent.click(findingsList().getByRole("button", { name: /TLS weak cipher/ }));
    await waitFor(() => expect(detailSpy).toHaveBeenCalledWith(project.id, "f_2"));
    await act(async () => {
      bDetail.resolve(detailFor(f2));
      await Promise.resolve();
    });
    expect(await screen.findByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();

    await act(async () => {
      saveDeferred.resolve(savedNew);
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([savedNew, f1, f2]);
      await Promise.resolve();
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(screen.getByRole("heading", { name: "TLS weak cipher" })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /TLS weak cipher/ }).getAttribute("aria-pressed"),
    ).toBe("true");
    expect(findingsList().getByRole("button", { name: /Created finding/ })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /Created finding/ }).getAttribute("aria-pressed"),
    ).toBe("false");
    expect(detailSpy.mock.calls.filter(([, id]) => id === "f_new")).toHaveLength(0);
  });

  it("selects and loads a newly created finding while remaining in the create context", async () => {
    const saveDeferred = deferred<Finding>();
    const refresh = deferred<Finding[]>();
    const newDetail = deferred<FindingDetailView>();
    const savedNew: Finding = {
      id: "f_new", projectId: project.id, title: "Created finding", severity: "medium",
      confidence: "", asset: "new.example", bodyMd: "created body", evidence: "[]",
      state: "draft", createdAt: 200, updatedAt: 300,
    };
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockImplementation((_pid, id) =>
        id === "f_new" ? newDetail.promise : Promise.resolve(detailFor(f1)),
      );
    vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: /New finding/ }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: savedNew.title },
    });
    fireEvent.change(screen.getByLabelText("Affected asset"), {
      target: { value: savedNew.asset },
    });
    fireEvent.change(screen.getByLabelText("Finding description markdown"), {
      target: { value: savedNew.bodyMd },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(wails.findingsSave).toHaveBeenCalledTimes(1));

    await act(async () => {
      saveDeferred.resolve(savedNew);
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([savedNew, f1, f2]);
      await Promise.resolve();
    });
    await waitFor(() => expect(detailSpy).toHaveBeenCalledWith(project.id, "f_new"));
    await act(async () => {
      newDetail.resolve(detailFor(savedNew));
      await Promise.resolve();
    });

    expect(await screen.findByRole("heading", { name: savedNew.title })).toBeTruthy();
  });

});

describe("ProjectFindingsPanel editor session ownership", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(wails, "assetsList").mockResolvedValue([]);
  });

  const findingsList = () => within(screen.getByRole("list", { name: "Findings list" }));

  it("does not close a second create editor when the first create save resolves", async () => {
    const saveDeferred = deferred<Finding>();
    const refresh = deferred<Finding[]>();
    const savedFirst: Finding = {
      id: "f_new", projectId: project.id, title: "First create", severity: "medium",
      confidence: "", asset: "first.example", bodyMd: "first body", evidence: "[]",
      state: "draft", createdAt: 200, updatedAt: 300,
    };
    const listSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1])
      .mockImplementationOnce(() => refresh.promise);
    vi.spyOn(wails, "findingDetail").mockResolvedValue(detailFor(f1));
    const saveSpy = vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: /New finding/ }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: savedFirst.title },
    });
    fireEvent.change(screen.getByLabelText("Affected asset"), {
      target: { value: savedFirst.asset },
    });
    fireEvent.change(screen.getByLabelText("Finding description markdown"), {
      target: { value: savedFirst.bodyMd },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(saveSpy).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: /New finding/ }));
    expect((screen.getByLabelText("Finding title") as HTMLInputElement).value).toBe("");

    await act(async () => {
      saveDeferred.resolve(savedFirst);
      await Promise.resolve();
    });
    await waitFor(() => expect(listSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([savedFirst, f1]);
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save finding" })).toBeTruthy(),
    );
    expect(screen.queryByRole("button", { name: "Saving…" })).toBeNull();

    expect((screen.getByLabelText("Finding title") as HTMLInputElement).value).toBe("");
    expect(findingsList().getByRole("button", { name: /First create/ })).toBeTruthy();
    expect(
      findingsList().getByRole("button", { name: /First create/ }).getAttribute("aria-pressed"),
    ).toBe("false");
    expect(saveSpy).toHaveBeenCalledTimes(1);
    expect(saveSpy.mock.calls[0][1].title).toBe(savedFirst.title);
  });

  it("does not show the first create save failure in a second create editor", async () => {
    const saveDeferred = deferred<Finding>();
    const listSpy = vi.spyOn(wails, "findingsList").mockResolvedValue([f1]);
    vi.spyOn(wails, "findingDetail").mockResolvedValue(detailFor(f1));
    vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: /New finding/ }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: "First draft" },
    });
    fireEvent.change(screen.getByLabelText("Affected asset"), {
      target: { value: "first.example" },
    });
    fireEvent.change(screen.getByLabelText("Finding description markdown"), {
      target: { value: "first body" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(wails.findingsSave).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: /New finding/ }));
    expect((screen.getByLabelText("Finding title") as HTMLInputElement).value).toBe("");
    expect(screen.getByRole("button", { name: "Saving…" })).toBeDisabled();

    await act(async () => {
      saveDeferred.reject(new Error("first create failed"));
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save finding" })).toBeTruthy(),
    );
    expect(screen.queryByRole("button", { name: "Saving…" })).toBeNull();

    expect((screen.getByLabelText("Finding title") as HTMLInputElement).value).toBe("");
    expect(screen.queryByText(/first create failed/)).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(listSpy).toHaveBeenCalledTimes(1);
  });

  it("does not clobber a canceled and reopened editor when an earlier save settles", async () => {
    const saveDeferred = deferred<Finding>();
    const refresh = deferred<Finding[]>();
    const findingsListSpy = vi
      .spyOn(wails, "findingsList")
      .mockResolvedValueOnce([f1, f2])
      .mockImplementationOnce(() => refresh.promise);
    const detailSpy = vi
      .spyOn(wails, "findingDetail")
      .mockResolvedValueOnce(detailFor(f1))
      .mockResolvedValue(detailFor(f2));
    const saveSpy = vi.spyOn(wails, "findingsSave").mockReturnValue(saveDeferred.promise);

    render(<ProjectFindingsPanel project={project} onOpenAsset={vi.fn()} />);
    await waitFor(() =>
      expect(screen.getByRole("heading", { name: "SQL injection /login" })).toBeTruthy(),
    );

    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: "First edit" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save finding" }));
    await waitFor(() => expect(saveSpy).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(await screen.findByRole("heading", { name: "SQL injection /login" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Edit finding" }));
    fireEvent.change(screen.getByLabelText("Finding title"), {
      target: { value: "Second edit" },
    });

    const savedFirst = { ...f1, title: "First edit", updatedAt: 250 };
    await act(async () => {
      saveDeferred.resolve(savedFirst);
      await Promise.resolve();
    });
    await waitFor(() => expect(findingsListSpy).toHaveBeenCalledTimes(2));
    await act(async () => {
      refresh.resolve([savedFirst, f2]);
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Save finding" })).not.toBeDisabled(),
    );

    expect((screen.getByLabelText("Finding title") as HTMLInputElement).value).toBe("Second edit");
    expect(findingsList().getByRole("button", { name: /First edit/ })).toBeTruthy();
    expect(detailSpy.mock.calls.filter(([, id]) => id === "f_1")).toHaveLength(1);
    expect(saveSpy).toHaveBeenCalledTimes(1);
  });
});
