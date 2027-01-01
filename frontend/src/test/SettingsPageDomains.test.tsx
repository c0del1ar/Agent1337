import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { SettingsPage, type SettingsPageProps } from "../components/SettingsPage";
import * as wails from "../lib/wails";
import type { ProviderAccount, ProviderInfo } from "../lib/wails";
import { useProviderStore } from "../stores/providerStore";

function baseProps(overrides: Partial<SettingsPageProps> = {}): SettingsPageProps {
  return {
    open: true,
    theme: "dark",
    nativeBypass: false,
    showThinking: true,
    smartAgent: false,
    onClose: vi.fn(),
    onToggleTheme: vi.fn(),
    onToggleNativeBypass: vi.fn(),
    onToggleShowThinking: vi.fn(),
    onToggleSmartAgent: vi.fn(),
    ...overrides,
  };
}

function renderSettings(overrides: Partial<SettingsPageProps> = {}) {
  const props = baseProps(overrides);
  const result = render(<SettingsPage {...props} />);
  return { ...result, props };
}

beforeEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
  useProviderStore.getState().reset();
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("SettingsPage lifecycle and navigation", () => {
  it("opens the canonical Skills library from General", () => {
    const onOpenLibrarySkills = vi.fn();
    renderSettings({ onOpenLibrarySkills });
    fireEvent.click(screen.getByRole("button", { name: "Manage skills" }));
    expect(onOpenLibrarySkills).toHaveBeenCalledOnce();
  });

  it("resolves provider identity before requesting managed balance on open", async () => {
    const calls: string[] = [];
    vi.spyOn(wails, "providerGet").mockImplementation(async () => {
      calls.push("providerGet");
      return { baseUrl: "https://api.test/v1", model: "m1", hasKey: true };
    });
    vi.spyOn(wails, "providerBalance").mockImplementation(async () => {
      calls.push("providerBalance");
      return null;
    });
    vi.spyOn(wails, "toolDenyGet").mockImplementation(async () => {
      calls.push("toolDenyGet");
      return [];
    });
    vi.spyOn(wails, "pathDenyGet").mockImplementation(async () => {
      calls.push("pathDenyGet");
      return [];
    });
    vi.spyOn(wails, "getWorkspaceInfo").mockImplementation(async () => {
      calls.push("getWorkspaceInfo");
      return null;
    });
    vi.spyOn(wails, "customProvidersList").mockImplementation(async () => {
      calls.push("customProvidersList");
      return { list: [], active: "" };
    });
    vi.spyOn(wails, "providerPresets").mockImplementation(async () => {
      calls.push("providerPresets");
      return [];
    });
    vi.spyOn(wails, "skillsList").mockImplementation(async () => {
      calls.push("skillsList");
      return [];
    });
    vi.spyOn(wails, "desktopGet").mockImplementation(async () => {
      calls.push("desktopGet");
      return null;
    });
    vi.spyOn(wails, "getSettings").mockImplementation(async () => {
      calls.push("getSettings");
      return {};
    });

    renderSettings();
    expect(calls).toEqual(["getWorkspaceInfo", "desktopGet"]);
    fireEvent.click(screen.getByRole("button", { name: "AI Runtime" }));
    await waitFor(() => expect(calls).toContain("providerBalance"));
    expect(calls.slice(2)).toEqual(["providerGet", "customProvidersList", "providerPresets", "providerBalance"]);
    for (const name of ["Security & Privacy", "Execution", "AI Runtime"]) {
      fireEvent.click(screen.getByRole("button", { name }));
    }
    expect(calls.slice(6)).toEqual(["toolDenyGet", "pathDenyGet", "getSettings"]);
  });

  it("does not request managed balance while a custom provider is active", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "http://localhost:11434/v1",
      model: "llama",
      hasKey: true,
      custom: true,
      customName: "Local",
    });
    const balance = vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({
      list: [{ id: "cp1", name: "Local", baseUrl: "http://localhost:11434/v1", apiKey: "sk-…1234", model: "llama" }],
      active: "cp1",
    });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);

    renderSettings({ initialTab: "api" });
    await screen.findByText(/Credits & usage are available only while the Agent1337 Developer API is active/);
    expect(balance).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Test endpoint" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Refresh" })).toBeDisabled();
  });

  it("does not request managed balance when the managed provider has no usable key", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "https://api.test/v1",
      model: "",
      hasKey: false,
    });
    const balance = vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);

    renderSettings({ initialTab: "api" });
    await screen.findByText(/Not activated yet — paste your developer API key above/);
    expect(balance).not.toHaveBeenCalled();
  });

  it("marks built-in detail inactive and hides custom metadata while a keyed custom provider is active", async () => {
    const custom = {
      id: "cp1",
      name: "Local",
      baseUrl: "http://localhost:11434/v1",
      apiKey: "cus-…9999",
      model: "llama",
    };
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: custom.baseUrl,
      model: custom.model,
      hasKey: true,
      keyMask: custom.apiKey,
      custom: true,
      customName: custom.name,
    });
    const balance = vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [custom], active: custom.id });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);

    renderSettings({ initialTab: "api" });
    await screen.findByText(/Inactive — active provider is/);
    expect(screen.getAllByText("Inactive")[0]).toBeTruthy();
    expect(screen.queryByText("Active")).toBeNull();
    expect(screen.queryByText(/cus-…9999/)).toBeNull();
    expect(screen.getByText(/Managed credential status is hidden while a custom provider is active/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Test endpoint" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Refresh" })).toBeDisabled();
    expect(balance).not.toHaveBeenCalled();
  });

  it("honors initialTab and keeps provider form state across tab switches", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "https://api.test/v1",
      model: "m1",
      hasKey: true,
    });
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);

    renderSettings({ initialTab: "api" });
    expect(screen.getByRole("button", { name: /AI Runtime/i }).classList.contains("is-active")).toBe(true);
    await screen.findByText("m1");

    const keyInput = screen.getByLabelText("Developer API key") as HTMLInputElement;
    fireEvent.change(keyInput, { target: { value: "sk-draft" } });

    fireEvent.click(screen.getByRole("button", { name: /Security & Privacy/i }));
    expect(screen.queryByLabelText("Developer API key")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: /AI Runtime/i }));
    expect((screen.getByLabelText("Developer API key") as HTMLInputElement).value).toBe("sk-draft");
  });

  it("forwards vertical navigation wheel events without intercepting horizontal scrolling or zoom", () => {
    renderSettings();
    const nav = screen.getByRole("navigation", { name: "Settings categories" });
    const pane = screen.getByRole("main");
    Object.defineProperty(pane, "scrollTop", { value: 0, writable: true });
    Object.defineProperties(nav, {
      scrollTop: { value: 0, writable: true },
      scrollHeight: { value: 200, writable: true },
      clientHeight: { value: 200 },
    });

    const wheel = (init: WheelEventInit) => nav.dispatchEvent(new WheelEvent("wheel", { cancelable: true, ...init }));
    expect(wheel({ deltaY: 48 })).toBe(false);
    expect(pane.scrollTop).toBe(48);
    wheel({ deltaX: 60, deltaY: 2 });
    wheel({ deltaY: 48, ctrlKey: true });
    wheel({ deltaY: 48, shiftKey: true });
    expect(pane.scrollTop).toBe(48);

    Object.defineProperty(nav, "scrollHeight", { value: 400 });
    wheel({ deltaY: 30 });
    expect(pane.scrollTop).toBe(48);
    nav.scrollTop = 200;
    wheel({ deltaY: 30 });
    expect(pane.scrollTop).toBe(78);
  });

  it("traps keyboard focus in a discard confirmation and restores it on Escape", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "https://api.test/v1", model: "m1", hasKey: true,
    });
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    const { props } = renderSettings({ initialTab: "runtime" });
    const input = await screen.findByLabelText("Developer API key");
    fireEvent.change(input, { target: { value: "synthetic-draft" } });
    const back = screen.getByRole("button", { name: "Back to workspace" });
    back.focus();
    fireEvent.click(back);

    const dialog = screen.getByRole("alertdialog", { name: "Discard unsaved provider changes" });
    expect(dialog).toHaveAccessibleDescription(/Closing Settings discards unsaved edits/);
    expect(dialog).toHaveFocus();
    fireEvent.keyDown(dialog, { key: "Tab" });
    expect(screen.getByRole("button", { name: "Keep editing" })).toHaveFocus();
    fireEvent.keyDown(document.activeElement!, { key: "Tab", shiftKey: true });
    expect(screen.getByRole("button", { name: "Discard and close" })).toHaveFocus();
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(back).toHaveFocus();
    expect(input).toHaveValue("synthetic-draft");
    expect(props.onClose).not.toHaveBeenCalled();
  });

  it("ignores stale initial-load responses after close and reopen", async () => {
    let resolveFirst!: (value: ProviderInfo | null) => void;
    let resolveSecond!: (value: ProviderInfo | null) => void;
    const providerGet = vi
      .spyOn(wails, "providerGet")
      .mockImplementationOnce(() => new Promise<ProviderInfo | null>((resolve) => { resolveFirst = resolve; }))
      .mockImplementationOnce(() => new Promise<ProviderInfo | null>((resolve) => { resolveSecond = resolve; }));

    const { rerender, props } = renderSettings({ initialTab: "api" });
    rerender(<SettingsPage {...props} open={false} />);
    rerender(<SettingsPage {...props} open={true} initialTab="api" />);
    expect(providerGet).toHaveBeenCalledTimes(2);

    await act(async () => {
      resolveSecond({ baseUrl: "https://api.test/v1", model: "new-model", hasKey: true });
      await Promise.resolve();
    });
    await act(async () => {
      resolveFirst({ baseUrl: "https://api.test/v1", model: "old-model", hasKey: true });
      await Promise.resolve();
    });

    await screen.findByText("new-model");
    expect(screen.queryByText("old-model")).toBeNull();
  });

  it("cleans up its Escape listener on unmount and focuses the dialog", () => {
    const { props, unmount } = renderSettings();
    expect(document.activeElement).toBe(screen.getByRole("dialog", { name: "Settings Page" }));
    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    });
    expect(props.onClose).toHaveBeenCalledTimes(1);

    unmount();
    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    });
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });
});

