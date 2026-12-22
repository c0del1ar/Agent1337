import { describe, expect, it, beforeEach } from "vitest";
import { useRunStore } from "../stores/runStore";
import type { AgentRun } from "../lib/wails";

describe("runStore live event merging", () => {
  beforeEach(() => {
    useRunStore.setState({ byId: {}, eventsByRun: {}, updateRevision: 0, agentRevision: 0 });
  });

  it("applies run updates and deduplicates timeline events by id", () => {
    const run: AgentRun = {
      id: "run_1", trigger: "user_message", status: "executing", pendingGateCount: 0, createdAt: 1,
    };
    useRunStore.getState().applyUpdate(run);
    expect(useRunStore.getState().byId.run_1.status).toBe("executing");
    expect(useRunStore.getState().updateRevision).toBe(1);

    const event = { id: 7, runId: "run_1", kind: "status", label: "Execution started", createdAt: 2 };
    useRunStore.getState().applyEvent({ runId: "run_1", event });
    useRunStore.getState().applyEvent({ runId: "run_1", event });
    expect(useRunStore.getState().eventsByRun.run_1).toHaveLength(1);
    useRunStore.getState().bumpAgents();
    expect(useRunStore.getState().agentRevision).toBe(1);
  });
});
