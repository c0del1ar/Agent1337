import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { act, render, screen, fireEvent, waitFor } from "@testing-library/react";
import { ProjectWorkspace } from "../components/ProjectWorkspace";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { notifyBugHuntingChanged } from "../lib/bugHuntingStatus";
import * as wails from "../lib/wails";
import type { ReportComparison, ReportListItem, TaskDTO, WorkspaceEntry } from "../lib/wails";

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/Projects/acme" };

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

function task(partial: Partial<TaskDTO>): TaskDTO {
  return {
    id: "t1",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "running",
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    params: {},
    ...partial,
  };
}

function report(partial: Partial<ReportListItem>): ReportListItem {
  return {
    id: "r1",
    projectId: project.id,
    path: "/w/Projects/acme/Reports/report-2026.html",
    file: "report-2026.html",
    createdAt: 200,
    taskCount: 3,
    ...partial,
  };
}

const emptyComparison: ReportComparison = {
  from: { id: "r1", path: "/a", createdAt: 100, taskCount: 1 },
  to: { id: "r2", path: "/b", createdAt: 200, taskCount: 2 },
  fromCoverage: { total: 1, rated: 1, detected: 0 },
  toCoverage: { total: 1, rated: 1, detected: 1 },
  tasksAdded: [],
  tasksRemoved: [],
  techniquesGained: [],
  techniquesLost: [],
  transitions: [],
  counterDeltas: [],
  stateDeltas: [],
};

