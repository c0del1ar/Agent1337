import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { act, render, screen, fireEvent, waitFor } from "@testing-library/react";
import { EmptyState } from "../components/chat/EmptyState";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import { notifyProjectsChanged } from "../lib/projectEvents";
import type { WorkspaceEntry } from "../lib/wails";

describe("EmptyState: Tactical Mission Launcher (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §4)", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
  });

  it("renders new mission title, tactical badge, and posture bar", () => {
    render(React.createElement(EmptyState));

    expect(screen.getByText("New Mission")).toBeTruthy();
    expect(screen.getByText(/AGENT1337 · Tactical Investigation Compositor/)).toBeTruthy();
    expect(screen.getByText("Neutral toolkit")).toBeTruthy();
    expect(screen.getByText("Audit trail ready")).toBeTruthy();
  });

  it("shows enforced scope posture only when the backend reports it", async () => {
    vi.spyOn(wails, "bugHuntingStatus").mockResolvedValue({
      enabled: true,
      scopeLoaded: true,
      guardActive: true,
    });
    render(React.createElement(EmptyState));
    await waitFor(() => expect(screen.getByText("Scope enforced")).toBeTruthy());
    expect(screen.getByText(/strict scope containment/)).toBeTruthy();
  });

  it("shows needs-scope posture in Bug Hunting mode without loaded scope", async () => {
    vi.spyOn(wails, "bugHuntingStatus").mockResolvedValue({
      enabled: true,
      scopeLoaded: false,
      guardActive: false,
    });
    render(React.createElement(EmptyState));
    await waitFor(() => expect(screen.getByText("Scope: load Authorized Scope")).toBeTruthy());
  });

  it("provides target scope input", () => {
    render(React.createElement(EmptyState));

    const targetInput = screen.getByLabelText("Assessment Target") as HTMLInputElement;
    expect(targetInput).toBeTruthy();
    expect(targetInput.value).toBe("127.0.0.1/32");

    fireEvent.change(targetInput, { target: { value: "192.168.1.0/24" } });
    expect(targetInput.value).toBe("192.168.1.0/24");
  });

  it("prepares a mission prompt when Use prompt is clicked", () => {
    render(React.createElement(EmptyState));

    const targetInput = screen.getByLabelText("Assessment Target") as HTMLInputElement;
    fireEvent.change(targetInput, { target: { value: "api.corp.internal" } });

    const usePromptBtn = screen.getByTitle("Prepare the surface scan prompt in the composer");
    fireEvent.click(usePromptBtn);

    expect(useChatStore.getState().composerText).toContain("api.corp.internal");
    expect(useChatStore.getState().composerText).toContain("surface discovery");
  });

  it("formats workflow preset prompt using current target input", () => {
    render(React.createElement(EmptyState));

    const targetInput = screen.getByLabelText("Assessment Target") as HTMLInputElement;
    fireEvent.change(targetInput, { target: { value: "10.0.5.0/24" } });

    const topPortsChip = screen.getByTitle("Use preset: Top 20 Ports");
    fireEvent.click(topPortsChip);

    expect(useChatStore.getState().composerText).toContain("10.0.5.0/24");
    expect(useChatStore.getState().composerText).toContain("top 20 ports");
  });
});

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((res) => {
    resolve = res;
  });
  return { promise, resolve };
}

const projectA: WorkspaceEntry = { id: "ws_a", name: "Alpha Project", path: "/w/alpha" };
const projectB: WorkspaceEntry = { id: "ws_b", name: "Beta Project", path: "/w/beta" };

