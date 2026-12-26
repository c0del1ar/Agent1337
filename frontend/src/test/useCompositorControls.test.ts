import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, renderHook } from "@testing-library/react";
import { useCompositorControls } from "../app/compositor/useCompositorControls";

function makeFocusable(tag: "input" | "div" = "input") {
  const el = document.createElement(tag);
  if (tag === "div") el.tabIndex = 0;
  el.dataset.testCompositorEl = "true";
  document.body.appendChild(el);
  return el;
}

function stubAnimationFrames() {
  const frames: FrameRequestCallback[] = [];
  vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
    frames.push(cb);
    return frames.length;
  });
  return {
    frames,
    run() {
      const pending = frames.splice(0);
      for (const cb of pending) cb(0);
    },
  };
}

beforeEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
  document.querySelectorAll("[data-test-compositor-el]").forEach((el) => el.remove());
});

describe("useCompositorControls — initial state and workspace selection", () => {
  it("starts with the original default compositor state", () => {
    const { result } = renderHook(() => useCompositorControls());

    expect(result.current.activeWorkspace).toBe(2);
    expect(result.current.focusedTile).toBe("chat");
    expect(result.current.soloTile).toBeNull();
    expect(result.current.tasksOpen).toBe(true);
    expect(result.current.canvasSwitching).toBe(false);
  });

  it("selects workspace 1 with chat solo, hidden tasks, and chat focus", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useCompositorControls());

    act(() => result.current.selectWorkspace(1));

    expect(result.current.activeWorkspace).toBe(1);
    expect(result.current.soloTile).toBe("chat");
    expect(result.current.tasksOpen).toBe(false);
    expect(result.current.focusedTile).toBe("chat");
    expect(result.current.canvasSwitching).toBe(true);

    act(() => {
      vi.advanceTimersByTime(160);
    });
    expect(result.current.canvasSwitching).toBe(false);
  });

  it("selects workspace 2, clearing solo and showing tasks without changing focus", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useCompositorControls());
    act(() => {
      result.current.setActiveWorkspace(1);
      result.current.setSoloTile("chat");
      result.current.setTasksOpen(false);
      result.current.setFocusedTile("tasks");
    });

    act(() => result.current.selectWorkspace(2));

    expect(result.current.activeWorkspace).toBe(2);
    expect(result.current.soloTile).toBeNull();
    expect(result.current.tasksOpen).toBe(true);
    expect(result.current.focusedTile).toBe("tasks");
    expect(result.current.canvasSwitching).toBe(true);
  });

  it("selects workspace 3 with tasks solo, visible tasks, and task focus", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useCompositorControls());

    act(() => result.current.selectWorkspace(3));

    expect(result.current.activeWorkspace).toBe(3);
    expect(result.current.soloTile).toBe("tasks");
    expect(result.current.tasksOpen).toBe(true);
    expect(result.current.focusedTile).toBe("tasks");
    expect(result.current.canvasSwitching).toBe(true);
  });

  it("cycles workspaces 1 → 2 → 3 → 1", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useCompositorControls());
    act(() => {
      result.current.setActiveWorkspace(1);
      result.current.setSoloTile("chat");
      result.current.setTasksOpen(false);
    });

    act(() => result.current.cycleWorkspace());
    expect(result.current.activeWorkspace).toBe(2);
    expect(result.current.soloTile).toBeNull();
    expect(result.current.tasksOpen).toBe(true);
    act(() => {
      vi.advanceTimersByTime(160);
    });

    act(() => result.current.cycleWorkspace());
    expect(result.current.activeWorkspace).toBe(3);
    expect(result.current.soloTile).toBe("tasks");
    expect(result.current.focusedTile).toBe("tasks");
    act(() => {
      vi.advanceTimersByTime(160);
    });

    act(() => result.current.cycleWorkspace());
    expect(result.current.activeWorkspace).toBe(1);
    expect(result.current.soloTile).toBe("chat");
    expect(result.current.tasksOpen).toBe(false);
    expect(result.current.focusedTile).toBe("chat");
  });

  it("activates canvas switching immediately and ends it after exactly 160 ms", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useCompositorControls());

    act(() => result.current.triggerCanvasSwitch());
    expect(result.current.canvasSwitching).toBe(true);

    act(() => {
      vi.advanceTimersByTime(159);
    });
    expect(result.current.canvasSwitching).toBe(true);

    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(result.current.canvasSwitching).toBe(false);
  });
});

