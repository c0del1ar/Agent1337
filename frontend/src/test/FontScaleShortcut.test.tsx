import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, fireEvent, act } from "@testing-library/react";
import * as wails from "../lib/wails";
import { stepFontScale } from "../features/settings/useSettings";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import App from "../App";

describe("stepFontScale", () => {
  it("moves one rung at a time in both directions", () => {
    expect(stepFontScale(1, 1)).toBe(1.1);
    expect(stepFontScale(1.1, 1)).toBe(1.25);
    expect(stepFontScale(1, -1)).toBe(0.9);
    expect(stepFontScale(0.9, -1)).toBe(0.8);
  });

  it("clamps at 0.5–2.0 instead of wrapping around", () => {
    expect(stepFontScale(2, 1)).toBe(2);
    expect(stepFontScale(0.5, -1)).toBe(0.5);
  });

  it("snaps free values to the nearest rung first", () => {
    expect(stepFontScale(1.05, 1)).toBe(1.1);
    expect(stepFontScale(1.7, -1)).toBe(1.5);
  });
});

describe("Ctrl +/- zoom shortcut (50%–200%, browser-like)", () => {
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
    expect(scale()).toBe("1.1");

    await act(async () => {
      fireEvent.keyDown(window, { key: "=", ctrlKey: true });
    });
    expect(scale()).toBe("1.25");

    await act(async () => {
      fireEvent.keyDown(window, { key: "-", ctrlKey: true });
    });
    expect(scale()).toBe("1.1");
  });

  it("resets to 100% with Ctrl+0", async () => {
    await renderApp();

    await act(async () => {
      fireEvent.keyDown(window, { key: "+", ctrlKey: true, shiftKey: true });
    });
    expect(scale()).toBe("1.1");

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
    expect(scale()).toBe("0.9");
  });

  it("keeps the latest zoom while saving and restores the last successful scale on failure", async () => {
    await renderApp();
    let complete!: () => void;
    const save = vi.spyOn(wails, "saveSettings")
      .mockImplementationOnce(() => new Promise(resolve => { complete = () => resolve({}); }))
      .mockRejectedValueOnce(new Error("write failed"));
    await act(async () => {
      for (let i = 0; i < 3; i++) fireEvent.keyDown(window, { key: "=", ctrlKey: true });
    });
    expect(scale()).toBe("1.5");
    expect(save).toHaveBeenCalledTimes(1);
    await act(async () => complete());
    expect(save).toHaveBeenLastCalledWith({ "ui.font_scale": "1.5" });
    expect(scale()).toBe("1.1");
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
    expect(scale()).toBe("1.5");
  });
});
