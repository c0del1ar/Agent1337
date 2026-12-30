import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, act, within } from "@testing-library/react";
import { Composer } from "../components/Composer";
import { ModelFlyout } from "../components/composer/ModelFlyout";
import * as wails from "../lib/wails";
import { useProviderStore } from "../stores/providerStore";

describe("Composer Model Picker: Disconnected & Provider Workflows", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useProviderStore.getState().reset();
  });

  it("preserves the saved OpenAI effort but hides it on native Messages routes", async () => {
    const connection = { name: "Messages", baseUrl: "https://example.test/v1", model: "native" };
    const info = {
      ...connection, custom: true, customName: connection.name, hasKey: false, models: ["native"],
    };
    vi.spyOn(wails, "providerGet").mockResolvedValue({ ...info, protocol: "anthropic" });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({
      active: "native", list: [{ ...connection, id: "native", apiKey: "", protocol: "anthropic" }],
    });
    vi.spyOn(wails, "getSettings").mockResolvedValue({ "provider.reasoning_effort": "high" });
    await act(async () => {
      render(<Composer disabled={false} onEnsureConversation={vi.fn()} onOpenSettings={vi.fn()} />);
    });
    expect(screen.getByRole("button", { name: /Model:\s*Messages\s*native/i })).toBeVisible();
    expect(screen.queryByRole("button", { name: /Thinking effort/i })).toBeNull();
    act(() => useProviderStore.setState({ info: { ...info, custom: false, hasKey: true, reasoningEfforts: ["low", "high"] } }));
    expect(screen.getByRole("button", { name: /Thinking effort: high/i })).toBeVisible();
  });

  it("offers only advertised levels and keeps the saved preference on a failed write", async () => {
    const info = { baseUrl: "https://example.test/v1", model: "reasoning", hasKey: true, models: ["reasoning"],
      reasoningEfforts: ["low", "high"] };
    useProviderStore.setState({ info, identityStatus: "ready" });
    vi.spyOn(wails, "getSettings").mockResolvedValue({ "provider.reasoning_effort": '"high"' });
    const save = vi.spyOn(wails, "saveSettings").mockRejectedValueOnce(new Error("Could not save"))
      .mockResolvedValueOnce({ "provider.reasoning_effort": '"low"' });
    render(<ModelFlyout />);
    const trigger = await screen.findByRole("button", { name: "Thinking effort: High" });
    fireEvent.keyDown(trigger, { key: "ArrowDown" });
    const menu = screen.getByRole("menu", { name: "Thinking effort" });
    expect(within(menu).getAllByRole("menuitemradio").map((button) => button.textContent)).toEqual(["Auto", "Low", "High"]);
    const high = within(menu).getByRole("menuitemradio", { name: "High" });
    const low = within(menu).getByRole("menuitemradio", { name: "Low" });
    expect(high).toHaveFocus();
    fireEvent.keyDown(high, { key: "ArrowUp" });
    expect(low).toHaveFocus();
    fireEvent.click(low);
    expect(await within(menu).findByRole("alert")).toHaveTextContent("Thinking effort was not saved.");
    expect(high).toHaveAttribute("aria-checked", "true");
    await act(async () => fireEvent.click(low));
    expect(save).toHaveBeenLastCalledWith({ "provider.reasoning_effort": "low" });
    expect(trigger).toHaveFocus();
    expect(trigger).toHaveAccessibleName("Thinking effort: Low");

    act(() => useProviderStore.setState({ info: { ...info, model: "basic", reasoningEfforts: [] } }));
    fireEvent.click(screen.getByRole("button", { name: "Thinking effort: Auto" }));
    expect(screen.getAllByRole("menuitemradio").map((choice) => choice.textContent)).toEqual(["Auto"]);
    expect(screen.getByText("Saved preference is Low.")).toBeInTheDocument();
  });

  it("shows Auto while capability is unknown and refreshes levels for the active model", async () => {
    const info = { baseUrl: "https://example.test/v1", model: "chosen", custom: true, hasKey: false, models: ["chosen"] };
    useProviderStore.setState({ info, identityStatus: "ready" });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    vi.spyOn(wails, "providerModels").mockResolvedValue(["chosen"]);
    vi.spyOn(wails, "providerGet").mockResolvedValue({ ...info, reasoningEfforts: ["medium"] });
    await act(async () => render(<ModelFlyout />));
    fireEvent.click(screen.getByRole("button", { name: "Thinking effort: Auto" }));
    expect(screen.getByText(/hasn’t reported effort levels/)).toBeInTheDocument();
    expect(screen.getAllByRole("menuitemradio")).toHaveLength(1);
    fireEvent.click(screen.getByRole("menuitem", { name: "Refresh model capabilities" }));
    expect(await screen.findByRole("menuitemradio", { name: "Medium" })).toBeVisible();
    expect(screen.queryByRole("menuitemradio", { name: "High" })).not.toBeInTheDocument();
  });

  it("renders model trigger button even when Developer API has no key and empty models", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "https://api.agent1337.internal",
      model: "",
      hasKey: false,
      keyMask: "",
      fromEnv: false,
      models: [],
    });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({
      active: "",
      list: [],
    });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});

    let res: ReturnType<typeof render>;
    await act(async () => {
      res = render(
        React.createElement(Composer, {
          disabled: false,
          onEnsureConversation: vi.fn(),
          onOpenSettings: vi.fn(),
        })
      );
    });

    // Model trigger should remain visible and indicate missing key instead of disappearing
    const trigger = screen.getByRole("button", { name: /Model:/i });
    expect(trigger).toBeTruthy();
    expect(screen.getByText("Agent1337")).toBeTruthy();
    expect(screen.getByText("Not configured")).toBeTruthy();
  });

  it("opens menu and shows unconfigured message with a Manage providers link", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "https://api.agent1337.internal",
      model: "",
      hasKey: false,
      keyMask: "",
      fromEnv: false,
      models: [],
    });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({
      active: "",
      list: [],
    });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});

    const onOpenSettings = vi.fn();
    let res: ReturnType<typeof render>;
    await act(async () => {
      res = render(
        React.createElement(Composer, {
          disabled: false,
          onEnsureConversation: vi.fn(),
          onOpenSettings,
        })
      );
    });

    const trigger = screen.getByRole("button", { name: /Model:/i });
    await act(async () => {
      fireEvent.click(trigger);
    });

    expect(screen.getByText("Developer API key is not configured.")).toBeTruthy();

    const configBtn = screen.getByRole("menuitem", { name: "Manage providers" });
    expect(configBtn).toBeTruthy();
    await act(async () => {
      fireEvent.click(configBtn);
    });

    expect(onOpenSettings).toHaveBeenCalledTimes(1);
  });

  it("offers no provider activation or cross-provider discovery when disconnected", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "https://api.agent1337.internal",
      model: "",
      hasKey: false,
      keyMask: "",
      fromEnv: false,
      models: [],
    });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({
      active: "",
      list: [
        {
          id: "cp_ollama",
          name: "Ollama Local",
          baseUrl: "http://localhost:11434/v1",
          apiKey: "",
          model: "llama3:8b",
        },
      ],
    });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    const cp = {
      id: "cp_ollama",
      name: "Ollama Local",
      baseUrl: "http://localhost:11434/v1",
      apiKey: "",
      model: "llama3:8b",
    };
    const activateSpy = vi.spyOn(wails, "customProviderActivate").mockResolvedValue({
      outcome: "activated",
      provider: cp,
      model: cp.model,
      verified: true,
      verification: "endpoint_verified",
    });

    let res: ReturnType<typeof render>;
    await act(async () => {
      res = render(
        React.createElement(Composer, {
          disabled: false,
          onEnsureConversation: vi.fn(),
        })
      );
    });

    const trigger = screen.getByRole("button", { name: /Model:/i });
    await act(async () => {
      fireEvent.click(trigger);
    });

    expect(screen.queryByText(/Ollama Local/)).toBeNull();
    expect(screen.queryByRole("menuitemradio")).toBeNull();
    expect(activateSpy).not.toHaveBeenCalled();
    expect(wails.customProvidersList).not.toHaveBeenCalled();
  });

  it("displays model list and selects model when provider is connected", async () => {
    vi.spyOn(wails, "providerGet").mockResolvedValue({
      baseUrl: "https://api.agent1337.internal",
      model: "agent1337-core",
      hasKey: true,
      keyMask: "ak_t••••1337",
      fromEnv: false,
      models: ["agent1337-core", "agent1337-deep"],
    });
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({
      active: "",
      list: [],
    });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    const setModelSpy = vi.spyOn(wails, "providerSetModel").mockResolvedValue({
      baseUrl: "https://api.agent1337.internal",
      model: "agent1337-deep",
      hasKey: true,
      keyMask: "ak_t••••1337",
      fromEnv: false,
      models: ["agent1337-core", "agent1337-deep"],
    });

    let res: ReturnType<typeof render>;
    await act(async () => {
      res = render(
        React.createElement(Composer, {
          disabled: false,
          onEnsureConversation: vi.fn(),
        })
      );
    });

    const trigger = screen.getByRole("button", { name: /Model:/i });
    expect(screen.getByText("agent1337-core")).toBeTruthy();

    await act(async () => {
      fireEvent.click(trigger);
    });

    const selected = screen.getByRole("menuitemradio", { name: "agent1337-core", checked: true });
    const search = screen.getByRole("searchbox", { name: "Search models" });
    expect(search).toHaveFocus();
    fireEvent.change(search, { target: { value: "deep" } });
    expect(selected).not.toBeInTheDocument();
    fireEvent.keyDown(search, { key: "ArrowDown" });
    expect(screen.getByRole("menuitemradio",{name:"agent1337-deep"})).toHaveFocus();
    fireEvent.keyDown(document.activeElement!, {key:"Escape"});
    expect(trigger).toHaveFocus();
    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.keyDown(trigger, {key:"ArrowDown"});
    expect(screen.getByText(/new turns across conversations/)).toBeVisible();
    const deepModelBtn = screen.getByRole("menuitemradio", { name: "agent1337-deep" });
    expect(deepModelBtn).toBeTruthy();

    await act(async () => {
      fireEvent.click(deepModelBtn);
    });

    expect(setModelSpy).toHaveBeenCalledWith("agent1337-deep");
  });
  it.each([
    { isComposing: true },
    { keyCode: 229 },
  ])("keeps model search focused for composition key events %j", async (composition) => {
    useProviderStore.setState({
      identityStatus: "ready",
      info: { baseUrl: "https://example.test/v1", hasKey: true, model: "alpha", models: ["alpha", "beta"] },
    });
    vi.spyOn(wails, "getSettings").mockResolvedValue({});
    await act(async () => render(<ModelFlyout />));
    const trigger = screen.getByRole("button", { name: /Model:.*alpha/ });
    fireEvent.click(trigger);
    const dialog = screen.getByRole("dialog", { name: "Choose model" });
    const search = within(dialog).getByRole("searchbox", { name: "Search models" });
    const globalEscape = vi.fn();
    window.addEventListener("keydown", globalEscape);
    try {
      for (const key of ["ArrowDown", "ArrowUp", "Escape"]) {
        expect(fireEvent.keyDown(search, { key, ...composition })).toBe(true);
        expect(search).toHaveFocus();
        expect(dialog).toBeVisible();
      }
      expect(globalEscape.mock.calls.some(([event]) => event.key === "Escape")).toBe(false);
    } finally {
      window.removeEventListener("keydown", globalEscape);
    }

    fireEvent.keyDown(search, { key: "ArrowDown" });
    const firstModel = within(dialog).getByRole("menuitemradio", { name: "alpha" });
    expect(firstModel).toHaveFocus();
    fireEvent.keyDown(firstModel, { key: "Escape" });
    expect(dialog).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it("retries failed discovery for the active connection and keeps errors private", async () => {
    vi.spyOn(wails,"providerGet").mockResolvedValue({custom:true,customName:"Local",model:"old",hasKey:false,baseUrl:"http://localhost/v1"});
    vi.spyOn(wails,"getSettings").mockResolvedValue({});
    const discover=vi.spyOn(wails,"providerModels").mockRejectedValueOnce(new Error("401 private-value")).mockResolvedValue(["old","new"]);
    const inactive=vi.spyOn(wails,"customProviderModels");
    render(<Composer disabled={false} onEnsureConversation={vi.fn()} onOpenSettings={vi.fn()} />);
    fireEvent.click(await screen.findByRole("button",{name:/^Model:\s*Local\s*old$/}));
    expect(await screen.findByRole("alert")).toHaveTextContent("Authentication failed");
    expect(screen.queryByText(/private-value/)).toBeNull();
    fireEvent.click(screen.getByRole("menuitem",{name:"Retry"}));
    const selected = await screen.findByRole("menuitemradio", { name: "old", checked: true });
    expect(selected).toBeVisible();
    expect(screen.getByRole("searchbox", { name: "Search models" })).toHaveFocus();
    expect(discover).toHaveBeenCalledTimes(2);
    expect(inactive).not.toHaveBeenCalled();
  });
});
