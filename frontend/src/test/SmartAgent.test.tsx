import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import React from "react";
import { render, fireEvent, screen, act } from "@testing-library/react";
import { SettingsPage } from "../components/SettingsPage";
import { useSettings } from "../features/settings/useSettings";
import * as wails from "../lib/wails";

function renderSettings(overrides: Record<string, unknown> = {}) {
  const props = {
    open: true,
    theme: "dark" as const,
    fontScale: "normal" as const,
    nativeBypass: false,
    showThinking: true,
    smartAgent: false,
    onClose: vi.fn(),
    onToggleTheme: vi.fn(),
    onSetFontScale: vi.fn(),
    onToggleNativeBypass: vi.fn(),
    onToggleShowThinking: vi.fn(),
    onToggleSmartAgent: vi.fn(),
    ...overrides,
  };
  const res = render(React.createElement(SettingsPage, props));
  return { ...res, props };
}

describe("Settings: Smart Agent performance mode", () => {
  it("exposes a Performance category with the Smart Agent switch off by default", () => {
    const { props } = renderSettings();

    fireEvent.click(screen.getByRole("button", { name: /Execution/i }));

    expect(screen.getByText("Resource budget")).toBeTruthy();
    const toggle = screen.getByRole("switch", { name: /Smart Agent resource saving/i });
    expect(toggle.getAttribute("aria-checked")).toBe("false");

    fireEvent.click(toggle);
    expect(props.onToggleSmartAgent).toHaveBeenCalledTimes(1);
  });

  it("shows the reduced budget when Smart Agent is on", () => {
    renderSettings({ smartAgent: true });
    fireEvent.click(screen.getByRole("button", { name: /Execution/i }));

    const toggle = screen.getByRole("switch", { name: /Smart Agent resource saving/i });
    expect(toggle.getAttribute("aria-checked")).toBe("true");
    const summary = screen.getByText("Current resource limits");
    expect(summary.closest("details")).not.toHaveAttribute("open");
    fireEvent.click(summary);
    expect(summary.closest("details")).toHaveAttribute("open");

    // Budget read-out reflects the backend constants (internal/perf).
    // Per-tool concurrency and parallel tool calls are both 2 when on.
    expect(screen.getAllByText("2", { selector: ".settings-kv-val" })).toHaveLength(2);
    expect(screen.getByText("3", { selector: ".settings-kv-val" })).toBeTruthy();
    expect(screen.getByText("500 ms")).toBeTruthy();
  });

  it("shows the full-speed budget when Smart Agent is off", () => {
    renderSettings({ smartAgent: false });
    fireEvent.click(screen.getByRole("button", { name: /Execution/i }));

    fireEvent.click(screen.getByText("Current resource limits"));
    expect(screen.getByText("4", { selector: ".settings-kv-val" })).toBeTruthy();
    expect(screen.getByText("10", { selector: ".settings-kv-val" })).toBeTruthy();
    expect(screen.getByText("200 ms")).toBeTruthy();
    expect(screen.getByRole("switch", { name: /Smart Agent resource saving/i })).not.toBeChecked();
  });
});

describe("useSettings: smart agent persistence", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  function Harness() {
    const s = useSettings();
    return React.createElement(
      "button",
      { onClick: () => s.setSmartAgent(!s.smartAgent) },
      `smart:${String(s.smartAgent)}`,
    );
  }

  it("defaults to off and saves perf.smart_agent", async () => {
    const save = vi.spyOn(wails, "saveSettings").mockResolvedValue({});
    vi.spyOn(wails, "getSettings").mockResolvedValue({});

    render(React.createElement(Harness));
    const btn = screen.getByRole("button");
    await act(async () => {
      await Promise.resolve();
    });
    expect(btn.textContent).toBe("smart:false");
    expect(document.documentElement.getAttribute("data-smart-agent")).toBe("off");

    await act(async () => {
      fireEvent.click(btn);
    });
    expect(btn.textContent).toBe("smart:true");
    expect(save).toHaveBeenCalledWith({ "perf.smart_agent": "true" });
    // CSS memakai atribut ini untuk mematikan blur/animasi mahal.
    expect(document.documentElement.getAttribute("data-smart-agent")).toBe("on");
  });

  it("reads a stored true value and rolls back when saving fails", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({ "perf.smart_agent": `"true"` });
    const save = vi
      .spyOn(wails, "saveSettings")
      .mockRejectedValue(new Error("disk full"));
    const quiet = vi.spyOn(console, "error").mockImplementation(() => {});

    render(React.createElement(Harness));
    const btn = screen.getByRole("button");
    await act(async () => {
      await Promise.resolve();
    });
    expect(btn.textContent).toBe("smart:true");
    expect(document.documentElement.getAttribute("data-smart-agent")).toBe("on");

    await act(async () => {
      fireEvent.click(btn);
      await Promise.resolve();
    });
    expect(save).toHaveBeenCalledWith({ "perf.smart_agent": "false" });
    expect(btn.textContent).toBe("smart:true"); // rollback
    expect(document.documentElement.getAttribute("data-smart-agent")).toBe("on");
    quiet.mockRestore();
  });
});
