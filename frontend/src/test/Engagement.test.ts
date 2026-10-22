import { describe, expect, it } from "vitest";
import type { EngagementSummary } from "../lib/wails";
import {
  engagementHeadline,
  hasEngagementSignal,
  severitySlices,
  summarySignature,
  targetLine,
  worstSeverity,
} from "../lib/engagement";

function summary(over: Partial<EngagementSummary> = {}): EngagementSummary {
  return {
    tasks: 3,
    failed: 0,
    running: 0,
    targets: 2,
    openPorts: 5,
    rows: 40,
    findings: 0,
    severity: {},
    topTargets: [],
    firstAt: 100,
    lastAt: 200,
    ...over,
  };
}

describe("severitySlices", () => {
  it("orders critical first and drops empty levels", () => {
    const slices = severitySlices(summary({ severity: { low: 2, critical: 1 } }));
    expect(slices.map((s) => s.level)).toEqual(["critical", "low"]);
  });

  it("computes each share against the total findings, not the row count", () => {
    const slices = severitySlices(summary({ severity: { critical: 1, high: 3 } }));
    expect(slices.map((s) => s.pct)).toEqual([25, 75]);
  });

  it("returns nothing when there are no findings", () => {
    expect(severitySlices(summary())).toEqual([]);
  });

  it("ignores labels outside the four-level scale", () => {
    const slices = severitySlices(
      summary({ severity: { critical: 1, unknown: 9, info: 4 } as Record<string, number> }),
    );
    expect(slices).toHaveLength(1);
    expect(slices[0]).toMatchObject({ level: "critical", count: 1, pct: 100 });
  });
});

describe("worstSeverity", () => {
  it("picks the heaviest level present", () => {
    expect(worstSeverity(summary({ severity: { low: 9, high: 1 } }))).toBe("high");
  });

  it("returns null when there is nothing to tone", () => {
    expect(worstSeverity(summary())).toBeNull();
  });
});

describe("hasEngagementSignal", () => {
  it("stays hidden for a conversation with no results", () => {
    expect(hasEngagementSignal(summary({ targets: 0, openPorts: 0, findings: 0 }))).toBe(false);
  });

  it("shows as soon as one target was touched", () => {
    expect(hasEngagementSignal(summary({ targets: 1, openPorts: 0 }))).toBe(true);
  });
});

describe("targetLine", () => {
  it("omits zero parts instead of writing them", () => {
    expect(targetLine({ target: "10.0.0.2", open: 1, findings: 0 })).toBe("1 port");
    expect(targetLine({ target: "CVE-2030-0001", open: 0, findings: 2 })).toBe("2 findings");
  });

  it("uses singular forms for one", () => {
    expect(targetLine({ target: "x", open: 1, findings: 1 })).toBe("1 port · 1 finding");
  });
});

describe("engagementHeadline", () => {
  it("says so when nothing was recorded", () => {
    expect(engagementHeadline(summary({ targets: 0, openPorts: 0 }))).toBe(
      "No results recorded yet",
    );
  });

  it("reports hosts and open ports together", () => {
    expect(engagementHeadline(summary({ targets: 3, openPorts: 7 }))).toBe("3 hosts · 7 open ports");
  });

  it("keeps singular host and port readable", () => {
    expect(engagementHeadline(summary({ targets: 1, openPorts: 1 }))).toBe("1 host · 1 open port");
  });
});

describe("summarySignature", () => {
  it("changes when a task reaches a terminal status", () => {
    const before = summarySignature([
      { id: "t1", status: "completed" },
      { id: "t2", status: "running" },
    ]);
    const after = summarySignature([
      { id: "t1", status: "completed" },
      { id: "t2", status: "completed" },
    ]);
    expect(before).not.toBe(after);
  });

  it("does not change while a task is still running", () => {
    // Ini yang mencegah query agregat berjalan pada setiap event counter.
    const a = summarySignature([{ id: "t1", status: "running" }]);
    const b = summarySignature([{ id: "t1", status: "running" }]);
    expect(a).toBe(b);
  });

  it("ignores task order", () => {
    const a = summarySignature([
      { id: "t2", status: "completed" },
      { id: "t1", status: "failed" },
    ]);
    const b = summarySignature([
      { id: "t1", status: "failed" },
      { id: "t2", status: "completed" },
    ]);
    expect(a).toBe(b);
  });
});
