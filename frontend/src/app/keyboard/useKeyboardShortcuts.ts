import { useEffect, type Dispatch, type SetStateAction } from "react";
import type { WorkbenchRequest } from "../../components/WorkbenchPanel";
import { FONT_SCALE_DEFAULT, stepFontScale } from "../../features/settings/useSettings";
import { isCompositionKey } from "../../lib/keyboard";
import type { TaskDTO } from "../../lib/wails";

export interface UseKeyboardShortcutsDeps {
  activeWorkspace: 1 | 2 | 3;
  soloTile: "chat" | "tasks" | null;
  focusedTile: "chat" | "tasks";
  paletteOpen: boolean;
  approvalsOpen: boolean;
  shortcutsOpen: boolean;
  attackOpen: boolean;
  drawerTaskId: string | null;
  settingsOpen: boolean;
  workbench: WorkbenchRequest | null;
  sidebarOpen: boolean;
  sidebarPinned: boolean;
  setWhichKeyVisible: (visible: boolean) => void;
  setPaletteOpen: Dispatch<SetStateAction<boolean>>;
  setApprovalsOpen: Dispatch<SetStateAction<boolean>>;
  setShortcutsOpen: Dispatch<SetStateAction<boolean>>;
  setAttackOpen: Dispatch<SetStateAction<boolean>>;
  setDrawerTaskId: Dispatch<SetStateAction<string | null>>;
  setSidebarOpen: Dispatch<SetStateAction<boolean>>;
  setSoloTile: Dispatch<SetStateAction<"chat" | "tasks" | null>>;
  setFontScale: (scale: number) => void;
  closeSettings: () => void;
  closeWorkbench: () => void;
  selectWorkspace: (ws: 1 | 2 | 3) => void;
  switchTileFocus: (target?: "chat" | "tasks", focusElement?: boolean) => void;
  focusComposer: () => void;
  newChat: () => void;
  newPrivateChat: () => Promise<void>;
  toggleSidebar: () => void;
  toggleTasks: () => void;
  getTasks: () => Record<string, TaskDTO>;
  cancelTask: (taskId: string) => Promise<unknown>;
}

