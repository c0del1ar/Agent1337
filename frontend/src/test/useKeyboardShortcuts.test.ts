import { describe, expect, it, vi, afterEach } from "vitest";
import React from "react";
import { act, fireEvent, renderHook } from "@testing-library/react";
import {
  useKeyboardShortcuts,
  type UseKeyboardShortcutsDeps,
} from "../app/keyboard/useKeyboardShortcuts";
import { FONT_SCALE_DEFAULT, stepFontScale } from "../features/settings/useSettings";
import type { TaskDTO } from "../lib/wails";

function makeTask(id: string, status: TaskDTO["status"]): TaskDTO {
  return {
    id,
    tool: "port_scan",
    toolVersion: "1.0",
    status,
    workdir: "/w",
    createdAt: 1,
    counters: {},
    params: {},
  };
}

function createDeps(overrides: Partial<UseKeyboardShortcutsDeps> = {}): UseKeyboardShortcutsDeps {
  return {
    activeWorkspace: 2,
    soloTile: null,
    focusedTile: "chat",
    paletteOpen: false,
    approvalsOpen: false,
    shortcutsOpen: false,
    attackOpen: false,
    drawerTaskId: null,
    settingsOpen: false,
    workbench: null,
    sidebarOpen: false,
    sidebarPinned: true,
    setWhichKeyVisible: vi.fn(),
    setPaletteOpen: vi.fn(),
    setApprovalsOpen: vi.fn(),
    setShortcutsOpen: vi.fn(),
    setAttackOpen: vi.fn(),
    setDrawerTaskId: vi.fn(),
    setSidebarOpen: vi.fn(),
    setSoloTile: vi.fn(),
    setFontScale: vi.fn(),
    closeSettings: vi.fn(),
    closeWorkbench: vi.fn(),
    selectWorkspace: vi.fn(),
    switchTileFocus: vi.fn(),
    focusComposer: vi.fn(),
    newChat: vi.fn(),
    newPrivateChat: vi.fn(async () => undefined),
    toggleSidebar: vi.fn(),
    toggleTasks: vi.fn(),
    getTasks: vi.fn(() => ({})),
    cancelTask: vi.fn(async () => undefined),
    ...overrides,
  };
}

function press(init: KeyboardEventInit) {
  const event = new KeyboardEvent("keydown", { cancelable: true, bubbles: true, ...init });
  const prevent = vi.spyOn(event, "preventDefault");
  const stop = vi.spyOn(event, "stopPropagation");
  window.dispatchEvent(event);
  return { event, prevent, stop };
}

function pressUp(init: KeyboardEventInit) {
  const event = new KeyboardEvent("keyup", { cancelable: true, bubbles: true, ...init });
  window.dispatchEvent(event);
  return event;
}

function focusElement<T extends HTMLElement>(el: T): T {
  el.dataset.testKeyboardEl = "true";
  document.body.appendChild(el);
  el.focus();
  return el;
}

function toggleValue(mock: ReturnType<typeof vi.fn>, current: boolean): boolean {
  const updater = mock.mock.calls[mock.mock.calls.length - 1][0] as (prev: boolean) => boolean;
  return updater(current);
}

const escapeRelatedKeys: Array<keyof UseKeyboardShortcutsDeps> = [
  "setPaletteOpen",
  "setApprovalsOpen",
  "setShortcutsOpen",
  "setAttackOpen",
  "setDrawerTaskId",
  "closeSettings",
  "closeWorkbench",
  "setSidebarOpen",
  "setSoloTile",
  "selectWorkspace",
];

afterEach(() => {
  vi.restoreAllMocks();
  if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
  document.querySelectorAll("[data-test-keyboard-el]").forEach((el) => el.remove());
  document.documentElement.removeAttribute("data-font-scale");
});

