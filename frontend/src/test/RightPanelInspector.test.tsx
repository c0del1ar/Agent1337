import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { TaskSidebar } from "../components/TaskSidebar";
import { useChatStore } from "../stores/chatStore";
import { useTaskStore } from "../stores/taskStore";
import * as wails from "../lib/wails";
import type { TaskDTO } from "../lib/wails";

function task(over: Partial<TaskDTO> = {}): TaskDTO {
  return {
    id: "t1",
    tool: "port_scan",
    toolVersion: "1.0",
    status: "completed",
    workdir: "/tmp",
    createdAt: 100,
    startedAt: 100,
    finishedAt: 112,
    counters: {},
    params: {},
    conversationId: "c1",
    ...over,
  };
}

describe("Right panel contextual execution inspector", () => {
  beforeEach(() => {
    useChatStore.getState().reset();
    useChatStore.setState({ activeConvId: "c1", conversations: [] });
    useTaskStore.setState({ tasks: {}, order: [] });
    vi.restoreAllMocks();
  });

  it("renders flat editorial task rows with status node, summary, progress and details action", async () => {
    const running = task({
      id: "t_run",
      tool: "web_crawl",
      status: "running",
      params: { url: "https://aryakun.site", max_pages: 24 },
      done: 12,
      total: 24,
    });
    useTaskStore.setState({ tasks: { t_run: running }, order: ["t_run"] });
    const onOpenTask = vi.fn();

    let container!: HTMLElement;
    await act(async () => {
      ({ container } = render(<TaskSidebar embedded onOpenTask={onOpenTask} />));
      await Promise.resolve();
    });

    const row = container.querySelector(".task-sidebar-card.pp-task-row");
    expect(row).toBeTruthy();
    expect(row?.classList.contains("is-keyboard-cursor")).toBe(true);
    expect(row?.querySelector(".pp-status-node--info")).toBeTruthy();
    expect(screen.getByText("Web Crawl")).toBeTruthy();
    expect(screen.getByText("https://aryakun.site")).toBeTruthy();
    expect(screen.getByText("12/24")).toBeTruthy();
    expect(screen.getByText("Running")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /Open Web Crawl details/ }));
    expect(onOpenTask).toHaveBeenCalledWith("t_run");
  });

  it("renders one warning band for a pending approval and approves via existing task API", async () => {
    const approveSpy = vi.spyOn(wails, "taskApprove").mockResolvedValue(undefined);
    const gate = task({
      id: "t_gate",
      tool: "shell_run",
      status: "pending_confirmation",
      params: { command: "dig aryakun.site ANY +short" },
      gateLevel: "high",
      gateReason: "Shell command needs explicit approval.",
      gateSubject: "dig aryakun.site ANY +short",
    });
    useTaskStore.setState({ tasks: { t_gate: gate }, order: ["t_gate"] });

    const { container } = render(<TaskSidebar embedded onOpenTask={vi.fn()} />);

    const band = container.querySelector(".pp-task-row--gate");
    expect(band).toBeTruthy();
    expect(screen.getByText("Shell command needs explicit approval.")).toBeTruthy();
    expect(screen.getByText("dig aryakun.site ANY +short")).toBeTruthy();
    expect(screen.getByText(/Nothing has run yet/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Allow" }));
    await waitFor(() => expect(approveSpy).toHaveBeenCalledWith("t_gate"));
    expect(useTaskStore.getState().tasks["t_gate"].gateDecision).toBe("approved");
  });

  it("rolls back the optimistic decision when Deny fails and offers retry", async () => {
    vi.spyOn(wails, "taskDeny").mockRejectedValue(new Error("backend unavailable"));
    const gate = task({
      id: "t_gate",
      tool: "shell_run",
      status: "pending_confirmation",
      gateReason: "Shell command needs approval.",
      gateSubject: "echo hi",
    });
    useTaskStore.setState({ tasks: { t_gate: gate }, order: ["t_gate"] });

    render(<TaskSidebar embedded onOpenTask={vi.fn()} />);
    fireEvent.click(screen.getByRole("button", { name: "Deny" }));

    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("Could not deny Shell Run"),
    );
    const current = useTaskStore.getState().tasks["t_gate"];
    expect(current.status).toBe("pending_confirmation");
    expect(current.gateDecision).not.toBe("denied");
    expect(screen.getByRole("button", { name: "Retry" })).toBeTruthy();
  });

  it("labels provider status as Model provider, not Gateway", async () => {
    let container!: HTMLElement;
    await act(async () => {
      ({ container } = render(<TaskSidebar embedded onOpenTask={vi.fn()} />));
      await Promise.resolve();
    });
    expect(screen.getByText("Workspace Context")).toBeTruthy();
    expect(screen.getByText("Model provider")).toBeTruthy();
    expect(screen.queryByText("Gateway")).toBeNull();
    expect(container.querySelector(".pp-context-label")?.textContent).toBe("Scope Policy");
  });
});
