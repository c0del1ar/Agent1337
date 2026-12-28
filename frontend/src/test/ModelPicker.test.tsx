import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { Composer } from "../components/Composer";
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
    expect(screen.getByRole("button", { name: /Model: native/i })).toBeVisible();
    expect(screen.queryByRole("button", { name: /Thinking effort/i })).toBeNull();
    act(() => useProviderStore.setState({ info: { ...info, custom: false, hasKey: true } }));
    expect(screen.getByRole("button", { name: /Thinking effort: high/i })).toBeVisible();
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

  it("opens menu and shows unconfigured message with Configure in Settings button", async () => {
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

    const configBtn = screen.getByRole("button", { name: /Configure in Settings/i });
    expect(configBtn).toBeTruthy();
    await act(async () => {
      fireEvent.click(configBtn);
    });

    expect(onOpenSettings).toHaveBeenCalledTimes(1);
  });

  it("allows switching to custom provider when Developer API is unconfigured", async () => {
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

    const ollamaBtn = screen.getByRole("menuitemradio", { name: /Ollama Local/i });
    expect(ollamaBtn).toBeTruthy();

    await act(async () => {
      fireEvent.click(ollamaBtn);
    });

    expect(activateSpy).toHaveBeenCalledWith("cp_ollama", {});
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

    const deepModelBtn = screen.getByRole("menuitemradio", { name: "agent1337-deep" });
    expect(deepModelBtn).toBeTruthy();

    await act(async () => {
      fireEvent.click(deepModelBtn);
    });

    expect(setModelSpy).toHaveBeenCalledWith("agent1337-deep");
  });
});