describe("SettingsPage provider domain", () => {
  it("loads balance, activates provider, tests connection, and shows activation errors", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "https://api.test/v1",
      model: "m1",
      hasKey: true,
      keyMask: "sk-…1234",
    });
    vi.spyOn(wails, "providerBalance").mockResolvedValue({
      creditBalance: 12.5,
      usage: { requests: 3, tokensIn: 10, tokensOut: 20 },
    });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    const activate = vi.spyOn(wails, "providerActivate").mockResolvedValue({
      baseUrl: "https://api.test/v1",
      model: "m2",
      hasKey: true,
    });
    const test = vi.spyOn(wails, "providerTest").mockResolvedValue({ ok: true, latencyMs: 12 });

    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /AI Runtime/i }));
    await screen.findByText(/12\.5 credits/);
    expect(screen.getByText(/Used: 3 requests/)).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Developer API key"), { target: { value: "  sk-new  " } });
    fireEvent.click(screen.getByRole("button", { name: "Validate & activate" }));
    await waitFor(() => expect(activate).toHaveBeenCalledWith("sk-new"));
    await screen.findByText("Activated — model: m2");
    expect((screen.getByLabelText("Developer API key") as HTMLInputElement).value).toBe("");

    fireEvent.click(screen.getByRole("button", { name: "Test endpoint" }));
    await screen.findByText("Endpoint reachable · 12 ms");
    expect(test).toHaveBeenCalledTimes(1);

    activate.mockRejectedValueOnce(new Error("bad key"));
    fireEvent.change(screen.getByLabelText("Developer API key"), { target: { value: "sk-bad" } });
    fireEvent.click(screen.getByRole("button", { name: "Validate & activate" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Authentication failed");
  });

  it("adds, edits, and removes a custom provider", async () => {
    const saved: Array<{ id: string; name: string; baseUrl: string; apiKey: string; model?: string }> = [];
    vi.spyOn(wails, "providerGet").mockResolvedValue(null);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    const list = vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    const save = vi.spyOn(wails, "customProvidersSave").mockImplementation(async (next) => {
      saved.length = 0;
      saved.push(...next);
      const persisted = next.map((p) => (p.id ? p : { ...p, id: "cp1" }));
      return { list: persisted, active: "" };
    });

    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /AI Runtime/i }));
    await waitFor(() => expect(useProviderStore.getState().catalogStatus).toBe("ready"));
    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(screen.getByRole("button", { name: /Custom OpenAI-compatible/ }));
    fireEvent.change(screen.getByLabelText("Custom provider name"), { target: { value: " Local " } });
    fireEvent.change(screen.getByLabelText("Custom provider base URL"), {
      target: { value: " http://localhost:11434/v1 " },
    });
    vi.spyOn(wails, "customProviderModels").mockResolvedValue(["llama"]);

    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    await screen.findByText(/Saved as inactive/);
    fireEvent.click(await screen.findByRole("button", { name: "Save only" }));
    await screen.findByText(/Model saved. Connection remains inactive/);
    expect(save).toHaveBeenCalledWith(
      [{ id: "cp1", name: "Local", baseUrl: "http://localhost:11434/v1", apiKey: "", model: "llama" }],
      expect.any(String),
      expect.anything(),
    );

    await screen.findByRole("button", { name: /Local/ });
    fireEvent.click(screen.getByRole("button", { name: /Local/ }));
    fireEvent.click(screen.getByRole("button", { name: "Edit configuration" }));
    fireEvent.change(screen.getByLabelText("Provider name"), { target: { value: "Local 2" } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() =>
      expect(save).toHaveBeenLastCalledWith(
        [expect.objectContaining({ id: "cp1", name: "Local 2" })],
        expect.any(String),
        expect.anything(),
      ),
    );
    await screen.findByText("Provider saved.");

    fireEvent.click(screen.getByRole("button", { name: /Local 2/ }));
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove provider" }));
    await waitFor(() => expect(save).toHaveBeenLastCalledWith([], expect.any(String)));
    expect(list).toHaveBeenCalled();
  });

  it("refreshes identity, customActive, and managed controls after removing the active custom provider", async () => {
    const custom = {
      id: "cp1",
      name: "Local",
      baseUrl: "http://localhost:11434/v1",
      apiKey: "cus-…9999",
      model: "llama",
    };
    const customInfo: ProviderInfo = {
      baseUrl: custom.baseUrl,
      model: custom.model,
      hasKey: true,
      keyMask: custom.apiKey,
      custom: true,
      customName: custom.name,
    };
    const managedInfo: ProviderInfo = {
      baseUrl: "https://api.test/v1",
      model: "m1",
      hasKey: true,
      keyMask: "sk-…1234",
    };
    const providerGet = vi
      .spyOn(wails, "providerGet")
      .mockResolvedValueOnce(customInfo)
      .mockResolvedValue(managedInfo);
    const list = vi
      .spyOn(wails, "customProvidersList")
      .mockResolvedValueOnce({ list: [custom], active: custom.id })
      .mockResolvedValue({ list: [], active: "" });
    const save = vi.spyOn(wails, "customProvidersSave").mockResolvedValue({ list: [], active: "" });
    const balance = vi.spyOn(wails, "providerBalance").mockResolvedValue({ creditBalance: 9.5 });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);

    renderSettings({ initialTab: "api" });
    fireEvent.click(await screen.findByRole("button", { name: /^Local$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove provider" }));

    await waitFor(() => expect(save).toHaveBeenLastCalledWith([], expect.any(String)));
    await screen.findByText(/9\.5 credits/);
    expect(providerGet).toHaveBeenCalledTimes(2);
    expect(list).toHaveBeenCalledTimes(1);
    expect(balance).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("button", { name: /^Local$/ })).toBeNull();
    expect(screen.getAllByText(/Active ·/)[0]).toBeTruthy();
    expect(screen.getByRole("button", { name: "Test endpoint" })).not.toBeDisabled();
    expect(screen.getByRole("button", { name: "Refresh" })).not.toBeDisabled();
    expect(screen.queryByText(/cus-…9999/)).toBeNull();
  });

  it("ignores delayed balance responses after switching providers", async () => {
    const preset = {
      id: "local-ai",
      name: "Local AI",
      baseUrl: "http://localhost:11434/v1",
      description: "Local endpoint",
      defaultModel: "llama3",
      keyOptional: true,
    };
    const added = {
      id: "cp_new",
      name: "Local AI",
      baseUrl: "http://localhost:11434/v1",
      apiKey: "k",
      model: "llama3",
    };
    let resolveBalance!: (value: ProviderAccount | null) => void;
    const pendingBalance = new Promise<ProviderAccount | null>((resolve) => {
      resolveBalance = resolve;
    });
    vi.spyOn(wails, "providerGet")
      .mockResolvedValueOnce({ baseUrl: "https://api.test/v1", model: "m1", hasKey: true })
      .mockResolvedValue({
        baseUrl: added.baseUrl,
        model: added.model,
        hasKey: true,
        custom: true,
        customName: added.name,
      });
    const balance = vi.spyOn(wails, "providerBalance").mockReturnValue(pendingBalance);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([preset]);
    vi.spyOn(wails, "customProvidersList")
      .mockResolvedValueOnce({ list: [], active: "" })
      .mockResolvedValue({ list: [added], active: added.id });
    vi.spyOn(wails, "customProvidersSave").mockResolvedValue({ list: [added], active: "" });
    vi.spyOn(wails, "customProviderActivate").mockResolvedValue({
      outcome: "activated",
      provider: added,
      model: added.model,
      verified: true,
      verification: "endpoint_verified",
    });

    renderSettings({ initialTab: "api" });
    await waitFor(() => expect(balance).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(await screen.findByRole("button", { name: /Local AI/ }));
    fireEvent.change(screen.getByLabelText("Local AI API key"), { target: { value: "k" } });
    vi.spyOn(wails, "customProviderModels").mockResolvedValue(["llama3"]);
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    fireEvent.click(await screen.findByRole("button", { name: "Save & use for new turns" }));
    await screen.findByText("Active — Local AI (model: llama3)");

    fireEvent.click(screen.getByRole("button", { name: /Agent1337 Developer API/i }));
    await screen.findByText(/Credits & usage are available only while the Agent1337 Developer API is active/);

    await act(async () => {
      resolveBalance({ creditBalance: 777 });
      await Promise.resolve();
    });

    expect(screen.queryByText(/777 credits/)).toBeNull();
    expect(screen.getByText(/Credits & usage are available only while the Agent1337 Developer API is active/)).toBeTruthy();
    expect(balance).toHaveBeenCalledTimes(1);
  });

  it("ignores a delayed initial identity response after a provider switch", async () => {
    const preset = {
      id: "local-ai",
      name: "Local AI",
      baseUrl: "http://localhost:11434/v1",
      description: "Local endpoint",
      defaultModel: "llama3",
      keyOptional: true,
    };
    const added = {
      id: "cp_new",
      name: "Local AI",
      baseUrl: "http://localhost:11434/v1",
      apiKey: "k",
      model: "llama3",
    };
    let resolveOld!: (value: ProviderInfo | null) => void;
    const oldIdentity = new Promise<ProviderInfo | null>((resolve) => {
      resolveOld = resolve;
    });
    vi.spyOn(wails, "providerGet")
      .mockImplementationOnce(() => oldIdentity)
      .mockResolvedValue({
        baseUrl: added.baseUrl,
        model: added.model,
        hasKey: true,
        custom: true,
        customName: added.name,
      });
    const balance = vi.spyOn(wails, "providerBalance").mockResolvedValue({ creditBalance: 555 });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([preset]);
    vi.spyOn(wails, "customProvidersList")
      .mockResolvedValueOnce({ list: [], active: "" })
      .mockResolvedValue({ list: [added], active: added.id });
    vi.spyOn(wails, "customProvidersSave").mockResolvedValue({ list: [added], active: "" });
    vi.spyOn(wails, "customProviderActivate").mockResolvedValue({
      outcome: "activated",
      provider: added,
      model: added.model,
      verified: true,
      verification: "endpoint_verified",
    });

    renderSettings({ initialTab: "api" });
    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(await screen.findByRole("button", { name: /Local AI/ }));
    fireEvent.change(screen.getByLabelText("Local AI API key"), { target: { value: "k" } });
    vi.spyOn(wails, "customProviderModels").mockResolvedValue(["llama3"]);
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    fireEvent.click(await screen.findByRole("button", { name: "Save & use for new turns" }));
    await screen.findByText("Active — Local AI (model: llama3)");

    fireEvent.click(screen.getByRole("button", { name: /Agent1337 Developer API/i }));
    await screen.findByText(/Credits & usage are available only while the Agent1337 Developer API is active/);

    await act(async () => {
      resolveOld({ baseUrl: "https://api.test/v1", model: "old-model", hasKey: true });
      await Promise.resolve();
    });

    await screen.findByText(/Credits & usage are available only while the Agent1337 Developer API is active/);
    expect(screen.queryByText(/old-model/)).toBeNull();
    expect(screen.queryByText(/555 credits/)).toBeNull();
    expect(balance).not.toHaveBeenCalled();
  });

  it("clears stale managed balance and blocks refresh after activating a custom provider", async () => {
    const preset = {
      id: "local-ai",
      name: "Local AI",
      baseUrl: "http://localhost:11434/v1",
      description: "Local endpoint",
      defaultModel: "llama3",
      keyOptional: true,
    };
    const added = {
      id: "cp_new",
      name: "Local AI",
      baseUrl: "http://localhost:11434/v1",
      apiKey: "k",
      model: "llama3",
    };
    const customInfo = {
      baseUrl: "http://localhost:11434/v1",
      model: "llama3",
      hasKey: true,
      custom: true,
      customName: "Local AI",
    };
    vi.spyOn(wails, "providerGet")
      .mockResolvedValueOnce({ baseUrl: "https://api.test/v1", model: "m1", hasKey: true })
      .mockResolvedValue(customInfo);
    const balance = vi.spyOn(wails, "providerBalance").mockResolvedValue({ creditBalance: 12.5 });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([preset]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValueOnce({ list: [], active: "" }).mockResolvedValue({ list: [added], active: added.id });
    vi.spyOn(wails, "customProvidersSave").mockResolvedValue({ list: [added], active: "" });
    vi.spyOn(wails, "customProviderActivate").mockResolvedValue({
      outcome: "activated",
      provider: added,
      model: added.model,
      verified: true,
      verification: "endpoint_verified",
    });

    renderSettings({ initialTab: "api" });
    await screen.findByText(/12\.5 credits/);
    expect(balance).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(await screen.findByRole("button", { name: /Local AI/ }));
    fireEvent.change(screen.getByLabelText("Local AI API key"), { target: { value: "k" } });
    vi.spyOn(wails, "customProviderModels").mockResolvedValue(["llama3"]);
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    fireEvent.click(await screen.findByRole("button", { name: "Save & use for new turns" }));
    await screen.findByText("Active — Local AI (model: llama3)");

    fireEvent.click(screen.getByRole("button", { name: /Agent1337 Developer API/i }));
    await screen.findByText(/Credits & usage are available only while the Agent1337 Developer API is active/);
    expect(screen.queryByText(/12\.5 credits/)).toBeNull();
    expect(balance).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "Refresh" })).toBeDisabled();
  });

  it("installs a preset provider and activates it", async () => {
    const preset = {
      id: "local-ai",
      name: "Local AI",
      baseUrl: "http://localhost:11434/v1",
      description: "Local endpoint",
      defaultModel: "llama3",
      keyOptional: true,
    };
    const added = {
      id: "cp_new",
      name: "Local AI",
      baseUrl: "http://localhost:11434/v1",
      apiKey: "k",
      model: "llama3",
    };
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "http://localhost:11434/v1",
      model: "llama3",
      hasKey: false,
      custom: true,
      customName: "Local AI",
    });
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([preset]);
    const list = vi.spyOn(wails, "customProvidersList")
      .mockResolvedValueOnce({ list: [], active: "" })
      .mockResolvedValue({ list: [added], active: "cp_new" });
    const save = vi
      .spyOn(wails, "customProvidersSave")
      .mockResolvedValue({ list: [added], active: "" });
    const activate = vi
      .spyOn(wails, "customProviderActivate")
      .mockResolvedValue({
        outcome: "activated",
        provider: added,
        model: added.model,
        verified: true,
        verification: "endpoint_verified",
      });

    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /AI Runtime/i }));
    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(await screen.findByRole("button", { name: /Local AI/ }));
    fireEvent.change(screen.getByLabelText("Local AI API key"), { target: { value: "k" } });
    vi.spyOn(wails, "customProviderModels").mockResolvedValue(["llama3"]);
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    fireEvent.click(await screen.findByRole("button", { name: "Save & use for new turns" }));

    await screen.findByText("Active — Local AI (model: llama3)");
    expect(save).toHaveBeenCalledWith(
      [expect.objectContaining({ name: "Local AI", baseUrl: preset.baseUrl, apiKey: "k", model: "" })],
      expect.any(String),
      expect.objectContaining({}),
    );
    expect(activate).toHaveBeenCalledWith("cp_new", {});
    expect(list).toHaveBeenCalledTimes(2);
  });
});