export function useKeyboardShortcuts({
  activeWorkspace,
  soloTile,
  focusedTile,
  paletteOpen,
  approvalsOpen,
  shortcutsOpen,
  attackOpen,
  drawerTaskId,
  settingsOpen,
  workbench,
  sidebarOpen,
  sidebarPinned,
  setWhichKeyVisible,
  setPaletteOpen,
  setApprovalsOpen,
  setShortcutsOpen,
  setAttackOpen,
  setDrawerTaskId,
  setSidebarOpen,
  setSoloTile,
  setFontScale,
  closeSettings,
  closeWorkbench,
  selectWorkspace,
  switchTileFocus,
  focusComposer,
  newChat,
  newPrivateChat,
  toggleSidebar,
  toggleTasks,
  getTasks,
  cancelTask,
}: UseKeyboardShortcutsDeps): void {
  // Global Keyboard Shortcuts (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (isCompositionKey(e)) return;
      const activeEl = document.activeElement;
      const isInput =
        activeEl instanceof HTMLInputElement ||
        activeEl instanceof HTMLTextAreaElement ||
        activeEl?.getAttribute("contenteditable") === "true";

      // Which-key hints bar on Ctrl held
      if ((e.key === "Control" || e.key === "Meta") && !isInput) {
        setWhichKeyVisible(true);
      }

      // Escape: Hierarchical dismissal
      if (e.key === "Escape") {
        if (paletteOpen) {
          e.preventDefault();
          setPaletteOpen(false);
          return;
        }
        if (approvalsOpen) {
          e.preventDefault();
          setApprovalsOpen(false);
          return;
        }
        if (shortcutsOpen) {
          e.preventDefault();
          setShortcutsOpen(false);
          return;
        }
        if (attackOpen) {
          e.preventDefault();
          setAttackOpen(false);
          return;
        }
        if (drawerTaskId) {
          e.preventDefault();
          setDrawerTaskId(null);
          return;
        }
        if (settingsOpen) {
          e.preventDefault();
          closeSettings();
          return;
        }
        if (workbench) {
          e.preventDefault();
          closeWorkbench();
          return;
        }
        if (sidebarOpen && !sidebarPinned) {
          e.preventDefault();
          setSidebarOpen(false);
          return;
        }
        // Dismiss typing focus before touching the canvas arrangement, so
        // Escape in the composer never jumps workspaces.
        if (isInput) {
          (activeEl as HTMLElement)?.blur();
          return;
        }
        // Canvas unwind: fixed solo workspaces (1/3) step back to the split,
        // transient solos collapse — Escape must never land as a no-op.
        if (activeWorkspace === 1 || activeWorkspace === 3) {
          e.preventDefault();
          selectWorkspace(2);
          return;
        }
        if (soloTile) {
          e.preventDefault();
          setSoloTile(null);
          return;
        }
      }

      const ctrlOrMeta = e.ctrlKey || e.metaKey;

      // Ctrl/Cmd + '+' / '-' / '0': zoom UI 50%–200%, seperti browser.
      // '=' dan '_' ikut ditangani karena layout US mengirim karakter
      // bergeser itu untuk Ctrl+Shift+= dan Ctrl+Shift+-. Berlaku juga saat
      // fokus di input: mengubah ukuran teks tidak boleh menuntut klik dulu.
      if (ctrlOrMeta && (e.key === "+" || e.key === "=" || e.key === "-" || e.key === "_" || e.key === "0")) {
        e.preventDefault();
        if (e.key === "0") {
          setFontScale(FONT_SCALE_DEFAULT);
        } else {
          // Baca skala yang sedang terpasang, bukan dari closure: menahan
          // tombol mengirim keydown lebih cepat daripada React me-render
          // ulang, dan nilai basi akan membuat sebagian langkah hilang.
          const attr = document.documentElement.getAttribute("data-font-scale");
          const current = Number(attr);
          const up = e.key === "+" || e.key === "=";
          setFontScale(
            stepFontScale(Number.isFinite(current) ? current : FONT_SCALE_DEFAULT, up ? 1 : -1),
          );
        }
        return;
      }

      // Ctrl/Cmd + P or K: Command palette (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && (e.key.toLowerCase() === "p" || e.key.toLowerCase() === "k")) {
        e.preventDefault();
        setPaletteOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + 1..3: Workspaces (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && !e.shiftKey && (e.key === "1" || e.key === "2" || e.key === "3")) {
        e.preventDefault();
        const ws = Number(e.key) as 1 | 2 | 3;
        selectWorkspace(ws);
        return;
      }

      // Ctrl/Cmd + ; or ': Move focus between tiles (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && (e.key === ";" || e.key === "'")) {
        e.preventDefault();
        switchTileFocus(undefined, true);
        return;
      }

      // Ctrl/Cmd + \\: Solo / un-solo focused tile (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && !e.shiftKey && (e.key === "\\" || e.code === "Backslash")) {
        e.preventDefault();
        setSoloTile((prev) => (prev ? null : focusedTile));
        return;
      }

      // Ctrl/Cmd + G: Approvals inbox (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "g") {
        e.preventDefault();
        setApprovalsOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + I: Jump to composer from any tile (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
      if (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "i") {
        e.preventDefault();
        focusComposer();
        return;
      }

      // Ctrl/Cmd + Shift + N: New private (ephemeral) conversation
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "n") {
        e.preventDefault();
        void newPrivateChat();
        return;
      }

      // Ctrl/Cmd + N: New conversation
      if (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "n") {
        e.preventDefault();
        newChat();
        return;
      }

      // Ctrl/Cmd + Shift + T: Toggle task tile
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "t") {
        e.preventDefault();
        toggleTasks();
        return;
      }

      // Ctrl/Cmd + B or Ctrl/Cmd + Shift + S: Toggle navigation sidebar
      if (
        (ctrlOrMeta && !e.shiftKey && e.key.toLowerCase() === "b") ||
        (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "s")
      ) {
        e.preventDefault();
        toggleSidebar();
        return;
      }

      // Ctrl/Cmd + / or ? (when not typing): Toggle shortcuts cheatsheet
      if ((ctrlOrMeta && e.key === "/") || (!isInput && e.key === "?")) {
        e.preventDefault();
        setShortcutsOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + Shift + A: ATT&CK coverage matrix
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "a") {
        e.preventDefault();
        setAttackOpen((prev) => !prev);
        return;
      }

      // Ctrl/Cmd + Shift + C: Cancel focused/active running task
      if (ctrlOrMeta && e.shiftKey && e.key.toLowerCase() === "c") {
        e.preventDefault();
        const currentTasks = getTasks();
        if (drawerTaskId && currentTasks[drawerTaskId]) {
          const t = currentTasks[drawerTaskId];
          if (t.status === "running" || t.status === "queued" || t.status === "canceling") {
            cancelTask(t.id).catch(() => undefined);
            return;
          }
        }
        const active = Object.values(currentTasks).find(
          (t) => t.status === "running" || t.status === "queued",
        );
        if (active) {
          cancelTask(active.id).catch(() => undefined);
        }
      }
    };

    const onKeyUp = (e: KeyboardEvent) => {
      if (e.key === "Control" || e.key === "Meta") {
        setWhichKeyVisible(false);
      }
    };

    const onBlur = () => {
      setWhichKeyVisible(false);
    };

    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("keyup", onKeyUp);
    window.addEventListener("blur", onBlur);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("keyup", onKeyUp);
      window.removeEventListener("blur", onBlur);
    };
  }, [
    activeWorkspace,
    approvalsOpen,
    attackOpen,
    cancelTask,
    closeSettings,
    closeWorkbench,
    drawerTaskId,
    focusComposer,
    focusedTile,
    getTasks,
    newChat,
    newPrivateChat,
    paletteOpen,
    selectWorkspace,
    setApprovalsOpen,
    setAttackOpen,
    setDrawerTaskId,
    setFontScale,
    setPaletteOpen,
    setShortcutsOpen,
    setSidebarOpen,
    setSoloTile,
    setWhichKeyVisible,
    settingsOpen,
    shortcutsOpen,
    sidebarOpen,
    sidebarPinned,
    soloTile,
    switchTileFocus,
    toggleSidebar,
    toggleTasks,
    workbench,
  ]);
}
