import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MessageView } from "../components/chat/MessageView";
import * as wails from "../lib/wails";
import { useTaskStore } from "../stores/taskStore";

const task: wails.TaskDTO = {
  id: "workshop", tool: "read_file", toolVersion: "1", status: "running",
  createdAt: 1700000000, workdir: "/example", counters: {}, params: {},
};

function showStep(result?: wails.ToolResultRecord) {
  render(<MessageView showThinking={false} m={{
    role: "assistant", id: "review", content: "Workshop notes", conversationId: "notes", createdAt: 1,
    toolCalls: [{ id: "read", name: task.tool }], toolResults: result ? [result] : [],
  }} />);
  const work = screen.getByRole("button", { name: /Work · 1 step/ });
  if (work.getAttribute("aria-expanded") === "false") fireEvent.click(work);
  return screen.getByRole("button", { name: /Read File/ });
}

beforeEach(() => useTaskStore.setState({ tasks: {}, order: [] }));
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("does not turn a task acknowledgement into a completion or let a delayed task read undo cancellation", async () => {
  let resolve!: (value: wails.TaskDTO) => void;
  vi.spyOn(wails, "taskGet").mockReturnValue(new Promise(done => { resolve = done; }));
  const step = showStep({ id: "read", status: "ok", taskId: task.id });
  expect(step).toHaveAccessibleDescription("No confirmed result");
  act(() => useTaskStore.getState().applyCreated(task));
  expect(step).toHaveAccessibleDescription("Running");
  act(() => useTaskStore.getState().applyStatus({ taskId: task.id, status: "canceled" }));
  await act(async () => resolve({ ...task, status: "pending_confirmation" }));
  expect(step).toHaveAccessibleDescription("Canceled");
  expect(screen.getByRole("button", { name: /Work · 1 step/ })).toHaveTextContent("1 ended with issues");
  expect(useTaskStore.getState().tasks[task.id].status).toBe("canceled");
  expect(screen.queryByRole("button", { name: "Allow" })).toBeNull();
  fireEvent.click(step);
  expect(screen.queryByText(/Execution Failed|Denied by user/)).toBeNull();
});

it("keeps an explicit denial distinct from cancellation in the row and copied work", async () => {
  useTaskStore.getState().applyCreated({ ...task, status: "canceled", gateDecision: "denied" });
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", Object.create(navigator, { clipboard: { value: { writeText } } }));
  const step = showStep({ id: "read", taskId: task.id, status: "pending_confirmation" });
  expect(step).toHaveAccessibleDescription("Denied by user");
  fireEvent.click(screen.getByRole("button", { name: "Copy work log" }));
  await screen.findByText("Work log copied");
  expect(writeText).toHaveBeenCalledWith("Work log\n\nRead File · Denied by user");
});

it("counts saved failures even when the call itself returned ok", () => {
  vi.spyOn(wails, "taskGet").mockResolvedValue(null);
  const step = showStep({ id: "read", taskId: task.id, status: "ok", summary: { status: "failed" } });
  expect(step).toHaveAccessibleDescription("Failed");
  expect(screen.getByRole("button", { name: /Work · 1 step/ })).toHaveTextContent("1 failed");
});

it("does not animate unanswered historical calls as live activity", () => {
  const step = showStep();
  expect(step).toHaveAccessibleDescription("No confirmed result");
  expect(step.querySelector(".chat-progress-indicator, .text-ok")).toBeNull();
});

it("reports unavailable clipboard access and copies the current task state on retry", async () => {
  vi.stubGlobal("navigator", Object.create(navigator, { clipboard: { value: undefined } }));
  useTaskStore.getState().applyCreated(task);
  vi.spyOn(wails, "taskLogTail").mockResolvedValue([]);
  fireEvent.click(showStep({ id: "read", taskId: task.id, status: "ok" }));
  const copy = screen.getByRole("button", { name: "Copy info about tool execution" });
  expect(copy).toHaveTextContent("Copy info");
  fireEvent.click(copy);
  expect(await screen.findByText("Copy failed. Try again.")).toBeVisible();
  act(() => useTaskStore.getState().applyStatus({ taskId: task.id, status: "paused" }));
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", Object.create(navigator, { clipboard: { value: { writeText } } }));
  fireEvent.click(copy);
  await screen.findByText("Tool info copied");
  expect(JSON.parse(writeText.mock.calls[0][0])).toMatchObject({ status: "paused", taskId: task.id });
});
