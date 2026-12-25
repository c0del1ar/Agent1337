import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import React from "react";
import { act, renderHook } from "@testing-library/react";
import { useAppSidebar } from "../app/sidebar/useAppSidebar";

type ChangeListener = (event: MediaQueryListEvent) => void;

function makeMql(initialMatches: boolean) {
  const listeners = new Set<ChangeListener>();
  const addEventListener = vi.fn((type: string, listener: ChangeListener) => {
    if (type === "change") listeners.add(listener);
  });
  const removeEventListener = vi.fn((type: string, listener: ChangeListener) => {
    if (type === "change") listeners.delete(listener);
  });
  const mql = {
    matches: initialMatches,
    media: "",
    onchange: null,
    addEventListener,
    removeEventListener,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(() => true),
  } as unknown as MediaQueryList;

  return {
    mql,
    listeners,
    addEventListener,
    removeEventListener,
    emit(matches: boolean) {
      (mql as { matches: boolean }).matches = matches;
      for (const listener of Array.from(listeners)) {
        listener({ matches } as MediaQueryListEvent);
      }
    },
  };
}

function installMatchMedia(narrow: ReturnType<typeof makeMql>, medium: ReturnType<typeof makeMql>) {
  const matchMedia = vi.fn((query: string) => {
    if (query === "(max-width: 860px)") return narrow.mql;
    if (query === "(max-width: 1360px)") return medium.mql;
    throw new Error(`Unexpected media query: ${query}`);
  });
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: matchMedia as unknown as typeof window.matchMedia,
  });
  return matchMedia;
}

function installUnavailableMatchMedia() {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: undefined,
  });
}

let originalMatchMedia: typeof window.matchMedia | undefined;

beforeEach(() => {
  originalMatchMedia = window.matchMedia;
  localStorage.clear();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  localStorage.clear();
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: originalMatchMedia,
  });
});

describe("useAppSidebar — persisted state", () => {
  it("uses defaults when localStorage and matchMedia are unavailable", () => {
    installUnavailableMatchMedia();
    const { result } = renderHook(() => useAppSidebar());

    expect(result.current.sidebarOpen).toBe(true);
    expect(result.current.sidebarPinned).toBe(true);
    expect(result.current.sidebarWidth).toBe(280);
    expect(result.current.sidebarClosing).toBe(false);
    expect(result.current.isNarrow).toBe(false);
    expect(result.current.isMediumViewport).toBe(false);
  });

  it("restores valid persisted sidebar state", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    localStorage.setItem("agent1337_sidebar_open", "false");
    localStorage.setItem("agent1337_sidebar_pinned", "false");
    localStorage.setItem("agent1337_sidebar_width", "420");

    const { result, unmount } = renderHook(() => useAppSidebar());
    expect(result.current.sidebarOpen).toBe(false);
    expect(result.current.sidebarPinned).toBe(false);
    expect(result.current.sidebarWidth).toBe(420);
    unmount();

    for (const width of [200, 600]) {
      localStorage.setItem("agent1337_sidebar_width", String(width));
      const next = renderHook(() => useAppSidebar());
      expect(next.result.current.sidebarWidth).toBe(width);
      next.unmount();
    }
  });

  it("falls back to 280 for invalid or out-of-range stored widths", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);

    for (const stored of ["abc", "199", "601", "", "0"]) {
      localStorage.setItem("agent1337_sidebar_width", stored);
      const { result, unmount } = renderHook(() => useAppSidebar());
      expect(result.current.sidebarWidth, `stored width ${stored}`).toBe(280);
      unmount();
    }
  });

  it("clamps resize operations to 220–560 and persists the clamped width", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const { result } = renderHook(() => useAppSidebar());

    act(() => result.current.handleResizeSidebarWidth(320));
    expect(result.current.sidebarWidth).toBe(320);
    expect(localStorage.getItem("agent1337_sidebar_width")).toBe("320");

    act(() => result.current.handleResizeSidebarWidth(100));
    expect(result.current.sidebarWidth).toBe(220);
    expect(localStorage.getItem("agent1337_sidebar_width")).toBe("220");

    act(() => result.current.handleResizeSidebarWidth(900));
    expect(result.current.sidebarWidth).toBe(560);
    expect(localStorage.getItem("agent1337_sidebar_width")).toBe("560");
  });

  it("toggles pin state and persists both values", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const { result } = renderHook(() => useAppSidebar());

    act(() => result.current.toggleSidebarPin());
    expect(result.current.sidebarPinned).toBe(false);
    expect(localStorage.getItem("agent1337_sidebar_pinned")).toBe("false");

    act(() => result.current.toggleSidebarPin());
    expect(result.current.sidebarPinned).toBe(true);
    expect(localStorage.getItem("agent1337_sidebar_pinned")).toBe("true");
  });

  it("preserves defaults when localStorage reads throw", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("storage blocked");
    });

    const { result } = renderHook(() => useAppSidebar());
    expect(result.current.sidebarOpen).toBe(true);
    expect(result.current.sidebarPinned).toBe(true);
    expect(result.current.sidebarWidth).toBe(280);
  });

  it("preserves state transitions when localStorage writes throw", () => {
    vi.useFakeTimers();
    localStorage.setItem("agent1337_sidebar_open", "false");
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("storage blocked");
    });

    const { result } = renderHook(() => useAppSidebar());
    expect(result.current.sidebarOpen).toBe(false);

    act(() => result.current.toggleSidebar());
    expect(result.current.sidebarOpen).toBe(true);

    act(() => result.current.handleResizeSidebarWidth(400));
    expect(result.current.sidebarWidth).toBe(400);

    act(() => result.current.toggleSidebarPin());
    expect(result.current.sidebarPinned).toBe(false);

    act(() => result.current.toggleSidebar());
    expect(result.current.sidebarClosing).toBe(true);
    act(() => {
      vi.advanceTimersByTime(180);
    });
    expect(result.current.sidebarOpen).toBe(false);
    expect(result.current.sidebarClosing).toBe(false);
  });
});