describe("useCompositorControls — tile focus and DOM behavior", () => {
  it("toggles focus between tiles and supports an explicit target", () => {
    const { result } = renderHook(() => useCompositorControls());

    act(() => result.current.switchTileFocus());
    expect(result.current.focusedTile).toBe("tasks");

    act(() => result.current.switchTileFocus());
    expect(result.current.focusedTile).toBe("chat");

    act(() => result.current.switchTileFocus("tasks"));
    expect(result.current.focusedTile).toBe("tasks");

    act(() => result.current.switchTileFocus("chat"));
    expect(result.current.focusedTile).toBe("chat");
  });

  it("does not schedule DOM focus when focusElement is false", () => {
    const raf = stubAnimationFrames();
    const { result } = renderHook(() => useCompositorControls());

    act(() => result.current.switchTileFocus("tasks"));
    act(() => result.current.switchTileFocus("chat", false));

    expect(raf.frames).toHaveLength(0);
  });

  it("focuses chat using #chat-composer-input before .composer-input", () => {
    const raf = stubAnimationFrames();
    const sendinel = makeFocusable();
    sendinel.focus();
    const primary = makeFocusable();
    primary.id = "chat-composer-input";
    const fallback = makeFocusable();
    fallback.className = "composer-input";

    const { result } = renderHook(() => useCompositorControls());
    act(() => result.current.switchTileFocus("chat", true));
    expect(raf.frames).toHaveLength(1);
    expect(document.activeElement).toBe(sendinel);

    raf.run();
    expect(document.activeElement).toBe(primary);

    primary.remove();
    sendinel.focus();
    act(() => result.current.switchTileFocus("chat", true));
    raf.run();
    expect(document.activeElement).toBe(fallback);
  });

  it("focuses tasks using #tasks-tile-list before .task-sidebar-list", () => {
    const raf = stubAnimationFrames();
    const sendinel = makeFocusable();
    sendinel.focus();
    const primary = makeFocusable();
    primary.id = "tasks-tile-list";
    const fallback = makeFocusable();
    fallback.className = "task-sidebar-list";

    const { result } = renderHook(() => useCompositorControls());
    act(() => result.current.switchTileFocus("tasks", true));

    raf.run();
    expect(document.activeElement).toBe(primary);

    primary.remove();
    sendinel.focus();
    act(() => result.current.switchTileFocus("tasks", true));
    raf.run();
    expect(document.activeElement).toBe(fallback);
  });

  it("does not steal focus while text is selected, but focuses when selection is blank", () => {
    const raf = stubAnimationFrames();
    const sendinel = makeFocusable();
    sendinel.focus();
    const target = makeFocusable();
    target.id = "chat-composer-input";
    const selection = vi.spyOn(window, "getSelection");
    selection.mockReturnValue({ toString: () => " selected text " } as Selection);

    const { result } = renderHook(() => useCompositorControls());
    act(() => result.current.switchTileFocus("chat", true));
    raf.run();
    expect(document.activeElement).toBe(sendinel);

    selection.mockReturnValue({ toString: () => "   " } as Selection);
    act(() => result.current.switchTileFocus("chat", true));
    raf.run();
    expect(document.activeElement).toBe(target);
  });
});

