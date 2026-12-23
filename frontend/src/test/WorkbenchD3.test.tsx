import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import App from "../App";
import { WorkbenchPanel, type WorkbenchRequest } from "../components/WorkbenchPanel";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import { useRunStore } from "../stores/runStore";
import * as wails from "../lib/wails";
import phantomCss from "../app/phantom/11-workbench.css?raw";
import shellCss from "../app/phantom/01-shell.css?raw";
import type {
  AgentRun,
  RunDetailView,
  RunSummary,
  TaskDTO,
  WorkspaceEntry,
  WorkbenchArtifact,
  WorkbenchTaskContext,
} from "../lib/wails";

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/Projects/acme" };

const rootEntries = [
  { name: "docs", path: "docs", isDir: true, sizeBytes: 0, modTime: 100 },
  { name: "empty", path: "empty", isDir: true, sizeBytes: 0, modTime: 100 },
  { name: "blocked", path: "blocked", isDir: true, sizeBytes: 0, modTime: 100 },
  { name: "notes.txt", path: "notes.txt", isDir: false, sizeBytes: 12, modTime: 100 },
  { name: "long.txt", path: "long.txt", isDir: false, sizeBytes: 300000, modTime: 100 },
  { name: "image.png", path: "image.png", isDir: false, sizeBytes: 80, modTime: 100 },
  { name: "data.bin", path: "data.bin", isDir: false, sizeBytes: 5000, modTime: 100 },
];

const sampleTask: TaskDTO = {
  id: "t_task",
  tool: "port_scan",
  toolVersion: "1.0",
  status: "completed",
  workdir: "/w/Projects/acme",
  createdAt: 100,
  startedAt: 100,
  finishedAt: 110,
  counters: { rows: 2 },
  params: { targets: "127.0.0.1" },
  projectId: "ws_1",
  conversationId: "c1",
};

