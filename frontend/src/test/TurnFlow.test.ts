import { describe, it, expect, vi, beforeEach } from "vitest";
import { useChatStore } from "../stores/chatStore";
import * as wails from "../lib/wails";

/**
 * Turn flow (chat send → first delta → tool phases → done):
 * beginTurn/cancelPendingTurn membuat indikator "thinking" tampil seketika
 * saat submit (bukan menunggu delta pertama provider), dan turnTools
 * menampilkan aktivitas tool nyata dari event chat:tool.
 */

const setActiveConv = () =>
  useChatStore.getState().setActive({
    id: "conv-1",
    title: "T",
    createdAt: 1,
    updatedAt: 1,
    messages: [],
  });

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe("turn flow — optimistic start, tool trail, cleanup", () => {
  beforeEach(() => {
    useChatStore.setState(useChatStore.getInitialState(), true);
    vi.restoreAllMocks();
    setActiveConv();
  });

  it("beginTurn shows the working state instantly; cancelPendingTurn rolls it back when no delta arrived", () => {
    useChatStore.getState().beginTurn("conv-1");
    expect(useChatStore.getState().streaming).toBe(true);

    useChatStore.getState().cancelPendingTurn();
    expect(useChatStore.getState().streaming).toBe(false);
  });

  it("cancelPendingTurn leaves the turn alone once a delta has arrived", () => {
    useChatStore.getState().beginTurn("conv-1");
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-1", delta: "hello" });
    useChatStore.getState().cancelPendingTurn();
    expect(useChatStore.getState().streaming).toBe(true);
    expect(useChatStore.getState().streamingMsgId).toBe("m-1");
  });

  it("beginTurn ignores turns for inactive conversations", () => {
    useChatStore.getState().beginTurn("conv-other");
    expect(useChatStore.getState().streaming).toBe(false);
  });

  it("applyToolEvent builds a capped trail, dedupes repeats, ignores other conversations", () => {
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "port_scan" });
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "port_scan" });
    useChatStore.getState().applyToolEvent({ convId: "conv-2", msgId: "m", tool: "subdomain_enum" });
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "dir_bruteforce", taskId: "t1" });
    let tools = useChatStore.getState().turnTools;
    expect(tools).toHaveLength(2);
    expect(tools[0].tool).toBe("port_scan");
    expect(tools[1].tool).toBe("dir_bruteforce");
    expect(tools[1].taskId).toBe("t1");

    for (let i = 0; i < 20; i++) {
      useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: `tool_${i}` });
    }
    tools = useChatStore.getState().turnTools;
    expect(tools).toHaveLength(8);
    expect(tools[tools.length - 1].tool).toBe("tool_19");
  });

  it("text deltas build the live timeline; done clears streaming and swaps in the DB view", async () => {
    vi.spyOn(wails, "conversationGet").mockResolvedValue({
      id: "conv-1",
      title: "T",
      createdAt: 1,
      updatedAt: 1,
      messages: [
        { id: "m-1", conversationId: "conv-1", role: "assistant", content: "done text", createdAt: 5 },
      ],
    });

    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "port_scan" });
    expect(useChatStore.getState().turnTools).toHaveLength(1);

    // Timeline live: teks setelah tool membuka segmen BARU setelah
    // tool row (terjalin), bukan menimpa pesan.
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-1", delta: "final" });
    const segs = useChatStore.getState().turnSegments;
    expect(segs).toHaveLength(2);
    expect(segs[0]).toEqual({ kind: "tool", tool: "port_scan", taskId: undefined, status: undefined });
    expect(segs[1]).toEqual({ kind: "text", text: "final" });
    // Placeholder per-pesan tidak ada lagi — pesan hanya dari DB.
    expect(useChatStore.getState().messages).toHaveLength(0);

    // Delta berikutnya menempel ke segmen teks yang sama.
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-1", delta: " answer" });
    expect(useChatStore.getState().turnSegments[1]).toEqual({ kind: "text", text: "final answer" });

    await useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    const s = useChatStore.getState();
    expect(s.streaming).toBe(false);
    expect(s.streamingMsgId).toBe(null);
    expect(s.turnTools).toHaveLength(0);
    // Timeline live ditukar tampilan DB (leadText dipersist backend).
    expect(s.turnSegments).toHaveLength(0);
    expect(s.messages).toHaveLength(1);
  });

  it("applyToolEvent updates the announce row in place when the status arrives", () => {
    // Pengumuman TANPA taskId (loop mengirimnya sebelum eksekusi)...
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "port_scan", args: { targets: "10.0.0.5" } });
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "http_probe", args: { targets: "10.0.0.5" } });
    // ...lalu penyelesaian BER-taskId harus menutup baris pengumumannya
    // sendiri — bukan menambah baris "TASK COMPLETED" kedua.
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "port_scan", taskId: "t1", status: "completed" });
    let segs = useChatStore.getState().turnSegments;
    expect(segs).toHaveLength(2);
    expect(segs[0]).toEqual({
      kind: "tool", tool: "port_scan", taskId: "t1", status: "completed", args: { targets: "10.0.0.5" },
    });
    expect(segs[1]).toEqual({
      kind: "tool", tool: "http_probe", taskId: undefined, status: undefined, args: { targets: "10.0.0.5" },
    });

    // Utility tanpa taskId pun menutup barisnya (status "ok").
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "http_probe", status: "ok" });
    segs = useChatStore.getState().turnSegments;
    expect(segs).toHaveLength(2);
    expect(segs[1]).toMatchObject({ tool: "http_probe", status: "ok" });

    // Panggilan KEDUA tool yang sama di iterasi berikutnya membuka
    // baris baru (baris pertama sudah tertutup status).
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m", tool: "port_scan", args: { targets: "10.0.0.7" } });
    segs = useChatStore.getState().turnSegments;
    expect(segs).toHaveLength(3);
    expect(segs[2]).toMatchObject({ tool: "port_scan", status: undefined });
  });

  it("applyThought accumulates the live thought buffer; done clears it (history reads the reasoning column)", async () => {
    vi.spyOn(wails, "conversationGet").mockResolvedValue({
      id: "conv-1",
      title: "T",
      createdAt: 1,
      updatedAt: 1,
      messages: [
        {
          id: "m-1",
          conversationId: "conv-1",
          role: "assistant",
          content: "jawaban",
          reasoning: "pikir keras",
          createdAt: 5,
        },
      ],
    });

    useChatStore.getState().applyThought({ convId: "conv-1", msgId: "m-1", delta: "pikir " });
    useChatStore.getState().applyThought({ convId: "conv-1", msgId: "m-1", delta: "keras" });
    useChatStore.getState().applyThought({ convId: "conv-2", msgId: "m-9", delta: "bukan giliran ini" });
    expect(useChatStore.getState().turnThoughts).toBe("pikir keras");

    await useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    expect(useChatStore.getState().turnThoughts).toBe("");
    // Riwayat membaca kolom reasoning baris pesan, bukan buffer live.
    expect(useChatStore.getState().messages[0]?.reasoning).toBe("pikir keras");
  });

  it("does not let a stale applyDone history reload overwrite a newer turn", async () => {
    const pending = deferred<Awaited<ReturnType<typeof wails.conversationGet>>>();
    vi.spyOn(wails, "conversationGet").mockReturnValueOnce(pending.promise);

    const done = useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    useChatStore.getState().beginTurn("conv-1");
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-new", delta: "new live answer" });

    pending.resolve({
      id: "conv-1",
      title: "T",
      createdAt: 1,
      updatedAt: 1,
      messages: [
        { id: "m-old", conversationId: "conv-1", role: "assistant", content: "old answer", createdAt: 1 },
      ],
    });
    await done;

    const state = useChatStore.getState();
    expect(state.messages).toEqual([]);
    expect(state.turnSegments).toEqual([{ kind: "text", text: "new live answer" }]);
    expect(state.streaming).toBe(true);
    expect(state.finalizing).toBe(false);
  });

  it("keeps a newer turn when a stale applyDone reload resolves without detail", async () => {
    const pending = deferred<Awaited<ReturnType<typeof wails.conversationGet>>>();
    vi.spyOn(wails, "conversationGet").mockReturnValueOnce(pending.promise);

    const done = useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    useChatStore.getState().beginTurn("conv-1");
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-new", delta: "survives null" });

    pending.resolve(null);
    await done;

    const state = useChatStore.getState();
    expect(state.turnSegments).toEqual([{ kind: "text", text: "survives null" }]);
    expect(state.streaming).toBe(true);
    expect(state.finalizing).toBe(false);
  });

  it("keeps a newer turn when a stale applyDone reload rejects", async () => {
    const pending = deferred<Awaited<ReturnType<typeof wails.conversationGet>>>();
    vi.spyOn(wails, "conversationGet").mockReturnValueOnce(pending.promise);

    const done = useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    useChatStore.getState().beginTurn("conv-1");
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-new", delta: "survives rejection" });

    pending.reject(new Error("network lost"));
    await done;

    const state = useChatStore.getState();
    expect(state.turnSegments).toEqual([{ kind: "text", text: "survives rejection" }]);
    expect(state.streaming).toBe(true);
    expect(state.finalizing).toBe(false);
  });

  it("ignores a pending applyDone history reload after switching away and back", async () => {
    const oldHistory = deferred<Awaited<ReturnType<typeof wails.conversationGet>>>();
    let conv1Calls = 0;
    vi.spyOn(wails, "conversationGet").mockImplementation((id: string) => {
      if (id === "conv-1" && conv1Calls++ === 0) return oldHistory.promise;
      return Promise.resolve({
        id,
        title: id,
        createdAt: 1,
        updatedAt: 1,
        messages: [
          { id: `m-${id}`, conversationId: id, role: "assistant", content: `current ${id}`, createdAt: 5 },
        ],
      });
    });

    const done = useChatStore.getState().applyDone({ convId: "conv-1", reason: "complete" });
    await useChatStore.getState().openConversation("conv-2");
    await useChatStore.getState().openConversation("conv-1");
    expect(useChatStore.getState().messages[0].id).toBe("m-conv-1");

    oldHistory.resolve({
      id: "conv-1",
      title: "T",
      createdAt: 1,
      updatedAt: 1,
      messages: [
        { id: "m-old", conversationId: "conv-1", role: "assistant", content: "stale", createdAt: 1 },
      ],
    });
    await done;

    const state = useChatStore.getState();
    expect(state.activeConvId).toBe("conv-1");
    expect(state.messages[0].id).toBe("m-conv-1");
    expect(state.messages[0].content).toBe("current conv-1");
  });

  it("replaces a text recovery draft in one update and ignores stale replacements", () => {
    setActiveConv();
    const store = useChatStore.getState();
    store.applyTurnStart({ convId: "conv-1", msgId: "original", runId: "run" });
    store.applyDelta({ convId: "conv-1", msgId: "original", delta: "First draft" });
    store.applyRetry({ convId: "conv-1", msgId: "original", attempt: 1, max: 1, kind: "text_recovery" });
    expect(useChatStore.getState().turnSegments).toEqual([{ kind: "text", text: "First draft" }]);
    expect(useChatStore.getState().turnRetrying?.kind).toBe("text_recovery");
    store.applyReset({ convId: "conv-1", msgId: "stale", replacement: "Wrong turn" });
    expect(useChatStore.getState().turnSegments).toEqual([{ kind: "text", text: "First draft" }]);
    store.applyReset({ convId: "conv-1", msgId: "original", replacement: "Complete answer" });
    expect(useChatStore.getState().turnSegments).toEqual([{ kind: "text", text: "Complete answer" }]);
    expect(useChatStore.getState().turnRetrying).toBeNull();
  });

  it("chat:reset drops the in-flight text; chat:retry shows reconnecting and a delta clears it", () => {
    useChatStore.getState().beginTurn("conv-1");
    // Generasi pertama mengalir sebagian lalu putus.
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-1", delta: "partial text that died" });
    expect(useChatStore.getState().turnSegments).toHaveLength(1);

    useChatStore.getState().applyReset({ convId: "conv-1", msgId: "m-1" });
    // Segmen teks in-flight dibuang; tool row (bila ada) dipertahankan.
    expect(useChatStore.getState().turnSegments).toHaveLength(0);

    // Loop menunggu backoff: status reconnecting, bukan error.
    useChatStore.getState().applyRetry({ convId: "conv-1", msgId: "m-1", attempt: 1, max: 3, error: "connection reset" });
    expect(useChatStore.getState().turnRetrying).toEqual({ attempt: 1, max: 3, error: "connection reset" });

    // Delta dari attempt baru membersihkan status dan mulai segmen segar.
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-1", delta: "fresh generation" });
    const s = useChatStore.getState();
    expect(s.turnRetrying).toBeNull();
    expect(s.turnSegments).toEqual([{ kind: "text", text: "fresh generation" }]);

    // Tool row setelah teks: reset hanya membuang teks EKOR (generasi
    // in-flight) — teks di depan tool row adalah leadText-nya, tetap.
    useChatStore.getState().applyToolEvent({ convId: "conv-1", msgId: "m-1", tool: "port_scan", taskId: "t1", status: "completed" });
    useChatStore.getState().applyDelta({ convId: "conv-1", msgId: "m-1", delta: "in-flight again" });
    useChatStore.getState().applyReset({ convId: "conv-1", msgId: "m-1" });
    expect(useChatStore.getState().turnSegments).toEqual([
      { kind: "text", text: "fresh generation" },
      { kind: "tool", tool: "port_scan", taskId: "t1", status: "completed" },
    ]);
  });
});
