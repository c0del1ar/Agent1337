import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { CreateProjectModal } from "../components/CreateProjectModal";
import * as wails from "../lib/wails";

describe("CreateProjectModal", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("creates a managed project through WorkspaceCreate and reports the result", async () => {
    const entry = { id: "ws_1", name: "Acme Q4", path: "/w/Projects/acme-q4" };
    const create = vi.spyOn(wails, "workspaceCreate").mockResolvedValue(entry);
    const onCreated = vi.fn();
    const onClose = vi.fn();
    render(<CreateProjectModal open onClose={onClose} onCreated={onCreated} />);

    fireEvent.change(screen.getByLabelText("Project name"), {
      target: { value: "  Acme Q4  " },
    });
    fireEvent.click(screen.getByRole("button", { name: /Create project/ }));
    await waitFor(() => expect(create).toHaveBeenCalledWith("Acme Q4"));
    expect(onCreated).toHaveBeenCalledWith(entry);
    expect(onClose).toHaveBeenCalled();
  });

  it("shows backend creation errors and keeps the modal open", async () => {
    vi.spyOn(wails, "workspaceCreate").mockRejectedValue(
      new Error("project name is reserved on Windows"),
    );
    const onCreated = vi.fn();
    const onClose = vi.fn();
    render(<CreateProjectModal open onClose={onClose} onCreated={onCreated} />);
    fireEvent.change(screen.getByLabelText("Project name"), { target: { value: "CON" } });
    fireEvent.click(screen.getByRole("button", { name: /Create project/ }));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("reserved on Windows"));
    expect(onCreated).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });

  it("keeps opening an existing folder behind the advanced disclosure", async () => {
    const entry = { id: "ws_2", name: "Existing", path: "/external/existing" };
    const add = vi.spyOn(wails, "workspaceAdd").mockResolvedValue(entry);
    const onCreated = vi.fn();
    render(<CreateProjectModal open onClose={vi.fn()} onCreated={onCreated} />);
    expect(screen.queryByRole("button", { name: /Choose folder/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Advanced: open an existing/ }));
    fireEvent.click(screen.getByRole("button", { name: /Choose folder/ }));
    await waitFor(() => expect(add).toHaveBeenCalled());
    expect(onCreated).toHaveBeenCalledWith(entry);
  });
});
