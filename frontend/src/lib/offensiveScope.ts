/**
 * Butuh-scope kelas offensive (ADR 0001, ticket #63): composer dan
 * launcher menampilkan hint SEBELUM submit bila (a) ada tool
 * offensive-class terdaftar dan (b) percakapan aktif — atau percakapan
 * yang akan dibuat — belum punya program scope dimuat. Gateway pasti
 * menolak panggilan kelas dalam kondisi itu, jadi user perlu tahu dari
 * awal, bukan dari error setelah kirim.
 */

import { useEffect, useState } from "react";
import { onEvent, scopeGet, toolList } from "./wails";
import { useChatStore } from "../stores/chatStore";

// ToolList hanya berubah antar build — satu fetch dipakai seluruh
// instance hook; ProgramsDeltaWatcher mengubah scope, bukan manifest.
let offensiveKnown: boolean | null = null;

async function anyOffensiveTool(): Promise<boolean> {
  if (offensiveKnown !== null) return offensiveKnown;
  try {
    const tools = await toolList();
    offensiveKnown = tools.some((t) => t.offensive);
  } catch {
    offensiveKnown = false;
  }
  return offensiveKnown;
}

/** Reset cache manifest untuk test — production tidak memanggil ini. */
export function resetOffensiveScopeCacheForTests(): void {
  offensiveKnown = null;
}

/**
 * Hint aktif = ada tool kelas terdaftar DAN proyek target belum memuat
 * program scope. Percakapan tanpa proyek dianggap belum dimuat — tidak
 * ada tempat memuat scope sama sekali.
 */
export function useOffensiveScopeHint(): boolean {
  const [hint, setHint] = useState(false);
  const [refreshTick, setRefreshTick] = useState(0);
  const activeConvId = useChatStore((s) => s.activeConvId);
  const pendingWorkspaceId = useChatStore((s) => s.pendingWorkspaceId);
  const conversations = useChatStore((s) => s.conversations);

  // Proyek target = milik percakapan aktif; belum ada percakapan berarti
  // proyek dari pilihan workspace berikutnya (pending).
  const workspaceId =
    (activeConvId
      ? conversations.find((c) => c.id === activeConvId)?.workspaceId
      : "") ||
    pendingWorkspaceId ||
    "";

  // Scope berubah lewat panel/watcher — programs:delta memicu hitung
  // ulang; subscription murah bila tidak ada tool kelas.
  useEffect(() => {
    if (offensiveKnown === false) return undefined;
    return onEvent("programs:delta", () => setRefreshTick((n) => n + 1));
  }, []);

  useEffect(() => {
    let alive = true;
    void (async () => {
      if (!(await anyOffensiveTool())) {
        if (alive) setHint(false);
        return;
      }
      if (!workspaceId) {
        if (alive) setHint(true);
        return;
      }
      try {
        const cfg = await scopeGet(workspaceId);
        if (alive) setHint(!cfg.entries || cfg.entries.length === 0);
      } catch {
        // Gagal baca scope diperlakukan belum-dimuat — hint aman, bukan
        // janji kosong.
        if (alive) setHint(true);
      }
    })();
    return () => {
      alive = false;
    };
  }, [workspaceId, refreshTick]);

  return hint;
}