describe("useKeyboardShortcuts — Escape priority", () => {
  it("runs only the highest-priority Escape action in the original order", () => {
    const workbench = {
      projectId: "ws_1",
      projectName: "Acme",
      section: "files" as const,
      origin: { kind: "project" as const, label: "Project files · Acme" },
    };
    const allOpen: Partial<UseKeyboardShortcutsDeps> = {
      paletteOpen: true,
      approvalsOpen: true,
      shortcutsOpen: true,
      attackOpen: true,
      drawerTaskId: "t1",
      settingsOpen: true,
      workbench,
      sidebarOpen: true,
      sidebarPinned: false,
      activeWorkspace: 1,
      soloTile: "chat",
    };

    const cases: Array<{
      name: string;
      overrides: Partial<UseKeyboardShortcutsDeps>;
      expectedKey: keyof UseKeyboardShortcutsDeps;
      expectedArgs: unknown[];
      prevented: boolean;
    }> = [
      {
        name: "palette",
        overrides: allOpen,
        expectedKey: "setPaletteOpen",
        expectedArgs: [false],
        prevented: true,
      },
      {
        name: "approvals",
        overrides: { ...allOpen, paletteOpen: false },
        expectedKey: "setApprovalsOpen",
        expectedArgs: [false],
        prevented: true,
      },
      {
        name: "shortcuts",
        overrides: { ...allOpen, paletteOpen: false, approvalsOpen: false },
        expectedKey: "setShortcutsOpen",
        expectedArgs: [false],
        prevented: true,
      },
      {
        name: "attack",
        overrides: { ...allOpen, paletteOpen: false, approvalsOpen: false, shortcutsOpen: false },
        expectedKey: "setAttackOpen",
        expectedArgs: [false],
        prevented: true,
      },
      {
        name: "drawer",
        overrides: {
          ...allOpen,
          paletteOpen: false,
          approvalsOpen: false,
          shortcutsOpen: false,
          attackOpen: false,
        },
        expectedKey: "setDrawerTaskId",
        expectedArgs: [null],
        prevented: true,
      },
      {
        name: "settings",
        overrides: {
          ...allOpen,
          paletteOpen: false,
          approvalsOpen: false,
          shortcutsOpen: false,
          attackOpen: false,
          drawerTaskId: null,
        },
        expectedKey: "closeSettings",
        expectedArgs: [],
        prevented: true,
      },
      {
        name: "workbench",
        overrides: {
          ...allOpen,
          paletteOpen: false,
          approvalsOpen: false,
          shortcutsOpen: false,
          attackOpen: false,
          drawerTaskId: null,
          settingsOpen: false,
        },
        expectedKey: "closeWorkbench",
        expectedArgs: [],
        prevented: true,
      },
      {
        name: "unpinned sidebar",
        overrides: {
          ...allOpen,
          paletteOpen: false,
          approvalsOpen: false,
          shortcutsOpen: false,
          attackOpen: false,
          drawerTaskId: null,
          settingsOpen: false,
          workbench: null,
        },
        expectedKey: "setSidebarOpen",
        expectedArgs: [false],
        prevented: true,
      },
      {
        name: "fixed workspace 1",
        overrides: {
          activeWorkspace: 1,
          soloTile: "chat",
        },
        expectedKey: "selectWorkspace",
        expectedArgs: [2],
        prevented: true,
      },
      {
        name: "fixed workspace 3",
        overrides: {
          activeWorkspace: 3,
          soloTile: "chat",
        },
        expectedKey: "selectWorkspace",
        expectedArgs: [2],
        prevented: true,
      },
      {
        name: "transient solo tile",
        overrides: {
          soloTile: "chat",
        },
        expectedKey: "setSoloTile",
        expectedArgs: [null],
        prevented: true,
      },
    ];

    for (const testCase of cases) {
      const deps = createDeps(testCase.overrides);
      const { unmount } = renderHook(() => useKeyboardShortcuts(deps));
      const { event, stop } = press({ key: "Escape" });

      expect(event.defaultPrevented).toBe(testCase.prevented);
      expect(stop).not.toHaveBeenCalled();
      expect(deps[testCase.expectedKey]).toHaveBeenCalledWith(...testCase.expectedArgs);
      for (const key of escapeRelatedKeys) {
        if (key !== testCase.expectedKey) {
          expect(deps[key], `${testCase.name} must not invoke ${key}`).not.toHaveBeenCalled();
        }
      }
      unmount();
    }
  });

  it("blurs a focused input on Escape without changing canvas state", () => {
    const deps = createDeps({ activeWorkspace: 1, soloTile: "chat" });
    const { unmount } = renderHook(() => useKeyboardShortcuts(deps));
    const input = focusElement(document.createElement("textarea"));
    expect(document.activeElement).toBe(input);

    const { event, prevent } = press({ key: "Escape" });

    expect(document.activeElement).not.toBe(input);
    expect(prevent).not.toHaveBeenCalled();
    expect(event.defaultPrevented).toBe(false);
    expect(deps.selectWorkspace).not.toHaveBeenCalled();
    expect(deps.setSoloTile).not.toHaveBeenCalled();
    input.remove();
    unmount();
  });

  it.each([{ isComposing: true }, { keyCode: 229 }])("leaves composition keys to the input method %j", (composition) => {
    const deps = createDeps({ activeWorkspace: 1, soloTile: "chat" });
    renderHook(() => useKeyboardShortcuts(deps));
    const input = focusElement(document.createElement("textarea"));

    expect(press({ key: "Escape", ...composition }).event.defaultPrevented).toBe(false);
    expect(document.activeElement).toBe(input);
    expect(press({ key: "p", ctrlKey: true, ...composition }).event.defaultPrevented).toBe(false);
    expect(deps.setPaletteOpen).not.toHaveBeenCalled();
    expect(deps.selectWorkspace).not.toHaveBeenCalled();
  });

  it("lets a higher-priority overlay win over input blur", () => {
    const deps = createDeps({ paletteOpen: true });
    const { unmount } = renderHook(() => useKeyboardShortcuts(deps));
    const input = focusElement(document.createElement("input"));
    expect(document.activeElement).toBe(input);

    const { event } = press({ key: "Escape" });

    expect(event.defaultPrevented).toBe(true);
    expect(deps.setPaletteOpen).toHaveBeenCalledWith(false);
    expect(document.activeElement).toBe(input);
    input.remove();
    unmount();
  });

  it("does nothing and does not preventDefault when no Escape layer applies", () => {
    const deps = createDeps();
    const { unmount } = renderHook(() => useKeyboardShortcuts(deps));

    const { event, prevent } = press({ key: "Escape" });

    expect(event.defaultPrevented).toBe(false);
    expect(prevent).not.toHaveBeenCalled();
    for (const key of escapeRelatedKeys) expect(deps[key]).not.toHaveBeenCalled();
    unmount();
  });
});