describe("ProjectWorkspace", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [] });
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: project.id,
      definition: { configured: true, loaded: true, included: 2, excluded: 1, name: "Acme" },
      enforcement: { modeEnabled: true, active: true, reason: "active" },
    });
    vi.spyOn(wails, "projectReports").mockResolvedValue([
      report({ id: "r1", file: "report-old.html", createdAt: 100 }),
      report({ id: "r2", file: "report-new.html", createdAt: 200 }),
    ]);
  });

  it("shows only functional tabs and real project context", async () => {
    useChatStore.setState({
      conversations: [
        { id: "c1", title: "Initial recon", createdAt: 10, updatedAt: 200, workspaceId: project.id },
        { id: "c2", title: "Other project", createdAt: 10, updatedAt: 100, workspaceId: "ws_2" },
      ],
    });
    const active = task({ id: "active", tool: "port_scan", status: "running", conversationId: "c1" });
    useTaskStore.setState({ tasks: { [active.id]: active }, order: [active.id] });
    const onOpenConversation = vi.fn();
    const onNewChatInProject = vi.fn();
    const onOpenTask = vi.fn();

    const { container } = render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={onOpenConversation}
        onNewChatInProject={onNewChatInProject}
        onOpenTask={onOpenTask}
      />,
    );

    expect(container.querySelector(".project-workspace.pp-project")?.getAttribute("data-project-tab")).toBe("overview");
    expect(screen.getByRole("tab", { name: /Overview/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Chats/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Assets/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Findings/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Reports/ })).toBeTruthy();
    expect(screen.getByRole("tab", { name: /Runs/ })).toBeTruthy();

    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    expect(screen.getByText(/2 included · 1 excluded/)).toBeTruthy();
    expect(screen.getByText(/project, chat, or discovered asset never authorizes/i)).toBeTruthy();
    expect(screen.queryByText("Other project")).toBeNull();
    await waitFor(() => expect(screen.getByText("2 reports")).toBeTruthy());

    fireEvent.click(screen.getByRole("button", { name: /Initial recon/ }));
    expect(onOpenConversation).toHaveBeenCalledWith("c1");
    fireEvent.click(screen.getAllByRole("button", { name: /Port Scan/ })[0]);
    expect(onOpenTask).toHaveBeenCalledWith("active");

    fireEvent.click(screen.getByRole("tab", { name: /Chats/ }));
    expect(container.querySelector(".project-workspace")?.getAttribute("data-project-tab")).toBe("chats");
    expect(screen.queryByText("Other project")).toBeNull();
    fireEvent.click(screen.getAllByRole("button", { name: /New chat/ })[0]);
    expect(onNewChatInProject).toHaveBeenCalledWith(project.id);
  });

  it("includes conversationless project-linked Run tasks and excludes other projects", async () => {
    useChatStore.setState({ conversations: [] });
    const runTask = task({
      id: "t_playbook_run",
      tool: "port_scan",
      status: "completed",
      runId: "run_playbook",
      projectId: project.id,
    });
    const foreign = task({
      id: "t_foreign",
      tool: "discover_hosts",
      status: "completed",
      runId: "run_other",
      projectId: "ws_2",
    });
    useTaskStore.setState({
      tasks: { [runTask.id]: runTask, [foreign.id]: foreign },
      order: [runTask.id, foreign.id],
    });
    const onOpenTask = vi.fn();
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
        onOpenTask={onOpenTask}
      />,
    );
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    expect(screen.getByText("1 completed")).toBeTruthy();
    expect(screen.queryByText("Discover Hosts")).toBeNull();
    fireEvent.click(screen.getAllByRole("button", { name: /Port Scan/ })[0]);
    expect(onOpenTask).toHaveBeenCalledWith("t_playbook_run");
  });

  it("evaluates assessment targets only through the backend ScopeEvaluate binding", async () => {
    const evalScope = vi.spyOn(wails, "scopeEvaluate").mockResolvedValue({
      projectId: project.id,
      scopeLoaded: true,
      targets: [
        { target: "example.com", status: "in_scope", inScope: true, excluded: false },
      ],
    });
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    fireEvent.change(screen.getByLabelText("Assessment Target"), {
      target: { value: "example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Check scope" }));
    await waitFor(() =>
      expect(evalScope).toHaveBeenCalledWith(project.id, ["example.com"]),
    );
    expect(await screen.findByText("In authorized scope")).toBeTruthy();
    expect(screen.getByText(/Backend matched this target/)).toBeTruthy();
  });

  it("shows scope-disabled posture from backend status without client authorization", async () => {
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: project.id,
      definition: { configured: true, loaded: true, included: 1, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    await waitFor(() => expect(screen.getByText("Scope disabled")).toBeTruthy());
    expect(screen.getByText(/enforcement is off/)).toBeTruthy();
  });

  it("manages reports through existing export, open, and compare bindings", async () => {
    const exportReport = vi.spyOn(wails, "projectExportReport").mockResolvedValue("/w/Projects/acme/Reports/new.html");
    const openReport = vi.spyOn(wails, "projectReportOpen").mockResolvedValue(undefined);
    const compare = vi.spyOn(wails, "projectCompareReports").mockResolvedValue(emptyComparison);
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText("report-old.html")).toBeTruthy());
    expect(screen.getByText("report-new.html")).toBeTruthy();
    expect(document.querySelectorAll(".project-report-row").length).toBe(2);
    const reportHead = document.querySelector(".project-report-list-head");
    expect(reportHead).toBeTruthy();
    expect(reportHead?.textContent).not.toContain("Compare");
    expect(reportHead?.textContent).toContain("Report");
    expect(reportHead?.textContent).toContain("Actions");
    expect(reportHead?.firstElementChild?.textContent).toBe("");
    expect(
      screen.getByRole("checkbox", { name: "Select report report-old.html for comparison" }),
    ).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Open report report-old.html" }));
    await waitFor(() => expect(openReport).toHaveBeenCalledWith(project.id, "r1"));

    fireEvent.click(
      screen.getByRole("checkbox", { name: "Select report report-old.html for comparison" }),
    );
    fireEvent.click(
      screen.getByRole("checkbox", { name: "Select report report-new.html for comparison" }),
    );
    const compareBtn = screen.getByRole("button", { name: /Compare \(2\/2\)/ });
    expect((compareBtn as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(compareBtn);
    await waitFor(() =>
      expect(compare).toHaveBeenCalledWith(project.id, "r1", "r2"),
    );

    fireEvent.click(screen.getByRole("button", { name: /Export report \(HTML\)/ }));
    await waitFor(() => expect(exportReport).toHaveBeenCalledWith(project.id));
  });

  it("exports a STIX bundle and clears its loading state", async () => {
    const exportStix = vi
      .spyOn(wails, "projectExportStix")
      .mockResolvedValue("/w/Projects/acme/Reports/stix.json");
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText("report-old.html")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Export STIX 2\.1/ }));
    await waitFor(() => expect(exportStix).toHaveBeenCalledWith(project.id));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /Export STIX 2\.1/ })).not.toBeDisabled(),
    );
  });

  it("renders the project-scoped Runs destination with shared RunsPanel", async () => {
    const search = vi.spyOn(wails, "runSearch").mockResolvedValue([]);
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
        onOpenTask={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /Runs/ }));
    await waitFor(() =>
      expect(search).toHaveBeenCalledWith(expect.objectContaining({ projectId: project.id })),
    );
    expect(await screen.findByText("No runs recorded yet")).toBeTruthy();
  });

  it("shows a useful empty reports state and exports the first report", async () => {
    vi.spyOn(wails, "projectReports").mockResolvedValue([]);
    const exportReport = vi.spyOn(wails, "projectExportReport").mockResolvedValue("/w/Projects/acme/Reports/first.html");
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText("No reports yet")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Export first report/ }));
    await waitFor(() => expect(exportReport).toHaveBeenCalledWith(project.id));
  });
});

