import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { SettingsPage, type SettingsPageProps } from "../components/SettingsPage";
import { IntegrationsLibrary } from "../components/library/IntegrationsLibrary";
import { useChatStore } from "../stores/chatStore";
import { useProviderStore } from "../stores/providerStore";
import * as wails from "../lib/wails";
import type {
  CustomProvider,
  CustomProvidersView,
  ProviderAccount,
  ProviderInfo,
} from "../lib/wails";

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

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

function view(partial: Partial<CustomProvidersView> = {}): CustomProvidersView {
  return {
    list: [],
    active: "",
    revision: "rev-0",
    issues: [],
    activeError: "",
    ...partial,
  };
}

function activated(cp: CustomProvider) {
  return {
    outcome: "activated" as const,
    provider: cp,
    model: cp.model ?? "",
    verified: true,
    verification: "endpoint_verified",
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

describe("R-01 catalog consistency and recovery", () => {
  it("preserves last-known-good catalog on refresh failure and separates preset failures", async () => {
    const customList = vi.spyOn(wails, "customProvidersList");
    const presets = vi.spyOn(wails, "providerPresets");
    const save = vi.spyOn(wails, "customProvidersSave");

    customList.mockResolvedValueOnce(view({ list: [local], active: local.id, revision: "rev-1" }));
    presets.mockRejectedValueOnce(new Error("preset down"));
    await useProviderStore.getState().loadCatalog();
    let st = useProviderStore.getState();
    expect(st.customs).toEqual([local]);
    expect(st.customActive).toBe(local.id);
    expect(st.catalogRevision).toBe("rev-1");
    expect(st.catalogStatus).toBe("ready");
    expect(st.catalogLoaded).toBe(true);
    expect(st.catalogError).toBeNull();
    expect(st.presetsStatus).toBe("error");
    expect(st.presetsError).toBe("Check workspace access and retry.");
    expect(st.presets).toEqual([]);

    // Refresh failure preserves last-known-good custom state and revision.
    customList.mockRejectedValueOnce(new Error("custom down"));
    presets.mockResolvedValueOnce([]);
    await useProviderStore.getState().loadCatalog();
    st = useProviderStore.getState();
    expect(st.customs).toEqual([local]);
    expect(st.customActive).toBe(local.id);
    expect(st.catalogRevision).toBe("rev-1");
    expect(st.catalogStatus).toBe("error");
    expect(st.catalogError).toBe("Check workspace access and retry.");
    expect(st.catalogLoaded).toBe(true);

    // Catalog-dependent mutation is blocked until a successful reload.
    await expect(
      useProviderStore.getState().saveCustomProviders([local]),
    ).rejects.toThrow(/could not be loaded|reload/i);
    expect(save).not.toHaveBeenCalled();

    // Recovery reload then retry succeeds with the new revision.
    customList.mockResolvedValueOnce(view({ list: [local], active: local.id, revision: "rev-2" }));
    presets.mockResolvedValueOnce([]);
    await useProviderStore.getState().loadCatalog();
    save.mockResolvedValueOnce(
      view({ list: [local], active: local.id, revision: "rev-3" }),
    );
    await useProviderStore.getState().saveCustomProviders([{ ...local, name: "Local 2" }]);
    expect(save).toHaveBeenCalledWith(
      [expect.objectContaining({ name: "Local 2" })],
      "rev-2",
      { dropInvalid: undefined },
    );
    st = useProviderStore.getState();
    expect(st.catalogRevision).toBe("rev-3");
    expect(st.catalogStatus).toBe("ready");
    expect(st.catalogError).toBeNull();
  });

  it("blocks initial catalog Add while loading and retries after load", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    const pendingList = deferred<CustomProvidersView>();
    vi.spyOn(wails, "customProvidersList").mockReturnValue(pendingList.promise);
    const save = vi.spyOn(wails, "customProvidersSave").mockResolvedValue(
      view({
        list: [{ id: "cp_new", name: "Draft", baseUrl: "http://localhost:9/v1", apiKey: "", model: "" }],
        revision: "rev-1",
      }),
    );

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(screen.getByRole("button", { name: /Custom OpenAI-compatible/ }));
    fireEvent.change(screen.getByLabelText("Custom provider name"), { target: { value: "Draft" } });
    fireEvent.change(screen.getByLabelText("Custom provider base URL"), {
      target: { value: "http://localhost:9/v1" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(/still loading/i);
    expect(save).not.toHaveBeenCalled();
    expect((screen.getByLabelText("Custom provider name") as HTMLInputElement).value).toBe("Draft");

    await act(async () => {
      pendingList.resolve(view({ revision: "rev-0" }));
      await Promise.resolve();
    });
    await waitFor(() => expect(useProviderStore.getState().catalogStatus).toBe("ready"));
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    await screen.findByText(/Saved as inactive/);
    expect(save).toHaveBeenCalledWith(
      [expect.objectContaining({ name: "Draft" })],
      "rev-0",
      { dropInvalid: undefined },
    );
  });

  it("blocks Add after initial catalog load failure and recovers through Retry", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    const customList = vi
      .spyOn(wails, "customProvidersList")
      .mockRejectedValueOnce(new Error("db locked"))
      .mockResolvedValue(view({ revision: "rev-after-retry" }));
    const save = vi.spyOn(wails, "customProvidersSave").mockResolvedValue(
      view({ list: [{...local,name:"Draft"}], revision: "rev-next" }),
    );

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /Could not load provider catalog: Storage is busy/,
    );
    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(screen.getByRole("button", { name: /Custom OpenAI-compatible/ }));
    fireEvent.change(screen.getByLabelText("Custom provider name"), { target: { value: "Draft" } });
    fireEvent.change(screen.getByLabelText("Custom provider base URL"), {
      target: { value: "http://localhost:9/v1" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    expect(await screen.findByText(/provider catalog could not be loaded/)).toBeTruthy();
    expect(save).not.toHaveBeenCalled();

    customList.mockResolvedValue(view({ revision: "rev-after-retry" }));
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(useProviderStore.getState().catalogStatus).toBe("ready"));
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    await screen.findByText(/Saved as inactive/);
    expect(save).toHaveBeenCalledWith(
      [expect.objectContaining({ name: "Draft" })],
      "rev-after-retry",
      { dropInvalid: undefined },
    );
  });

  it("keeps manual Add available when presets fail but custom catalog succeeds", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({ list: [local], active: "", revision: "rev-1" }),
    );
    vi.spyOn(wails, "providerPresets").mockRejectedValue(new Error("preset request failed"));
    const save = vi.spyOn(wails, "customProvidersSave").mockResolvedValue(
      view({ list: [local, { ...local, id: "cp2", name: "Manual" }], revision: "rev-2" }),
    );

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    expect(await screen.findByText(/Could not load provider presets: Check workspace access and retry./)).toBeTruthy();
    expect(await screen.findByRole("button", { name: /^Local$/ })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Add provider/i }));
    fireEvent.click(screen.getByRole("button", { name: /Custom OpenAI-compatible/ }));
    fireEvent.change(screen.getByLabelText("Custom provider name"), { target: { value: "Manual" } });
    fireEvent.change(screen.getByLabelText("Custom provider base URL"), {
      target: { value: "http://localhost:9/v1" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save & continue" }));
    await screen.findByText(/Saved as inactive/);
    expect(save).toHaveBeenCalledWith(
      expect.arrayContaining([expect.objectContaining({ name: "Manual" })]),
      "rev-1",
      { dropInvalid: undefined },
    );
  });

  it("preserves draft and error on stale catalog save rejection, then recovers after reload", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(localInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    const list = vi
      .spyOn(wails, "customProvidersList")
      .mockResolvedValue(view({ list: [local], active: local.id, revision: "rev-1" }));
    const save = vi
      .spyOn(wails, "customProvidersSave")
      .mockRejectedValueOnce(new Error("provider catalog changed since it was loaded — reload and retry; nothing was saved"))
      .mockResolvedValue(
        view({
          list: [{ ...local, name: "Renamed" }],
          active: local.id,
          revision: "rev-3",
        }),
      );

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(await screen.findByRole("button", { name: /^Local$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Edit configuration" }));
    fireEvent.change(screen.getByLabelText("Provider name"), { target: { value: "Renamed" } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("provider catalog changed since it was loaded");
    expect((screen.getByLabelText("Provider name") as HTMLInputElement).value).toBe("Renamed");
    expect(useProviderStore.getState().customs).toEqual([local]);
    expect(useProviderStore.getState().catalogRevision).toBe("rev-1");

    // Loading a newer revision must never silently rebase an old draft.
    list.mockResolvedValue(
      view({ list: [{ ...local, name: "Local elsewhere" }], active: local.id, revision: "rev-2" }),
    );
    await act(async () => {
      await useProviderStore.getState().loadCatalog();
    });
    await waitFor(() => expect(useProviderStore.getState().catalogRevision).toBe("rev-2"));
    const staleSave = screen.getByRole("button", { name: "Save changes" }) as HTMLButtonElement;
    expect(staleSave.disabled).toBe(true);
    fireEvent.click(staleSave);
    expect(save).toHaveBeenCalledTimes(1);
    expect((screen.getByLabelText("Provider name") as HTMLInputElement).value).toBe("Renamed");
    fireEvent.click(screen.getByRole("button", { name: "Discard draft and review latest" }));
    fireEvent.click(screen.getByRole("button", { name: "Edit configuration" }));
    expect((screen.getByLabelText("Provider name") as HTMLInputElement).value).toBe("Local elsewhere");
    fireEvent.change(screen.getByLabelText("Provider name"), { target: { value: "Renamed" } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(2));
    expect(save).toHaveBeenLastCalledWith(
      [expect.objectContaining({ name: "Renamed" })],
      "rev-2",
      { dropInvalid: undefined },
    );
  });

  it("surfaces invalid catalog issues and repairs only after explicit confirmation", async () => {
    const bad = {
      index: 0,
      id: "cp_bad",
      name: "Bad",
      baseUrl: "http://127.0.0.1:1/v1",
      error: "base URL must not contain a query string or fragment",
    };
    vi.spyOn(wails, "providerGet").mockRejectedValue(
      new Error('active custom provider "Bad" is invalid: base URL must not contain a query string or fragment — repair or deactivate it in Settings'),
    );
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({
        list: [local],
        active: "cp_bad",
        revision: "rev-1",
        issues: [bad],
        activeError:
          'active custom provider "Bad" is invalid: base URL must not contain a query string or fragment — repair or deactivate it in Settings',
      }),
    );
    const save = vi.spyOn(wails, "customProvidersSave").mockResolvedValue(
      view({ list: [local], active: "", revision: "rev-2" }),
    );

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    expect(await screen.findByText(/Saved custom provider catalog has invalid entries/)).toBeTruthy();
    expect(screen.getByText(/Deactivate custom provider/)).toBeTruthy();
    expect(screen.getByRole("button", { name: /^Local$/ })).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Repair catalog" }));
    const dialog = await screen.findByRole("alertdialog", { name: "Repair provider catalog" });
    expect(dialog.textContent).toContain("Valid providers are preserved");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(save).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Repair catalog" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove invalid entries" }));
    await waitFor(() => expect(save).toHaveBeenCalled());
    expect(save).toHaveBeenCalledWith([local], "rev-1", { dropInvalid: true });
    await waitFor(() =>
      expect(screen.queryByText(/Saved custom provider catalog has invalid entries/)).toBeNull(),
    );
  });
});

describe("R-02/R-04/R-08 catalog and model validation UI", () => {
  it("blocks clearing the active custom model inline and preserves the saved model", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(localInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({ list: [local], active: local.id, revision: "rev-1" }),
    );
    const save = vi.spyOn(wails, "customProvidersSave");

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(await screen.findByRole("button", { name: /^Local$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Edit configuration" }));
    const modelInput = screen.getByLabelText("Provider model") as HTMLInputElement;
    expect(modelInput.value).toBe("llama");
    expect(screen.getByText(/Model \(required for the active provider\)/)).toBeTruthy();
    fireEvent.change(modelInput, { target: { value: "   " } });
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /Model is required for the active custom provider/,
    );
    const saveBtn = screen.getByRole("button", { name: "Save changes" }) as HTMLButtonElement;
    expect(saveBtn.disabled).toBe(true);
    expect(save).not.toHaveBeenCalled();
    // Draft remains in the form; stored state is untouched.
    expect(modelInput.value).toBe("   ");
    expect(useProviderStore.getState().customs[0].model).toBe("llama");
  });

  it("supports explicit same-endpoint key removal and unchecks it when a replacement key is typed", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(localInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({ list: [local], active: local.id, revision: "rev-1" }),
    );
    const save = vi.spyOn(wails, "customProvidersSave").mockImplementation(async (list, _rev) => {
      const first = list[0];
      return view({
        list: [{ ...first, apiKey: first.apiKey ? mask(first.apiKey) : "" }],
        active: local.id,
        revision: "rev-2",
      });
    });

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    fireEvent.click(await screen.findByRole("button", { name: /^Local$/ }));
    fireEvent.click(screen.getByRole("button", { name: "Edit configuration" }));
    expect(screen.getByText(/for the active connection/)).toBeTruthy();
    const clearBox = screen.getByLabelText(
      "Remove stored API key and continue without a key",
    ) as HTMLInputElement;
    vi.spyOn(wails, "providerTest").mockResolvedValue({ ok: true, latencyMs: 8 });
    const keyInput = screen.getByLabelText("Provider API key") as HTMLInputElement;
    expect(keyInput.placeholder).toContain("leave blank to keep");

    // Typing a replacement unchecks clear.
    fireEvent.click(clearBox);
    expect(clearBox.checked).toBe(true);
    fireEvent.change(keyInput, { target: { value: "new-key" } });
    expect(clearBox.checked).toBe(false);
    fireEvent.change(keyInput, { target: { value: "" } });

    fireEvent.click(clearBox);
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await screen.findByText("Provider saved.");
    expect(save).toHaveBeenCalledWith(
      [
        expect.objectContaining({
          id: "cp1",
          baseUrl: local.baseUrl,
          apiKey: "",
          clearApiKey: true,
          model: "llama",
        }),
      ],
      "rev-1",
      { dropInvalid: undefined },
    );
    await waitFor(() =>
      expect(
        screen.queryByLabelText("Remove stored API key and continue without a key"),
      ).toBeNull(),
    );
  });

  it("keeps backend/frontend verification consistent and preserves state on rejected model selection", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({ ...managedInfo, models: ["m1"] });
    vi.spyOn(wails, "providerTest")
      .mockResolvedValueOnce({
        ok: false,
        latencyMs: 4,
        failureKind: "model_unavailable",
        verification: "model_unavailable",
        error: "no model selected",
      })
      .mockResolvedValueOnce({
        ok: true,
        latencyMs: 5,
        verification: "endpoint_verified",
      });
    await useProviderStore.getState().loadIdentity();
    await useProviderStore.getState().testProvider();
    expect(useProviderStore.getState().info?.verification).toBe("model_unavailable");
    await useProviderStore.getState().testProvider();
    expect(useProviderStore.getState().info?.verification).toBe("endpoint_verified");

    const emptyModelInfo = { ...managedInfo, model: "", models: [], verification: "not_checked" };
    useProviderStore.getState().applyInfo(emptyModelInfo);
    vi.spyOn(wails, "providerModels").mockResolvedValueOnce(["m1"]);
    await useProviderStore.getState().loadModels();
    expect(useProviderStore.getState().info?.verification).toBe("model_unavailable");

    const validInfo = { ...managedInfo, model: "m1", models: ["m1"], verification: "endpoint_verified" };
    useProviderStore.getState().applyInfo(validInfo);
    vi.spyOn(wails, "providerSetModel").mockRejectedValueOnce(new Error("model m9 not offered"));
    await expect(useProviderStore.getState().setModel("m9")).rejects.toThrow(/not offered/);
    expect(useProviderStore.getState().info?.model).toBe("m1");
    expect(useProviderStore.getState().info?.verification).toBe("endpoint_verified");
  });
});

describe("R-03/R-06/R-07 loading, recovery, and activation control truthfulness", () => {
  it("does not show not-set/configured-empty labels during initial loading or failure", async () => {
    const pending = deferred<ProviderInfo | null>();
    vi.spyOn(wails, "providerGet")
      .mockImplementationOnce(() => pending.promise)
      .mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(view({ revision: "rev-1" }));

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    expect(await screen.findByText("Loading provider status…")).toBeTruthy();
    expect(screen.queryByText("not set")).toBeNull();
    expect(screen.queryByText(/Paste your key to activate/)).toBeNull();
    expect(screen.queryByText(/Not activated yet — paste/)).toBeNull();

    await act(async () => {
      pending.reject(new Error("db locked"));
      await Promise.resolve();
    });
    const err = await screen.findByRole("alert");
    expect(err.textContent).toContain("Could not load provider status: Storage is busy");
    expect(screen.queryByText("not set")).toBeNull();
    expect(screen.queryByText(/Paste your key to activate/)).toBeNull();
    expect(screen.queryByText(/Not activated yet — paste/)).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    await screen.findAllByText(/api\.test/);
    expect(screen.queryByText("not set")).toBeNull();
    expect(screen.getAllByText(/Active ·/)[0]).toBeTruthy();
  });

  it("uses one eligibility predicate for button and Enter, supports switching from custom active, and preserves the route on failure", async () => {
    let active: "custom" | "managed" = "custom";
    vi.spyOn(wails, "providerGet").mockImplementation(async () =>
      active === "custom" ? localInfo : managedInfo,
    );
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockImplementation(async () =>
      view({
        list: [local],
        active: active === "custom" ? local.id : "",
        revision: active === "custom" ? "rev-1" : "rev-2",
      }),
    );
    const pendingActivate = deferred<ProviderInfo>();
    const activate = vi
      .spyOn(wails, "providerActivate")
      .mockImplementationOnce(() => pendingActivate.promise)
      .mockImplementation(async () => {
        active = "managed";
        return managedInfo;
      });

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    const input = (await screen.findByLabelText("Developer API key")) as HTMLInputElement;
    const button = screen.getByRole("button", { name: "Validate & activate" }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);

    fireEvent.change(input, { target: { value: "   " } });
    expect(button.disabled).toBe(true);
    fireEvent.keyDown(input, { key: "Enter" });
    expect(activate).not.toHaveBeenCalled();

    fireEvent.change(input, { target: { value: "sk-new" } });
    expect(button.disabled).toBe(false);
    fireEvent.keyDown(input, { key: "Enter" });
    expect(activate).toHaveBeenCalledWith("sk-new");
    // Pending activation disables both paths and prevents duplicates.
    expect(button.disabled).toBe(true);
    fireEvent.keyDown(input, { key: "Enter" });
    expect(activate).toHaveBeenCalledTimes(1);
    await act(async () => {
      pendingActivate.reject(new Error("authentication failed"));
      await Promise.resolve();
    });
    expect(await screen.findByRole("alert")).toHaveTextContent("Authentication failed");
    expect(await screen.findByText(/Inactive — active provider is/)).toBeTruthy();
    expect(useProviderStore.getState().info?.custom).toBe(true);
    expect(input.value).toBe("sk-new");

    // Successful switch to managed clears custom active and loads managed identity.
    fireEvent.click(button);
    await waitFor(() => expect(activate).toHaveBeenCalledTimes(2));
    await screen.findByText("Activated — model: m1");
    await waitFor(() => expect(useProviderStore.getState().info?.custom).toBeFalsy());
    expect(useProviderStore.getState().customActive).toBe("");
  });

  it("preserves last-known-good identity during a refresh failure with explicit refresh status", async () => {
    vi.spyOn(wails, "providerGet")
      .mockResolvedValueOnce(managedInfo)
      .mockRejectedValueOnce(new Error("temporary read failure"));
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(view({ revision: "rev-1" }));
    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    await screen.findAllByText(/api\.test/);
    await act(async () => {
      await useProviderStore.getState().loadIdentity();
    });
    expect(useProviderStore.getState().info?.baseUrl).toBe(managedInfo.baseUrl);
    expect(useProviderStore.getState().info?.verification).toBe(managedInfo.verification);
    expect(await screen.findByText(/Could not refresh provider status: Check workspace access and retry./)).toBeTruthy();
    expect(screen.getByText(/Showing last loaded status/)).toBeTruthy();
    expect(screen.getAllByText(/api\.test/)).toBeTruthy();
  });

  it("deactivates an invalid active custom route from the recovery banner", async () => {
    vi.spyOn(wails, "providerGet")
      .mockRejectedValueOnce(new Error('active custom provider "gone" is missing from the saved catalog — repair or deactivate it in Settings'))
      .mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList")
      .mockResolvedValueOnce(
        view({
          list: [local],
          active: "gone",
          revision: "rev-1",
          activeError: 'active custom provider "gone" is missing from the saved catalog — repair or deactivate it in Settings',
        }),
      )
      .mockResolvedValue(view({ list: [local], active: "", revision: "rev-2" }));
    const deactivate = vi.spyOn(wails, "customProviderDeactivate").mockResolvedValue(undefined);

    render(<SettingsPage {...settingsProps({ initialTab: "api" })} />);
    const btn = await screen.findByRole("button", { name: "Deactivate custom provider" });
    fireEvent.click(btn);
    await waitFor(() => expect(deactivate).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(useProviderStore.getState().customActive).toBe(""));
    await screen.findAllByText(/api\.test/);
  });
});

describe("R-05 shared store mutation and refresh races", () => {
  it("does not let a read-only endpoint test suppress persistent activation reconciliation or clear busy state early", async () => {
    vi.spyOn(wails, "providerActivate").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    const catalog = deferred<CustomProvidersView>();
    vi.spyOn(wails, "customProvidersList").mockReturnValue(catalog.promise);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "providerTest").mockResolvedValue({
      ok: true,
      latencyMs: 1,
      verification: "endpoint_verified",
    });

    const activation = useProviderStore.getState().activateManaged("sk-new");
    await waitFor(() => expect(wails.providerActivate).toHaveBeenCalled());
    await waitFor(() => expect(useProviderStore.getState().mutating).toBe("activate-managed"));
    await useProviderStore.getState().testProvider();
    expect(useProviderStore.getState().mutating).toBe("activate-managed");

    catalog.resolve(view({ revision: "rev-1" }));
    await activation;
    const st = useProviderStore.getState();
    expect(st.info?.baseUrl).toBe(managedInfo.baseUrl);
    expect(st.info?.model).toBe(managedInfo.model);
    expect(st.info?.hasKey).toBe(true);
    expect(st.info?.custom).toBeFalsy();
    expect(st.identityStatus).toBe("ready");
    expect(st.catalogStatus).toBe("ready");
    expect(st.mutating).toBeNull();
  });

  it("applies successful activation identity even when catalog refresh fails, and preserves last-known-good catalog", async () => {
    vi.spyOn(wails, "customProvidersList")
      .mockResolvedValueOnce(view({ list: [local], active: local.id, revision: "rev-1" }))
      .mockRejectedValueOnce(new Error("catalog down"))
      .mockResolvedValue(view({ list: [], active: "", revision: "rev-2" }));
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    await useProviderStore.getState().loadCatalog();
    expect(useProviderStore.getState().customs).toEqual([local]);

    vi.spyOn(wails, "providerActivate").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    await useProviderStore.getState().activateManaged("sk-new");
    const st = useProviderStore.getState();
    expect(st.info).toEqual(managedInfo);
    expect(st.identityStatus).toBe("ready");
    expect(st.catalogStatus).toBe("error");
    expect(st.catalogError).toBe("Check workspace access and retry.");
    expect(st.customs).toEqual([local]);
    expect(st.catalogRevision).toBe("rev-1");
    expect(st.mutating).toBeNull();

    // Recovery reload clears catalog error and updates valid state.
    await useProviderStore.getState().loadCatalog();
    expect(useProviderStore.getState().catalogStatus).toBe("ready");
    expect(useProviderStore.getState().catalogRevision).toBe("rev-2");
    expect(useProviderStore.getState().customs).toEqual([]);
  });

  it("ignores delayed old catalog response after deactivation", async () => {
    const oldCatalog = deferred<CustomProvidersView>();
    let listCalls = 0;
    vi.spyOn(wails, "customProvidersList").mockImplementation(() => {
      listCalls += 1;
      if (listCalls === 1) return oldCatalog.promise;
      return Promise.resolve(view({ list: [], active: "", revision: "rev-new" }));
    });
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProviderDeactivate").mockResolvedValue(undefined);
    vi.spyOn(wails, "providerGet")
      .mockResolvedValueOnce(localInfo)
      .mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);

    const oldLoad = useProviderStore.getState().loadCatalog();
    const deactivate = useProviderStore.getState().deactivateCustom();
    await deactivate;
    oldCatalog.resolve(view({ list: [local], active: local.id, revision: "rev-old" }));
    await oldLoad;
    const st = useProviderStore.getState();
    expect(st.customs).toEqual([]);
    expect(st.customActive).toBe("");
    expect(st.catalogRevision).toBe("rev-new");
    expect(st.mutating).toBeNull();
  });

  it("ignores delayed previous balance after switching to a keyless custom route", async () => {
    const oldBalance = deferred<ProviderAccount | null>();
    vi.spyOn(wails, "providerBalance").mockReturnValue(oldBalance.promise);
    vi.spyOn(wails, "providerGet")
      .mockResolvedValueOnce(managedInfo)
      .mockResolvedValue({ ...localInfo, hasKey: false, keyMask: "" });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({ list: [{ ...local, apiKey: "" }], active: local.id, revision: "rev-2" }),
    );
    vi.spyOn(wails, "customProviderActivate").mockResolvedValue(
      activated({ ...local, apiKey: "" }),
    );
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);

    const loading = useProviderStore.getState().loadIdentity();
    await waitFor(() => expect(wails.providerBalance).toHaveBeenCalled());
    expect(useProviderStore.getState().balanceLoading).toBe(true);
    await useProviderStore.getState().activateCustom(local.id, {});
    expect(useProviderStore.getState().account).toBeNull();
    await act(async () => {
      oldBalance.resolve({ creditBalance: 777 });
      await Promise.resolve();
    });
    await loading;
    expect(useProviderStore.getState().account).toBeNull();
    expect(useProviderStore.getState().balanceMsg).toBeNull();
  });

  it("rejects overlapping activation until model selection reconciles", async () => {
    const oldModel = deferred<ProviderInfo>();
    vi.spyOn(wails, "providerGet")
      .mockResolvedValueOnce(localInfo)
      .mockResolvedValue({
        ...localInfo,
        baseUrl: "http://localhost:2/v1",
        customName: "Second",
        model: "other",
        models: ["other"],
      });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({
        list: [local, { id: "cp2", name: "Second", baseUrl: "http://localhost:2/v1", apiKey: "", model: "other" }],
        active: "cp2",
        revision: "rev-2",
      }),
    );
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    await useProviderStore.getState().loadIdentity();
    await useProviderStore.getState().loadCatalog();

    vi.spyOn(wails, "providerSetModel").mockReturnValue(oldModel.promise);
    vi.spyOn(wails, "customProviderActivate").mockResolvedValue(
      activated({ id: "cp2", name: "Second", baseUrl: "http://localhost:2/v1", apiKey: "", model: "other" }),
    );
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);

    const selecting = useProviderStore.getState().setModel("m-old");
    await expect(useProviderStore.getState().activateCustom("cp2", {})).rejects.toThrow(/in progress/);
    expect(wails.customProviderActivate).not.toHaveBeenCalled();
    oldModel.resolve({ ...localInfo, model: "m-old" });
    await selecting;
    expect(useProviderStore.getState().info?.model).toBe("m-old");
    await useProviderStore.getState().activateCustom("cp2", {});
    const st = useProviderStore.getState();
    expect(st.info?.customName).toBe("Second");
    expect(st.info?.model).toBe("other");
    expect(st.mutating).toBeNull();
  });

  it("reconciles activation against older identity loads and applies a newer identity refresh", async () => {
    const oldIdentity = deferred<ProviderInfo | null>();
    const newerInfo: ProviderInfo = { ...managedInfo, model: "newer-model" };
    vi.spyOn(wails, "providerActivate").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(view({ revision: "rev-1" }));
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "providerGet")
      .mockImplementationOnce(() => oldIdentity.promise)
      .mockResolvedValue(newerInfo);

    const olderIdentityLoad = useProviderStore.getState().loadIdentity();
    const activation = useProviderStore.getState().activateManaged("sk-new");
    await waitFor(() => expect(useProviderStore.getState().info?.model).toBe(managedInfo.model));
    await useProviderStore.getState().loadIdentity();
    expect(useProviderStore.getState().info?.model).toBe("newer-model");
    oldIdentity.resolve({ ...managedInfo, model: "old-model" });
    await olderIdentityLoad;
    await activation;
    expect(useProviderStore.getState().info?.model).toBe("newer-model");
    expect(useProviderStore.getState().identityStatus).toBe("ready");
    expect(useProviderStore.getState().mutating).toBeNull();
  });

  it("keeps activation busy when a competing model write is rejected", async () => {
    const activate = deferred<ProviderInfo>();
    const setModel = deferred<ProviderInfo>();
    vi.spyOn(wails, "providerActivate").mockReturnValue(activate.promise);
    vi.spyOn(wails, "providerSetModel").mockReturnValue(setModel.promise);
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(view({ revision: "rev-1" }));
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);

    const older = useProviderStore.getState().activateManaged("sk-new");
    expect(useProviderStore.getState().mutating).toBe("activate-managed");
    await expect(useProviderStore.getState().setModel("m2")).rejects.toThrow(/in progress/);
    expect(wails.providerSetModel).not.toHaveBeenCalled();
    expect(useProviderStore.getState().mutating).toBe("activate-managed");
    activate.resolve(managedInfo);
    await older;
    const newer = useProviderStore.getState().setModel("m2");
    expect(useProviderStore.getState().mutating).toBe("set-model");
    setModel.resolve({ ...managedInfo, model: "m2" });
    await newer;
    expect(useProviderStore.getState().mutating).toBeNull();
  });

  it("clears busy state after a failed mutation and allows a subsequent successful mutation", async () => {
    vi.spyOn(wails, "providerActivate")
      .mockRejectedValueOnce(new Error("bad key"))
      .mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerGet").mockResolvedValue(managedInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({ list: [local], active: "", revision: "rev-1" }),
    );
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);

    await expect(useProviderStore.getState().activateManaged("bad")).rejects.toThrow("bad key");
    expect(useProviderStore.getState().mutating).toBeNull();
    await useProviderStore.getState().activateManaged("good");
    expect(useProviderStore.getState().mutating).toBeNull();
    expect(useProviderStore.getState().info).toEqual(managedInfo);
  });
});