describe("useCompositorControls — solo and task toggles", () => {
  it("clears an already-soloed tile", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useCompositorControls());

    act(() => result.current.toggleSolo("chat"));
    expect(result.current.soloTile).toBe("chat");
    expect(result.current.focusedTile).toBe("chat");
    expect(result.current.canvasSwitching).toBe(true);

    act(() => result.current.toggleSolo("chat"));
    expect(result.current.soloTile).toBeNull();
    expect(result.current.focusedTile).toBe("chat");
  });

  it("selects and focuses a different tile when soloing another tile", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useCompositorControls());

    act(() => result.current.toggleSolo("tasks"));
    expect(result.current.soloTile).toBe("tasks");
    expect(result.current.focusedTile).toBe("tasks");
    expect(result.current.canvasSwitching).toBe(true);

    act(() => result.current.toggleSolo("chat"));
    expect(result.current.soloTile).toBe("chat");
    expect(result.current.focusedTile).toBe("chat");
  });

  it("clears chat solo only when opening tasks", () => {
    const first = renderHook(() => useCompositorControls());
    act(() => first.result.current.toggleSolo("chat"));

    act(() => first.result.current.toggleTasks());
    expect(first.result.current.tasksOpen).toBe(false);
    expect(first.result.current.soloTile).toBe("chat");

    act(() => first.result.current.toggleTasks());
    expect(first.result.current.tasksOpen).toBe(true);
    expect(first.result.current.soloTile).toBeNull();
    first.unmount();

    const second = renderHook(() => useCompositorControls());
    act(() => {
      second.result.current.setSoloTile("tasks");
      second.result.current.setTasksOpen(false);
    });
    act(() => second.result.current.toggleTasks());
    expect(second.result.current.tasksOpen).toBe(true);
    expect(second.result.current.soloTile).toBe("tasks");
  });
});

describe("useCompositorControls — direct setters, rerender, and StrictMode", () => {
  it("exposes direct setters for App and other hooks", () => {
    const { result } = renderHook(() => useCompositorControls());

    act(() => {
      result.current.setActiveWorkspace(3);
      result.current.setFocusedTile("tasks");
      result.current.setSoloTile("tasks");
      result.current.setTasksOpen(false);
    });

    expect(result.current.activeWorkspace).toBe(3);
    expect(result.current.focusedTile).toBe("tasks");
    expect(result.current.soloTile).toBe("tasks");
    expect(result.current.tasksOpen).toBe(false);

    act(() => {
      result.current.setActiveWorkspace((prev) => (prev === 3 ? 1 : 2));
    });
    expect(result.current.activeWorkspace).toBe(1);
  });

  it("preserves state across rerenders", () => {
    vi.useFakeTimers();
    const { result, rerender } = renderHook(() => useCompositorControls());
    act(() => result.current.selectWorkspace(3));
    act(() => {
      vi.advanceTimersByTime(160);
    });

    rerender();

    expect(result.current.activeWorkspace).toBe(3);
    expect(result.current.focusedTile).toBe("tasks");
    expect(result.current.soloTile).toBe("tasks");
    expect(result.current.tasksOpen).toBe(true);
    expect(result.current.canvasSwitching).toBe(false);
  });

  it("works cleanly under StrictMode", () => {
    vi.useFakeTimers();
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);
    const { result, unmount } = renderHook(() => useCompositorControls(), { wrapper });

    expect(result.current.activeWorkspace).toBe(2);
    expect(result.current.focusedTile).toBe("chat");
    expect(result.current.soloTile).toBeNull();
    expect(result.current.tasksOpen).toBe(true);

    act(() => result.current.selectWorkspace(1));
    expect(result.current.activeWorkspace).toBe(1);
    expect(result.current.soloTile).toBe("chat");
    expect(result.current.tasksOpen).toBe(false);
    expect(result.current.canvasSwitching).toBe(true);

    act(() => {
      vi.advanceTimersByTime(160);
    });
    expect(result.current.canvasSwitching).toBe(false);
    unmount();
  });
});