describe("ProjectWorkspace stale async protection", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [] });
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
  });

  it("ignores scope, report, and target responses from a previously selected project", async () => {
    const projectB: WorkspaceEntry = { id: "ws_2", name: "Beta", path: "/w/Projects/beta" };
    let resolveScopeA!: (v: Awaited<ReturnType<typeof wails.authorizedScopeStatus>>) => void;
    let resolveReportsA!: (v: ReportListItem[]) => void;
    let resolveTargetA!: (v: Awaited<ReturnType<typeof wails.scopeEvaluate>>) => void;
    const scopeA = new Promise<Awaited<ReturnType<typeof wails.authorizedScopeStatus>>>((r) => {
      resolveScopeA = r;
    });
    const reportsA = new Promise<ReportListItem[]>((r) => {
      resolveReportsA = r;
    });
    const targetA = new Promise<Awaited<ReturnType<typeof wails.scopeEvaluate>>>((r) => {
      resolveTargetA = r;
    });
    vi.spyOn(wails, "authorizedScopeStatus").mockImplementation(async (id = "") => {
      if (id === project.id) return scopeA;
      return {
        projectId: id,
        definition: { configured: true, loaded: true, included: 1, excluded: 0 },
        enforcement: { modeEnabled: true, active: true, reason: "active" },
      };
    });
    vi.spyOn(wails, "projectReports").mockImplementation(async (id) => {
      if (id === project.id) return reportsA;
      return [report({ id: "rb", projectId: id, file: "beta-report.html" })];
    });
    vi.spyOn(wails, "scopeEvaluate").mockImplementation(async (id) => {
      if (id === project.id) return targetA;
      return {
        projectId: id,
        scopeLoaded: true,
        targets: [{ target: "beta.example", status: "out_of_scope", inScope: false, excluded: false }],
      };
    });

    const { rerender } = render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    fireEvent.change(screen.getByLabelText("Assessment Target"), { target: { value: "old.example" } });
    fireEvent.click(screen.getByRole("button", { name: "Check scope" }));

    // Switch to project B before project A's requests settle.
    rerender(
      <ProjectWorkspace
        project={projectB}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());

    // Late project A responses must not overwrite project B.
    resolveScopeA({
      projectId: project.id,
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    resolveReportsA([report({ id: "ra", projectId: project.id, file: "alpha-report.html" })]);
    resolveTargetA({
      projectId: project.id,
      scopeLoaded: true,
      targets: [{ target: "old.example", status: "excluded", inScope: false, excluded: true }],
    });
    await new Promise((r) => setTimeout(r, 0));
    expect(screen.getByText("Active scope")).toBeTruthy();
    expect(screen.queryByText("Scope disabled")).toBeNull();
    expect(screen.queryByText("Excluded from authorized scope")).toBeNull();

    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText("beta-report.html")).toBeTruthy());
    expect(screen.queryByText("alpha-report.html")).toBeNull();
  });

  it("invalidates an in-flight target check when scope settings change", async () => {
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: project.id,
      definition: { configured: true, loaded: true, included: 1, excluded: 0 },
      enforcement: { modeEnabled: true, active: true, reason: "active" },
    });
    vi.spyOn(wails, "projectReports").mockResolvedValue([]);
    const targetEval = deferred<Awaited<ReturnType<typeof wails.scopeEvaluate>>>();
    const evalScope = vi.spyOn(wails, "scopeEvaluate").mockReturnValue(targetEval.promise);

    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    fireEvent.change(screen.getByLabelText("Assessment Target"), {
      target: { value: "old.example" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Check scope" }));
    await waitFor(() =>
      expect(evalScope).toHaveBeenCalledWith(project.id, ["old.example"]),
    );
    expect(screen.getByRole("button", { name: "Checking…" })).toBeDisabled();

    act(() => {
      notifyBugHuntingChanged();
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Check scope" })).not.toBeDisabled(),
    );

    await act(async () => {
      targetEval.resolve({
        projectId: project.id,
        scopeLoaded: true,
        targets: [{ target: "old.example", status: "excluded", inScope: false, excluded: true }],
      });
      await Promise.resolve();
    });

    expect(screen.queryByText("Excluded from authorized scope")).toBeNull();
    expect(screen.queryByText(/Backend matched this target/)).toBeNull();
    expect(screen.getByRole("button", { name: "Check scope" })).not.toBeDisabled();
  });

  it("keeps a newer export loading state when an old project's export settles after A → B → A", async () => {
    const projectB: WorkspaceEntry = { id: "ws_2", name: "Beta", path: "/w/Projects/beta" };
    const first = deferred<string>();
    const second = deferred<string>();
    const exportReport = vi
      .spyOn(wails, "projectExportReport")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);
    vi.spyOn(wails, "authorizedScopeStatus").mockImplementation(async (id = "") => ({
      projectId: id,
      definition: { configured: true, loaded: true, included: 1, excluded: 0 },
      enforcement: { modeEnabled: true, active: true, reason: "active" },
    }));
    vi.spyOn(wails, "projectReports").mockImplementation(async (id) => [
      report({ id: `r_${id}`, projectId: id, file: `${id}-report.html` }),
    ]);

    const renderWorkspace = (p: WorkspaceEntry) => (
      <ProjectWorkspace
        project={p}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />
    );
    const { rerender } = render(renderWorkspace(project));
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText("ws_1-report.html")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Export report \(HTML\)/ }));
    await waitFor(() => expect(exportReport).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("button", { name: /Exporting…/ })).toBeDisabled();

    rerender(renderWorkspace(projectB));
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    rerender(renderWorkspace(project));
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText("ws_1-report.html")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Export report \(HTML\)/ }));
    await waitFor(() => expect(exportReport).toHaveBeenCalledTimes(2));
    expect(screen.getByRole("button", { name: /Exporting…/ })).toBeDisabled();

    await act(async () => {
      first.resolve("/w/Reports/old.html");
      await Promise.resolve();
    });
    expect(screen.getByRole("button", { name: /Exporting…/ })).toBeDisabled();

    await act(async () => {
      second.resolve("/w/Reports/new.html");
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /Export report \(HTML\)/ })).not.toBeDisabled(),
    );
  });

  it("keeps a newer STIX export loading state when an old project's export settles after A → B → A", async () => {
    const projectB: WorkspaceEntry = { id: "ws_2", name: "Beta", path: "/w/Projects/beta" };
    const first = deferred<string>();
    const second = deferred<string>();
    const exportStix = vi
      .spyOn(wails, "projectExportStix")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);
    vi.spyOn(wails, "authorizedScopeStatus").mockImplementation(async (id = "") => ({
      projectId: id,
      definition: { configured: true, loaded: true, included: 1, excluded: 0 },
      enforcement: { modeEnabled: true, active: true, reason: "active" },
    }));
    vi.spyOn(wails, "projectReports").mockImplementation(async (id) => [
      report({ id: `r_${id}`, projectId: id, file: `${id}-report.html` }),
    ]);

    const renderWorkspace = (p: WorkspaceEntry) => (
      <ProjectWorkspace
        project={p}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />
    );
    const { rerender } = render(renderWorkspace(project));
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText("ws_1-report.html")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Export STIX 2\.1/ }));
    await waitFor(() => expect(exportStix).toHaveBeenCalledTimes(1));
    expect(screen.getByRole("button", { name: "Exporting STIX…" })).toBeDisabled();

    rerender(renderWorkspace(projectB));
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    rerender(renderWorkspace(project));
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText("ws_1-report.html")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Export STIX 2\.1/ }));
    await waitFor(() => expect(exportStix).toHaveBeenCalledTimes(2));
    expect(screen.getByRole("button", { name: "Exporting STIX…" })).toBeDisabled();

    await act(async () => {
      first.resolve("/w/Reports/old-stix.json");
      await Promise.resolve();
    });
    expect(screen.getByRole("button", { name: "Exporting STIX…" })).toBeDisabled();

    await act(async () => {
      second.resolve("/w/Reports/new-stix.json");
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /Export STIX 2\.1/ })).not.toBeDisabled(),
    );
  });
});

