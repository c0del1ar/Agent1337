import { describe, it, expect, vi } from "vitest";
import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import { ReportCompareModal } from "../components/ReportCompareModal";
import type { ReportComparison } from "../lib/wails";

function comparison(partial: Partial<ReportComparison> = {}): ReportComparison {
  return {
    from: { id: "r1", path: "/p/Reports/a.html", createdAt: 1700000000, taskCount: 2 },
    to: { id: "r2", path: "/p/Reports/b.html", createdAt: 1700003600, taskCount: 3 },
    fromCoverage: { total: 2, rated: 1, detected: 0 },
    toCoverage: { total: 3, rated: 3, detected: 2 },
    tasksAdded: [
      { id: "t_new", tool: "discover_hosts", status: "completed", detection: "detected" },
    ],
    tasksRemoved: [
      { id: "t_gone", tool: "dns_lookup", status: "completed", detection: "" },
    ],
    techniquesGained: [
      { id: "T1018", name: "Remote System Discovery", detection: "detected", tasks: 1, tools: ["discover_hosts"] },
    ],
    techniquesLost: [
      { id: "T1590", name: "Gather Victim Network Information", detection: "", tasks: 1 },
    ],
    transitions: [
      { technique: "T1046", name: "Network Service Discovery", from: "not_detected", to: "detected" },
    ],
    counterDeltas: [{ key: "open", from: 1, to: 4, delta: 3 }],
    stateDeltas: [{ state: "open", from: 1, to: 3, delta: 2 }],
    ...partial,
  };
}

describe("ReportCompareModal", () => {
  it("renders nothing when closed", () => {
    const { container } = render(
      <ReportCompareModal
        open={false}
        projectName="clientA"
        comparison={comparison()}
        loading={false}
        error=""
        onClose={() => undefined}
      />,
    );
    expect(container.firstChild).toBeNull();
  });

  it("renders coverage, technique deltas, transitions, and counter/state tables", () => {
    render(
      <ReportCompareModal
        open
        projectName="clientA"
        comparison={comparison()}
        loading={false}
        error=""
        onClose={() => undefined}
      />,
    );

    expect(screen.getByText("Report comparison")).toBeInTheDocument();
    expect(screen.getByText("clientA")).toBeInTheDocument();
    expect(screen.getByText("Techniques gained")).toBeInTheDocument();
    expect(screen.getByText("Techniques lost")).toBeInTheDocument();
    expect(screen.getByText("T1018")).toBeInTheDocument();
    expect(screen.getByText("T1590")).toBeInTheDocument();
    expect(screen.getByText("Detection transitions")).toBeInTheDocument();
    expect(screen.getAllByText("detected").length).toBeGreaterThan(0);
    expect(screen.getAllByText("NOT detected").length).toBeGreaterThan(0);
    expect(screen.getByText("Counter changes")).toBeInTheDocument();
    expect(screen.getByText("Result state changes")).toBeInTheDocument();
    expect(screen.getByText("+3")).toBeInTheDocument();
    expect(screen.getAllByText("+2").length).toBeGreaterThan(0);
    expect(screen.getByText("added")).toBeInTheDocument();
    expect(screen.getByText("removed")).toBeInTheDocument();
  });

  it("shows an empty state when snapshots are identical", () => {
    render(
      <ReportCompareModal
        open
        projectName="clientA"
        comparison={comparison({
          tasksAdded: [],
          tasksRemoved: [],
          techniquesGained: [],
          techniquesLost: [],
          transitions: [],
          counterDeltas: [],
          stateDeltas: [],
          fromCoverage: { total: 2, rated: 2, detected: 1 },
          toCoverage: { total: 2, rated: 2, detected: 1 },
        })}
        loading={false}
        error=""
        onClose={() => undefined}
      />,
    );
    expect(screen.getByText(/No differences/)).toBeInTheDocument();
  });

  it("shows the backend error instead of a table", () => {
    render(
      <ReportCompareModal
        open
        projectName="clientA"
        comparison={null}
        loading={false}
        error="report bukan milik proyek"
        onClose={() => undefined}
      />,
    );
    expect(screen.getByText("report bukan milik proyek")).toBeInTheDocument();
    expect(screen.queryByText("Techniques gained")).toBeNull();
  });

  it("closes on Escape and on backdrop click", () => {
    const onClose = vi.fn();
    render(
      <ReportCompareModal
        open
        projectName="clientA"
        comparison={comparison()}
        loading={false}
        error=""
        onClose={onClose}
      />,
    );
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);

    fireEvent.click(document.querySelector(".approval-modal-overlay")!);
    expect(onClose).toHaveBeenCalledTimes(2);
  });
});