describe("Stage D.3 Workbench Files and previews", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("lazily expands the project tree, previews text/image/binary, and handles empty/error states", async () => {
    vi.spyOn(wails, "workbenchFiles").mockImplementation(async (_pid, path = "") => {
      if (path === "docs") {
        return {
          projectId: "ws_1",
          path,
          entries: [
            { name: "readme.md", path: "docs/readme.md", isDir: false, sizeBytes: 8, modTime: 100 },
          ],
        };
      }
      if (path === "empty") return { projectId: "ws_1", path, entries: [] };
      if (path === "blocked") throw new Error("folder blocked by backend");
      return { projectId: "ws_1", path, entries: rootEntries, truncated: true };
    });
    vi.spyOn(wails, "workbenchFilePreview").mockImplementation(async (_pid, path) => {
      const name = path.split("/").pop() || path;
      if (name === "image.png") {
        return {
          projectId: "ws_1", path, name, sizeBytes: 80, modTime: 100, kind: "image",
          dataUrl: "data:image/png;base64,iVBORw0KGgo=",
        };
      }
      if (name === "data.bin") {
        return {
          projectId: "ws_1", path, name, sizeBytes: 5000, modTime: 100, kind: "binary",
          hex: [{ offset: 0, hex: "00 01 02", ascii: "..." }],
          truncated: true,
          message: "Binary preview is bounded to the first 4 KiB.",
        };
      }
      if (name === "long.txt") {
        return {
          projectId: "ws_1", path, name, sizeBytes: 300000, modTime: 100, kind: "text",
          content: "long text", truncated: true,
          message: "Preview is truncated to the first 256 KiB.",
        };
      }
      return {
        projectId: "ws_1", path, name, sizeBytes: 12, modTime: 100, kind: "text",
        content: `content of ${path}`,
      };
    });

    const request: WorkbenchRequest = {
      projectId: "ws_1",
      projectName: "Acme",
      section: "files",
      origin: { kind: "project", label: "Project files · Acme" },
    };
    const { container } = render(
      <WorkbenchPanel request={request} onClose={vi.fn()} onOpenTask={vi.fn()} onOpenRun={vi.fn()} />,
    );

    expect(screen.getByRole("region", { name: "Contextual Workbench" })).toBeTruthy();
    expect(container.querySelector(".workbench-overlay.pp-workbench")).toBeTruthy();
    expect(screen.getByText("From project")).toBeTruthy();
    expect(screen.getByText("Project files · Acme")).toBeTruthy();
    expect(await screen.findByText("notes.txt")).toBeTruthy();
    expect(screen.getByText(/Directory listing is bounded to the first 7 safe entries/)).toBeTruthy();

    const docsBtn = screen.getByRole("button", { name: /docs/ });
    fireEvent.click(docsBtn);
    await waitFor(() => expect(wails.workbenchFiles).toHaveBeenCalledWith("ws_1", "docs"));
    expect(docsBtn.getAttribute("aria-expanded")).toBe("true");
    expect(await screen.findByText("readme.md")).toBeTruthy();
    expect(container.querySelector(".wb-tree-children .wb-tree-row")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /readme\.md/ }));
    expect(await screen.findByText("content of docs/readme.md")).toBeTruthy();
    expect(screen.getByRole("button", { name: /readme\.md/ }).className).toContain("is-selected");

    fireEvent.click(screen.getByRole("button", { name: /image\.png/ }));
    expect(await screen.findByRole("img", { name: "Preview of image.png" })).toBeTruthy();
    expect(screen.getByText("image")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /data\.bin/ }));
    expect(await screen.findByText("Binary preview is bounded to the first 4 KiB.")).toBeTruthy();
    expect(container.querySelector(".wb-hex-viewer")?.textContent).toContain("00 01 02");

    fireEvent.click(screen.getByRole("button", { name: /long\.txt/ }));
    expect(await screen.findByText("Preview is truncated to the first 256 KiB.")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /empty/ }));
    expect(await screen.findByText("Empty folder")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /blocked/ }));
    expect(await screen.findByText("folder blocked by backend")).toBeTruthy();
    const beforeRetry = vi.mocked(wails.workbenchFiles).mock.calls.length;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() =>
      expect(vi.mocked(wails.workbenchFiles).mock.calls.length).toBeGreaterThan(beforeRetry),
    );

    fireEvent.click(screen.getByRole("button", { name: "Acme" }));
    await waitFor(() => expect(screen.queryByText("readme.md")).toBeNull());
    expect(screen.getByText("notes.txt")).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Terminal" }));
    expect(screen.getByText("Interactive terminal deferred")).toBeTruthy();
    expect(screen.getByText(/does not expose an unrestricted OS shell/i)).toBeTruthy();
    expect(screen.getByText(/gateway-approved/i)).toBeTruthy();
    expect(document.querySelector(".wb-terminal-deferred input, .wb-terminal-deferred textarea")).toBeNull();
  });

  it("shows loading and preview error states without fabricating file content", async () => {
    let resolveList!: (value: any) => void;
    vi.spyOn(wails, "workbenchFiles").mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveList = resolve;
        }) as Promise<any>,
    );
    vi.spyOn(wails, "workbenchFilePreview").mockRejectedValue(new Error("preview blocked by backend"));
    render(
      <WorkbenchPanel
        request={{
          projectId: "ws_1",
          projectName: "Acme",
          section: "files",
          origin: { kind: "project", label: "Project files · Acme" },
        }}
        onClose={vi.fn()}
        onOpenTask={vi.fn()}
        onOpenRun={vi.fn()}
      />,
    );
    expect(screen.getByText("Loading folder…")).toBeTruthy();
    resolveList({
      projectId: "ws_1",
      path: "",
      entries: [{ name: "notes.txt", path: "notes.txt", isDir: false, sizeBytes: 12, modTime: 100 }],
    });
    expect(await screen.findByText("notes.txt")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /notes\.txt/ }));
    expect(await screen.findByText(/Preview unavailable for/)).toBeTruthy();
    expect(screen.getByText(/preview blocked by backend/)).toBeTruthy();
    expect(screen.queryByText("No preview loaded")).toBeNull();
  });

  it("keeps Workbench presentation scoped to Phantom tokens and narrow containment", () => {
    expect(phantomCss).toContain(".pp-workbench .workbench-head");
    expect(phantomCss).toContain(".pp-workbench .wb-tree-children");
    expect(phantomCss).toContain(".pp-workbench .wb-preview-text");
    expect(phantomCss).toContain(".pp-workbench .wb-terminal-deferred");
    expect(shellCss).toContain(".pp-select-control select");
    expect(shellCss).toMatch(/\.pp-select-control select \{[\s\S]*appearance: none/);
    expect(phantomCss).toMatch(/\.pp-workbench \.wb-filter-selects \.pp-select-control/);
    expect(phantomCss.indexOf(".pp-workbench .wb-filter-row--stack .runs-search")).toBeGreaterThan(
      phantomCss.indexOf(".pp-workbench .wb-filter-row .runs-search {"),
    );
    expect(phantomCss).toMatch(
      /\.pp-workbench \.wb-filter-row--stack \.runs-search \{[\s\S]*flex: 0 0 auto;[\s\S]*height: 30px;/,
    );
    expect(phantomCss).toMatch(/@media \(max-width: 900px\)[\s\S]*\.pp-workbench \.wb-pane-grid/);
    expect(phantomCss).toMatch(/\.pp-workbench \.wb-file-row\.is-selected[\s\S]*var\(--accent\)/);
  });

  const mockTreeGeometry = (treeHeight: number, sideClipBottom?: number) => {
    const rect = (top: number, bottom: number): DOMRect =>
      ({ top, bottom, left: 0, right: 400, width: 400, height: bottom - top, x: 0, y: top, toJSON: () => ({}) }) as DOMRect;
    const originalComputedStyle = window.getComputedStyle.bind(window);
    vi.spyOn(window, "getComputedStyle").mockImplementation((el: Element) => {
      const style = originalComputedStyle(el);
      return new Proxy(style, {
        get(target, prop) {
          if (prop === "overflowY") {
            if ((el as HTMLElement).classList.contains("wb-side-pane")) return "hidden";
            if ((el as HTMLElement).classList.contains("wb-tree")) return "auto";
          }
          const value = Reflect.get(target, prop);
          return typeof value === "function" ? value.bind(target) : value;
        },
      });
    });
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this.classList.contains("wb-tree")) return rect(100, 100 + treeHeight);
      if (this.classList.contains("wb-side-pane")) return rect(80, sideClipBottom ?? 100 + treeHeight + 12);
      if (this.dataset.filePath) {
        const tree = document.querySelector(".wb-tree") as HTMLElement | null;
        const st = tree?.scrollTop ?? 0;
        return rect(230 - st, 264 - st);
      }
      return rect(0, 1000);
    });
  };

  it("restores a deeply nested initial file inside the effective clipped tree viewport", async () => {
    vi.spyOn(wails, "workbenchFiles").mockImplementation(async (pid, path = "") => {
      if (path === "a") {
        return { projectId: pid, path, entries: [{ name: "b", path: "a/b", isDir: true, sizeBytes: 0, modTime: 100 }] };
      }
      if (path === "a/b") {
        return { projectId: pid, path, entries: [{ name: "deep.txt", path: "a/b/deep.txt", isDir: false, sizeBytes: 20, modTime: 100 }] };
      }
      if (path === "") {
        return { projectId: pid, path, entries: [{ name: "a", path: "a", isDir: true, sizeBytes: 0, modTime: 100 }] };
      }
      return { projectId: pid, path, entries: [] };
    });
    vi.spyOn(wails, "workbenchFilePreview").mockResolvedValue({
      projectId: "ws_1", path: "a/b/deep.txt", name: "deep.txt", sizeBytes: 20,
      modTime: 100, kind: "text", content: "deep preview",
    });
    // The side pane clips 10px above the tree's own bottom edge.
    mockTreeGeometry(120, 190);

    const { container } = render(
      <WorkbenchPanel
        request={{
          projectId: "ws_1",
          projectName: "Acme",
          section: "files",
          origin: { kind: "project", label: "Project files · Acme", filePath: "a/b/deep.txt" },
        }}
        onClose={vi.fn()}
        onOpenTask={vi.fn()}
        onOpenRun={vi.fn()}
      />,
    );
    expect(await screen.findByText("deep preview")).toBeTruthy();
    await waitFor(() => expect(wails.workbenchFiles).toHaveBeenCalledWith("ws_1", "a/b"));
    const tree = container.querySelector(".wb-tree") as HTMLElement;
    const row = screen.getByRole("button", { name: /deep\.txt/ });
    await waitFor(() => expect(tree.scrollTop).toBeGreaterThan(0));
    const rowRect = row.getBoundingClientRect();
    expect(rowRect.top).toBeGreaterThanOrEqual(100 + 4);
    expect(rowRect.bottom).toBeLessThanOrEqual(190 - 4 + 0.01);
    expect(tree.scrollTop).toBe(78);
    expect(row.className).toContain("is-selected");
    expect(window.scrollY).toBe(0);
  });

  it.each([
    { label: "900px", height: 155 },
    { label: "760px", height: 137 },
    { label: "520px", height: 122 },
  ])("keeps the selected row fully inside the effective tree viewport at $label", async ({ height }) => {
    vi.spyOn(wails, "workbenchFiles").mockResolvedValue({
      projectId: "ws_1",
      path: "",
      entries: [{ name: "last.txt", path: "last.txt", isDir: false, sizeBytes: 20, modTime: 100 }],
    });
    vi.spyOn(wails, "workbenchFilePreview").mockResolvedValue({
      projectId: "ws_1", path: "last.txt", name: "last.txt", sizeBytes: 20,
      modTime: 100, kind: "text", content: "last preview",
    });
    mockTreeGeometry(height);

    const { container } = render(
      <WorkbenchPanel
        request={{
          projectId: "ws_1", projectName: "Acme", section: "files",
          origin: { kind: "project", label: "Project files · Acme" },
        }}
        onClose={vi.fn()}
        onOpenTask={vi.fn()}
        onOpenRun={vi.fn()}
      />,
    );
    const row = await screen.findByRole("button", { name: /last\.txt/ });
    fireEvent.click(row);
    const tree = container.querySelector(".wb-tree") as HTMLElement;
    await waitFor(() => expect(tree.scrollTop).toBeGreaterThan(0));
    const r = row.getBoundingClientRect();
    const effectiveTop = 100;
    const effectiveBottom = 100 + height;
    expect(r.top).toBeGreaterThanOrEqual(effectiveTop + 4);
    expect(r.bottom).toBeLessThanOrEqual(effectiveBottom - 4 + 0.01);
    expect(window.scrollY).toBe(0);
  });

  it("scrolls the final file into view and preserves user scrolling during unrelated folder expansion", async () => {
    vi.spyOn(wails, "workbenchFiles").mockImplementation(async (pid, path = "") => {
      if (path === "alpha") {
        return {
          projectId: pid, path,
          entries: [
            { name: "mid.txt", path: "alpha/mid.txt", isDir: false, sizeBytes: 8, modTime: 100 },
            { name: "final.txt", path: "alpha/final.txt", isDir: false, sizeBytes: 8, modTime: 100 },
          ],
        };
      }
      if (path === "beta") {
        return { projectId: pid, path, entries: [{ name: "other.txt", path: "beta/other.txt", isDir: false, sizeBytes: 8, modTime: 100 }] };
      }
      return {
        projectId: pid, path,
        entries: [
          { name: "alpha", path: "alpha", isDir: true, sizeBytes: 0, modTime: 100 },
          { name: "beta", path: "beta", isDir: true, sizeBytes: 0, modTime: 100 },
        ],
      };
    });
    vi.spyOn(wails, "workbenchFilePreview").mockImplementation(async (_pid, path) => ({
      projectId: "ws_1", path, name: path.split("/").pop() || path, sizeBytes: 8, modTime: 100,
      kind: "text", content: `preview ${path}`,
    }));
    mockTreeGeometry(120, 190);

    const { container } = render(
      <WorkbenchPanel
        request={{
          projectId: "ws_1", projectName: "Acme", section: "files",
          origin: { kind: "project", label: "Project files · Acme" },
        }}
        onClose={vi.fn()}
        onOpenTask={vi.fn()}
        onOpenRun={vi.fn()}
      />,
    );
    await screen.findByText("alpha");
    fireEvent.click(screen.getByRole("button", { name: /alpha/ }));
    const finalRow = await screen.findByRole("button", { name: /final\.txt/ });
    fireEvent.click(finalRow);
    const tree = container.querySelector(".wb-tree") as HTMLElement;
    await waitFor(() => expect(tree.scrollTop).toBeGreaterThan(0));
    const scrolled = tree.scrollTop;
    const afterSelect = finalRow.getBoundingClientRect();
    expect(afterSelect.top).toBeGreaterThanOrEqual(104);
    expect(afterSelect.bottom).toBeLessThanOrEqual(190 - 4 + 0.01);

    // Simulate user scrolling upward, then expanding an unrelated folder:
    // selection has not changed, so the view must not jump back.
    tree.scrollTop = 0;
    fireEvent.click(screen.getByRole("button", { name: /beta/ }));
    await screen.findByText("other.txt");
    expect(tree.scrollTop).toBe(0);
    expect(scrolled).toBeGreaterThan(0);
  });

  it("keeps visited pane state across tabs and resets for a different project request", async () => {
    vi.spyOn(wails, "workbenchFiles").mockImplementation(async (pid, path = "") => {
      if (path === "docs") {
        return {
          projectId: pid,
          path,
          entries: [
            { name: "readme.md", path: "docs/readme.md", isDir: false, sizeBytes: 8, modTime: 100 },
          ],
        };
      }
      return {
        projectId: pid,
        path,
        entries:
          pid === "ws_2"
            ? [{ name: "other.txt", path: "other.txt", isDir: false, sizeBytes: 5, modTime: 100 }]
            : [{ name: "notes.txt", path: "notes.txt", isDir: false, sizeBytes: 12, modTime: 100 }, rootEntries[0]],
      };
    });
    vi.spyOn(wails, "workbenchFilePreview").mockImplementation(async (_pid, path) => ({
      projectId: "ws_1", path, name: path.split("/").pop() || path, sizeBytes: 12, modTime: 100,
      kind: "text", content: `content of ${path}`,
    }));
    vi.spyOn(wails, "workbenchTasks").mockResolvedValue([
      { id: "t1", tool: "port_scan", status: "completed", createdAt: 100 },
    ]);
    const taskCtx: WorkbenchTaskContext = {
      id: "t1", tool: "port_scan", status: "completed", createdAt: 100,
      projectId: "ws_1", params: { targets: "127.0.0.1" },
    };
    vi.spyOn(wails, "workbenchTask").mockResolvedValue(taskCtx);
    vi.spyOn(wails, "workbenchTaskLogs").mockResolvedValue([
      { seq: 1, ts: 10, level: "info", msg: "scan started" },
    ]);
    const artifacts: WorkbenchArtifact[] = [
      {
        id: "f_1", taskId: "t1", name: "output.txt", path: "Results/output.txt", kind: "text",
        sizeBytes: 20, createdAt: 100, projectId: "ws_1", tool: "port_scan",
        taskStatus: "completed", readable: true,
      },
    ];
    vi.spyOn(wails, "workbenchArtifacts").mockResolvedValue(artifacts);
    vi.spyOn(wails, "workbenchArtifactPreview").mockResolvedValue({
      projectId: "ws_1", path: "Results/output.txt", name: "output.txt", sizeBytes: 20,
      modTime: 100, kind: "text", content: "artifact output\n",
    });
    vi.spyOn(wails, "projectReports").mockResolvedValue([]);
    vi.spyOn(wails, "findingsList").mockResolvedValue([]);

    const request: WorkbenchRequest = {
      projectId: "ws_1",
      projectName: "Acme",
      section: "files",
      origin: { kind: "task", label: "Task t_task · port_scan", taskId: "t_task" },
    };
    const { container, rerender } = render(
      <WorkbenchPanel request={request} onClose={vi.fn()} onOpenTask={vi.fn()} onOpenRun={vi.fn()} />,
    );
    expect(screen.getByText("From task")).toBeTruthy();
    await screen.findByText("notes.txt");
    fireEvent.click(screen.getByRole("button", { name: /docs/ }));
    fireEvent.click(await screen.findByRole("button", { name: /readme\.md/ }));
    expect(await screen.findByText("content of docs/readme.md")).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Output" }));
    expect(await screen.findByText("scan started")).toBeTruthy();
    expect(screen.getByLabelText("Filter project tasks by status")).toBeTruthy();
    expect(screen.getByLabelText("Filter task logs by level")).toBeTruthy();
    expect(container.querySelectorAll(".pp-workbench .pp-select-control select").length).toBe(2);
    const taskSearch = screen.getByLabelText("Search project tasks");
    fireEvent.change(taskSearch, { target: { value: "port" } });

    fireEvent.click(screen.getByRole("tab", { name: "Artifacts" }));
    expect(await screen.findByText("artifact output")).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Files" }));
    expect(screen.getByText("content of docs/readme.md")).toBeTruthy();
    expect(screen.getByRole("button", { name: /readme\.md/ }).className).toContain("is-selected");
    expect(container.querySelectorAll(".wb-panel")).toHaveLength(3);

    fireEvent.click(screen.getByRole("tab", { name: "Output" }));
    expect((screen.getByLabelText("Search project tasks") as HTMLInputElement).value).toBe("port");

    rerender(
      <WorkbenchPanel
        request={{
          projectId: "ws_2",
          projectName: "Other",
          section: "files",
          origin: { kind: "project", label: "Project files · Other" },
          nonce: 2,
        }}
        onClose={vi.fn()}
        onOpenTask={vi.fn()}
        onOpenRun={vi.fn()}
      />,
    );
    expect(await screen.findByText("other.txt")).toBeTruthy();
    expect(wails.workbenchFiles).toHaveBeenCalledWith("ws_2", "");
    expect(screen.queryByText("content of docs/readme.md")).toBeNull();
    expect(screen.getByText("Project files · Other")).toBeTruthy();
  });
});