describe("useAppSidebar — responsive breakpoints", () => {
  it("evaluates initial breakpoint values independently", () => {
    const narrow = makeMql(true);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const first = renderHook(() => useAppSidebar());
    expect(first.result.current.isNarrow).toBe(true);
    expect(first.result.current.isMediumViewport).toBe(false);
    first.unmount();

    const narrow2 = makeMql(false);
    const medium2 = makeMql(true);
    installMatchMedia(narrow2, medium2);
    const second = renderHook(() => useAppSidebar());
    expect(second.result.current.isNarrow).toBe(false);
    expect(second.result.current.isMediumViewport).toBe(true);
  });

  it("updates breakpoint state from media query change events", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const { result } = renderHook(() => useAppSidebar());

    act(() => narrow.emit(true));
    expect(result.current.isNarrow).toBe(true);
    act(() => medium.emit(true));
    expect(result.current.isMediumViewport).toBe(true);
    act(() => {
      narrow.emit(false);
      medium.emit(false);
    });
    expect(result.current.isNarrow).toBe(false);
    expect(result.current.isMediumViewport).toBe(false);
  });

  it("adds and cleans up both media query listeners", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const { unmount } = renderHook(() => useAppSidebar());

    expect(narrow.addEventListener).toHaveBeenCalledWith("change", expect.any(Function));
    expect(medium.addEventListener).toHaveBeenCalledWith("change", expect.any(Function));
    expect(narrow.listeners.size).toBe(1);
    expect(medium.listeners.size).toBe(1);

    unmount();

    expect(narrow.removeEventListener).toHaveBeenCalledWith(
      "change",
      narrow.addEventListener.mock.calls[0][1],
    );
    expect(medium.removeEventListener).toHaveBeenCalledWith(
      "change",
      medium.addEventListener.mock.calls[0][1],
    );
    expect(narrow.listeners.size).toBe(0);
    expect(medium.listeners.size).toBe(0);
  });

  it("does not duplicate listeners on rerender and keeps state", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const { result, rerender } = renderHook(() => useAppSidebar());

    act(() => result.current.handleResizeSidebarWidth(400));
    expect(narrow.listeners.size).toBe(1);
    expect(medium.listeners.size).toBe(1);

    rerender();

    expect(result.current.sidebarWidth).toBe(400);
    expect(narrow.addEventListener).toHaveBeenCalledTimes(1);
    expect(medium.addEventListener).toHaveBeenCalledTimes(1);
    expect(narrow.listeners.size).toBe(1);
    expect(medium.listeners.size).toBe(1);
  });

  it("stays clean under StrictMode setup/cleanup/remount", () => {
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(React.StrictMode, null, children);

    const { unmount } = renderHook(() => useAppSidebar(), { wrapper });

    // StrictMode may run setup -> cleanup -> setup; exactly one active listener remains.
    expect(narrow.listeners.size).toBe(1);
    expect(medium.listeners.size).toBe(1);
    expect(narrow.addEventListener.mock.calls.length).toBe(
      narrow.removeEventListener.mock.calls.length + 1,
    );
    expect(medium.addEventListener.mock.calls.length).toBe(
      medium.removeEventListener.mock.calls.length + 1,
    );

    unmount();
    expect(narrow.listeners.size).toBe(0);
    expect(medium.listeners.size).toBe(0);
    expect(narrow.addEventListener.mock.calls.length).toBe(
      narrow.removeEventListener.mock.calls.length,
    );
    expect(medium.addEventListener.mock.calls.length).toBe(
      medium.removeEventListener.mock.calls.length,
    );
  });
});

describe("useAppSidebar — open/close and timer behavior", () => {
  it("opens immediately and persists true immediately", () => {
    localStorage.setItem("agent1337_sidebar_open", "false");
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const { result } = renderHook(() => useAppSidebar());
    expect(result.current.sidebarOpen).toBe(false);

    act(() => result.current.toggleSidebar());

    expect(result.current.sidebarOpen).toBe(true);
    expect(result.current.sidebarClosing).toBe(false);
    expect(localStorage.getItem("agent1337_sidebar_open")).toBe("true");
  });

  it("closes only after the 180 ms timeout and persists at that original time", () => {
    vi.useFakeTimers();
    const narrow = makeMql(false);
    const medium = makeMql(false);
    installMatchMedia(narrow, medium);
    const { result } = renderHook(() => useAppSidebar());
    expect(result.current.sidebarOpen).toBe(true);
    expect(localStorage.getItem("agent1337_sidebar_open")).toBeNull();

    act(() => result.current.toggleSidebar());

    expect(result.current.sidebarOpen).toBe(true);
    expect(result.current.sidebarClosing).toBe(true);
    expect(localStorage.getItem("agent1337_sidebar_open")).toBeNull();

    act(() => {
      vi.advanceTimersByTime(179);
    });
    expect(result.current.sidebarOpen).toBe(true);
    expect(result.current.sidebarClosing).toBe(true);
    expect(localStorage.getItem("agent1337_sidebar_open")).toBeNull();

    act(() => {
      vi.advanceTimersByTime(1);
    });
    expect(result.current.sidebarOpen).toBe(false);
    expect(result.current.sidebarClosing).toBe(false);
    expect(localStorage.getItem("agent1337_sidebar_open")).toBe("false");
  });
});
