import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import App from "../App";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import { notifyProjectsChanged } from "../lib/projectEvents";

describe("Phase 1 App integration", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [], providerConfigured: null, providerStatus: null });
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
    localStorage.clear();
  });

  it("creates a project from the Home flow and opens its functional workspace", async () => {
    const entry = { id: "ws_new", name: "Acme Q4", path: "/w/Projects/acme-q4" };
    let created = false;
    vi.spyOn(wails, "workspaceList").mockImplementation(async () => (created ? [entry] : []));
    vi.spyOn(wails, "workspaceCreate").mockImplementation(async () => {
      created = true;
      return entry;
    });
    vi.spyOn(wails, "projectReports").mockResolvedValue([]);
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: entry.id,
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });

    const { container } = render(<App />);
    await waitFor(() =>
      expect(container.querySelector(".compositor-rail")).toBeTruthy(),
    );

    // Home setup is the single entry point; Projects rail opens the same
    // project creation flow when no project exists.
    await waitFor(() => expect(screen.getByText("Create first project")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Projects workspace" }));
    const dialog = screen.getByRole("dialog", { name: "Create project" });
    fireEvent.change(within(dialog).getByLabelText("Project name"), {
      target: { value: "Acme Q4" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: /Create project/ }));

    await waitFor(() => expect(screen.getByRole("heading", { name: "Acme Q4" })).toBeTruthy());
    expect(screen.getByRole("tab", { name: /Overview/ })).toBeTruthy();
    expect(screen.queryByRole("tab", { name: /Runs/ })).toBeNull();

    // Detach/remove synchronization: when the registry no longer contains
    // the selected project, App closes its workspace and returns to Home.
    created = false;
    notifyProjectsChanged();
    await waitFor(() => expect(screen.queryByRole("heading", { name: "Acme Q4" })).toBeNull());
    await waitFor(() => expect(screen.getByText("Set up your workstation")).toBeTruthy());
  });
});
