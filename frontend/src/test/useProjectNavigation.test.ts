import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, renderHook, waitFor } from "@testing-library/react";
import { useProjectNavigation } from "../app/projects/useProjectNavigation";
import { notifyProjectsChanged } from "../lib/projectEvents";
import * as wails from "../lib/wails";
import type { WorkspaceEntry } from "../lib/wails";

const projectA: WorkspaceEntry = { id: "ws_a", name: "Alpha", path: "/w/alpha" };
const projectB: WorkspaceEntry = { id: "ws_b", name: "Beta", path: "/w/beta" };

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

function makeDeps(overrides: Partial<Parameters<typeof useProjectNavigation>[0]> = {}) {
  const deps = {
    triggerCanvasSwitch: vi.fn(),
    ensureChatSurface: vi.fn(),
    activeConvId: null as string | null,
    conversations: [],
    pendingWorkspaceId: null as string | null,
    onRequestCreateProject: vi.fn(),
    onProjectRegistryCommitted: vi.fn(),
    ...overrides,
  };
  return deps;
}

beforeEach(() => {
  vi.restoreAllMocks();
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("useProjectNavigation — registry ownership and synchronization", () => {
  it("loads the initial project registry", async () => {
    const workspaceList = vi.spyOn(wails, "workspaceList").mockResolvedValue([projectA]);
    const deps = makeDeps();
    const { result } = renderHook(() => useProjectNavigation(deps));

    await waitFor(() => expect(result.current.projects).toEqual([projectA]));
    expect(workspaceList).toHaveBeenCalledTimes(1);
    expect(result.current.projectsRef.current).toEqual([projectA]);
    expect(deps.triggerCanvasSwitch).not.toHaveBeenCalled();
  });

  it("refreshes on PROJECTS_CHANGED_EVENT", async () => {
    const workspaceList = vi
      .spyOn(wails, "workspaceList")
      .mockResolvedValueOnce([projectA])
      .mockResolvedValueOnce([projectA, projectB]);
    const deps = makeDeps();
    const { result } = renderHook(() => useProjectNavigation(deps));
    await waitFor(() => expect(result.current.projects).toEqual([projectA]));

    act(() => notifyProjectsChanged());

    await waitFor(() => expect(result.current.projects).toEqual([projectA, projectB]));
    expect(workspaceList).toHaveBeenCalledTimes(2);
  });

  it("removes its event listener and invalidates the reload sequence on unmount", async () => {
    const pending = deferred<WorkspaceEntry[]>();
    vi.spyOn(wails, "workspaceList").mockReturnValueOnce(pending.promise);
    const addSpy = vi.spyOn(window, "addEventListener");
    const removeSpy = vi.spyOn(window, "removeEventListener");
    const deps = makeDeps();
    const { unmount } = renderHook(() => useProjectNavigation(deps));

    const addCall = addSpy.mock.calls.find(([type]) => type === "agent1337:projects-changed");
    expect(addCall).toBeTruthy();
    unmount();
    const removeCall = removeSpy.mock.calls.find(([type]) => type === "agent1337:projects-changed");
    expect(removeCall).toBeTruthy();
    expect(removeCall?.[1]).toBe(addCall?.[1]);

    await act(async () => {
      pending.resolve([projectA]);
      await Promise.resolve();
    });
    // The invalidated response must not commit after unmount.
    expect(deps.onProjectRegistryCommitted).not.toHaveBeenCalled();
  });

  it("keeps only the latest overlapping reload result", async () => {
    const reloads: Deferred<WorkspaceEntry[]>[] = [];
    const initial = deferred<WorkspaceEntry[]>();
    vi.spyOn(wails, "workspaceList")
      .mockReturnValueOnce(initial.promise)
      .mockImplementationOnce(() => {
        const d = deferred<WorkspaceEntry[]>();
        reloads.push(d);
        return d.promise;
      })
      .mockImplementationOnce(() => {
        const d = deferred<WorkspaceEntry[]>();
        reloads.push(d);
        return d.promise;
      });
    const deps = makeDeps();
    const { result } = renderHook(() => useProjectNavigation(deps));
    await act(async () => {
      initial.resolve([projectA]);
      await Promise.resolve();
    });

    act(() => notifyProjectsChanged());
    act(() => notifyProjectsChanged());
    expect(reloads).toHaveLength(2);

    await act(async () => {
      reloads[1].resolve([projectB]);
      await Promise.resolve();
    });
    await waitFor(() => expect(result.current.projects).toEqual([projectB]));

    await act(async () => {
      reloads[0].resolve([projectA]);
      await Promise.resolve();
    });
    expect(result.current.projects).toEqual([projectB]);
    expect(result.current.projectsRef.current).toEqual([projectB]);
  });

  it("does not let an older reload overwrite a newer committed registry write", async () => {
    const pendingReload = deferred<WorkspaceEntry[]>();
    vi.spyOn(wails, "workspaceList")
      .mockResolvedValueOnce([projectA])
      .mockReturnValueOnce(pendingReload.promise);
    const deps = makeDeps();
    const { result } = renderHook(() => useProjectNavigation(deps));
    await waitFor(() => expect(result.current.projects).toEqual([projectA]));

    act(() => notifyProjectsChanged());
    act(() => result.current.commitProjects([projectB]));

    await act(async () => {
      pendingReload.resolve([projectA]);
      await Promise.resolve();
    });
    expect(result.current.projects).toEqual([projectB]);
    expect(result.current.projectsRef.current).toEqual([projectB]);
  });

  it("commits and reloads before opening the project workspace on project creation", async () => {
    const pendingReload = deferred<WorkspaceEntry[]>();
    vi.spyOn(wails, "workspaceList")
      .mockResolvedValueOnce([projectA])
      .mockReturnValueOnce(pendingReload.promise);
    const deps = makeDeps();
    const { result } = renderHook(() => useProjectNavigation(deps));
    await waitFor(() => expect(result.current.projects).toEqual([projectA]));

    act(() => result.current.handleProjectCreated(projectB));

    expect(result.current.projects).toEqual([projectA, projectB]);
    expect(result.current.projectsRef.current).toEqual([projectA, projectB]);
    expect(deps.triggerCanvasSwitch).toHaveBeenCalledTimes(1);
    expect(deps.ensureChatSurface).toHaveBeenCalledTimes(1);
    expect(result.current.projectWorkspaceId).toBe(projectB.id);
    expect(result.current.projectDestination).toEqual({ tab: "overview" });

    await act(async () => {
      pendingReload.resolve([projectA, projectB]);
      await Promise.resolve();
    });
    expect(result.current.projects).toEqual([projectA, projectB]);
  });

  it("does duplicate project creation entries and keeps commit/reload/open order", async () => {
    const pendingReload = deferred<WorkspaceEntry[]>();
    vi.spyOn(wails, "workspaceList")
      .mockResolvedValueOnce([projectA])
      .mockReturnValueOnce(pendingReload.promise);
    const deps = makeDeps();
    const { result } = renderHook(() => useProjectNavigation(deps));
    await waitFor(() => expect(result.current.projects).toEqual([projectA]));

    act(() => result.current.handleProjectCreated(projectA));
    expect(result.current.projects).toEqual([projectA]);
    expect(result.current.projectsRef.current).toEqual([projectA]);
    expect(deps.triggerCanvasSwitch).toHaveBeenCalledTimes(1);
  });

  it("clears selection and notifies Workbench when the selected project disappears", async () => {
    vi.spyOn(wails, "workspaceList").mockResolvedValue([projectA]);
    const deps = makeDeps();
    const { result } = renderHook(() => useProjectNavigation(deps));
    await waitFor(() => expect(result.current.projects).toEqual([projectA]));

    act(() => result.current.openProjectWorkspace(projectA));
    expect(result.current.projectWorkspaceId).toBe(projectA.id);
    expect(result.current.projectWorkspace).toEqual(projectA);
    expect(deps.triggerCanvasSwitch).toHaveBeenCalledTimes(1);
    expect(deps.ensureChatSurface).toHaveBeenCalledTimes(1);

    vi.mocked(wails.workspaceList).mockResolvedValue([projectB]);
    act(() => notifyProjectsChanged());

    await waitFor(() => expect(result.current.projectWorkspaceId).toBeNull());
    expect(result.current.projectWorkspace).toBeNull();
    expect(deps.onProjectRegistryCommitted).toHaveBeenCalledWith([projectB]);
  });

  it("opens a valid project destination and ignores a missing project", async () => {
    vi.spyOn(wails, "workspaceList").mockResolvedValue([projectA]);
    const deps = makeDeps();
    const { result } = renderHook(() => useProjectNavigation(deps));
    await waitFor(() => expect(result.current.projects).toEqual([projectA]));

    act(() => result.current.openProjectDestination(projectB.id, "assets"));
    expect(result.current.projectWorkspaceId).toBeNull();
    expect(deps.triggerCanvasSwitch).not.toHaveBeenCalled();
    expect(deps.ensureChatSurface).not.toHaveBeenCalled();

    act(() => result.current.openProjectDestination(projectA.id, "findings", "f_1"));
    expect(result.current.projectWorkspaceId).toBe(projectA.id);
    expect(result.current.projectDestination).toEqual({ tab: "findings", findingId: "f_1" });
    expect(deps.triggerCanvasSwitch).toHaveBeenCalledTimes(1);
    expect(deps.ensureChatSurface).toHaveBeenCalledTimes(1);
  });

  it("opens project destination from active or pending conversation workspace", async () => {
    vi.spyOn(wails, "workspaceList").mockResolvedValue([projectA, projectB]);
    const activeDeps = makeDeps({
      activeConvId: "c1",
      conversations: [{ id: "c1", title: "x", createdAt: 1, updatedAt: 1, workspaceId: projectB.id }],
    });
    const activeHook = renderHook(() => useProjectNavigation(activeDeps));
    await waitFor(() => expect(activeHook.result.current.projects).toEqual([projectA, projectB]));
    act(() => activeHook.result.current.openProjectsDestination());
    expect(activeHook.result.current.projectWorkspaceId).toBe(projectB.id);
    activeHook.unmount();

    const pendingDeps = makeDeps({ activeConvId: null, pendingWorkspaceId: projectB.id });
    const pendingHook = renderHook(() => useProjectNavigation(pendingDeps));
    await waitFor(() => expect(pendingHook.result.current.projects).toEqual([projectA, projectB]));
    act(() => pendingHook.result.current.openProjectsDestination());
    expect(pendingHook.result.current.projectWorkspaceId).toBe(projectB.id);
    pendingHook.unmount();

    const emptyDeps = makeDeps();
    vi.mocked(wails.workspaceList).mockResolvedValue([]);
    const emptyHook = renderHook(() => useProjectNavigation(emptyDeps));
    await waitFor(() => expect(emptyHook.result.current.projects).toEqual([]));
    act(() => emptyHook.result.current.openProjectsDestination());
    expect(emptyDeps.onRequestCreateProject).toHaveBeenCalledTimes(1);
    expect(emptyDeps.triggerCanvasSwitch).not.toHaveBeenCalled();
  });

  it("stays clean under StrictMode mount/cleanup/remount", async () => {
    const workspaceList = vi.spyOn(wails, "workspaceList").mockResolvedValue([projectA]);
    const deps = makeDeps();
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);
    const { result, unmount } = renderHook(() => useProjectNavigation(deps), { wrapper });

    await waitFor(() => expect(result.current.projects).toEqual([projectA]));
    // StrictMode may run setup/cleanup/setup; final state must have one registry copy.
    expect(workspaceList.mock.calls.length).toBeGreaterThanOrEqual(1);
    expect(result.current.projectsRef.current).toEqual([projectA]);

    act(() => result.current.resetProjectSurface());
    expect(result.current.projectWorkspaceId).toBeNull();
    expect(result.current.projectDestination).toBeNull();
    unmount();
  });
});