describe("ProjectWorkspace visual polish states", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [] });
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
    vi.spyOn(wails, "projectReports").mockResolvedValue([]);
  });

  it("collapses raw storage paths behind Project details", () => {
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: project.id,
      definition: { configured: true, loaded: true, included: 1, excluded: 0 },
      enforcement: { modeEnabled: true, active: true, reason: "active" },
    });
    const { container } = render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    const details = container.querySelector(".project-ws-details") as HTMLDetailsElement;
    expect(details).toBeTruthy();
    expect(details.open).toBe(false);
    expect(screen.getByText("Project details")).toBeTruthy();
    expect(screen.getByText("Storage path")).toBeTruthy();
    expect(screen.getByText(project.path)).toBeTruthy();
  });

  it("shows one scope loading state and transition to loaded content", async () => {
    let resolveScope!: (v: Awaited<ReturnType<typeof wails.authorizedScopeStatus>>) => void;
    const pending = new Promise<Awaited<ReturnType<typeof wails.authorizedScopeStatus>>>((r) => {
      resolveScope = r;
    });
    vi.spyOn(wails, "authorizedScopeStatus").mockReturnValue(pending);
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    expect(screen.getByText("Checking scope…")).toBeTruthy();
    expect(screen.queryByText(/Loading scope status from backend/i)).toBeNull();

    resolveScope({
      projectId: project.id,
      definition: { configured: true, loaded: true, included: 2, excluded: 0 },
      enforcement: { modeEnabled: true, active: true, reason: "active" },
    });
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    expect(screen.getByText(/2 included · 0 excluded/)).toBeTruthy();
  });

  it("offers a recoverable scope error state with Retry", async () => {
    const scope = vi
      .spyOn(wails, "authorizedScopeStatus")
      .mockRejectedValueOnce(new Error("backend unavailable"))
      .mockResolvedValue({
        projectId: project.id,
        definition: { configured: true, loaded: true, included: 1, excluded: 0 },
        enforcement: { modeEnabled: true, active: true, reason: "active" },
      });
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    await waitFor(() => expect(screen.getByText("Scope status unavailable")).toBeTruthy());
    expect(screen.getByText(/Could not load Authorized Scope status/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.getByText("Active scope")).toBeTruthy());
    expect(scope).toHaveBeenCalledTimes(2);
  });

  it("offers a recoverable report-history error state with Retry", async () => {
    const loadReports = vi
      .spyOn(wails, "projectReports")
      .mockRejectedValueOnce(new Error("report index unavailable"))
      .mockResolvedValue([report({ id: "r1", file: "recovered.html" })]);
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: project.id,
      definition: { configured: true, loaded: true, included: 1, excluded: 0 },
      enforcement: { modeEnabled: true, active: true, reason: "active" },
    });
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    await waitFor(() => expect(screen.getByText(/Could not load report history/)).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.getByText("recovered.html")).toBeTruthy());
    expect(loadReports).toHaveBeenCalledTimes(2);
    expect(screen.getByText(/task, detection, and finding changes for this project/)).toBeTruthy();
  });
});

