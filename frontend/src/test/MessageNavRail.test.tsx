import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { ChatArea } from "../components/ChatArea";
import { useChatStore } from "../stores/chatStore";
import type { ChatMessageRow } from "../lib/wails";

/**
 * Rail riwayat: peta pesan user di tepi kanan chat. Klik satu tanda
 * berarti lompat ke pesan itu — perilaku yang lazim di harness agent
 * (garis putus-putus di samping riwayat panjang).
 */

function msg(over: Partial<ChatMessageRow> & { id: string }): ChatMessageRow {
  return {
    conversationId: "c1",
    role: "user",
    content: "hello",
    createdAt: 1700000000,
    ...over,
  } as ChatMessageRow;
}

function conversation(n: number): ChatMessageRow[] {
  const rows: ChatMessageRow[] = [];
  for (let i = 0; i < n; i++) {
    rows.push(msg({ id: `u${i}`, role: "user", content: `question ${i}`, createdAt: 1700000000 + i * 2 }));
    rows.push(
      msg({ id: `a${i}`, role: "assistant", content: `answer ${i}`, createdAt: 1700000000 + i * 2 + 1 }),
    );
  }
  return rows;
}

function mount(rows: ChatMessageRow[]) {
  useChatStore.getState().reset();
  useChatStore.getState().setActive({
    id: "c1",
    title: "T",
    createdAt: 1,
    updatedAt: 1,
    messages: rows,
  });
  return render(<ChatArea busy={false} onRetry={() => undefined} onContinue={() => undefined} />);
}

