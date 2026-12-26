import {
  useCallback,
  useRef,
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
  // Refs mirror the latest committed UI state so batched calls within a
  // single interaction see the result of prior calls without side effects
  // inside functional state updaters.
  const activeWorkspaceRef = useRef(activeWorkspace);
  const focusedTileRef = useRef(focusedTile);
  const soloTileRef = useRef(soloTile);
  const tasksOpenRef = useRef(tasksOpen);
  activeWorkspaceRef.current = activeWorkspace;
  focusedTileRef.current = focusedTile;
  soloTileRef.current = soloTile;
  tasksOpenRef.current = tasksOpen;

  const setActiveWorkspaceState: Dispatch<SetStateAction<1 | 2 | 3>> = useCallback((next) => {
    const value = typeof next === "function" ? next(activeWorkspaceRef.current) : next;
    activeWorkspaceRef.current = value;
    setActiveWorkspace(value);
  }, []);
  const setFocusedTileState: Dispatch<SetStateAction<"chat" | "tasks">> = useCallback((next) => {
    const value = typeof next === "function" ? next(focusedTileRef.current) : next;
    focusedTileRef.current = value;
    setFocusedTile(value);
  }, []);
  const setSoloTileState: Dispatch<SetStateAction<"chat" | "tasks" | null>> = useCallback((next) => {
    const value = typeof next === "function" ? next(soloTileRef.current) : next;
    soloTileRef.current = value;
    setSoloTile(value);
  }, []);
  const setTasksOpenState: Dispatch<SetStateAction<boolean>> = useCallback((next) => {
    const value = typeof next === "function" ? next(tasksOpenRef.current) : next;
    tasksOpenRef.current = value;
    setTasksOpen(value);
  }, []);

  // Canvas crossfade on workspace switch or tile solo (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §2)
  const triggerCanvasSwitch = useCallback(() => {
    setCanvasSwitching(true);
    setTimeout(() => setCanvasSwitching(false), 160);
  }, []);

  // Switch tile focus helper with DOM focus shifting (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
  const switchTileFocus = useCallback((target?: "chat" | "tasks", focusElement = false) => {
    const next = target ?? (focusedTileRef.current === "chat" ? "tasks" : "chat");
    setFocusedTileState(next);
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
  }, [setFocusedTileState]);

  // Workspaces selection (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md §3)
  const selectWorkspace = useCallback((ws: 1 | 2 | 3) => {
    triggerCanvasSwitch();
    setActiveWorkspaceState(ws);
    if (ws === 1) {
      setSoloTileState("chat");
      setTasksOpenState(false);
      switchTileFocus("chat");
    } else if (ws === 2) {
      setSoloTileState(null);
      setTasksOpenState(true);
    } else if (ws === 3) {
      setSoloTileState("tasks");
      setTasksOpenState(true);
      switchTileFocus("tasks");
    }
  }, [setActiveWorkspaceState, setSoloTileState, setTasksOpenState, switchTileFocus, triggerCanvasSwitch]);

  const cycleWorkspace = useCallback(() => {
    const next = (activeWorkspaceRef.current === 1
      ? 2
      : activeWorkspaceRef.current === 2
        ? 3
        : 1) as 1 | 2 | 3;
    selectWorkspace(next);
  }, [selectWorkspace]);

  const toggleSolo = useCallback((tile: "chat" | "tasks") => {
    triggerCanvasSwitch();
    const isAlreadySolo = soloTileRef.current === tile;
    if (isAlreadySolo) {
      setSoloTileState(null);
      return;
    }
    setSoloTileState(tile);
    switchTileFocus(tile);
  }, [setSoloTileState, switchTileFocus, triggerCanvasSwitch]);

  const toggleTasks = useCallback(() => {
    const next = !tasksOpenRef.current;
    setTasksOpenState(next);
    if (next && soloTileRef.current === "chat") {
      setSoloTileState(null);
    }
  }, [setSoloTileState, setTasksOpenState]);

  return {
    activeWorkspace,
    focusedTile,
    soloTile,
    tasksOpen,
    canvasSwitching,
    setActiveWorkspace: setActiveWorkspaceState,
    setFocusedTile: setFocusedTileState,
    setSoloTile: setSoloTileState,
    setTasksOpen: setTasksOpenState,
    triggerCanvasSwitch,
    selectWorkspace,
    cycleWorkspace,
    switchTileFocus,
    toggleSolo,
    toggleTasks,
  };
}