describe("useKeyboardShortcuts — shortcut mappings", () => {
  it("preserves zoom shortcuts and reads the current font scale from the document", () => {
    document.documentElement.setAttribute("data-font-scale", "1");
    const deps = createDeps();
    const { unmount } = renderHook(() => useKeyboardShortcuts(deps));

    const up = press({ key: "=", ctrlKey: true });
    expect(up.event.defaultPrevented).toBe(true);
    expect(up.stop).not.toHaveBeenCalled();
    expect(deps.setFontScale).toHaveBeenLastCalledWith(stepFontScale(1, 1));

    press({ key: "_", metaKey: true });
    expect(deps.setFontScale).toHaveBeenLastCalledWith(stepFontScale(1, -1));

    press({ key: "0", ctrlKey: true });
    expect(deps.setFontScale).toHaveBeenLastCalledWith(FONT_SCALE_DEFAULT);

    // Zoom intentionally stays active while typing.
    const input = focusElement(document.createElement("input"));
    document.documentElement.setAttribute("data-font-scale", "1.25");
    press({ key: "-", ctrlKey: true });
    expect(deps.setFontScale).toHaveBeenLastCalledWith(stepFontScale(1.25, -1));
    input.remove();
    unmount();
  });

  it("preserves every non-zoom shortcut, modifier rule, and preventDefault behavior", () => {
    const workbench = null;
    const cases: Array<{
      name: string;
      init: KeyboardEventInit;
      overrides?: Partial<UseKeyboardShortcutsDeps>;
      expectedKey: keyof UseKeyboardShortcutsDeps;
      expectedArgs?: unknown[];
    }> = [
      { name: "ctrl+p palette", init: { key: "p", ctrlKey: true }, expectedKey: "setPaletteOpen" },
      { name: "meta+K palette uppercase", init: { key: "K", metaKey: true }, expectedKey: "setPaletteOpen" },
      { name: "ctrl+1 workspace", init: { key: "1", ctrlKey: true }, expectedKey: "selectWorkspace", expectedArgs: [1] },
      { name: "meta+2 workspace", init: { key: "2", metaKey: true }, expectedKey: "selectWorkspace", expectedArgs: [2] },
      { name: "ctrl+3 workspace", init: { key: "3", ctrlKey: true }, expectedKey: "selectWorkspace", expectedArgs: [3] },
      { name: "ctrl+; tile focus", init: { key: ";", ctrlKey: true }, expectedKey: "switchTileFocus", expectedArgs: [undefined, true] },
      { name: "meta+' tile focus", init: { key: "'", metaKey: true }, expectedKey: "switchTileFocus", expectedArgs: [undefined, true] },
      { name: "ctrl+\\ solo", init: { key: "\\", ctrlKey: true }, overrides: { focusedTile: "tasks" }, expectedKey: "setSoloTile" },
      { name: "ctrl+backslash code solo", init: { key: "|", code: "Backslash", ctrlKey: true }, expectedKey: "setSoloTile" },
      { name: "ctrl+g approvals", init: { key: "g", ctrlKey: true }, expectedKey: "setApprovalsOpen" },
      { name: "ctrl+i composer", init: { key: "i", ctrlKey: true }, expectedKey: "focusComposer" },
      { name: "ctrl+shift+n private", init: { key: "n", ctrlKey: true, shiftKey: true }, expectedKey: "newPrivateChat" },
      { name: "ctrl+n new chat", init: { key: "n", ctrlKey: true }, expectedKey: "newChat" },
      { name: "ctrl+shift+t tasks", init: { key: "t", ctrlKey: true, shiftKey: true }, expectedKey: "toggleTasks" },
      { name: "ctrl+b sidebar", init: { key: "b", ctrlKey: true }, expectedKey: "toggleSidebar" },
      { name: "ctrl+shift+s sidebar", init: { key: "s", ctrlKey: true, shiftKey: true }, expectedKey: "toggleSidebar" },
      { name: "ctrl+/ shortcuts", init: { key: "/", ctrlKey: true }, expectedKey: "setShortcutsOpen" },
      { name: "? shortcuts", init: { key: "?" }, expectedKey: "setShortcutsOpen" },
      { name: "ctrl+shift+a attack", init: { key: "a", ctrlKey: true, shiftKey: true }, expectedKey: "setAttackOpen" },
    ];

    for (const testCase of cases) {
      const deps = createDeps({ workbench, ...testCase.overrides });
      const { unmount } = renderHook(() => useKeyboardShortcuts(deps));
      const { event, stop } = press(testCase.init);

      expect(event.defaultPrevented, testCase.name).toBe(true);
      expect(stop, testCase.name).not.toHaveBeenCalled();
      if (testCase.expectedArgs) {
        expect(deps[testCase.expectedKey], testCase.name).toHaveBeenCalledWith(...testCase.expectedArgs);
      } else {
        expect(deps[testCase.expectedKey], testCase.name).toHaveBeenCalled();
      }
      unmount();
    }
  });

  it("preserves modifier guards that prevent a shortcut from firing", () => {
    const guarded: Array<{ init: KeyboardEventInit; forbidden: keyof UseKeyboardShortcutsDeps }> = [
      { init: { key: "1", ctrlKey: true, shiftKey: true }, forbidden: "selectWorkspace" },
      { init: { key: "\\", ctrlKey: true, shiftKey: true }, forbidden: "setSoloTile" },
      { init: { key: "g", ctrlKey: true, shiftKey: true }, forbidden: "setApprovalsOpen" },
      { init: { key: "i", ctrlKey: true, shiftKey: true }, forbidden: "focusComposer" },
      { init: { key: "/" }, forbidden: "setShortcutsOpen" },
    ];

    for (const testCase of guarded) {
      const deps = createDeps();
      const { unmount } = renderHook(() => useKeyboardShortcuts(deps));
      const { event } = press(testCase.init);
      expect(deps[testCase.forbidden]).not.toHaveBeenCalled();
      expect(event.defaultPrevented).toBe(false);
      unmount();
    }
  });

  it("preserves editable-element guards for which-key, ? help, and Escape blur", () => {
    const deps = createDeps();
    const { unmount } = renderHook(() => useKeyboardShortcuts(deps));
    const contentEditable = document.createElement("div");
    contentEditable.setAttribute("contenteditable", "true");
    contentEditable.tabIndex = 0;
    const cases: HTMLElement[] = [
      document.createElement("input"),
      document.createElement("textarea"),
      contentEditable,
    ];

    for (const el of cases) {
      focusElement(el);
      expect(document.activeElement).toBe(el);
      press({ key: "Control" });
      press({ key: "?" });
      expect(deps.setWhichKeyVisible).not.toHaveBeenCalled();
      expect(deps.setShortcutsOpen).not.toHaveBeenCalled();
      el.blur();
      el.remove();
    }
    unmount();
  });

  it("keeps Ctrl+/ active while an editable element is focused", () => {
    const deps = createDeps();
    const { unmount } = renderHook(() => useKeyboardShortcuts(deps));
    const input = focusElement(document.createElement("input"));

    press({ key: "/", ctrlKey: true });
    expect(deps.setShortcutsOpen).toHaveBeenCalledTimes(1);
    input.remove();
    unmount();
  });

  it("cancels the drawer task first, then falls back to an active running/queued task", () => {
    const tasks = {
      t_run: makeTask("t_run", "running"),
      t_queue: makeTask("t_queue", "queued"),
      t_cancel: makeTask("t_cancel", "canceling"),
      t_done: makeTask("t_done", "completed"),
    };

    const drawerDeps = createDeps({
      drawerTaskId: "t_cancel",
      getTasks: vi.fn(() => tasks),
    });
    const drawerHook = renderHook(() => useKeyboardShortcuts(drawerDeps));
    const drawerPress = press({ key: "c", ctrlKey: true, shiftKey: true });
    expect(drawerPress.event.defaultPrevented).toBe(true);
    expect(drawerDeps.cancelTask).toHaveBeenCalledWith("t_cancel");
    drawerHook.unmount();

    const fallbackDeps = createDeps({
      drawerTaskId: "t_done",
      getTasks: vi.fn(() => tasks),
    });
    const fallbackHook = renderHook(() => useKeyboardShortcuts(fallbackDeps));
    press({ key: "c", ctrlKey: true, shiftKey: true });
    expect(fallbackDeps.cancelTask).toHaveBeenCalledWith("t_run");
    fallbackHook.unmount();

    const noneDeps = createDeps({
      getTasks: vi.fn(() => ({ t_done: tasks.t_done })),
    });
    const noneHook = renderHook(() => useKeyboardShortcuts(noneDeps));
    const nonePress = press({ key: "c", ctrlKey: true, shiftKey: true });
    expect(nonePress.event.defaultPrevented).toBe(true);
    expect(noneDeps.cancelTask).not.toHaveBeenCalled();
    noneHook.unmount();
  });
});