describe("R-10 remaining acceptance coverage", () => {
  it("routes active endpoint testing from Library to AI Runtime", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue(localInfo);
    vi.spyOn(wails, "providerBalance").mockResolvedValue(null);
    vi.spyOn(wails, "providerPresets").mockResolvedValue([]);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({ list: [local], active: local.id, revision: "rev-1" }),
    );
    vi.spyOn(wails, "mcpSettings").mockResolvedValue({ servers: [], status: [] });
    const test = vi.spyOn(wails, "providerTest").mockResolvedValue({
      ok: true,
      latencyMs: 7,
      verification: "endpoint_verified",
    });
    const open = vi.fn();
    const library = render(<IntegrationsLibrary onOpenSettingsTab={open} />);
    await screen.findAllByText("Local");
    expect(screen.queryByRole("button", {name:/Test endpoint|Use built-in/})).toBeNull();
    fireEvent.click(screen.getByRole("button", {name:/Open AI Runtime/}));
    expect(open).toHaveBeenCalledWith("runtime");
    expect(test).not.toHaveBeenCalled();
    library.unmount();
    render(<SettingsPage {...settingsProps({initialTab:"runtime"})} />);
    const testBtn = await screen.findByRole("button", { name: "Test current route" });
    fireEvent.click(testBtn);
    await waitFor(() => expect(test).toHaveBeenCalledTimes(1));
    expect((await screen.findAllByText(/7 ms/)).length).toBeGreaterThan(0);
  });
});

