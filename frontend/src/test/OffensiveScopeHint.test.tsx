import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import React from "react";
import { render, screen, waitFor, fireEvent, act } from "@testing-library/react";
import {
  useOffensiveScopeHint,
  resetOffensiveScopeCacheForTests,
  useOffensiveScopeBannerVisible,
  dismissOffensiveScopeBanner,
  resetOffensiveScopeBannerForTests,
} from "../lib/offensiveScope";
import { OffensiveScopeHintChip } from "../components/OffensiveScopeHintChip";
import * as wails from "../lib/wails";
import { useChatStore } from "../stores/chatStore";

// Probe kecil: hook tidak punya UI sendiri — statusnya dibaca dari DOM.
function Probe() {
  const hint = useOffensiveScopeHint();
  return <div data-testid="hint">{hint ? "on" : "off"}</div>;
}

function BannerProbe({ duration, active = true }: { duration?: number; active?: boolean }) {
  const visible = useOffensiveScopeBannerVisible(duration, active);
  return <div data-testid="banner">{visible ? "visible" : "hidden"}</div>;
}

describe("Offensive scope hint (ADR 0001, ticket #63)", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    resetOffensiveScopeCacheForTests();
    resetOffensiveScopeBannerForTests();
    useChatStore.setState({
      activeConvId: null,
      pendingWorkspaceId: null,
      conversations: [],
    });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("stays off when no offensive-class tool is registered", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([
      { name: "port_scan", offensive: false },
    ] as unknown as wails.ToolInfo[]);

    render(<Probe />);
    await waitFor(() => expect(screen.getByTestId("hint").textContent).toBe("off"));
  });

  it("turns on with an offensive tool and no project scope", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([
      { name: "port_scan", offensive: false },
      { name: "offensive_probe", offensive: true },
    ] as unknown as wails.ToolInfo[]);
    useChatStore.setState({ pendingWorkspaceId: "ws_bare" });
    vi.spyOn(wails, "getSettings").mockResolvedValue({ "bugbounty.enabled": `"true"` });
    vi.spyOn(wails, "scopeGet").mockResolvedValue({
      guard: false,
      entries: [],
    } as wails.ScopeConfig);

    render(<Probe />);
    await waitFor(() => expect(screen.getByTestId("hint").textContent).toBe("on"));
  });

  it("stays off when Bug Hunting Platform mode is disabled", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([
      { name: "offensive_probe", offensive: true },
    ] as unknown as wails.ToolInfo[]);
    useChatStore.setState({ pendingWorkspaceId: "ws_bare" });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    vi.spyOn(wails, "scopeGet").mockResolvedValue({
      guard: false,
      bugHunting: "off",
      entries: [],
    } as wails.ScopeConfig);

    render(<Probe />);
    await waitFor(() => expect(screen.getByTestId("hint").textContent).toBe("off"));
  });

  it("stays off when the project has loaded scope entries", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([
      { name: "offensive_probe", offensive: true },
    ] as unknown as wails.ToolInfo[]);
    useChatStore.setState({
      activeConvId: "c1",
      conversations: [{ id: "c1", workspaceId: "ws_guard" } as never],
    });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    vi.spyOn(wails, "scopeGet").mockResolvedValue({
      guard: true,
      entries: [{ kind: "domain", value: "example.com" }],
    } as wails.ScopeConfig);

    render(<Probe />);
    await waitFor(() => expect(screen.getByTestId("hint").textContent).toBe("off"));
  });

  it("treats a conversation without a project as scope-less", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([
      { name: "offensive_probe", offensive: true },
    ] as unknown as wails.ToolInfo[]);
    // Tanpa pendingWorkspaceId dan tanpa percakapan: mode efektif
    // mengikuti default global (ON di sini) — hint on.
    vi.spyOn(wails, "getSettings").mockResolvedValue({ "bugbounty.enabled": `"true"` });
    vi.spyOn(wails, "scopeGet").mockResolvedValue({
      guard: false,
      entries: [],
    } as wails.ScopeConfig);

    render(<Probe />);
    await waitFor(() => expect(screen.getByTestId("hint").textContent).toBe("on"));
    expect(wails.scopeGet).not.toHaveBeenCalled();
  });

  it("does not start the auto-dismiss timer while the hint is inactive", () => {
    vi.useFakeTimers();
    const { rerender } = render(<BannerProbe duration={5000} active={false} />);
    expect(screen.getByTestId("banner").textContent).toBe("hidden");
    act(() => {
      vi.advanceTimersByTime(10000);
    });
    expect(screen.getByTestId("banner").textContent).toBe("hidden");
    // Activating later must reveal it with a fresh 5s timer.
    rerender(<BannerProbe duration={5000} active={true} />);
    expect(screen.getByTestId("banner").textContent).toBe("visible");
    act(() => {
      vi.advanceTimersByTime(5000);
    });
    expect(screen.getByTestId("banner").textContent).toBe("hidden");
  });

  it("shows scope banner initially and auto-dismisses after duration (5s)", async () => {
    vi.useFakeTimers();
    render(<BannerProbe duration={5000} />);

    expect(screen.getByTestId("banner").textContent).toBe("visible");

    act(() => {
      vi.advanceTimersByTime(5000);
    });

    expect(screen.getByTestId("banner").textContent).toBe("hidden");
  });

  it("dismisses scope banner immediately when dismissOffensiveScopeBanner is called", () => {
    render(<BannerProbe />);
    expect(screen.getByTestId("banner").textContent).toBe("visible");

    act(() => {
      dismissOffensiveScopeBanner();
    });

    expect(screen.getByTestId("banner").textContent).toBe("hidden");
  });

  it("triggers onDismiss when close button is clicked on OffensiveScopeHintChip", () => {
    const onDismiss = vi.fn();
    render(<OffensiveScopeHintChip onDismiss={onDismiss} />);

    const closeBtn = screen.getByLabelText("Dismiss scope warning");
    expect(closeBtn).toBeTruthy();

    fireEvent.click(closeBtn);
    expect(onDismiss).toHaveBeenCalledTimes(1);
  });
});
