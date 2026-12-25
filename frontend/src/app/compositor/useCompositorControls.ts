import {
  useCallback,
  useState,
  type Dispatch,
  type SetStateAction,
} from "react";

export interface UseCompositorControlsResult {
  activeWorkspace: 1 | 2 | 3;
  focusedTile: "chat" | "tasks";
  soloTile: "chat" | "tasks" | null;
  tasksOpen: boolean;
  canvasSwitching: boolean;
  setActiveWorkspace: Dispatch<SetStateAction<1 | 2 | 3>>;
  setFocusedTile: Dispatch<SetStateAction<"chat" | "tasks">>;
  setSoloTile: Dispatch<SetStateAction<"chat" | "tasks" | null>>;
  setTasksOpen: Dispatch<SetStateAction<boolean>>;
  triggerCanvasSwitch: () => void;
  selectWorkspace: (ws: 1 | 2 | 3) => void;
  cycleWorkspace: () => void;
  switchTileFocus: (target?: "chat" | "tasks", focusElement?: boolean) => void;
  toggleSolo: (tile: "chat" | "tasks") => void;
  toggleTasks: () => void;
}

export function useCompositorControls(): UseCompositorControlsResult {
  // Compositor & Tile state (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §1 & §3)
  const [activeWorkspace, setActiveWorkspace] = useState<1 | 2 | 3>(2);
  const [focusedTile, setFocusedTile] = useState<"chat" | "tasks">("chat");
  const [soloTile, setSoloTile] = useState<"chat" | "tasks" | null>(null);
  const [tasksOpen, setTasksOpen] = useState(true);
  const [canvasSwitching, setCanvasSwitching] = useState(false);

  // Canvas crossfade on workspace switch or tile solo (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §2)
  const triggerCanvasSwitch = useCallback(() => {
    setCanvasSwitching(true);
    setTimeout(() => setCanvasSwitching(false), 160);
  }, []);

  // Switch tile focus helper with DOM focus shifting (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
  const switchTileFocus = useCallback((target?: "chat" | "tasks", focusElement = false) => {
    setFocusedTile((prev) => {
      const next = target ?? (prev === "chat" ? "tasks" : "chat");
      if (focusElement) {
        requestAnimationFrame(() => {
          // Never steal focus or clear selection if user highlighted text
          const selection = window.getSelection()?.toString() || "";
          if (selection.trim().length > 0) return;

          if (next === "chat") {
            const input =
              document.getElementById("chat-composer-input") ??
              document.querySelector<HTMLTextAreaElement>(".composer-input");
            input?.focus();
          } else {
            const taskList =
              document.getElementById("tasks-tile-list") ??
              document.querySelector<HTMLElement>(".task-sidebar-list");
            taskList?.focus();
          }
        });
      }
      return next;
    });
  }, []);

  // Workspaces selection (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
  const selectWorkspace = useCallback((ws: 1 | 2 | 3) => {
    triggerCanvasSwitch();
    setActiveWorkspace(ws);
    if (ws === 1) {
      setSoloTile("chat");
      setTasksOpen(false);
      switchTileFocus("chat");
    } else if (ws === 2) {
      setSoloTile(null);
      setTasksOpen(true);
    } else if (ws === 3) {
      setSoloTile("tasks");
      setTasksOpen(true);
      switchTileFocus("tasks");
    }
  }, [switchTileFocus, triggerCanvasSwitch]);

  const cycleWorkspace = useCallback(() => {
    setActiveWorkspace((current) => {
      const next = (current === 1 ? 2 : current === 2 ? 3 : 1) as 1 | 2 | 3;
      selectWorkspace(next);
      return next;
    });
  }, [selectWorkspace]);

  const toggleSolo = useCallback((tile: "chat" | "tasks") => {
    triggerCanvasSwitch();
    setSoloTile((prev) => {
      if (prev === tile) return null;
      switchTileFocus(tile);
      return tile;
    });
  }, [switchTileFocus, triggerCanvasSwitch]);

  const toggleTasks = useCallback(() => {
    setTasksOpen((prev) => {
      const next = !prev;
      if (next && soloTile === "chat") {
        setSoloTile(null);
      }
      return next;
    });
  }, [soloTile]);

  return {
    activeWorkspace,
    focusedTile,
    soloTile,
    tasksOpen,
    canvasSwitching,
    setActiveWorkspace,
    setFocusedTile,
    setSoloTile,
    setTasksOpen,
    triggerCanvasSwitch,
    selectWorkspace,
    cycleWorkspace,
    switchTileFocus,
    toggleSolo,
    toggleTasks,
  };
}
