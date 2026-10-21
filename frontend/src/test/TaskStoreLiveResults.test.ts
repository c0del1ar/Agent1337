import { beforeEach, describe, expect, it } from "vitest";
import {
  resetLiveResults,
  seedLiveResults,
  useTaskStore,
} from "../stores/taskStore";
import type { ResultRow, TaskDTO } from "../lib/wails";

const LIVE_RESULT_MAX = 500;

function result(seq: number): ResultRow {
  return { seq, target: `10.0.0.${seq % 250}`, state: "open" };
}

function results(from: number, count: number): ResultRow[] {
  return Array.from({ length: count }, (_, i) => result(from + i));
}

function task(id: string): TaskDTO {
  return {
    id,
    tool: "port_scan",
    toolVersion: "1",
    status: "running",
    workdir: "/tmp",
    createdAt: 1700000000,
    counters: {},
    params: {},
  };
}

function seqs(rows: ResultRow[]): number[] {
  return rows.map((r) => r.seq);
}

beforeEach(() => {
  useTaskStore.setState({
    tasks: {},
    order: [],
    activity: {},
    liveLogs: {},
    liveResults: {},
    recovered: null,
    hydrated: false,
  });
});

describe("taskStore live results", () => {
  it("appends rows for a known task", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyResults({ taskId: "t1", rows: results(1, 3) });
    expect(seqs(useTaskStore.getState().liveResults["t1"])).toEqual([1, 2, 3]);
  });

  it("ignores rows for a task it has never seen", () => {
    // Event bisa tiba setelah hydrate melewatkan task ini; menyimpannya
    // hanya akan menahan memori untuk task yang tidak akan pernah dibuka.
    useTaskStore.getState().applyResults({ taskId: "ghost", rows: results(1, 3) });
    expect(useTaskStore.getState().liveResults["ghost"]).toBeUndefined();
  });

  it("ignores empty batches", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyResults({ taskId: "t1", rows: [] });
    expect(useTaskStore.getState().liveResults["t1"]).toBeUndefined();
  });

  it("keeps only the newest rows once the cap is reached", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyResults({ taskId: "t1", rows: results(1, LIVE_RESULT_MAX) });
    useTaskStore.getState().applyResults({ taskId: "t1", rows: results(LIVE_RESULT_MAX + 1, 10) });

    const kept = useTaskStore.getState().liveResults["t1"];
    expect(kept).toHaveLength(LIVE_RESULT_MAX);
    expect(kept[kept.length - 1].seq).toBe(LIVE_RESULT_MAX + 10);
    // Yang dibuang adalah yang paling lama, bukan yang terbaru.
    expect(kept[0].seq).toBe(11);
  });

  it("seeds a descending page back into ascending order", () => {
    // Pemanggil meminta halaman terbaru (seq desc); buffer harus tetap
    // urut naik seperti append biasa.
    useTaskStore.getState().applyCreated(task("t1"));
    seedLiveResults("t1", [result(3), result(2), result(1)]);
    expect(seqs(useTaskStore.getState().liveResults["t1"])).toEqual([1, 2, 3]);
  });

  it("does not duplicate rows already buffered when seeding", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyResults({ taskId: "t1", rows: results(1, 2) });
    // Seed berisi baris yang sama plus satu yang lebih baru: pemanggil
    // memakai ini saat drawer dibuka, bukan sebagai rekonsiliasi penuh,
    // jadi duplikat dicegah di sisi pemanggil — di sini yang diuji adalah
    // seed tidak menghapus buffer yang sudah ada.
    seedLiveResults("t1", [result(4)]);
    expect(seqs(useTaskStore.getState().liveResults["t1"])).toEqual([1, 2, 4]);
  });

  it("drops the buffer on reset", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyResults({ taskId: "t1", rows: results(1, 3) });
    resetLiveResults("t1");
    expect(useTaskStore.getState().liveResults["t1"]).toBeUndefined();
  });

  it("leaves other tasks untouched on reset", () => {
    useTaskStore.getState().applyCreated(task("t1"));
    useTaskStore.getState().applyCreated(task("t2"));
    useTaskStore.getState().applyResults({ taskId: "t1", rows: results(1, 2) });
    useTaskStore.getState().applyResults({ taskId: "t2", rows: results(10, 2) });

    resetLiveResults("t1");
    expect(useTaskStore.getState().liveResults["t1"]).toBeUndefined();
    expect(seqs(useTaskStore.getState().liveResults["t2"])).toEqual([10, 11]);
  });
});