describe("SettingsPage security and policy domains", () => {
  it("keeps unread policies unavailable and retains invalid drafts for correction", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    vi.spyOn(wails, "toolDenyGet").mockRejectedValueOnce(new Error("private")).mockResolvedValue(["http_.*"]);
    const paths = vi.spyOn(wails, "pathDenyGet").mockResolvedValue(["~/.ssh"]);
    vi.spyOn(wails, "toolDenySet").mockRejectedValue(new Error("pola deny list tidak sah private"));
    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /Security & Privacy/i }));
    await screen.findByText(/Could not load tool deny list/);
    expect(screen.queryByText("Save deny list")).toBeNull();
    fireEvent.click(screen.getByText("Retry"));
    fireEvent.change(await screen.findByDisplayValue("http_.*"), { target: { value: "[" } });
    fireEvent.click(screen.getByText("Save deny list"));
    expect(await screen.findByText(/Invalid tool pattern/)).toBeVisible();
    expect(screen.queryByText(/private/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Back to workspace" }));
    fireEvent.click(screen.getByText("Keep editing"));
    expect(screen.getByDisplayValue("[")).toBeVisible();
    expect(screen.getByDisplayValue("~/.ssh")).toBeVisible();
    expect(paths).toHaveBeenCalledTimes(1);
  });

  it("loads and saves tool and path deny lists", async () => {
    vi.spyOn(wails, "toolDenyGet").mockResolvedValue(["http_.*"]);
    vi.spyOn(wails, "pathDenyGet").mockResolvedValue(["~/.ssh"]);
    const saveTools = vi.spyOn(wails, "toolDenySet").mockResolvedValue(["http_.*"]);
    const savePaths = vi.spyOn(wails, "pathDenySet").mockResolvedValue(["~/.ssh"]);

    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /Security & Privacy/i }));
    await screen.findByDisplayValue("http_.*");
    await screen.findByDisplayValue("~/.ssh");

    const toolInput = screen.getByDisplayValue("http_.*");
    fireEvent.change(toolInput, { target: { value: "  http_.*  " } });
    fireEvent.click(screen.getByRole("button", { name: "Add pattern" }));
    const toolInputs = screen.getAllByLabelText("Tool deny list patterns entry");
    fireEvent.change(toolInputs[toolInputs.length - 1], { target: { value: "# ignored" } });
    fireEvent.click(screen.getByRole("button", { name: "Save deny list" }));
    await screen.findByText("Saved — 1 pattern active.");
    expect(saveTools).toHaveBeenCalledWith(["http_.*"]);

    fireEvent.click(screen.getByRole("button", { name: "Save protected paths" }));
    await screen.findByText("Saved — 1 protected path active.");
    expect(savePaths).toHaveBeenCalledWith(["~/.ssh"]);
  });

  it("rolls back computer control and Bug Hunting toggles when saving fails", async () => {
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    vi.spyOn(window, "confirm").mockReturnValue(true);
    vi.spyOn(wails, "saveSettings").mockRejectedValue(new Error("disk full"));

    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /Execution/i }));
    const computerToggle = await screen.findByRole("switch", { name: /Allow computer control/i });
    fireEvent.click(computerToggle);
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toBe(
        "Could not save computer control. Check workspace storage and retry.",
      ),
    );
    expect(computerToggle.getAttribute("aria-checked")).toBe("false");

    fireEvent.click(screen.getByRole("button", { name: /Platforms/i }));
    const bugToggle = await screen.findByRole("switch", {
      name: /Toggle Bug Hunting Platform mode globally/i,
    });
    fireEvent.click(bugToggle);
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toBe(
        "Could not save Bug Hunting mode. Check workspace storage and retry.",
      ),
    );
    expect(bugToggle.getAttribute("aria-checked")).toBe("false");
  });
});

