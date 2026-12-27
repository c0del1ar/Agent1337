import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { createEvent, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { PlaybookLibrary } from "../components/library/PlaybookLibrary";
import { SettingsPage } from "../components/SettingsPage";
import { useChatStore } from "../stores/chatStore";
import * as wails from "../lib/wails";
import type {
  Playbook,
  PlaybookInspection,
  ToolInfo,
  WorkspaceEntry,
} from "../lib/wails";

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/acme" };

const tools: ToolInfo[] = [
  { name: "tool_a", kind: "scanner", description: "Tool A", params: [] },
  { name: "tool_b", kind: "scanner", description: "Tool B", params: [] },
  { name: "tool_c", kind: "scanner", description: "Tool C", params: [] },
] as unknown as ToolInfo[];

const saved: Playbook = {
  id: "pb_1",
  name: "Saved Flow",
  description: "desc",
  steps: [
    { tool: "tool_a", params: { targets: "10.0.0.0/24" } },
    { tool: "tool_b", params: {} },
  ],
  createdAt: 1700000000,
};

const other: Playbook = {
  id: "pb_2",
  name: "Other Flow",
  description: "other",
  steps: [{ tool: "tool_c", params: { v: 3 } }],
  createdAt: 1700000100,
};

function useTwoPlaybooks() {
  vi.mocked(wails.playbookList).mockResolvedValue([saved, other]);
  vi.mocked(wails.playbookInspect).mockImplementation(async (id) =>
    inspection(id === other.id ? other : saved),
  );
}

function inspection(pb: Playbook): PlaybookInspection {
  return {
    id: pb.id,
    name: pb.name,
    description: pb.description,
    createdAt: pb.createdAt,
    steps: pb.steps.map((s, i) => ({
      step: i + 1,
      tool: s.tool,
      params: s.params ?? {},
      fields: [],
      availability: { name: s.tool, available: true, binaries: [], requiresPrivilege: false, requirements: [] },
    })),
    inputs: [],
    dependencies: [],
    valid: true,
    available: true,
    ready: true,
    errors: [],
  };
}

beforeEach(() => {
  vi.restoreAllMocks();
  useChatStore.getState().reset();
  useChatStore.setState({
    conversations: [{ id: "c1", title: "Acme chat", createdAt: 1, updatedAt: 2, workspaceId: "ws_1" }],
  });
  vi.spyOn(wails, "toolList").mockResolvedValue(tools);
  vi.spyOn(wails, "playbookList").mockResolvedValue([saved]);
  vi.spyOn(wails, "playbookInspect").mockImplementation(async () => inspection(saved));
  vi.spyOn(wails, "playbookValidate").mockImplementation(async (pb) => inspection(pb));
  vi.spyOn(wails, "playbookSave").mockImplementation(async (pb) => ({
    ...pb,
    id: pb.id || "pb_new",
    createdAt: pb.createdAt || 1,
  }));
  vi.spyOn(wails, "playbookRun").mockResolvedValue({
    playbookId: "pb_1",
    projectId: "ws_1",
    convId: "",
    runId: "run_1",
    steps: 2,
  });
  vi.spyOn(wails, "playbookDelete").mockResolvedValue(undefined);
});

describe("P0.7 canonical Library Playbook editor", () => {
  it("edits saved playbooks structurally with Graph/Fields, JSON params, reorder, save, and run", async () => {
    const { container } = render(
      <PlaybookLibrary projects={[project]} onOpenRun={vi.fn()} />,
    );
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Saved Flow"));

    // Saved playbooks are no longer read-only: tool select and structural controls exist.
    expect(screen.getByLabelText("Step 1 tool")).toBeTruthy();
    expect(screen.getByRole("button", { name: "+ Add step" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Advanced editor" })).toBeNull();

    // Shared PlaybookGraph is available and can add steps from the palette.
    fireEvent.click(screen.getByRole("tab", { name: "Graph" }));
    expect(screen.getByTestId("playbook-graph")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "tool_c" }));
    fireEvent.click(screen.getByRole("tab", { name: "Fields" }));
    expect(screen.getByText("Workflow (3 steps)")).toBeTruthy();

    // Reorder steps in Fields view.
    fireEvent.click(screen.getByRole("button", { name: "Move step 2 up" }));
    const selects = screen.getAllByLabelText(/Step \d tool/) as HTMLSelectElement[];
    expect(selects.map((s) => s.value)).toEqual(["tool_b", "tool_a", "tool_c"]);
    expect(screen.getByText("unsaved changes")).toBeTruthy();

    // Invalid raw JSON blocks save with inline feedback.
    const jsonBox = screen.getByLabelText("Step 2 parameters JSON") as HTMLTextAreaElement;
    fireEvent.change(jsonBox, { target: { value: "{bad json" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/parameters are not valid JSON/);
    expect(wails.playbookSave).not.toHaveBeenCalled();

    // Valid JSON edits persist through playbookSave and run still uses project context.
    fireEvent.change(jsonBox, { target: { value: '{"targets":"127.0.0.1/30"}' } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(wails.playbookSave).toHaveBeenCalled());
    const savedArg = vi.mocked(wails.playbookSave).mock.calls.at(-1)![0];
    expect(savedArg.steps.map((s) => s.tool)).toEqual(["tool_b", "tool_a", "tool_c"]);
    expect(savedArg.steps[1].params?.targets).toBe("127.0.0.1/30");

    fireEvent.click(screen.getByRole("button", { name: "Run playbook" }));
    await waitFor(() => expect(wails.playbookRun).toHaveBeenCalledWith("pb_1", "ws_1", ""));
  });

  it("removes a saved step and keeps at least structural editing in Graph view", async () => {
    render(<PlaybookLibrary projects={[project]} onOpenRun={vi.fn()} />);
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Saved Flow"));
    fireEvent.click(screen.getByRole("button", { name: "Remove step 2" }));
    expect(screen.getByText("Workflow (1 step)")).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: "Graph" }));
    fireEvent.click(screen.getByRole("button", { name: "tool_b" }));
    fireEvent.click(screen.getByRole("tab", { name: "Fields" }));
    expect(screen.getByText("Workflow (2 steps)")).toBeTruthy();
  });

  it("removes the Settings Playbooks tab and redirects legacy deep links to Library", async () => {
    const onOpenLibraryPlaybooks = vi.fn();
    vi.spyOn(wails, "providerGet").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    const { rerender } = render(
      <SettingsPage
        open
        theme="dark"
        nativeBypass={false}
        showThinking
        smartAgent={false}
        onClose={vi.fn()}
        onToggleTheme={vi.fn()}
        onToggleNativeBypass={vi.fn()}
        onToggleShowThinking={vi.fn()}
        onToggleSmartAgent={vi.fn()}
      />,
    );
    expect(screen.queryByRole("button", { name: /^Playbooks$/ })).toBeNull();
    expect(screen.queryByText("Pre-scripted multi-turn agent execution workflows.")).toBeNull();

    rerender(
      <SettingsPage
        open
        theme="dark"
        nativeBypass={false}
        showThinking
        smartAgent={false}
        initialTab={"playbooks" as unknown as never}
        onOpenLibraryPlaybooks={onOpenLibraryPlaybooks}
        onClose={vi.fn()}
        onToggleTheme={vi.fn()}
        onToggleNativeBypass={vi.fn()}
        onToggleShowThinking={vi.fn()}
        onToggleSmartAgent={vi.fn()}
      />,
    );
    await waitFor(() => expect(onOpenLibraryPlaybooks).toHaveBeenCalled());
    expect(screen.getByRole("button", { name: /Basic Settings/i }).classList.contains("is-active")).toBe(true);
  });
});


describe("R-09 Playbook unsaved edit protection", () => {
  it("prompts before replacing a dirty structured draft and cancel preserves it", async () => {
    useTwoPlaybooks();
    render(<PlaybookLibrary projects={[project]} onOpenRun={vi.fn()} />);
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Saved Flow"));
    fireEvent.change(screen.getByLabelText("Playbook name"), { target: { value: "Unsaved Name" } });
    expect(screen.getByText("unsaved changes")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /Other Flow/ }));
    expect(await screen.findByRole("alertdialog", { name: "Discard unsaved playbook changes" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alertdialog", { name: "Discard unsaved playbook changes" })).toBeNull();
    expect(screen.getByLabelText("Playbook name")).toHaveValue("Unsaved Name");

    fireEvent.click(screen.getByRole("button", { name: /Other Flow/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Discard changes" }));
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Other Flow"));
    expect(screen.queryByText("unsaved changes")).toBeNull();
  });

  it("treats invalid raw JSON edits as dirty and preserves them on cancel", async () => {
    useTwoPlaybooks();
    const { container } = render(<PlaybookLibrary projects={[project]} onOpenRun={vi.fn()} />);
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Saved Flow"));
    fireEvent.click(screen.getByRole("tab", { name: "Graph" }));
    const nodeTools = container.querySelectorAll<HTMLButtonElement>(".pb-node-tool");
    fireEvent.click(nodeTools[0]);
    const params = screen.getByLabelText(/^Parameters \(JSON/) as HTMLTextAreaElement;
    fireEvent.change(params, { target: { value: "{invalid-json" } });
    // Structured draft is unchanged, but raw JSON dirty state must still warn.
    expect(screen.getByText("unsaved changes")).toBeTruthy();
    expect(screen.getByRole("alert")).toHaveTextContent(/not valid JSON/);

    fireEvent.click(screen.getByRole("button", { name: /Other Flow/ }));
    expect(await screen.findByRole("alertdialog", { name: "Discard unsaved playbook changes" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByLabelText(/^Parameters \(JSON/)).toHaveValue("{invalid-json");

    fireEvent.click(screen.getByRole("button", { name: /Other Flow/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Discard changes" }));
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Other Flow"));
  });

  it("warns before a dirty draft is replaced by New, while cancel preserves the draft", async () => {
    render(<PlaybookLibrary projects={[project]} onOpenRun={vi.fn()} />);
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Saved Flow"));
    fireEvent.change(screen.getByLabelText("Playbook name"), { target: { value: "Dirty Draft" } });

    fireEvent.click(screen.getByRole("button", { name: /\+ New playbook/ }));
    expect(await screen.findByRole("alertdialog", { name: "Discard unsaved playbook changes" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByLabelText("Playbook name")).toHaveValue("Dirty Draft");

    fireEvent.click(screen.getByRole("button", { name: /\+ New playbook/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Discard changes" }));
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue(""));
    expect(screen.getByText("New playbook")).toBeTruthy();
  });

  it("round-trips raw graph params to Fields and preserves each step's raw text through graph reorder", async () => {
    render(<PlaybookLibrary projects={[project]} onOpenRun={vi.fn()} />);
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Saved Flow"));
    fireEvent.click(screen.getByRole("tab", { name: "Graph" }));
    const canvas = document.querySelector(".pb-graph-canvas") as HTMLElement;
    vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue({
      left: 0,
      top: 0,
      right: 1000,
      bottom: 400,
      width: 1000,
      height: 400,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    } as DOMRect);

    const nodes = () => document.querySelectorAll<HTMLButtonElement>(".pb-node-tool");
    fireEvent.click(nodes()[0]);
    const params1 = screen.getByLabelText(/^Parameters \(JSON/) as HTMLTextAreaElement;
    fireEvent.change(params1, { target: { value: '{"v":1}' } });
    fireEvent.click(nodes()[1]);
    const params2 = screen.getByLabelText(/^Parameters \(JSON/) as HTMLTextAreaElement;
    fireEvent.change(params2, { target: { value: '{"v":2}' } });

    // Graph -> Fields round trip preserves raw parameter text.
    fireEvent.click(screen.getByRole("tab", { name: "Fields" }));
    expect((screen.getByLabelText("Step 1 parameters JSON") as HTMLTextAreaElement).value).toBe('{"v":1}');
    expect((screen.getByLabelText("Step 2 parameters JSON") as HTMLTextAreaElement).value).toBe('{"v":2}');
    fireEvent.click(screen.getByRole("tab", { name: "Graph" }));
    const canvas2 = document.querySelector(".pb-graph-canvas") as HTMLElement;
    vi.spyOn(canvas2, "getBoundingClientRect").mockReturnValue({
      left: 0,
      top: 0,
      right: 1000,
      bottom: 400,
      width: 1000,
      height: 400,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    } as DOMRect);

    // Drag node 0 after node 1 (centers: node0 x=88, node1 x=336).
    const nodeEls = document.querySelectorAll<HTMLElement>(".pb-node");
    const firePointer = (
      el: Element,
      type: "pointerDown" | "pointerMove" | "pointerUp",
      x: number,
      y: number,
    ) => {
      const ev = createEvent[type](el, { bubbles: true, clientX: x, clientY: y });
      Object.defineProperty(ev, "clientX", { value: x });
      Object.defineProperty(ev, "clientY", { value: y });
      fireEvent(el, ev);
    };
    firePointer(nodeEls[0], "pointerDown", 30, 10);
    firePointer(canvas2, "pointerMove", 350, 32);
    firePointer(canvas2, "pointerUp", 350, 32);

    fireEvent.click(screen.getByRole("tab", { name: "Fields" }));
    const selects = screen.getAllByLabelText(/Step \d tool/) as HTMLSelectElement[];
    expect(selects.map((s) => s.value)).toEqual(["tool_b", "tool_a"]);
    expect((screen.getByLabelText("Step 1 parameters JSON") as HTMLTextAreaElement).value).toBe('{"v":2}');
    expect((screen.getByLabelText("Step 2 parameters JSON") as HTMLTextAreaElement).value).toBe('{"v":1}');

    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(wails.playbookSave).toHaveBeenCalled());
    const savedArg = vi.mocked(wails.playbookSave).mock.calls.at(-1)![0];
    expect(savedArg.steps.map((s) => s.tool)).toEqual(["tool_b", "tool_a"]);
    expect(savedArg.steps[0].params).toEqual({ v: 2 });
    expect(savedArg.steps[1].params).toEqual({ v: 1 });
  });
});