describe("useCompositorControls — updater purity and batching regressions", () => {
  it("cycleWorkspace triggers exactly one canvas transition per call under StrictMode", () => {
    vi.useFakeTimers();
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);
    const { result, unmount } = renderHook(() => useCompositorControls(), { wrapper });

    act(() => result.current.cycleWorkspace());
    expect(result.current.activeWorkspace).toBe(3);
    expect(result.current.soloTile).toBe("tasks");
    expect(result.current.focusedTile).toBe("tasks");
    expect(result.current.tasksOpen).toBe(true);
    expect(result.current.canvasSwitching).toBe(true);

    act(() => {
      vi.advanceTimersByTime(160);
    });
    expect(result.current.canvasSwitching).toBe(false);

    act(() => result.current.cycleWorkspace());
    expect(result.current.activeWorkspace).toBe(1);
    expect(result.current.soloTile).toBe("chat");
    expect(result.current.tasksOpen).toBe(false);
    expect(result.current.focusedTile).toBe("chat");
    expect(result.current.canvasSwitching).toBe(true);
    unmount();
  });

  it("switchTileFocus schedules exactly one animation frame per invocation under StrictMode", () => {
    const raf = stubAnimationFrames();
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);
    const { result, unmount } = renderHook(() => useCompositorControls(), { wrapper });

    act(() => result.current.switchTileFocus("tasks", true));
    expect(result.current.focusedTile).toBe("tasks");
    expect(raf.frames).toHaveLength(1);

    act(() => result.current.switchTileFocus("chat", true));
    expect(result.current.focusedTile).toBe("chat");
    expect(raf.frames).toHaveLength(2);
    unmount();
  });

  it("toggleSolo preserves solo and focus behavior under StrictMode", () => {
    vi.useFakeTimers();
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);
    const { result, unmount } = renderHook(() => useCompositorControls(), { wrapper });

    act(() => result.current.toggleSolo("tasks"));
    expect(result.current.soloTile).toBe("tasks");
    expect(result.current.focusedTile).toBe("tasks");
    expect(result.current.canvasSwitching).toBe(true);

    act(() => result.current.toggleSolo("tasks"));
    expect(result.current.soloTile).toBeNull();
    expect(result.current.focusedTile).toBe("tasks");

    act(() => result.current.toggleSolo("chat"));
    expect(result.current.soloTile).toBe("chat");
    expect(result.current.focusedTile).toBe("chat");
    unmount();
  });

  it("toggleTasks clears chat solo only when opening and preserves tasks solo", () => {
    const first = renderHook(() => useCompositorControls());
    act(() => first.result.current.toggleSolo("chat"));
    act(() => first.result.current.toggleTasks());
    expect(first.result.current.tasksOpen).toBe(false);
    expect(first.result.current.soloTile).toBe("chat");
    act(() => first.result.current.toggleTasks());
    expect(first.result.current.tasksOpen).toBe(true);
    expect(first.result.current.soloTile).toBeNull();
    first.unmount();

    const second = renderHook(() => useCompositorControls());
    act(() => {
      second.result.current.setSoloTile("tasks");
      second.result.current.setTasksOpen(false);
    });
    act(() => second.result.current.toggleTasks());
    expect(second.result.current.tasksOpen).toBe(true);
    expect(second.result.current.soloTile).toBe("tasks");
    second.unmount();
  });

  it("keeps repeated batched action calls behaving like sequential interactions", () => {
    vi.useFakeTimers();
    const { result } = renderHook(() => useCompositorControls());

    act(() => {
      result.current.toggleTasks();
      result.current.toggleTasks();
    });
    expect(result.current.tasksOpen).toBe(true);

    act(() => {
      result.current.toggleSolo("chat");
      result.current.toggleSolo("chat");
    });
    expect(result.current.soloTile).toBeNull();
    expect(result.current.focusedTile).toBe("chat");

    act(() => {
      result.current.switchTileFocus();
      result.current.switchTileFocus();
    });
    expect(result.current.focusedTile).toBe("chat");

    act(() => {
      result.current.cycleWorkspace();
      result.current.cycleWorkspace();
    });
    expect(result.current.activeWorkspace).toBe(1);
    expect(result.current.soloTile).toBe("chat");
    expect(result.current.canvasSwitching).toBe(true);
  });

  it("supports functional direct setters across batched calls", () => {
    const { result } = renderHook(() => useCompositorControls());

    act(() => {
      result.current.setTasksOpen((prev) => !prev);
      result.current.setTasksOpen((prev) => !prev);
      result.current.setFocusedTile((prev) => (prev === "chat" ? "tasks" : "chat"));
      result.current.setFocusedTile((prev) => (prev === "chat" ? "tasks" : "chat"));
      result.current.setSoloTile((prev) => (prev ? null : "chat"));
      result.current.setSoloTile((prev) => (prev ? null : "chat"));
    });

    expect(result.current.tasksOpen).toBe(true);
    expect(result.current.focusedTile).toBe("chat");
    expect(result.current.soloTile).toBeNull();
  });

  it("schedules no animation frame from non-focusing switchTileFocus calls", () => {
    const raf = stubAnimationFrames();
    const { result } = renderHook(() => useCompositorControls());
    act(() => {
      result.current.switchTileFocus("tasks");
      result.current.switchTileFocus("chat");
    });
    expect(raf.frames).toHaveLength(0);
  });
});