describe("SettingsPage skills, desktop, and privacy domains", () => {
  it("redirects the legacy skills target to Library without a second editor", async () => {
    const onOpenLibrarySkills = vi.fn();
    renderSettings({initialTab:"skills", onOpenLibrarySkills});
    await waitFor(() => expect(onOpenLibrarySkills).toHaveBeenCalledOnce());
    expect(screen.queryByRole("button",{ name:"Skills" })).toBeNull();
  });

  it("loads desktop preferences and persists toggles", async () => {
    vi.spyOn(wails, "desktopGet").mockResolvedValue({
      preferences: { notifications: true, closeToTray: false, startAtLogin: true },
      status: { available: true, permission: "granted", platform: "linux", devMode: false },
    });
    const save = vi.spyOn(wails, "desktopSave").mockResolvedValue({
      notifications: false,
      closeToTray: false,
      startAtLogin: true,
    });

    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /^General$/i }));
    const notifications = await screen.findByRole("switch", { name: "Desktop notifications" });
    await waitFor(() => expect(notifications.getAttribute("aria-checked")).toBe("true"));
    expect(screen.getByRole("switch", { name: "Start at login" }).getAttribute("aria-checked")).toBe("true");

    fireEvent.click(notifications);
    await waitFor(() =>
      expect(save).toHaveBeenCalledWith({
        notifications: false,
        closeToTray: false,
        startAtLogin: true,
      }),
    );
    await waitFor(() => expect(notifications.getAttribute("aria-checked")).toBe("false"));
  });

  it("exports the audit log and shows the result", async () => {
    const exportAudit = vi.spyOn(wails, "auditExport").mockResolvedValue("/tmp/audit.jsonl");
    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /Security & Privacy/i }));
    fireEvent.click(screen.getByRole("button", { name: "Export audit log (JSONL)" }));
    await screen.findByText("Exported to /tmp/audit.jsonl");
    expect(exportAudit).toHaveBeenCalledTimes(1);
  });

  it("shows audit export failures", async () => {
    vi.spyOn(wails, "auditExport").mockRejectedValue(new Error("disk full"));
    renderSettings();
    fireEvent.click(screen.getByRole("button", { name: /Security & Privacy/i }));
    fireEvent.click(screen.getByRole("button", { name: "Export audit log (JSONL)" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(/Could not export the audit log/);
  });
});

describe("Settings destinations", () => {
  it.each([
    ["basic", "General"], ["performance", "Execution"], ["shell", "Execution"],
    ["privacy", "Security & Privacy"], ["mcp", "Connections"], ["api", "AI Runtime"],
    ["platforms", "Platforms"], ["unknown", "General"],
    ["constructor", "General"],
  ])("resolves %s to %s", (tab, label) => {
    renderSettings({ initialTab: tab as SettingsPageProps["initialTab"] });
    expect(screen.getByRole("heading", { level: 1, name: label })).toBeTruthy();
    expect(screen.getByRole("button", { current: "page" })).toHaveTextContent(label);
  });

  it("keeps the selected category across parent renders with new callbacks", () => {
    const { rerender, props } = renderSettings({ onOpenLibraryPlaybooks: vi.fn() });
    fireEvent.click(screen.getByRole("button", { name: "Execution" }));
    rerender(<SettingsPage {...props} theme="light" onOpenLibraryPlaybooks={vi.fn()} />);
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("Execution");
  });

  it("reveals desktop preferences inside General", () => {
    renderSettings({ initialTab: "desktop" });
    expect(document.activeElement?.id).toBe("settings-desktop");
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("General");
  });
});

describe("Runtime model selection", () => {
  const managed = { hasKey: true, baseUrl: "https://example.test/v1", model: "alpha" };
  it("preserves the active model on failure and publishes a validated retry", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(managed);
    vi.spyOn(wails, "providerModels").mockResolvedValue(["alpha", "beta"]);
    const save = vi.spyOn(wails, "providerSetModel")
      .mockRejectedValueOnce(new Error("model unavailable"))
      .mockResolvedValue({ ...managed, model: "beta" });
    renderSettings({ initialTab: "runtime" });
    fireEvent.click(await screen.findByRole("button", { name: "Discover models" }));
    fireEvent.click(await screen.findByRole("radio", { name: "beta" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Model unavailable");
    expect(screen.getByRole("radio", { name: "alpha" })).toBeChecked();
    fireEvent.click(screen.getByRole("radio", { name: "beta" }));
    await screen.findByText("Model saved for new turns.");
    expect(save).toHaveBeenLastCalledWith("beta");
    expect(useProviderStore.getState().info?.model).toBe("beta");
  });

  it("discovers on the selected inactive endpoint and saves only its model at the reviewed revision", async () => {
    const item = { id: "local", name: "Local", apiKey: "", baseUrl: "http://localhost/v1" };
    vi.spyOn(wails, "providerGet").mockResolvedValue(managed);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [item], active: "", revision: "one" });
    const discover = vi.spyOn(wails, "customProviderModels").mockResolvedValue(["gamma"]);
    const save = vi.spyOn(wails, "customProvidersSave").mockImplementation(async list => ({ list, active: "", revision: "two" }));
    renderSettings({ initialTab: "runtime" });
    fireEvent.click(await screen.findByRole("button", { name: "Local" }));
    expect(screen.getByRole("region", { name: "Current route" })).toHaveTextContent("alpha");
    fireEvent.click(screen.getByRole("button", { name: "Discover models" }));
    fireEvent.click(await screen.findByRole("radio", { name: "gamma" }));
    expect(discover).toHaveBeenCalledWith("local");
    fireEvent.click(screen.getByRole("button", { name: "Save model" }));
    await screen.findByText("Provider saved.");
    expect(save).toHaveBeenCalledWith([{ ...item, model: "gamma" }], "one", expect.anything());
    expect(useProviderStore.getState().info).toMatchObject(managed);
  });
});

describe("Guided connection setup", () => {
  const local = { id: "local", name: "Local", baseUrl: "http://localhost:11434/v1", apiKey: "" };
  function setup(list: wails.CustomProvider[] = []) {
    vi.spyOn(wails, "providerGet").mockResolvedValue({ baseUrl: "https://example.test", hasKey: true, model: "old" });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list, active: "", revision: "r1" });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([{ ...local, keyOptional: true }]);
    const save = vi.spyOn(wails, "customProvidersSave").mockImplementation(async (list, rev) => ({
      list: list.map(c => ({...c,id:local.id,apiKey:""})), active:"", revision: rev+"x",
    }));
    renderSettings({ initialTab: "runtime" });
    fireEvent.click(screen.getByRole("button", {name: "Add provider"}));
    return save;
  }

  it("allows separate protocols at one gateway while rejecting duplicates within a protocol", async () => {
    const save = setup([{ ...local, name: "Existing Messages", protocol: "anthropic" }]);
    fireEvent.click(await screen.findByRole("button", { name: /Custom Anthropic-compatible/ }));
    fireEvent.change(screen.getByLabelText("Custom provider name"), { target: { value: "Other" } });
    fireEvent.change(screen.getByLabelText("Custom provider base URL"), { target: { value: local.baseUrl } });
    expect(await screen.findByText(/Already saved as Existing Messages/)).toBeVisible();
    expect(screen.getByRole("button", { name: "Save & continue" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Back" }));
    fireEvent.click(screen.getByRole("button", { name: "Discard changes" }));
    fireEvent.click(await screen.findByRole("button", { name: /^Local/ }));
    expect(screen.getByRole("button", { name: "Save & continue" })).toBeEnabled();
    expect(save).not.toHaveBeenCalled();
  });

  it("saves an Anthropic Messages connection and retains its protocol without resending the key", async () => {
    const save = setup();
    const discover = vi.spyOn(wails, "customProviderModels").mockResolvedValue(["first", "second"]);
    fireEvent.click(await screen.findByRole("button", { name: /Custom Anthropic-compatible/ }));
    expect(screen.getByText(/x-api-key header/)).toBeVisible();
    const change = (label: string, value: string) =>
      fireEvent.change(screen.getByLabelText(label), { target: { value } });
    change("Custom provider name", "Messages");
    const baseUrl = "https://proxy.test/v1";
    change("Custom provider base URL", baseUrl + "/messages/");
    const next = screen.getByRole("button", { name: "Save & continue" });
    expect(next).toBeDisabled();
    change("Custom provider base URL", baseUrl);
    change("Custom provider API key", "temporary-input");
    await waitFor(() => expect(next).toBeEnabled());
    fireEvent.click(next);
    fireEvent.click(await screen.findByRole("radio", { name: "second" }));
    const entry = { name: "Messages", baseUrl, protocol: "anthropic" };
    expect(save).toHaveBeenCalledWith(
      [{ ...entry, id: "", model: "", apiKey: "temporary-input" }], "r1", expect.anything(),
    );
    expect(discover).toHaveBeenCalledWith(local.id);
    expect(JSON.stringify(useProviderStore.getState())).not.toContain("temporary-input");
    fireEvent.click(screen.getByRole("button", { name: "Save only" }));
    expect(await screen.findByText(/Model saved. Connection remains inactive/)).toBeVisible();
    expect(save).toHaveBeenLastCalledWith(
      [{ ...entry, id: local.id, apiKey: "", model: "second" }], "r1x", expect.anything(),
    );
    expect(screen.getByText(/Anthropic Messages · x-api-key/)).toBeVisible();
    expect(useProviderStore.getState().info?.model).toBe("old");
  });

  it("rejects unsafe endpoints and clears a key typed for a different URL", async () => {
    const save = setup();
    fireEvent.click(await screen.findByRole("button", { name: /Local/ }));
    fireEvent.change(screen.getByLabelText("Local API key"), { target: {value:"draft-secret"} });
    const url = screen.getByLabelText("Custom provider base URL");
    for (const value of ["https://user:pass@host", "https://host/v1?key=x", "http://host/chat/completions", "http:bad"]) {
      fireEvent.change(url, { target: {value} });
      expect(screen.getByRole("button", { name: "Save & continue" })).toBeDisabled();
    }
    expect(screen.getByLabelText("Local API key")).toHaveValue("");
    expect(save).not.toHaveBeenCalled();
  });

  it("keeps a saved inactive entry on discovery failure and offers consent only for a backend challenge", async () => {
    const save = setup();
    vi.spyOn(wails, "customProviderModels").mockRejectedValue(new Error("401 secret-response"));
    const activate = vi.spyOn(wails, "customProviderActivate")
      .mockResolvedValueOnce({ outcome: "blocked", failureKind: "auth_failed", provider: local, model:"manual", verified:false, verification:"auth_failed" })
      .mockResolvedValueOnce({ outcome: "confirmation_required", confirmationToken:"once", provider:local, model:"manual", verified:false, verification:"verification_unavailable" });
    fireEvent.click(await screen.findByRole("button", { name: /Local/ }));
    fireEvent.click(screen.getByRole("button", { name:"Save & continue" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Authentication failed");
    expect(screen.queryByText(/secret-response/)).toBeNull();
    expect(activate).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText("Manual model ID"),{target:{value:"manual"}});
    fireEvent.click(screen.getByRole("button",{name:"Save and retry activation"}));
    await waitFor(() => expect(activate).toHaveBeenCalledOnce());
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(useProviderStore.getState().info?.model).toBe("old");
    expect(save).toHaveBeenLastCalledWith([{...local,model:"manual"}],"r1x",expect.anything());
    fireEvent.click(screen.getByRole("button",{name:"Save and retry activation"}));
    expect(await screen.findByRole("alertdialog")).toHaveTextContent("without endpoint verification");
    expect(save).toHaveBeenCalledTimes(2);
  });
});
