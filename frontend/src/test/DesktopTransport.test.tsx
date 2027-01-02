import { StrictMode, useEffect } from "react";
import { act, render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { callBinding, hasBackend, openExternalURL } from "../lib/wails/core";
import { onEvent } from "../lib/wails/events";
import { getSettings, saveSettings } from "../lib/wails/settings";

afterEach(() => vi.unstubAllGlobals());

it("cleans up only the listener leaving a shared event, including StrictMode remounts", () => {
  type Receive = (payload: { projectId: string }) => void;
  const active = new Set<Receive>();
  const offAll = vi.fn(() => active.clear());
  vi.stubGlobal("runtime", {
    EventsOn: (name: string, receive: Receive) => {
      expect(name).toBe("programs:delta");
      active.add(receive);
      return () => active.delete(receive);
    },
    EventsOff: offAll,
  });

  const a = vi.fn<Receive>();
  const b = vi.fn<Receive>();
  function Consumer({ receive }: { receive: Receive }) {
    useEffect(() => onEvent("programs:delta", receive), [receive]);
    return null;
  }

  const tree = (mountA: boolean) => (
    <StrictMode>
      {mountA && <Consumer key="a" receive={a} />}
      <Consumer key="b" receive={b} />
    </StrictMode>
  );
  const view = render(tree(true));
  for (let i = 0; i < 20; i++) {
    view.rerender(tree(true));
    expect(active.size).toBe(2);
    view.rerender(tree(false));
    expect(active.size).toBe(1);
  }
  act(() => {
    active.forEach(fn => fn({ projectId: "project-a" }));
  });
  expect(a).not.toHaveBeenCalled();
  expect(b).toHaveBeenCalledExactlyOnceWith({ projectId: "project-a" });
  view.unmount();
  expect(active.size).toBe(0);
  expect(offAll).not.toHaveBeenCalled();
});

it("reports a missing binding on desktop and keeps the standalone browser fallback", async () => {
  vi.stubGlobal("go", undefined);
  expect(hasBackend()).toBe(false);
  await expect(getSettings()).resolves.toEqual({});
  vi.stubGlobal("runtime", { EventsOn: vi.fn() });
  const before = localStorage.getItem("agent1337.settings");
  await expect(saveSettings({ theme: "light" })).rejects.toThrow("binding SettingsSave unavailable");
  expect(localStorage.getItem("agent1337.settings")).toBe(before);
  vi.stubGlobal("runtime", undefined);
  vi.stubGlobal("go", { main: {} });
  await expect(getSettings()).rejects.toThrow("binding SettingsGet unavailable");
  vi.stubGlobal("go", { main: { App: {} } });
  expect(hasBackend()).toBe(true);
  await expect(callBinding("SettingsGet")).rejects.toThrow("wails: binding SettingsGet unavailable");
});

it("handles HTTP links through the runtime when available", () => {
  const open = vi.fn();
  vi.stubGlobal("runtime", undefined);
  expect(openExternalURL("https://example.test")).toBe(false);
  vi.stubGlobal("runtime", { BrowserOpenURL: open });
  expect(openExternalURL("file:///private.txt")).toBe(false);
  expect(openExternalURL("https://")).toBe(false);
  expect(openExternalURL("https://example.test")).toBe(true);
  expect(open).toHaveBeenCalledExactlyOnceWith("https://example.test");
});