describe("ProjectWorkspace Assets ↔ Findings investigation flow", () => {
  const asset = {
    id: "as_1", projectId: project.id, kind: "host", value: "api.example.com",
    host: "api.example.com", firstSeen: 10, lastSeen: 20,
  };
  const finding: wails.Finding = {
    id: "f_flow", projectId: project.id, title: "Flow finding", severity: "high",
    confidence: "medium", asset: "api.example.com", bodyMd: "detail", evidence: "[]",
    state: "draft", createdAt: 1, updatedAt: 2,
  };

  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [] });
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: project.id,
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    vi.spyOn(wails, "projectReports").mockResolvedValue([]);
    vi.spyOn(wails, "assetsList").mockResolvedValue([asset]);
    vi.spyOn(wails, "assetDetail").mockResolvedValue({
      asset,
      relatedFindings: [{
        finding,
        evidence: [{ ref: "task:t1", kind: "task", id: "t1", found: true, summary: "http_probe · completed", origin: "Task execution", taskId: "t1" }],
      }],
      coverage: [],
      observations: [],
      edges: [],
    });
    vi.spyOn(wails, "findingsList").mockResolvedValue([finding]);
    vi.spyOn(wails, "findingDetail").mockResolvedValue({
      finding,
      asset,
      assets: [{ asset, role: "primary", source: "finding" }],
      evidence: [{ ref: "task:t1", kind: "task", id: "t1", found: true, summary: "http_probe · completed", origin: "Task execution", taskId: "t1" }],
      events: [],
      retests: [],
    });
  });

  it("navigates Asset → Finding → Affected Asset without losing project context", async () => {
    render(
      <ProjectWorkspace
        project={project}
        onBack={vi.fn()}
        onOpenConversation={vi.fn()}
        onNewChatInProject={vi.fn()}
      />,
    );
    fireEvent.click(screen.getByRole("tab", { name: /Assets/ }));
    await waitFor(() => expect(screen.getByRole("button", { name: /api\.example\.com/ })).toBeTruthy());
    await waitFor(() => expect(wails.assetDetail).toHaveBeenCalledWith(project.id, "as_1"));
    fireEvent.click(await screen.findByRole("button", { name: /Flow finding/ }));
    await waitFor(() =>
      expect(screen.getByRole("tab", { name: /Findings/ }).getAttribute("aria-selected")).toBe("true"),
    );
    await waitFor(() => expect(wails.findingDetail).toHaveBeenCalledWith(project.id, "f_flow"));
    expect(await screen.findByText("Supporting evidence (1)")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "api.example.com" }));
    await waitFor(() =>
      expect(screen.getByRole("tab", { name: /Assets/ }).getAttribute("aria-selected")).toBe("true"),
    );
    await waitFor(() => expect(wails.assetDetail).toHaveBeenCalledWith(project.id, "as_1"));
  });
});
