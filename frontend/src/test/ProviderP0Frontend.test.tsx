import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import React from "react";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { SettingsPage, type SettingsPageProps } from "../components/SettingsPage";
import { Composer } from "../components/Composer";
import { IntegrationsLibrary } from "../components/library/IntegrationsLibrary";
import { useChatStore } from "../stores/chatStore";
import { useProviderStore } from "../stores/providerStore";
import * as wails from "../lib/wails";
import { providerErrorText } from "../lib/providerErrors";
import { providerStatusView } from "../lib/providerStatus";
import type { CustomProvider, ProviderInfo } from "../lib/wails";

function settingsProps(overrides: Partial<SettingsPageProps> = {}): SettingsPageProps {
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

const managedInfo: ProviderInfo = {
  baseUrl: "https://api.test/v1",
  model: "m1",
  hasKey: true,
  keyMask: "sk-…1234",
  verification: "not_checked",
};

const local: CustomProvider = {
  id: "cp1",
  name: "Local",
  baseUrl: "http://localhost:11434/v1",
  apiKey: "cus-…9999",
  model: "llama",
};

const localInfo: ProviderInfo = {
  baseUrl: local.baseUrl,
  model: "llama",
  hasKey: true,
  keyMask: local.apiKey,
  custom: true,
  customName: local.name,
  models: ["llama"],
  verification: "endpoint_verified",
};

function activated(cp: CustomProvider, verification = "endpoint_verified") {
  return {
    outcome: "activated" as const,
    provider: cp,
    model: cp.model ?? "",
    verified: verification === "endpoint_verified",
    verification,
  };
}

beforeEach(() => {
  vi.restoreAllMocks();
  localStorage.clear();
  useProviderStore.getState().reset();
  useChatStore.getState().reset();
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe("P0.2/P0.5/P0.6 Settings provider flows", () => {
  it("requires an explicit endpoint-change key decision and sends request-only clearApiKey", async () => {
    const check = vi.spyOn(wails, "providerTest").mockResolvedValue({ ok: true, latencyMs: 7 });
    vi.spyOn(wails, "providerGet").mockResolvedValue(localInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [local], active: local.id });
    const save = vi.spyOn(wails, "customProvidersSave").mockImplementation(async (next) => ({
      list: next.map((p) => (p.id ? { ...p, apiKey: p.apiKey ? mask(p.apiKey) : "" } : p)),
      active: local.id,
    }));

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(await screen.findByRole("button", { name: /^Local$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Edit configuration" }));
    await waitFor(() => expect((screen.getByLabelText("Provider base URL") as HTMLInputElement).value).toBe(local.baseUrl));

    fireEvent.change(screen.getByLabelText("Provider API key"), { target: { value: "draft-key" } });
    fireEvent.change(screen.getByLabelText("Provider base URL"), {
      target: { value: "http://localhost:11434/v2" },
    });
    expect(screen.getByLabelText("Provider API key")).toHaveValue("");
    expect(screen.getByText(/Endpoint changed\. The saved API key belongs to the previous endpoint/)).toBeTruthy();
    const saveBtn = screen.getByRole("button", { name: "Save changes" }) as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(true);

    const clearBox = screen.getByLabelText("Clear saved API key and continue without a key");
    fireEvent.click(clearBox);
    expect(saveBtn.disabled).toBe(false);
    fireEvent.click(saveBtn);

    await waitFor(() => expect(save).toHaveBeenCalled());
    const sent = vi.mocked(save).mock.calls[0][0];
    expect(sent[0]).toMatchObject({
      id: "cp1",
      baseUrl: "http://localhost:11434/v2",
      apiKey: "",
      clearApiKey: true,
    });
    expect(await screen.findByText("Provider saved.")).toBeTruthy();
    expect(check).toHaveBeenCalledOnce();
  });

  it("shows custom save feedback in the custom pane and preserves the draft on failure", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    let currentList = [local];
    vi.spyOn(wails, "customProvidersList").mockImplementation(async () => ({ list: currentList, active: "" }));
    const save = vi
      .spyOn(wails, "customProvidersSave")
      .mockRejectedValueOnce(new Error("disk full"))
      .mockImplementation(async (next) => {
        currentList = next.map((p) => ({ ...p, name: p.name.trim() || p.name }));
        return { list: currentList, active: "" };
      });

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(await screen.findByRole("button", { name: /^Local$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Edit configuration" }));
    fireEvent.change(screen.getByLabelText("Provider name"), { target: { value: "Renamed" } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

    const err = await screen.findByRole("alert");
    expect(err.textContent).toContain("Could not save the provider change");
    expect(err.textContent).not.toContain("disk full");
    expect((screen.getByLabelText("Provider name") as HTMLInputElement).value).toBe("Renamed");
    expect(screen.queryByText("Provider saved.")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await screen.findByText("Provider saved.");
    expect(save).toHaveBeenCalledTimes(2);

    // Feedback belongs to the custom pane and must not appear in built-in detail.
    fireEvent.click(screen.getByRole("button", { name: /Agent1337 Developer API/i }));
    expect(screen.queryByText("Provider saved.")).toBeNull();
  });

  it("handles manual confirmation in Settings without implying verification", async () => {
    let active = "";
    let first = true;
    let localVerification = "endpoint_verified";
    vi.spyOn(wails, "providerGet").mockImplementation(async () =>
      active ? { ...localInfo, verification: localVerification } : managedInfo,
    );
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockImplementation(async () => ({
      list: [local],
      active,
    }));
    const activate = vi.spyOn(wails, "customProviderActivate").mockImplementation(async (id, options) => {
      if (first) {
        first = false;
        return {
          outcome: "confirmation_required",
          provider: local,
          model: local.model ?? "",
          verified: false,
          verification: "not_checked",
          failureKind: "verification_unavailable",
          error: "endpoint does not support /models discovery",
          confirmationToken: "tok-once",
        };
      }
      expect(id).toBe("cp1");
      expect(options).toEqual({ confirmationToken: "tok-once" });
      active = "cp1";
      localVerification = "active_unverified";
      return activated(local, "active_unverified");
    });

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(await screen.findByRole("button", { name: /^Local$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Use this provider" }));

    expect(await screen.findByRole("alertdialog", { name: "Confirm manual model activation" })).toBeTruthy();
    expect(screen.getByText(/Active · not verified/)).toBeTruthy();
    expect(screen.queryByText(/Active — Local/)).toBeNull();
    expect(activate).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "Activate without verification" }));
    await screen.findByText(/Active — Local \(model: llama\) · endpoint not verified/);
    expect(activate).toHaveBeenCalledTimes(2);
    expect(screen.getAllByText("Active · not verified")[0]).toBeTruthy();
  });

  it("confirms custom removal in-app, preserves detail on failure, and updates fallback on success", async () => {
    let active = "cp1";
    let list = [local];
    vi.spyOn(wails, "providerGet").mockImplementation(async () => (active ? localInfo : managedInfo));
    vi.spyOn(wails, "providerBalance").mockResolvedValue({ creditBalance: 4.5 });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockImplementation(async () => ({
      list,
      active,
    }));
    const save = vi
      .spyOn(wails, "customProvidersSave")
      .mockRejectedValueOnce(new Error("cannot write"))
      .mockImplementation(async () => {
        active = "";
        list = [];
        return { list: [], active: "" };
      });

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(await screen.findByRole("button", { name: /^Local$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    const dialog = await screen.findByRole("alertdialog", { name: "Remove provider" });
    expect(dialog.textContent).toContain("Remove Local?");
    expect(dialog.textContent).toContain("switches new turns to the Agent1337 Developer API route");
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alertdialog", { name: "Remove provider" })).toBeNull();
    expect(screen.getByRole("button", { name: "Edit configuration" })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove provider" }));
    const err = await screen.findByRole("alert");
    expect(err.textContent).toContain("Could not save the provider change");
    expect(err.textContent).not.toContain("cannot write");
    expect(screen.getByRole("button", { name: "Local", current: true })).toBeTruthy();
    expect(save).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByRole("button", { name: "Remove" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove provider" }));
    await screen.findByText("Provider removed.");
    expect(save).toHaveBeenCalledTimes(2);
    expect(await screen.findByText(/4\.5 credits/)).toBeTruthy();
  });

  it("shows explicit loading/error states and guards dirty close with an in-app dialog", async () => {
    const getProvider = vi
      .spyOn(wails, "providerGet")
      .mockRejectedValueOnce(new Error("db locked"))
      .mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    const onClose = vi.fn();

    render(<SettingsPage {...settingsProps({ initialTab: "api", onClose })} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not load provider status: Storage is busy");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(getProvider).toHaveBeenCalledTimes(2));
    await screen.findAllByText(/api\.test/);

    fireEvent.change(screen.getByLabelText("Developer API key"), { target: { value: "sk-draft" } });
    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    });
    const dialog = await screen.findByRole("alertdialog", { name: "Discard unsaved provider changes" });
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole("button", { name: "Keep editing" }));
    expect((screen.getByLabelText("Developer API key") as HTMLInputElement).value).toBe("sk-draft");

    act(() => {
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }));
    });
    fireEvent.click(await screen.findByRole("button", { name: "Discard and close" }));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect((screen.getByLabelText("Developer API key") as HTMLInputElement).value).toBe("");
  });

  it("documents encrypted storage accurately and separates /models check from balance", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue({ creditBalance: 3 });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    await screen.findByText(/3 credits/);
    const check = screen.getByRole("button", { name: "Test endpoint" });
    expect(check).toBeTruthy();
    expect(check.getAttribute("title")).toContain("GET /models");
    expect(check.getAttribute("title")).toContain("Balance is refreshed separately");
    expect(
      screen.getByText(/Provider API keys are encrypted in local settings\. The encryption key is stored in your operating system's keyring when available, with a local key-file fallback\./),
    ).toBeTruthy();
    expect(screen.queryByText(/plaintext/i)).toBeNull();
    expect(screen.getAllByText("Active · not checked")[0]).toBeTruthy();
  });

  it("resets all add-provider fields when reopening Add provider", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([
      {
        id: "local-ai",
        name: "Local AI",
        baseUrl: "http://localhost:11434/v1",
        defaultModel: "llama3",
        keyOptional: true,
      },
    ]);
    vi.spyOn(wails, "customProvidersSave").mockResolvedValue({ list: [], active: "" });

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(await screen.findByRole("button", { name: /Add provider/i }));
    fireEvent.click(await screen.findByRole("button", { name: /Local AI/ }));
    fireEvent.change(screen.getByLabelText("Local AI API key"), { target: { value: "k" } });
    fireEvent.change(screen.getByLabelText("Custom provider name"), { target: { value: "Draft" } });
    fireEvent.click(screen.getByRole("button", { name: /Agent1337 Developer API/i }));
    // Discard guard appears because add view is dirty; confirm it.
    fireEvent.click(await screen.findByRole("button", { name: "Discard changes" }));
    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(screen.getByRole("button", { name: /Custom OpenAI-compatible/ }));
    expect((screen.getByLabelText("Custom provider name") as HTMLInputElement).value).toBe("");
    expect(screen.getByLabelText("Custom provider API key")).toHaveValue("");
    expect(screen.queryByLabelText("Local AI API key")).toBeNull();
  });
});

function mask(k: string): string {
  return k.length > 8 ? `${k.slice(0, 4)}…${k.slice(-4)}` : k;
}

describe("P0.3/P0.5 ModelFlyout inline failures and confirmation", () => {
  const managed: ProviderInfo = {
    baseUrl: "https://api.test/v1",
    model: "m1",
    hasKey: true,
    models: ["m1", "m2"],
    verification: "endpoint_verified",
  };

  it("preserves previous model and keeps menu open with inline error when model save fails", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(managed);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    const setModel = vi
      .spyOn(wails, "providerSetModel")
      .mockRejectedValueOnce(new Error("model m2 is not offered"))
      .mockResolvedValue({ ...managed, model: "m2" });

    render(
      <Composer
        disabled={false}
        onEnsureConversation={vi.fn()}
        onOpenSettings={vi.fn()}
      />,
    );
    const trigger = await screen.findByRole("button", { name: /Model:/i });
    await waitFor(() => expect(trigger.textContent).toContain("m1"));
    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole("menuitemradio", { name: "m2" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Model unavailable");
    expect(screen.getByRole("menu", { name: "Provider and model" })).toBeTruthy();
    expect(trigger.textContent).toContain("m1");
    expect(setModel).toHaveBeenCalledWith("m2");

    // A later successful selection updates the trigger and closes the menu.
    fireEvent.click(screen.getByRole("menuitemradio", { name: "m2" }));
    await waitFor(() => expect(trigger.textContent).toContain("m2"));
    expect(screen.queryByRole("menu", { name: "Provider and model" })).toBeNull();
  });

  it("preserves previous provider on blocked switch and handles manual confirmation", async () => {
    let active = "";
    let attempt = 0;
    let localVerification = "endpoint_verified";
    vi.spyOn(wails, "providerGet").mockImplementation(async () =>
      active ? { ...localInfo, verification: localVerification } : managed,
    );
    vi.spyOn(wails, "customProvidersList").mockImplementation(async () => ({
      list: [local],
      active,
    }));
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    const activate = vi.spyOn(wails, "customProviderActivate").mockImplementation(async (id, options) => {
      attempt += 1;
      if (attempt === 1) {
        return {
          outcome: "blocked",
          provider: local,
          model: local.model ?? "",
          verified: false,
          verification: "auth_failed",
          failureKind: "auth_failed",
          error: "API key rejected",
        };
      }
      if (attempt === 2) {
        expect(options).toEqual({});
        return {
          outcome: "confirmation_required",
          provider: local,
          model: local.model ?? "",
          verified: false,
          verification: "not_checked",
          failureKind: "verification_unavailable",
          error: "endpoint discovery unsupported",
          confirmationToken: "model-token",
        };
      }
      expect(id).toBe("cp1");
      expect(options).toEqual({ confirmationToken: "model-token" });
      active = "cp1";
      localVerification = "active_unverified";
      return activated(local, "active_unverified");
    });

    render(
      <Composer
        disabled={false}
        onEnsureConversation={vi.fn()}
        onOpenSettings={vi.fn()}
      />,
    );
    const trigger = await screen.findByRole("button", { name: /Model:/i });
    await waitFor(() => expect(trigger.textContent).toContain("Agent1337"));
    fireEvent.click(trigger);
    expect(screen.queryByRole("menuitemradio", { name: /Local/ })).toBeNull();
    fireEvent.click(screen.getByRole("menuitem", {name:"Manage providers"}));
    render(<SettingsPage {...settingsProps({ initialTab:"runtime" })} />);
    fireEvent.click(await screen.findByRole("button", {name:"Local"}));
    fireEvent.click(screen.getByRole("button", {name:"Use this provider"}));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toMatch(/Authentication failed/i);
    expect(trigger.textContent).toContain("Agent1337");
    expect(active).toBe("");

    // Second attempt requests explicit confirmation and still does not switch.
    fireEvent.click(screen.getByRole("button", {name:"Use this provider"}));
    expect(await screen.findByRole("alertdialog", { name: "Confirm manual model activation" })).toBeTruthy();
    expect(trigger.textContent).toContain("Agent1337");
    expect(active).toBe("");

    fireEvent.click(screen.getByRole("button", { name: "Activate without verification" }));
    await waitFor(() => expect(trigger.textContent).toContain("Local"));
    expect(activate).toHaveBeenCalledTimes(3);
    expect(useProviderStore.getState().info?.verification).toBe("active_unverified");
  });
});

describe("P0.3 Library handoff to AI Runtime", () => {
  it("handles confirmation_required and blocked activation explicitly", async () => {
    let active = "";
    let attempts = 0;
    vi.spyOn(wails, "providerGet").mockImplementation(async () => (active ? localInfo : managedInfo));
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockImplementation(async () => ({ list: [local], active }));
    vi.spyOn(wails, "mcpSettings").mockResolvedValue({ servers: [], status: [] });
    const activate = vi.spyOn(wails, "customProviderActivate").mockImplementation(async (_id, options) => {
      attempts += 1;
      if (attempts === 1) {
        return {
          outcome: "blocked",
          provider: local,
          model: "llama",
          verified: false,
          verification: "auth_failed",
          failureKind: "auth_failed",
          error: "API key rejected",
        };
      }
      if (attempts === 2) {
        return {
          outcome: "confirmation_required",
          provider: local,
          model: "llama",
          verified: false,
          verification: "not_checked",
          failureKind: "verification_unavailable",
          error: "endpoint discovery unsupported",
          confirmationToken: "integrations-token",
        };
      }
      expect(options).toEqual({ confirmationToken: "integrations-token" });
      active = "cp1";
      return activated(local, "active_unverified");
    });

    const open = vi.fn();
    const library = render(<IntegrationsLibrary onOpenSettingsTab={open} />);
    await screen.findByText("Agent1337 Developer API");
    expect(screen.queryByRole("button", {name:"Activate"})).toBeNull();
    fireEvent.click(screen.getByRole("button",{name:/Open AI Runtime/}));
    expect(open).toHaveBeenCalledWith("runtime");
    expect(activate).not.toHaveBeenCalled();
    library.unmount();
    render(<SettingsPage {...settingsProps({initialTab:"runtime"})} />);
    fireEvent.click(await screen.findByRole("button", {name:"Local"}));
    fireEvent.click(screen.getByRole("button", {name:"Use this provider"}));
    expect(await screen.findByRole("alert")).toHaveTextContent(/Authentication failed/i);
    expect(active).toBe("");

    fireEvent.click(screen.getByRole("button", {name:"Use this provider"}));
    expect(await screen.findByRole("alertdialog", { name: "Confirm manual model activation" })).toBeTruthy();
    expect(screen.queryByText(/Activated Local/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Activate without verification" }));
    expect(await screen.findByText(/Active — Local \(model: llama\) · endpoint not verified/)).toBeTruthy();
    expect(activate).toHaveBeenCalledTimes(3);
  });
});

describe("P0.4 shared provider store synchronization", () => {
  it("propagates activation to Composer and Integrations without reload and never stores raw keys", async () => {
    let active = "";
    const managedWithModels: ProviderInfo = { ...managedInfo, models: ["m1", "m2"], verification: "endpoint_verified" };
    vi.spyOn(wails, "providerGet").mockImplementation(async () => (active ? localInfo : managedWithModels));
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockImplementation(async () => ({
      list: [local],
      active,
    }));
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    vi.spyOn(wails, "mcpSettings").mockResolvedValue({ servers: [], status: [] });
    const activate = vi.spyOn(wails, "customProviderActivate").mockImplementation(async () => {
      active = "cp1";
      return activated(local);
    });
    const save = vi.spyOn(wails, "customProvidersSave").mockImplementation(async (list) => ({
      list: list.map((p) => ({
        ...p,
        id: p.id || "cp_saved",
        apiKey: p.apiKey ? mask("RAW-SECRET-KEY-123456") : "",
      })),
      active: "",
    }));

    render(
      <>
        <div data-testid="composer-root">
          <Composer
            disabled={false}
            onEnsureConversation={vi.fn()}
            onOpenSettings={vi.fn()}
          />
        </div>
        <div data-testid="integrations-root">
          <IntegrationsLibrary />
        </div>
      </>,
    );

    const trigger = await screen.findByRole("button", { name: /Model:/i });
    await within(screen.getByTestId("integrations-root")).findByText("Agent1337 Developer API");
    await waitFor(() => expect(trigger.textContent).toContain("Agent1337"));

    await act(async () => {
      const res = await useProviderStore.getState().activateCustom("cp1", {});
      expect(res.outcome).toBe("activated");
    });
    expect(activate).toHaveBeenCalledWith("cp1", {});
    await waitFor(() => expect(trigger.textContent).toContain("Local"));
    expect(within(screen.getByTestId("integrations-root")).getAllByText("Local").length).toBeGreaterThan(0);
    expect(useChatStore.getState().providerConfigured).toBe(true);

    // Raw key supplied to a save mutation is forwarded to the backend only;
    // the store retains just the backend's masked list.
    await act(async () => {
      await useProviderStore.getState().saveCustomProviders([
        { id: "", name: "New", baseUrl: "http://localhost:1/v1", apiKey: "RAW-SECRET-KEY-123456" },
      ]);
    });
    expect(save).toHaveBeenCalled();
    expect(JSON.stringify(useProviderStore.getState())).not.toContain("RAW-SECRET-KEY-123456");
  });

  it("maps verification states and structured failures consistently", () => {
    expect(providerStatusView(null, true, "not_checked")).toMatchObject({
      label: "Active · not checked",
      tone: "idle",
    });
    expect(providerStatusView(null, true, "active_unverified")).toMatchObject({
      label: "Active · not verified",
      tone: "warn",
    });
    expect(providerStatusView(null, true, "auth_failed")).toMatchObject({
      label: "Authentication failed",
      tone: "error",
    });
    expect(providerStatusView(null, true, "redirect_blocked").detail).toMatch(/Redirects blocked|redirected/i);
    expect(providerErrorText("model_unavailable", "model x missing")).toContain("Model unavailable");
    expect(providerErrorText("model_unavailable", "model x missing")).toContain("Choose a model");
    expect(providerErrorText(undefined, "private-value")).not.toContain("private-value");
    expect(providerErrorText("auth_failed", "401 private-value")).not.toContain("private-value");
  });
});

describe("Current route evidence", () => {
  it("keeps heartbeat evidence on a refresh but clears it when switching providers", () => {
    const store = useProviderStore.getState();
    store.applyInfo(managedInfo);
    useChatStore.getState().applyProviderStatus({ ok: true, latencyMs: 25 });
    store.applyInfo({ ...managedInfo });
    expect(useChatStore.getState().providerStatus?.latencyMs).toBe(25);
    store.applyInfo(localInfo);
    expect(useChatStore.getState().providerStatus).toBeNull();
    expect(providerStatusView({ok:true, latencyMs:25}, true, "auth_failed").label).toBe("Authentication failed");
  });

  it("blocks a known unavailable model on the active endpoint", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(localInfo);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({list:[local], active:local.id});
    render(<SettingsPage {...settingsProps({ initialTab:"runtime" })}/>);
    fireEvent.click(await screen.findByRole("button",{name:"Local"}));
    fireEvent.click(screen.getByRole("button",{name:"Edit configuration"}));
    fireEvent.change(screen.getByLabelText("Provider model"), { target: {value:"missing"} });
    expect(screen.getByRole("alert")).toHaveTextContent("Model unavailable");
    expect(screen.getByRole("button",{name:"Save changes"})).toBeDisabled();
  });
});