describe("Stage D.3 Workbench context restoration", () => {
  const baseAppMocks = () => {
    vi.spyOn(wails, "workspaceList").mockResolvedValue([project]);
    vi.spyOn(wails, "conversationList").mockResolvedValue([]);
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: "ws_1",
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    vi.spyOn(wails, "projectReports").mockResolvedValue([]);
    vi.spyOn(wails, "taskList").mockResolvedValue([]);
    vi.spyOn(wails, "providerGet").mockResolvedValue(null);
    vi.spyOn(wails, "toolList").mockResolvedValue([]);
    vi.spyOn(wails, "toolAvailabilityAll").mockResolvedValue([]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([]);
    vi.spyOn(wails, "workbenchFiles").mockResolvedValue({ projectId: "ws_1", path: "", entries: [] });
    vi.spyOn(wails, "workbenchTasks").mockResolvedValue([
      { id: "t_task", tool: "port_scan", status: "completed", createdAt: 100 },
    ]);
    vi.spyOn(wails, "workbenchTask").mockResolvedValue({
      id: "t_task", tool: "port_scan", status: "completed", createdAt: 100,
      projectId: "ws_1", params: {},
    });
    vi.spyOn(wails, "workbenchTaskLogs").mockResolvedValue([]);
  };

  beforeEach(() => {
    vi.restoreAllMocks();
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [], providerConfigured: null, providerStatus: null });
    useTaskStore.setState({ tasks: {}, order: [], unread: {} });
    useRunStore.setState({ byId: {}, eventsByRun: {}, updateRevision: 0, agentRevision: 0 });
    localStorage.clear();
  });

  it("restores the originating Task drawer on Workbench Return", async () => {
    baseAppMocks();
    const conv = { id: "c1", title: "Acme chat", createdAt: 1, updatedAt: 2, workspaceId: "ws_1" };
    vi.spyOn(wails, "conversationList").mockResolvedValue([conv]);
    vi.spyOn(wails, "conversationGet").mockResolvedValue({ ...conv, messages: [] });
    useChatStore.setState({
      activeConvId: "c1",
      conversations: [conv],
      providerConfigured: null,
      providerStatus: null,
    });
    vi.spyOn(wails, "taskList").mockResolvedValue([sampleTask]);
    vi.spyOn(wails, "taskGet").mockResolvedValue(sampleTask);
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([]);

    render(<App />);
    const openDetails = await screen.findByRole("button", { name: "Open Port Scan details" });
    fireEvent.click(openDetails);
    const drawer = await screen.findByRole("dialog", { name: "Task detail port_scan" });
    expect(drawer).toBeTruthy();

    fireEvent.click(within(drawer).getByRole("button", { name: "Workbench" }));
    const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
    expect(within(wb).getByText("From task")).toBeTruthy();
    expect(within(wb).getByText(/Task t_task · port_scan/)).toBeTruthy();

    fireEvent.click(within(wb).getByRole("button", { name: /Return/ }));
    await waitFor(() =>
      expect(screen.queryByRole("region", { name: "Contextual Workbench" })).toBeNull(),
    );
    expect(await screen.findByRole("dialog", { name: "Task detail port_scan" })).toBeTruthy();
  });

  it("returns to the selected Operations Run after Workbench closes", async () => {
    baseAppMocks();
    const run: AgentRun = {
      id: "run_1", projectId: "ws_1", trigger: "playbook", status: "completed",
      pendingGateCount: 0, createdAt: 100, startedAt: 100, finishedAt: 110, outcomeJson: "{}",
    };
    const summary: RunSummary = {
      id: "run_1", projectId: "ws_1", trigger: "playbook", status: "completed",
      pendingGateCount: 0, createdAt: 100, startedAt: 100, finishedAt: 110,
      projectName: "Acme", taskCount: 1, activeTaskCount: 0, agentCount: 0, activeAgentCount: 0,
    };
    const detail: RunDetailView = {
      run, projectName: "Acme", events: [], tasks: [], agents: [], gates: [], children: [],
      taskCount: 1, activeTaskCount: 0, agentCount: 0, activeAgentCount: 0,
    };
    vi.spyOn(wails, "runSearch").mockResolvedValue([summary]);
    vi.spyOn(wails, "runDetail").mockResolvedValue(detail);

    const { container } = render(<App />);
    await waitFor(() => expect(container.querySelector(".compositor-rail")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Operations" }));
    expect(await screen.findByText("run_1")).toBeTruthy();
    const wbButton = await screen.findByRole("button", { name: "Workbench" });
    fireEvent.click(wbButton);
    const wb = await screen.findByRole("region", { name: "Contextual Workbench" });
    expect(within(wb).getByText("From run")).toBeTruthy();
    expect(within(wb).getByText("Run run_1")).toBeTruthy();
    expect(wails.workbenchTasks).toHaveBeenCalledWith("ws_1", 200);

    fireEvent.click(within(wb).getByRole("button", { name: /Return/ }));
    await waitFor(() =>
      expect(screen.queryByRole("region", { name: "Contextual Workbench" })).toBeNull(),
    );
    expect(screen.getByRole("heading", { name: "run_1" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Workbench" })).toBeTruthy();
  });
});