describe("useKeyboardShortcuts — which-key and lifecycle", () => {
  it("tracks which-key visibility on Control/Meta keydown/keyup and window blur", () => {
    const deps = createDeps();
    const { unmount } = renderHook(() => useKeyboardShortcuts(deps));

    press({ key: "Control" });
    press({ key: "Meta" });
    expect(deps.setWhichKeyVisible).toHaveBeenCalledTimes(2);
    expect(deps.setWhichKeyVisible).toHaveBeenLastCalledWith(true);

    const input = focusElement(document.createElement("input"));
    press({ key: "Control" });
    expect(deps.setWhichKeyVisible).toHaveBeenCalledTimes(2);
    input.remove();

    pressUp({ key: "Control" });
    expect(deps.setWhichKeyVisible).toHaveBeenLastCalledWith(false);
    const beforeBlur = vi.mocked(deps.setWhichKeyVisible).mock.calls.length;
    act(() => {
      window.dispatchEvent(new Event("blur"));
    });
    expect(deps.setWhichKeyVisible).toHaveBeenCalledTimes(beforeBlur + 1);
    expect(deps.setWhichKeyVisible).toHaveBeenLastCalledWith(false);
    unmount();
  });

  it("registers listeners once, removes them on cleanup, and observes latest callbacks", () => {
    const addSpy = vi.spyOn(window, "addEventListener");
    const removeSpy = vi.spyOn(window, "removeEventListener");
    const deps = createDeps();
    const { rerender, unmount } = renderHook(({ d }) => useKeyboardShortcuts(d), {
      initialProps: { d: deps },
    });

    const listenerTypes = (mock: typeof addSpy) =>
      mock.mock.calls
        .map(([type]) => type)
        .filter((type) => type === "keydown" || type === "keyup" || type === "blur");
    expect(listenerTypes(addSpy)).toEqual(["keydown", "keyup", "blur"]);

    press({ key: "n", ctrlKey: true });
    expect(deps.newChat).toHaveBeenCalledTimes(1);

    const nextNewChat = vi.fn();
    rerender({ d: { ...deps, newChat: nextNewChat } });
    expect(listenerTypes(removeSpy)).toEqual(["keydown", "keyup", "blur"]);
    press({ key: "n", ctrlKey: true });
    expect(deps.newChat).toHaveBeenCalledTimes(1);
    expect(nextNewChat).toHaveBeenCalledTimes(1);

    unmount();
    press({ key: "n", ctrlKey: true });
    expect(nextNewChat).toHaveBeenCalledTimes(1);
  });

  it("stays clean across StrictMode setup/cleanup/remount without duplicate listeners", () => {
    const deps = createDeps();
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);
    const first = renderHook(() => useKeyboardShortcuts(deps), { wrapper });

    press({ key: "n", ctrlKey: true });
    expect(deps.newChat).toHaveBeenCalledTimes(1);

    first.unmount();
    press({ key: "n", ctrlKey: true });
    expect(deps.newChat).toHaveBeenCalledTimes(1);

    const second = renderHook(() => useKeyboardShortcuts(deps), { wrapper });
    press({ key: "n", ctrlKey: true });
    expect(deps.newChat).toHaveBeenCalledTimes(2);

    second.unmount();
    press({ key: "n", ctrlKey: true });
    expect(deps.newChat).toHaveBeenCalledTimes(2);
  });
});
