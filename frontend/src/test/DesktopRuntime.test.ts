import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { onEvent } from "../lib/wails/events";
import { installDesktop } from "../lib/wails/transport";
import { chatStop } from "../lib/wails/chat";

// Keep the generated bindings and v3 runtime intact. Only the outside of the
// webview (native message channel and HTTP responses) is simulated.
beforeEach(async () => {
  vi.stubGlobal("webkit", { messageHandlers: { external: { postMessage: vi.fn() } } });
  vi.stubGlobal("fetch", vi.fn(async () => new Response(null, { status: 404 })));
  const { installNativeDesktop } = await import("../lib/wails/native");
  installNativeDesktop();
});

afterEach(() => {
  installDesktop();
  vi.unstubAllGlobals();
});

it("removes only one subscription from the v3 event dispatcher", () => {
  const first = vi.fn();
  const second = vi.fn();
  const leave = onEvent("chat:delta", first);
  const finish = onEvent("chat:delta", second);
  const { dispatchWailsEvent } = (window as unknown as {
    _wails: { dispatchWailsEvent(event: { name: string; data: unknown }): void };
  })._wails;
  const data = { convId: "b", msgId: "reply", delta: "minutes" };
  leave();
  dispatchWailsEvent({ name: "chat:delta", data });
  finish();
  dispatchWailsEvent({ name: "chat:delta", data });
  expect(first).not.toHaveBeenCalled();
  expect(second).toHaveBeenCalledExactlyOnceWith(data);
});

it("passes both IDs to Wails and keeps only the safe domain code from its RuntimeError", async () => {
  const post = vi.fn(async () => Response.json({
    kind: "RuntimeError", message: "Authorization: Bearer private", cause: { code: "turn_in_progress" },
  }, { status: 500 }));
  vi.stubGlobal("fetch", post);
  await expect(chatStop("conversation", "run")).rejects.toMatchObject({
    name: "DesktopError", code: "turn_in_progress",
    message: "Another turn is still in progress in this conversation.",
  });
  expect(post).toHaveBeenCalledOnce();
  const [, init] = vi.mocked(fetch).mock.calls[0];
  expect(JSON.parse(String(init?.body)).args.args).toEqual(["conversation", "run"]);
});
