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

  it("supports fuzzy acronym matching (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)", () => {
    const launcherCmds: Command[] = [
      { id: "1", label: "Workspace 2: Split View", section: "Actions", run: () => undefined },
      { id: "2", label: "Security gate approvals inbox", section: "Actions", run: () => undefined },
      { id: "3", label: "Discover Live Hosts", section: "Tasks", run: () => undefined },
    ];
    // "ws2" matches "Workspace 2: Split View"
    const ws2 = filterCommands(launcherCmds, "ws2");
    expect(ws2[0]?.id).toBe("1");

    // "dlh" matches "Discover Live Hosts"
    const dlh = filterCommands(launcherCmds, "dlh");
    expect(dlh[0]?.id).toBe("3");
  });

  it("matches sublabel such as file paths or task command targets", () => {
    const launcherCmds: Command[] = [
      { id: "p1", label: "Project Alpha", sublabel: "/home/user/client-audit", section: "Projects", run: () => undefined },
      { id: "t1", label: "Port Scan", sublabel: "192.168.1.100 -p 80,443", section: "Tasks", run: () => undefined },
    ];
    const gotPath = filterCommands(launcherCmds, "client-audit");
    expect(gotPath).toHaveLength(1);
    expect(gotPath[0]?.id).toBe("p1");

    const gotIp = filterCommands(launcherCmds, "192.168");
    expect(gotIp).toHaveLength(1);
    expect(gotIp[0]?.id).toBe("t1");
  });

  it("filters by category tabs (Actions, Chats, Projects, Tasks)", () => {
    const launcherCmds: Command[] = [
      { id: "a1", label: "New chat", section: "Actions", run: () => undefined },
      { id: "c1", label: "Report Discussion", section: "Conversations", run: () => undefined },
      { id: "p1", label: "Engagement Corp", section: "Projects", run: () => undefined },
      { id: "t1", label: "Subdomain Enum", section: "Tasks", run: () => undefined },
    ];

    expect(filterCommands(launcherCmds, "", "all")).toHaveLength(4);
    expect(filterCommands(launcherCmds, "", "actions")).toHaveLength(1);
    expect(filterCommands(launcherCmds, "", "actions")[0]?.id).toBe("a1");

    expect(filterCommands(launcherCmds, "", "chats")).toHaveLength(1);
    expect(filterCommands(launcherCmds, "", "chats")[0]?.id).toBe("c1");

    expect(filterCommands(launcherCmds, "", "projects")).toHaveLength(1);
    expect(filterCommands(launcherCmds, "", "projects")[0]?.id).toBe("p1");

    expect(filterCommands(launcherCmds, "", "tasks")).toHaveLength(1);
    expect(filterCommands(launcherCmds, "", "tasks")[0]?.id).toBe("t1");
  });
});

describe("chatStore: partial-response notice + provider heartbeat", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
  });

  it("sets turnPartial only for partial done events of the active conversation", async () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    await useChatStore.getState().applyDone({
      convId: "conv-1",
      reason: "partial",
      runId: "run-1",
    });
    expect(useChatStore.getState().turnPartial).toBe("partial");
    expect(useChatStore.getState().partialRunId).toBe("run-1");

    await useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    expect(useChatStore.getState().turnPartial).toBe(false);

    await useChatStore.getState().applyDone({ convId: "conv-1", reason: "error", error: "x" });
    expect(useChatStore.getState().turnPartial).toBe(false);
  });

  it("ignores done events from other conversations", async () => {
    useChatStore.setState({ activeConvId: "conv-1" });
    await useChatStore.getState().applyDone({ convId: "other", reason: "partial" });
    expect(useChatStore.getState().turnPartial).toBe(false);
  });

  it("clears turnPartial when a new message is sent or the conversation changes", () => {
    useChatStore.setState({ activeConvId: "conv-1", turnPartial: "partial" });
    useChatStore.getState().applyLocalUser("conv-1", "go on");
    expect(useChatStore.getState().turnPartial).toBe(false);

    useChatStore.setState({ turnPartial: "partial" });
    useChatStore.getState().reset();
    expect(useChatStore.getState().turnPartial).toBe(false);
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
