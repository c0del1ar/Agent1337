import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen } from "@testing-library/react";
import { ChatArea } from "../components/ChatArea";
import { useChatStore } from "../stores/chatStore";
import * as wails from "../lib/wails";

/**
 * chat:turn_start: giliran yang dipicu di luar composer (Continue,
 * resume gate, antrean) harus menampilkan indikator kerja seketika.
 * Tanpa sinyal ini UI diam sampai token pertama — terlihat membeku, lalu
 * jawabannya muncul sekaligus.
 */

const setActiveConv = (messages: unknown[] = []) =>
  useChatStore.getState().setActive({
    id: "conv-1",
    title: "T",
    createdAt: 1,
    updatedAt: 1,
    messages: messages as never,
  });

describe("turn start from a non-composer trigger", () => {
  beforeEach(() => {
    useChatStore.setState(useChatStore.getInitialState(), true);
    setActiveConv();
  });

  it("turns the working state on and clears the previous turn's banners", () => {
    useChatStore.setState({
      turnPartial: "partial",
      turnAwaitingGate: true,
      chatError: { message: "boom", kind: "network", canContinue: true },
    });

    act(() => {
      useChatStore.getState().applyTurnStart({ convId: "conv-1" });
    });

    const s = useChatStore.getState();
    expect(s.streaming).toBe(true);
    expect(s.turnPartial).toBe(false);
    expect(s.turnAwaitingGate).toBe(false);
    expect(s.chatError).toBeNull();
    expect(s.turnSegments).toHaveLength(0);
    expect(s.turnThoughts).toBe("");
  });

  it("ignores a turn start for another conversation", () => {
    act(() => {
      useChatStore.getState().applyTurnStart({ convId: "conv-other" });
    });
    expect(useChatStore.getState().streaming).toBe(false);
  });

  it("renders the thinking indicator even with no messages yet", () => {
    act(() => {
      useChatStore.getState().applyTurnStart({ convId: "conv-1" });
    });

    const { container } = render(
      <ChatArea busy={false} onRetry={() => undefined} onContinue={() => undefined} />,
    );

    // Bukan layar kosong: timeline live tampil dengan satu strip status kerja.
    expect(container.querySelector(".zcode-turn-strip")).not.toBeNull();
    expect(container.querySelector(".zcode-turn-strip-dot")).not.toBeNull();
    expect(screen.queryByText(/What do you want/i)).toBeNull();
  });

  it("keeps the indicator after the partial-response banner is dismissed by a Continue", () => {
    useChatStore.setState({ turnPartial: "partial" });
    act(() => {
      useChatStore.getState().applyTurnStart({ convId: "conv-1" });
    });

    const { container } = render(
      <ChatArea busy={false} onRetry={() => undefined} onContinue={() => undefined} />,
    );

    expect(screen.queryByText(/Partial work was saved/i)).toBeNull();
    expect(container.querySelector(".zcode-turn-strip")).not.toBeNull();
  });
});

describe("hand-off from live turn to persisted history", () => {
  beforeEach(() => {
    useChatStore.setState(useChatStore.getInitialState(), true);
    setActiveConv();
    vi.restoreAllMocks();
  });

  it("keeps the streamed answer on screen while the reload is in flight", async () => {
    act(() => {
      useChatStore.getState().applyTurnStart({ convId: "conv-1" });
      useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-1", delta: "final answer" });
    });

    // Reload yang menggantung: UI harus tetap menampilkan jawaban yang
    // sudah dialirkan, bukan mengosongkannya lalu memunculkannya lagi.
    let release: (v: unknown) => void = () => undefined;
    vi.spyOn(wails, "conversationGet").mockImplementation(
      () => new Promise((res) => { release = res as (v: unknown) => void; }),
    );

    let done: Promise<void> = Promise.resolve();
    act(() => {
      done = useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    });

    expect(useChatStore.getState().streaming).toBe(false);
    expect(useChatStore.getState().finalizing).toBe(true);
    expect(useChatStore.getState().turnSegments).toHaveLength(1);

    const { container } = render(
      <ChatArea busy={false} onRetry={() => undefined} onContinue={() => undefined} />,
    );
    expect(screen.getByText("final answer")).toBeInTheDocument();
    // Jawaban final bukan giliran berjalan — spinner tidak boleh muncul.
    expect(container.querySelector(".zcode-thinking")).toBeNull();

    await act(async () => {
      release({
        id: "conv-1",
        title: "T",
        createdAt: 1,
        updatedAt: 1,
        messages: [
          {
            id: "m-1",
            conversationId: "conv-1",
            role: "assistant",
            content: "final answer",
            createdAt: 1,
          },
        ],
      });
      await done;
    });

    expect(useChatStore.getState().finalizing).toBe(false);
    expect(useChatStore.getState().turnSegments).toHaveLength(0);
    expect(useChatStore.getState().messages).toHaveLength(1);
  });
});