describe("message history rail", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("shows one mark per user message, ignoring assistant replies", () => {
    mount(conversation(3));
    expect(screen.getByRole("navigation", { name: /message history/i })).toBeInTheDocument();
    const toggle = screen.getByRole("button", { name: "History" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: /jump to message/i })).toBeNull();
    fireEvent.click(toggle);
    expect(screen.getAllByRole("button", { name: /jump to message/i })).toHaveLength(3);
    // Isi pesan assistant tidak menghasilkan tanda.
    expect(screen.queryByLabelText(/answer 0/i)).toBeNull();
  });

  it("stays out of the way for a short conversation", () => {
    mount(conversation(1));
    expect(screen.queryByRole("navigation", { name: /message history/i })).toBeNull();
  });

  it("scrolls to the clicked user message", () => {
    const { container } = mount(conversation(4));
    const scroll = container.querySelector(".chat-scroll") as HTMLElement;
    const scrollTo = vi.fn();
    // jsdom tidak mengimplementasikan scroll; catat target lompatannya.
    Object.defineProperty(scroll, "scrollTo", { value: scrollTo, writable: true });

    const target = container.querySelector('[data-nav-anchor="u2"]') as HTMLElement;
    expect(target).not.toBeNull();
    target.getBoundingClientRect = () =>
      ({ top: 400, bottom: 440, left: 0, right: 0, width: 0, height: 40, x: 0, y: 400, toJSON: () => ({}) }) as DOMRect;
    scroll.getBoundingClientRect = () =>
      ({ top: 100, bottom: 700, left: 0, right: 0, width: 0, height: 600, x: 0, y: 100, toJSON: () => ({}) }) as DOMRect;
    scroll.scrollTop = 50;

    fireEvent.click(screen.getByRole("button", { name: "History" }));
    fireEvent.click(screen.getByRole("button", { name: /jump to message 3/i }));

    // 400 - 100 + 50 - 12 = 338
    expect(scrollTo).toHaveBeenCalledWith(expect.objectContaining({ top: 338 }));
  });

  it("marks the message the reader is looking at", () => {
    const { container } = mount(conversation(3));
    const scroll = container.querySelector(".chat-scroll") as HTMLElement;
    scroll.getBoundingClientRect = () =>
      ({ top: 0, bottom: 600, left: 0, right: 0, width: 0, height: 600, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect;

    const first = container.querySelector('[data-nav-anchor="u0"]') as HTMLElement;
    const second = container.querySelector('[data-nav-anchor="u1"]') as HTMLElement;
    const third = container.querySelector('[data-nav-anchor="u2"]') as HTMLElement;
    first.getBoundingClientRect = () =>
      ({ top: -200, bottom: -160, left: 0, right: 0, width: 0, height: 40, x: 0, y: -200, toJSON: () => ({}) }) as DOMRect;
    second.getBoundingClientRect = () =>
      ({ top: 20, bottom: 60, left: 0, right: 0, width: 0, height: 40, x: 0, y: 20, toJSON: () => ({}) }) as DOMRect;
    // Masih di bawah viewport — belum boleh dianggap "sedang dibaca".
    third.getBoundingClientRect = () =>
      ({ top: 300, bottom: 340, left: 0, right: 0, width: 0, height: 40, x: 0, y: 300, toJSON: () => ({}) }) as DOMRect;

    act(() => {
      scroll.dispatchEvent(new Event("scroll"));
    });

    fireEvent.click(screen.getByRole("button", { name: "History" }));
    const marks = screen.getAllByRole("button", { name: /jump to message/i });
    expect(marks[1].getAttribute("aria-current")).toBe("true");
    expect(marks[0].getAttribute("aria-current")).toBeNull();
  });

  it("shows the last request's context details and jumps to a summarized message", () => {
    const { container } = mount(conversation(3));
    const store = useChatStore.getState();
    const notice = {
      convId: "c1", runId: "active", estimatedTokens: 2800, inputBudget: 16000,
      omittedMessages: 2, compactedMessages: 1, summaryThrough: "u0",
      omittedRange: { firstMessageId: "u0", lastMessageId: "a0" },
      currentInputs: [
        { name: "notes.md", kind: "excerpt" as const, truncated: true, bytes: 512 },
        { name: "figure.png", kind: "reference" as const },
      ],
      summaryRefresh: "failed" as const,
    };
    act(() => {
      store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" });
      store.applyContextNotice({ ...notice, runId: "stale" });
    });
    expect(screen.queryByText("Context adjusted for this turn")).not.toBeInTheDocument();
    act(() => store.applyContextNotice(notice));
    act(() => store.applyLocalUser("c1", "Late acknowledgement for the current turn", { id: "current-user" }));
    expect(screen.getByText("Context adjusted for this turn")).toBeVisible();
    act(() => store.applyLocalUser("c1", "Next question", { id: "queued-user", submissionState: "queued" }));
    fireEvent.click(screen.getByText("Context adjusted for this turn"));
    expect(screen.getByText(/Excerpt included/)).toHaveTextContent("512 bytes");
    expect(screen.getByText(/Reference only/)).toHaveTextContent("figure.png");
    expect(screen.getByText(/could not be refreshed/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Show last omitted message" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Show last summarized message" }));
    expect(container.querySelector('[data-nav-anchor="u0"]')).toHaveFocus();
    expect(screen.getByRole("button", { name: "Jump to latest messages" })).toBeInTheDocument();

    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "incompatible", compactedMessages: 0 }));
    expect(screen.getByText(/can’t read the saved summary/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Show last summarized message" })).not.toBeInTheDocument();

    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "budget_skipped", compactedMessages: 0 }));
    expect(screen.getByText(/wasn’t room for the saved summary/)).toBeInTheDocument();

    act(() => store.applyTurnStart({ convId: "c1", runId: "next", msgId: "next-response" }));
    expect(screen.queryByText("Context adjusted for this turn")).not.toBeInTheDocument();
  });

  it("keeps a stable mark for a user row that has no id yet", () => {
    const rows = [
      msg({ id: "", role: "user", content: "optimistic", createdAt: 1700000000 }),
      msg({ id: "a0", role: "assistant", content: "reply", createdAt: 1700000001 }),
      msg({ id: "u1", role: "user", content: "second", createdAt: 1700000002 }),
      msg({ id: "a1", role: "assistant", content: "reply 2", createdAt: 1700000003 }),
      msg({ id: "u2", role: "user", content: "third", createdAt: 1700000004 }),
      msg({ id: "a2", role: "assistant", content: "reply 3", createdAt: 1700000005 }),
    ];
    mount(rows);
    fireEvent.click(screen.getByRole("button", { name: "History" }));
    const marks = screen.getAllByRole("button", { name: /jump to message/i });
    expect(marks).toHaveLength(3);
    expect(marks[0].getAttribute("title")).toBe("optimistic");
    expect(marks[2].getAttribute("title")).toBe("third");
  });
});