function mask(k: string): string {
  return k.length > 8 ? `${k.slice(0, 4)}…${k.slice(-4)}` : k;
}

describe("Provider catalog and probe ordering", () => {
  it("only permits explicit repair of malformed data and keeps pending presets alive", async () => {
    const pending = deferred<wails.ProviderPreset[]>();
    vi.spyOn(wails, "providerPresets").mockReturnValue(pending.promise);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue(
      view({ issues: [{ index: -1, error: "malformed JSON" }] }),
    );
    const save = vi.spyOn(wails, "customProvidersSave").mockResolvedValue(view({ revision: "rev-1" }));
    const store = useProviderStore.getState();
    const loading = store.loadCatalog();
    await waitFor(() => expect(useProviderStore.getState().catalogLoaded).toBe(true));
    await expect(store.saveCustomProviders([local])).rejects.toThrow(/malformed/);
    await expect(store.removeCustom(local.id)).rejects.toThrow(/malformed/);
    expect(save).not.toHaveBeenCalled();
    await store.saveCustomProviders([], { dropInvalid: true, refresh: false });
    await expect(store.saveCustomProviders([local], { expectedRevision: "rev-0" })).rejects.toThrow(/changed/);
    expect(save).toHaveBeenCalledTimes(1);
    pending.resolve([]);
    await loading;
    expect(useProviderStore.getState().presetsStatus).toBe("ready");
    expect(useProviderStore.getState().presetsLoading).toBe(false);
  });

  it("ignores older endpoint results and errors after newer tests or model discovery", async () => {
    const first = deferred<wails.ProviderTestResult>();
    const late = deferred<wails.ProviderTestResult>();
    vi.spyOn(wails, "providerTest")
      .mockReturnValueOnce(first.promise)
      .mockResolvedValueOnce({ ok: false, latencyMs: 1, verification: "auth_failed" })
      .mockReturnValueOnce(late.promise);
    vi.spyOn(wails, "providerModels").mockResolvedValue(["m1"]);
    const store = useProviderStore.getState();
    store.applyInfo(managedInfo);
    const old = store.testProvider();
    await store.testProvider();
    first.resolve({ ok: true, latencyMs: 4, verification: "endpoint_verified" });
    expect(await old).toBeNull();
    expect(useProviderStore.getState().info?.verification).toBe("auth_failed");
    const oldFailure = store.testProvider();
    await store.loadModels();
    late.reject(new Error("late failure"));
    expect(await oldFailure).toBeNull();
    expect(useProviderStore.getState().info?.verification).toBe("endpoint_verified");
  });
});
