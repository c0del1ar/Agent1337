import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { EmptyState } from "../components/chat/EmptyState";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";

describe("EmptyState: Tactical Mission Launcher (DESIGN/UI.md §4)", () => {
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
    await waitFor(() => expect(screen.getByText("Scope: load program scope")).toBeTruthy());
  });

  it("provides target scope input and target chips", () => {
    render(React.createElement(EmptyState));

    const targetInput = screen.getByLabelText("Target Scope") as HTMLInputElement;
    expect(targetInput).toBeTruthy();
    expect(targetInput.value).toBe("127.0.0.1/32");

    // Click target chip via title
    const subnetChip = screen.getByTitle("Set target to 192.168.1.0/24");
    fireEvent.click(subnetChip);
    expect(targetInput.value).toBe("192.168.1.0/24");
  });

  it("launches mission with target when Launch button is clicked", () => {
    render(React.createElement(EmptyState));

    const targetInput = screen.getByLabelText("Target Scope") as HTMLInputElement;
    fireEvent.change(targetInput, { target: { value: "api.corp.internal" } });

    const launchBtn = screen.getByTitle("Launch surface scan with this target");
    fireEvent.click(launchBtn);

    expect(useChatStore.getState().composerText).toContain("api.corp.internal");
    expect(useChatStore.getState().composerText).toContain("surface discovery");
  });

  it("formats workflow preset prompt using current target input", () => {
    render(React.createElement(EmptyState));

    const targetInput = screen.getByLabelText("Target Scope") as HTMLInputElement;
    fireEvent.change(targetInput, { target: { value: "10.0.5.0/24" } });

    const topPortsChip = screen.getByTitle("Use preset: Top 20 Ports");
    fireEvent.click(topPortsChip);

    expect(useChatStore.getState().composerText).toContain("10.0.5.0/24");
    expect(useChatStore.getState().composerText).toContain("top 20 ports");
  });
});
