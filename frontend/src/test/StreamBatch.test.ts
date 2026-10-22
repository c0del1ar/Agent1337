import { describe, it, expect, vi } from "vitest";
import { createStreamBatcher } from "../lib/streamBatch";

/**
 * Streaming batching: provider mengirim delta per token, dan satu render
 * per token adalah penyebab utama UI tersendat saat giliran berjalan.
 * Batcher harus (a) menggabungkan fragmen berurutan, (b) menjaga urutan
 * delta → tool → delta, dan (c) bisa membuang buffer attempt yang putus.
 */

function manualScheduler() {
  const pending: Array<() => void> = [];
  return {
    schedule: (flush: () => void) => {
      pending.push(flush);
    },
    run: () => {
      const all = pending.splice(0);
      all.forEach((f) => f());
    },
    get queued() {
      return pending.length;
    },
  };
}

describe("streamBatch — one state update per frame", () => {
  it("coalesces consecutive deltas for the same message into a single callback", () => {
    const sched = manualScheduler();
    const onDelta = vi.fn();
    const batcher = createStreamBatcher({ onDelta, onThought: vi.fn(), schedule: sched.schedule });

    batcher.pushDelta({ convId: "c1", msgId: "m1", delta: "Hel" });
    batcher.pushDelta({ convId: "c1", msgId: "m1", delta: "lo " });
    batcher.pushDelta({ convId: "c1", msgId: "m1", delta: "world" });
    expect(onDelta).not.toHaveBeenCalled();

    sched.run();
    expect(onDelta).toHaveBeenCalledTimes(1);
    expect(onDelta).toHaveBeenCalledWith({ convId: "c1", msgId: "m1", delta: "Hello world" });
  });

  it("keeps thought and text fragments in arrival order", () => {
    const sched = manualScheduler();
    const seen: string[] = [];
    const batcher = createStreamBatcher({
      onDelta: (e) => seen.push(`text:${e.delta}`),
      onThought: (e) => seen.push(`thought:${e.delta}`),
      schedule: sched.schedule,
    });

    batcher.pushThought({ convId: "c1", msgId: "m1", delta: "hmm" });
    batcher.pushDelta({ convId: "c1", msgId: "m1", delta: "answer" });
    batcher.pushThought({ convId: "c1", msgId: "m1", delta: "again" });
    sched.run();

    expect(seen).toEqual(["thought:hmm", "text:answer", "thought:again"]);
  });

  it("does not merge fragments across messages or conversations", () => {
    const sched = manualScheduler();
    const onDelta = vi.fn();
    const batcher = createStreamBatcher({ onDelta, onThought: vi.fn(), schedule: sched.schedule });

    batcher.pushDelta({ convId: "c1", msgId: "m1", delta: "a" });
    batcher.pushDelta({ convId: "c2", msgId: "m1", delta: "b" });
    batcher.pushDelta({ convId: "c1", msgId: "m2", delta: "c" });
    sched.run();

    expect(onDelta).toHaveBeenCalledTimes(3);
  });

  it("flush delivers immediately (non-stream events must not overtake buffered text)", () => {
    const sched = manualScheduler();
    const onDelta = vi.fn();
    const batcher = createStreamBatcher({ onDelta, onThought: vi.fn(), schedule: sched.schedule });

    batcher.pushDelta({ convId: "c1", msgId: "m1", delta: "text before tool" });
    batcher.flush();
    expect(onDelta).toHaveBeenCalledTimes(1);

    // Frame berikutnya tidak mengirim ulang apa pun.
    sched.run();
    expect(onDelta).toHaveBeenCalledTimes(1);
  });

  it("drop discards buffered fragments of a regenerated attempt only", () => {
    const sched = manualScheduler();
    const onDelta = vi.fn();
    const batcher = createStreamBatcher({ onDelta, onThought: vi.fn(), schedule: sched.schedule });

    batcher.pushDelta({ convId: "c1", msgId: "m1", delta: "dead attempt" });
    batcher.pushDelta({ convId: "c2", msgId: "m9", delta: "other conversation" });
    batcher.drop("c1");
    sched.run();

    expect(onDelta).toHaveBeenCalledTimes(1);
    expect(onDelta).toHaveBeenCalledWith({
      convId: "c2",
      msgId: "m9",
      delta: "other conversation",
    });
  });
});
