import { describe, it, expect, beforeEach } from "vitest";
import { filterCommands, type Command } from "../components/CommandPalette";
import { useChatStore } from "../stores/chatStore";

const cmds: Command[] = [
  { id: "1", label: "New chat", hint: "Ctrl+N", section: "Actions", run: () => undefined },
  { id: "2", label: "Open settings", section: "Actions", run: () => undefined },
  { id: "3", label: "Scan hosts", section: "Conversations", run: () => undefined },
];

describe("Command palette filter", () => {
  it("returns all commands for an empty or blank query", () => {
    expect(filterCommands(cmds, "")).toHaveLength(3);
    expect(filterCommands(cmds, "   ")).toHaveLength(3);
  });

  it("matches label case-insensitively", () => {
    const got = filterCommands(cmds, "NEW CH");
    expect(got).toHaveLength(1);
    expect(got[0]?.id).toBe("1");
  });

  it("matches the section name", () => {
    expect(filterCommands(cmds, "conversations")).toHaveLength(1);
    expect(filterCommands(cmds, "actions")).toHaveLength(2);
  });

  it("returns nothing when nothing matches", () => {
    expect(filterCommands(cmds, "zzzz")).toHaveLength(0);
  });
});

describe("chatStore: iteration-cap notice + provider heartbeat", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
  });

  it("sets turnCapped only for iteration_cap done events of the active conversation", async () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    await useChatStore.getState().applyDone({
      convId: "conv-1",
      reason: "iteration_cap",
    });
    expect(useChatStore.getState().turnCapped).toBe(true);

    await useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    expect(useChatStore.getState().turnCapped).toBe(false);

    await useChatStore.getState().applyDone({ convId: "conv-1", reason: "error", error: "x" });
    expect(useChatStore.getState().turnCapped).toBe(false);
  });

  it("ignores done events from other conversations", async () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    await useChatStore.getState().applyDone({ convId: "other", reason: "iteration_cap" });
    expect(useChatStore.getState().turnCapped).toBe(false);
  });

  it("clears turnCapped when a new message is sent or the conversation changes", () => {
    useChatStore.setState({ activeConvId: "conv-1", turnCapped: true });
    useChatStore.getState().applyLocalUser("conv-1", "go on");
    expect(useChatStore.getState().turnCapped).toBe(false);

    useChatStore.setState({ turnCapped: true });
    useChatStore.getState().reset();
    expect(useChatStore.getState().turnCapped).toBe(false);
  });

  it("stores provider status with a receive timestamp", () => {
    useChatStore.getState().applyProviderStatus({ ok: true, latencyMs: 321 });
    const st = useChatStore.getState().providerStatus;
    expect(st?.ok).toBe(true);
    expect(st?.latencyMs).toBe(321);
    expect(typeof st?.at).toBe("number");

    useChatStore.getState().applyProviderStatus({ ok: false, latencyMs: 0, error: "boom" });
    const err = useChatStore.getState().providerStatus;
    expect(err?.ok).toBe(false);
    expect(err?.error).toBe("boom");
  });
});
