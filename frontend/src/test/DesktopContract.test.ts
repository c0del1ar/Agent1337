import { installDesktop } from "../lib/wails/transport";
import { installNativeDesktop } from "../lib/wails/native";
import { Events } from "@wailsio/runtime";
vi.mock("@wailsio/runtime", () => ({ Call: {}, Browser: {}, Events: { On: vi.fn() } }));

import { afterEach, describe, expect, it, vi } from "vitest";
import ts from "typescript";
import { chatQueueList, chatStop, chatSubmit, conversationGet } from "../lib/wails/chat";
import { onEvent } from "../lib/wails/events";
import { taskList } from "../lib/wails/tasks";
import type { ChatDeltaEvent, ChatSubmission } from "../lib/wails/types/chat";
import fixture from "./fixtures/wails-v2/chat.json";
import goSignatures from "./fixtures/wails-v2/signatures.txt?raw";
import declarations from "../../bindings/agent1337/app.ts?raw";

const adapters = import.meta.glob("../lib/wails/*.ts", {
  eager: true, query: "?raw", import: "default",
}) as Record<string, string>;

function installBackend(methods: Record<string, unknown>) {
  installDesktop({ methods });
}

afterEach(() => installDesktop());

describe("Wails v3 against the v2 desktop contract", () => {
  it("exposes the baseline methods to every domain adapter", () => {
    const baseline = goSignatures.trim().split(/\r?\n/).map(line => line.split("(")[0]);
    const methods = [...baseline, "DesktopSnapshot"].sort();
    const generated = ts.createSourceFile("app.ts", declarations, ts.ScriptTarget.Latest);
    expect(generated.statements.flatMap(node =>
      ts.isFunctionDeclaration(node) && node.name ? [node.name.text] : [],
    ).sort()).toEqual(methods);

    const calls = new Set<string>();
    for (const [path, source] of Object.entries(adapters)) {
      const file = ts.createSourceFile(path, source, ts.ScriptTarget.Latest);
      function visit(node: ts.Node) {
        if (ts.isCallExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === "callBinding") {
          const [method] = node.arguments;
          expect(method && ts.isStringLiteral(method), path).toBe(true);
          if (method && ts.isStringLiteral(method)) calls.add(method.text);
        }
        ts.forEachChild(node, visit);
      }
      visit(file);
    }
    // This method is also bound in v2. Only desktop Go callers use it.
    expect([...calls].sort()).toEqual(methods.filter(name => name !== "DesktopAction"));
  });

  it("preserves submission fields, attachment order and the receipt", async () => {
    const submit = vi.fn(async () => fixture.receipt);
    installBackend({ ChatSubmit: submit });
    const input = structuredClone(fixture.submit) as ChatSubmission;
    expect(await chatSubmit(input)).toEqual(fixture.receipt);
    expect(submit).toHaveBeenCalledExactlyOnceWith(fixture.submit);
  });

  it("forwards Stop with conversation ID before run ID", async () => {
    const stop = vi.fn(async () => undefined);
    installBackend({ ChatStopRun: stop });
    await chatStop("chat-a", "run-a");
    expect(stop).toHaveBeenCalledExactlyOnceWith("chat-a", "run-a");
  });

  it("preserves playback and attaches receipts in the order on the message", async () => {
    installBackend({ ConversationGet: async () => fixture.reopen });
    const result = await conversationGet("chat-a");
    expect(result?.activeTurn).toEqual(fixture.reopen.activeTurn);
    expect(result?.messages[0].attachmentReceipts).toEqual([
      fixture.reopen.attachmentReceipts[1],
      fixture.reopen.attachmentReceipts[0],
    ]);
  });

  it("preserves queue fields and normalizes a nil task slice", async () => {
    installBackend({
      ChatQueueList: async () => [fixture.queue],
      TaskList: async () => fixture.emptyTasks,
    });
    await expect(chatQueueList()).resolves.toEqual([fixture.queue]);
    await expect(taskList()).resolves.toEqual([]);
  });

  it("passes the live event payload to the listener without a wrapper", () => {
    const payload = fixture.reopen.activeTurn.playback[0].payload;
    const dispose = vi.fn();
    installNativeDesktop();
    vi.mocked(Events.On).mockImplementation((name, cb) => {
      expect(name).toBe("chat:delta");
      cb({ name, data: payload } as Parameters<typeof cb>[0]);
      return dispose;
    });
    const listener = vi.fn<(payload: ChatDeltaEvent) => void>();
    const off = onEvent("chat:delta", listener);
    expect(listener).toHaveBeenCalledExactlyOnceWith(payload);
    off();
    expect(dispose).toHaveBeenCalledTimes(1);
  });
});

it("never treats a missing submit receipt as success", async () => {
  installBackend({ ChatSubmit: async () => null });
  await expect(chatSubmit(fixture.submit as ChatSubmission)).rejects.toMatchObject({ code: "missing_receipt" });
});