describe("EmptyState standalone project refresh ordering", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [], providerConfigured: true, providerStatus: null });
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
  });

  it("starts the initial standalone workspaceList request and commits its result", async () => {
    const initial = deferred<WorkspaceEntry[]>();
    vi.spyOn(wails, "bugHuntingStatus").mockResolvedValue({
      enabled: false,
      scopeLoaded: false,
      guardActive: false,
    });
    vi.spyOn(wails, "getWorkspaceInfo").mockResolvedValue({ path: "/w", dbSizeBytes: 0 });
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: "",
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    const workspaceList = vi.spyOn(wails, "workspaceList").mockReturnValue(initial.promise);

    render(<EmptyState onCreateProject={vi.fn()} />);
    expect(workspaceList).toHaveBeenCalledTimes(1);

    await act(async () => {
      initial.resolve([projectA]);
      await Promise.resolve();
    });
    expect(await screen.findByText(projectA.name)).toBeTruthy();
  });

  it("does not let an older response overwrite a newer event-triggered response", async () => {
    const first = deferred<WorkspaceEntry[]>();
    const second = deferred<WorkspaceEntry[]>();
    vi.spyOn(wails, "bugHuntingStatus").mockResolvedValue({
      enabled: false,
      scopeLoaded: false,
      guardActive: false,
    });
    vi.spyOn(wails, "getWorkspaceInfo").mockResolvedValue({ path: "/w", dbSizeBytes: 0 });
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: "",
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    const workspaceList = vi
      .spyOn(wails, "workspaceList")
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise);

    render(<EmptyState onCreateProject={vi.fn()} />);
    expect(workspaceList).toHaveBeenCalledTimes(1);

    act(() => notifyProjectsChanged());
    expect(workspaceList).toHaveBeenCalledTimes(2);

    await act(async () => {
      second.resolve([projectB]);
      await Promise.resolve();
    });
    expect(await screen.findByText(projectB.name)).toBeTruthy();

    await act(async () => {
      first.resolve([projectA]);
      await Promise.resolve();
    });
    expect(screen.queryByText(projectA.name)).toBeNull();
    expect(screen.getByText(projectB.name)).toBeTruthy();
  });

  it("invalidates pending requests and removes the event listener on unmount", async () => {
    const pending = deferred<WorkspaceEntry[]>();
    vi.spyOn(wails, "bugHuntingStatus").mockResolvedValue({
      enabled: false,
      scopeLoaded: false,
      guardActive: false,
    });
    vi.spyOn(wails, "getWorkspaceInfo").mockResolvedValue({ path: "/w", dbSizeBytes: 0 });
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: "",
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    const workspaceList = vi.spyOn(wails, "workspaceList").mockReturnValue(pending.promise);
    const addSpy = vi.spyOn(window, "addEventListener");
    const removeSpy = vi.spyOn(window, "removeEventListener");

    const { unmount } = render(<EmptyState onCreateProject={vi.fn()} />);
    expect(workspaceList).toHaveBeenCalledTimes(1);
    const addCall = addSpy.mock.calls.find(([type]) => type === "agent1337:projects-changed");
    expect(addCall).toBeTruthy();

    unmount();
    const removeCall = removeSpy.mock.calls.find(([type]) => type === "agent1337:projects-changed");
    expect(removeCall?.[1]).toBe(addCall?.[1]);

    act(() => notifyProjectsChanged());
    expect(workspaceList).toHaveBeenCalledTimes(1);

    await act(async () => {
      pending.resolve([projectA]);
      await Promise.resolve();
    });
    expect(document.body.textContent).not.toContain(projectA.name);
  });

  it("does not start a standalone fetch or listener in prop-controlled mode", async () => {
    const workspaceList = vi.spyOn(wails, "workspaceList").mockResolvedValue([projectA]);
    const addSpy = vi.spyOn(window, "addEventListener");
    vi.spyOn(wails, "bugHuntingStatus").mockResolvedValue({
      enabled: false,
      scopeLoaded: false,
      guardActive: false,
    });
    vi.spyOn(wails, "getWorkspaceInfo").mockResolvedValue({ path: "/w", dbSizeBytes: 0 });
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: projectA.id,
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });

    render(<EmptyState projects={[projectA]} onCreateProject={vi.fn()} />);
    expect(await screen.findByText(projectA.name)).toBeTruthy();
    expect(workspaceList).not.toHaveBeenCalled();
    expect(addSpy.mock.calls.some(([type]) => type === "agent1337:projects-changed")).toBe(false);

    act(() => notifyProjectsChanged());
    expect(workspaceList).not.toHaveBeenCalled();
  });
});
