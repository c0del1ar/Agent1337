import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { useChatFollow } from "../components/chat/useChatFollow";

function FollowFixture({ conversation }: { conversation: string }) {
  const follow = useChatFollow(conversation, true);
  return <>
    <div data-testid="transcript" key={conversation} tabIndex={0} ref={follow.scrollRef}
      onWheel={follow.onWheel} onScroll={follow.onScroll} onKeyDown={follow.onKeyDown}>
      <div data-testid="output" style={{ overflowY: "auto" }}>Tool output</div>
    </div>
    <button onClick={follow.onActivity}>Incoming message</button>
    {!follow.isPinned && (
      <button onClick={follow.jumpToLatest}>
        {follow.hasNewActivity ? "New activity" : "Jump to latest"}
      </button>
    )}
  </>;
}

function geometry(element: HTMLElement, scrollHeight: number, clientHeight: number) {
  Object.defineProperties(element, {
    scrollHeight: { configurable: true, value: scrollHeight },
    clientHeight: { configurable: true, value: clientHeight },
  });
}

describe("conversation following", () => {
  it("ignores nested wheels, pauses for small history movements, and restores each conversation", () => {
    const { rerender } = render(<FollowFixture conversation="notes" />);
    const transcript = screen.getByTestId("transcript");
    const output = screen.getByTestId("output");
    geometry(transcript, 1000, 300);
    geometry(output, 400, 100);
    transcript.scrollTop = 700;
    fireEvent.scroll(transcript);

    fireEvent.wheel(output, { deltaY: -10 });
    expect(screen.queryByRole("button", { name: "Jump to latest" })).not.toBeInTheDocument();

    fireEvent.wheel(transcript, { deltaY: -1 });
    transcript.scrollTop = 699;
    fireEvent.scroll(transcript);
    expect(screen.getByRole("button", { name: "Jump to latest" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Incoming message" }));
    expect(screen.getByRole("button", { name: "New activity" })).toBeInTheDocument();
    expect(transcript.scrollTop).toBe(699);

    act(() => rerender(<FollowFixture conversation="other" />));
    expect(screen.queryByRole("button", { name: "Jump to latest" })).not.toBeInTheDocument();
    act(() => rerender(<FollowFixture conversation="notes" />));
    const restored = screen.getByTestId("transcript");
    geometry(restored, 1100, 300);
    expect(restored.scrollTop).toBe(699);
    expect(screen.getByRole("button", { name: "Jump to latest" })).toBeInTheDocument();
    fireEvent.keyDown(restored, { key: "End" });
    expect(restored.scrollTop).toBe(800);
    expect(screen.queryByRole("button", { name: "Jump to latest" })).not.toBeInTheDocument();
  });
});
