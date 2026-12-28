import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { SettingsPage } from "../components/SettingsPage";
import * as wails from "../lib/wails";

function renderSettings() {
  return render(
    React.createElement(SettingsPage, {
      open: true,
      theme: "dark" as const,
      nativeBypass: false,
      showThinking: true,
      smartAgent: false,
      onClose: vi.fn(),
      onToggleTheme: vi.fn(),
      onToggleNativeBypass: vi.fn(),
      onToggleShowThinking: vi.fn(),
      onToggleSmartAgent: vi.fn(),
    }),
  );
}

describe("Settings: Bug Hunting Platform mode", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("renames the tab and exposes the global toggle off by default", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    renderSettings();

    fireEvent.click(screen.getByRole("button", { name: /Platforms/i }));

    const toggle = await screen.findByRole("switch", {
      name: /Toggle Bug Hunting Platform mode globally/i,
    });
    expect(toggle.getAttribute("aria-checked")).toBe("false");
    expect(screen.getByText("Bug Hunting mode")).toBeTruthy();
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("Platforms");
    expect(screen.getByText("Global default")).toBeTruthy();
  });

  it("persists the global toggle to bugbounty.enabled", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    const save = vi.spyOn(wails, "saveSettings").mockResolvedValue({});
    renderSettings();

    fireEvent.click(screen.getByRole("button", { name: /Platforms/i }));
    const toggle = await screen.findByRole("switch", {
      name: /Toggle Bug Hunting Platform mode globally/i,
    });
    fireEvent.click(toggle);

    await waitFor(() =>
      expect(save).toHaveBeenCalledWith({ "bugbounty.enabled": "true" }),
    );
    expect(toggle.getAttribute("aria-checked")).toBe("true");
  });

  it("reads a stored true value on open", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({ "bugbounty.enabled": `"true"` });
    renderSettings();

    fireEvent.click(screen.getByRole("button", { name: /Platforms/i }));
    const toggle = await screen.findByRole("switch", {
      name: /Toggle Bug Hunting Platform mode globally/i,
    });
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("true"));
  });
});

describe("Settings: computer control opt-in", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("exposes the Allow computer control switch and persists computer.enabled", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);
    const save = vi.spyOn(wails, "saveSettings").mockResolvedValue({});
    renderSettings();

    fireEvent.click(screen.getByRole("button", { name: /Execution/i }));
    const toggle = await screen.findByRole("switch", { name: /Allow computer control/i });
    expect(toggle.getAttribute("aria-checked")).toBe("false");

    fireEvent.click(toggle);
    expect(confirmSpy).toHaveBeenCalled();
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith({ "computer.enabled": "true" }),
    );
    expect(toggle.getAttribute("aria-checked")).toBe("true");
  });

  it("does not enable computer control when the confirmation is cancelled", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    vi.spyOn(window, "confirm").mockReturnValue(false);
    const save = vi.spyOn(wails, "saveSettings").mockResolvedValue({});
    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /Execution/i }));
    const toggle = await screen.findByRole("switch", { name: /Allow computer control/i });
    fireEvent.click(toggle);
    expect(save).not.toHaveBeenCalled();
    expect(toggle.getAttribute("aria-checked")).toBe("false");
  });

  it("reads a stored true value on open", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({ "computer.enabled": `"true"` });
    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /Execution/i }));
    const toggle = await screen.findByRole("switch", { name: /Allow computer control/i });
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("true"));
  });
});
