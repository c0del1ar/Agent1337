import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { ScopePanel } from "../components/ScopePanel";
import {
  getSettings,
  saveSettings,
  scopeGet,
  scopeSave,
  type ScopeConfig,
} from "../lib/wails";

/**
 * Panel scope (issue #21): render entri, pilih override mode Bug Hunting
 * Platform, tambah entri manual masuk daftar, dan Save memanggil
 * scopeSave dengan config hasil edit.
 */

vi.mock("../lib/wails", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../lib/wails")>();
  return {
    ...actual,
    scopeGet: vi.fn(),
    scopeSave: vi.fn(async (_id: string, cfg: ScopeConfig) => cfg),
    scopeSyncHackerOne: vi.fn(),
    getSettings: vi.fn(async () => ({}) as Record<string, string>),
    saveSettings: vi.fn(async () => ({}) as Record<string, string>),
    authProfilesGet: vi.fn(async () => []),
    authProfilesSave: vi.fn(async () => undefined),
  };
});

const project = { id: "ws_1", name: "clientA", path: "/p/clientA" };

function fixture(): ScopeConfig {
  return {
    guard: false,
    platform: "hackerone",
    handle: "acme",
    name: "Acme",
    entries: [
      { id: "se_1", kind: "wildcard_domain", value: "*.example.com", source: "synced" },
      { id: "se_2", kind: "domain", value: "staging.example.com", source: "synced", excluded: true },
    ],
  };
}

beforeEach(() => {
  vi.mocked(scopeGet).mockResolvedValue(fixture());
  vi.mocked(saveSettings).mockClear();
  vi.mocked(scopeSave).mockClear();
});

describe("ScopePanel", () => {
  it("renders synced entries as editable rows with exclusion state", async () => {
    render(<ScopePanel open project={project} onClose={() => undefined} />);
    await waitFor(() =>
      expect(screen.getByDisplayValue("*.example.com")).toBeTruthy(),
    );
    expect(screen.getByDisplayValue("staging.example.com")).toBeTruthy();
    const editor = document.querySelector(".scope-entries-editor")!;
    expect(editor.textContent).toContain("1 excluded");
  });

  it("sets Bug Hunting Platform override and adds a manual entry, then saves the edited config", async () => {
    render(<ScopePanel open project={project} onClose={() => undefined} />);
    await waitFor(() =>
      expect(screen.getByDisplayValue("*.example.com")).toBeTruthy(),
    );

    fireEvent.change(screen.getByLabelText("Bug Hunting Platform mode"), {
      target: { value: "on" },
    });

    // Editor dinamis: Add entry menambah baris kosong, lalu diisi.
    fireEvent.click(screen.getByRole("button", { name: /Add entry/ }));
    fireEvent.change(screen.getByLabelText("Entry value 3"), {
      target: { value: "203.0.113.0/24" },
    });

    fireEvent.click(screen.getByRole("button", { name: /Save scope/ }));
    await waitFor(() => expect(scopeSave).toHaveBeenCalled());
    const saved = vi.mocked(scopeSave).mock.calls[0][1];
    const savedEntries = saved.entries ?? [];
    expect(saved.bugHunting).toBe("on");
    // baris tanpa value dibuang saat save
    expect(savedEntries.every((e) => e.value.trim() !== "")).toBe(true);
    expect(savedEntries.some((e) => e.value === "203.0.113.0/24" && e.kind === "domain")).toBe(
      true,
    );
    // entri synced tetap
    expect(savedEntries.some((e) => e.value === "*.example.com")).toBe(true);
  });

  it("renders nothing when closed", () => {
    const { container } = render(
      <ScopePanel open={false} project={project} onClose={() => undefined} />,
    );
    expect(container.firstChild).toBeNull();
  });
});
