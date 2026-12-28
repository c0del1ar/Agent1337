/**
 * MCPPanel — katalog preset (PLAN/12 tambahan): kartu preset dirender
 * dari MCPPresets, dan Install menyimpan DUA kali lewat jalur settings
 * biasa: disabled dulu, lalu enabled hanya kalau probe pertama lolos.
 * Backend di-mock via window.go karena panel hidup di belakang binding.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { MCPPanel } from "../components/MCPPanel";
import { useChatStore } from "../stores/chatStore";
import type { MCPServer, MCPSettingsView } from "../lib/wails";

const semgrepPreset = {
  id: "semgrep",
  title: "Semgrep",
  description: "Scan kode dengan engine Semgrep.",
  category: "sast",
  requires: "semgrep CLI di PATH.",
  server: {
    name: "semgrep",
    transport: "stdio",
    command: "semgrep",
    args: ["mcp"],
    enabled: false,
  },
};

function installFakeBackend(saves: MCPServer[][]) {
  const backend = {
    // servers: null — SENGaja meniru backend Go nyata: slice kosong
    // di-serialize sebagai null, dan dulu membunuh seluruh panel
    // (.map di atas null sebelum setLoaded). Regresi utama file ini.
    MCPSettings: vi.fn().mockResolvedValue({ servers: null, status: [] }),
    MCPPresets: vi.fn().mockResolvedValue([semgrepPreset]),
    MCPSettingsSave: vi.fn().mockImplementation((servers: MCPServer[]) => {
      saves.push(servers.map((s) => ({ ...s })));
      const view: MCPSettingsView = {
        servers,
        status: servers.map((s) => ({
          name: s.name,
          enabled: s.enabled,
          tool_count: s.enabled ? 3 : 0,
        })),
      };
      return Promise.resolve(view);
    }),
    MCPServerTest: vi.fn().mockResolvedValue({ tools: [] }),
    MCPResources: vi.fn().mockResolvedValue([]),
    MCPPrompts: vi.fn().mockResolvedValue([]),
  };
  (window as unknown as Record<string, unknown>).go = { main: { App: backend } };
  return backend;
}

describe("MCPPanel presets", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    vi.restoreAllMocks();
  });

  afterEach(() => {
    delete (window as unknown as Record<string, unknown>).go;
  });

  it("retries loading and manages a saved server with void OAuth and restart bindings", async () => {
    const app = installFakeBackend([]);
    app.MCPSettings.mockResolvedValue({servers:[{ name:"remote", transport:"http", url:"https://example.org/mcp", enabled:true }], status:[]})
      .mockRejectedValueOnce(new Error("private"));
    const api = Object.assign(app, {
      MCPOAuthConnect: vi.fn().mockResolvedValue(undefined),
      MCPOAuthStatus: vi.fn().mockResolvedValue({connected:false}),
      MCPServerDiag: vi.fn().mockResolvedValue({transport:"http", connected:true, toolCount:3}),
      MCPServerRestart: vi.fn().mockResolvedValue(undefined),
      MCPServerTools: vi.fn().mockResolvedValue([{name:"list", fullName:"remote_list", allowed:true, risk:"low"}]),
    });
    render(<MCPPanel />);
    fireEvent.click(await screen.findByText("Retry"));
    fireEvent.click(await screen.findByText("remote"));
    fireEvent.click(screen.getByText("Connect (OAuth)"));
    expect(await screen.findByText(/OAuth connected —/)).toBeVisible();
    expect(api.MCPOAuthConnect).toHaveBeenCalledWith("remote");
    fireEvent.click(screen.getByText("Restart"));
    await screen.findByText(/session restarted/);
    expect(api.MCPServerRestart).toHaveBeenCalledWith("remote");
    fireEvent.click(screen.getByText("Diagnostics"));
    expect(await screen.findByText(/connected · 3 tools/)).toBeVisible();
    fireEvent.click(screen.getByText("Tools"));
    const allowed = await screen.findByLabelText("allowed");
    fireEvent.click(allowed);
    expect(allowed).toBeChecked();
    expect(screen.getByText(/empty allowlist/)).toBeVisible();
    fireEvent.change(screen.getByDisplayValue("https://example.org/mcp"), {target:{value:"https://example.org/new"}});
    expect(screen.getByText("Connect (OAuth)")).toBeDisabled();
    expect(screen.getByText("Test")).toBeDisabled();
  });

  it("uses the post-restart probe even when the restart binding resolves", async () => {
    const app = installFakeBackend([]);
    app.MCPSettings.mockResolvedValue({
      servers: [{name: "remote", transport: "http", enabled: true}],
      status: [{name: "remote", enabled: true, tool_count: 4}],
    });
    Object.assign(app, {
      MCPServerRestart: vi.fn().mockResolvedValue(undefined),
      MCPServerDiag: vi.fn().mockResolvedValue({connected: false, toolCount: 0, lastError: "401 private-value"}),
    });
    render(<MCPPanel />);
    expect(await screen.findByText("4 tools available")).toBeVisible();
    fireEvent.click(screen.getByText("Restart"));
    expect(await screen.findByRole("alert")).toHaveTextContent("offline after restart");
    expect(screen.queryByText(/session restarted|private-value|4 tools available/)).toBeNull();
  });

  it("keeps import failures private, invalidates previews and never saves on parse", async () => {
    const app = installFakeBackend([]);
    Object.assign(app, { MCPImportParse: vi.fn()
      .mockRejectedValueOnce(new Error("invalid JSON private-value"))
      .mockResolvedValueOnce({ candidates:null, skipped:["private-value"] })
      .mockResolvedValue({candidates:[{ name:"remote", transport:"http", url:"https://example.test/private-value" }], skipped:null}) });
    render(<MCPPanel />);
    fireEvent.click(await screen.findByText("Import JSON"));
    const input=screen.getByLabelText("Import MCP config JSON");
    fireEvent.change(input, {target:{value:"{}"}});
    fireEvent.click(screen.getByText("Parse"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Check the JSON format");
    fireEvent.click(screen.getByText("Parse"));
    await screen.findByText(/No importable servers/);
    expect(screen.queryByText(/private-value/)).toBeNull();
    fireEvent.click(screen.getByText("Parse"));
    await screen.findByText("Add 1 server to draft");
    expect(screen.queryByText(/private-value/)).toBeNull();
    fireEvent.change(input, {target:{value:"{ }"}});
    expect(screen.queryByText("Add 1 server to draft")).toBeNull();
    expect(app.MCPSettingsSave).not.toHaveBeenCalled();
  });

  it("renders catalog rows with install button and requirements", async () => {
    installFakeBackend([]);
    render(<MCPPanel />);

    expect(await screen.findByText("Semgrep")).toBeInTheDocument();
    expect(screen.getByText(/semgrep CLI di PATH/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Install" })).toBeInTheDocument();
    // Katalog tampil berdampingan dengan daftar server yang masih kosong.
    expect(screen.getByText("No MCP servers configured.")).toBeInTheDocument();
  });

  it("install saves disabled first, then enables after clean probe", async () => {
    const saves: MCPServer[][] = [];
    const backend = installFakeBackend(saves);
    render(<MCPPanel />);

    fireEvent.click(await screen.findByRole("button", { name: "Install" }));

    await waitFor(() =>
      expect(screen.getByText(/installed and enabled/)).toBeInTheDocument(),
    );

    // Dua save: template disabled dengan penanda preset, lalu enabled.
    expect(saves).toHaveLength(2);
    expect(backend.MCPServerTest).toHaveBeenCalledWith("semgrep");
    const [disabledSave, enabledSave] = backend.MCPSettingsSave.mock.invocationCallOrder;
    const [probe] = backend.MCPServerTest.mock.invocationCallOrder;
    expect(probe).toBeGreaterThan(disabledSave);
    expect(probe).toBeLessThan(enabledSave);
    expect(saves[0]).toHaveLength(1);
    expect(saves[0][0]).toMatchObject({
      name: "semgrep",
      enabled: false,
      preset: "semgrep",
    });
    expect(saves[1][0]).toMatchObject({ name: "semgrep", enabled: true });

    // Kartu berubah jadi "installed", bukan menawarkan install ulang.
    expect(screen.queryByRole("button", { name: "Install" })).toBeNull();
    expect(screen.getByText("installed")).toBeInTheDocument();
  });

  it("never treats a silent disabled status as a successful connection", async () => {
    const saves: MCPServer[][] = [];
    const backend = installFakeBackend(saves);
    backend.MCPServerTest.mockResolvedValue({ tools: [], error: "401 private-value" });
    render(<MCPPanel />);
    fireEvent.click(await screen.findByRole("button", { name: "Install" }));
    expect(await screen.findByText(/installed but unreachable/)).toHaveTextContent("authentication");
    expect(screen.queryByText(/private-value/)).toBeNull();
    expect(saves).toHaveLength(1);
    expect(saves[0][0].enabled).toBe(false);
  });

  it("install keeps the server disabled when the probe fails", async () => {
    const saves: MCPServer[][] = [];
    const backend = installFakeBackend(saves);
    backend.MCPSettingsSave.mockImplementation((servers: MCPServer[]) => {
      saves.push(servers.map((s) => ({ ...s })));
      return Promise.resolve({
        servers,
        status: servers.map((s) => ({
          name: s.name,
          enabled: s.enabled,
          tool_count: 0,
          error: "connect gagal",
        })),
      });
    });
    render(<MCPPanel />);

    fireEvent.click(await screen.findByRole("button", { name: "Install" }));

    await waitFor(() =>
      expect(screen.getByText(/installed but unreachable/)).toBeInTheDocument(),
    );

    expect(saves).toHaveLength(1);
    expect(saves[0][0]).toMatchObject({ enabled: false, preset: "semgrep" });
    expect(screen.getByText("installed")).toBeInTheDocument();
  });

  it("shows a visible note when the MCPPresets binding is missing (stale build)", async () => {
    const backend = installFakeBackend([]);
    delete (backend as { MCPPresets?: unknown }).MCPPresets; // binary app lebih tua dari UI-nya
    render(<MCPPanel />);

    expect(await screen.findByText(/Preset catalog unavailable/)).toBeInTheDocument();
    // Pesannya menyuruh restart, bukan pura-pura fitur tidak ada.
    expect(screen.getByText(/Restart the app/)).toBeInTheDocument();
    // Server list tetap berfungsi normal di bawahnya.
    expect(screen.getByText("No MCP servers configured.")).toBeInTheDocument();
  });
});
