import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, act } from "@testing-library/react";
import { stepFontScale } from "../features/settings/useSettings";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import App from "../App";

describe("stepFontScale", () => {
  it("moves one level at a time in both directions", () => {
    expect(stepFontScale("normal", 1)).toBe("comfortable");
    expect(stepFontScale("comfortable", 1)).toBe("large");
    expect(stepFontScale("normal", -1)).toBe("compact");
    expect(stepFontScale("comfortable", -1)).toBe("normal");
  });

  it("clamps at the ends instead of wrapping around", () => {
    expect(stepFontScale("large", 1)).toBe("large");
    expect(stepFontScale("compact", -1)).toBe("compact");
  });
});

describe("Ctrl +/- font scale shortcut", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
    // Skala dipersist ke localStorage, jadi tiap test harus mulai dari 100%.
    localStorage.clear();
    document.documentElement.style.removeProperty("--font-scale");
  });

  const scale = () => document.documentElement.style.getPropertyValue("--font-scale");

  async function renderApp() {
    await act(async () => {
      render(React.createElement(App));
    });
  }

  it("steps up with Ctrl+= (unshifted '+') and down with Ctrl+-", async () => {
    await renderApp();

    await act(async () => {
      fireEvent.keyDown(window, { key: "=", ctrlKey: true });
    });
    expect(scale()).toBe("1.08");

    await act(async () => {
      fireEvent.keyDown(window, { key: "=", ctrlKey: true });
    });
    expect(scale()).toBe("1.18");

    await act(async () => {
      fireEvent.keyDown(window, { key: "-", ctrlKey: true });
    });
    expect(scale()).toBe("1.08");
  });

  it("resets to 100% with Ctrl+0", async () => {
    await renderApp();

    await act(async () => {
      fireEvent.keyDown(window, { key: "+", ctrlKey: true, shiftKey: true });
    });
    expect(scale()).toBe("1.08");

    await act(async () => {
      fireEvent.keyDown(window, { key: "0", ctrlKey: true });
    });
    expect(scale()).toBe("1");
  });

  it("keeps working while typing in the composer", async () => {
    await renderApp();

    const input = document.getElementById("chat-composer-input") as HTMLTextAreaElement;
    input.focus();

    await act(async () => {
      fireEvent.keyDown(input, { key: "-", ctrlKey: true });
    });
    expect(scale()).toBe("0.92");
  });

  it("applies every step when the key repeats before a re-render", async () => {
    await renderApp();

    // Menahan tombol mengirim keydown beruntun dalam satu task; langkah
    // harus tetap terakumulasi, bukan saling menimpa.
    await act(async () => {
      fireEvent.keyDown(window, { key: "=", ctrlKey: true });
      fireEvent.keyDown(window, { key: "=", ctrlKey: true });
      fireEvent.keyDown(window, { key: "=", ctrlKey: true });
    });
    expect(scale()).toBe("1.18");
  });
});
