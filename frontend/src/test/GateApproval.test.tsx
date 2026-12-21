import { describe, it, expect, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { ZCodeToolRow } from "../components/chat/ZCodeToolRow";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { TaskDTO } from "../lib/wails";

function gateTask(over: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id: "t_gate",
    tool: "cookie_audit",
    toolVersion: "1.0.0",
    status: "pending_confirmation",
    workdir: "/tmp",
    createdAt: 100,
    counters: {},
    params: {},
    gateLevel: "high",
    gateReason: "Cookie audit is a high-risk check on the login response",
    gateSubject: "https://portal.acme.test",
    gateDecision: "",
    ...over,
  };
}

beforeEach(() => {
  vi.restoreAllMocks();
  useTaskStore.setState({ tasks: {}, order: [] });
});

describe("chat approval gate row", () => {
  it("renders as a static gate with the risk reason inline", () => {
    useTaskStore.setState({ tasks: { t_gate: gateTask() }, order: ["t_gate"] });
    const { container } = render(
      <ZCodeToolRow
        call={{ id: "c1", name: "cookie_audit", args: { targets: "https://portal.acme.test" } }}
        result={{ id: "c1", status: "pending_confirmation", taskId: "t_gate" }}
      />,
    );
    const row = container.querySelector(".zcode-tool");
    expect(row?.classList.contains("zcode-tool--gate")).toBe(true);
    expect(row?.classList.contains("zcode-tool--running")).toBe(false);
    expect(screen.getByText(/high-risk check on the login response/)).toBeTruthy();
    expect(screen.getByText("https://portal.acme.test", { selector: ".zcode-gate-subject" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Allow" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Deny" })).toBeTruthy();
  });

  it("rolls back and reports an error when Deny fails at the backend", async () => {
    useTaskStore.setState({ tasks: { t_gate: gateTask() }, order: ["t_gate"] });
    vi.spyOn(wails, "taskDeny").mockRejectedValue(new Error("backend unavailable"));
    render(
      <ZCodeToolRow
        call={{ id: "c1", name: "cookie_audit" }}
        result={{ id: "c1", status: "pending_confirmation", taskId: "t_gate" }}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Deny" }));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("Could not deny Cookie Audit"));
    const task = useTaskStore.getState().tasks["t_gate"];
    expect(task.status).toBe("pending_confirmation");
    expect(task.gateDecision).toBeFalsy();
    expect(task.gateDecision).not.toBe("denied");
    expect(screen.getByRole("button", { name: "Deny" })).toBeTruthy();
  });
});
