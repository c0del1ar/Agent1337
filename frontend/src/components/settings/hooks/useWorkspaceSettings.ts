import { useEffect, useRef, useState } from "react";
import { getWorkspaceInfo, type WorkspaceInfo } from "../../../lib/wails";

export interface WorkspaceSettingsController {
  wsInfo: WorkspaceInfo | null;
  copiedPath: boolean;
  workspaceError: string;
  copyPath: () => void;
  load: (alive: () => boolean) => void;
}

export function useWorkspaceSettings(): WorkspaceSettingsController {
  const [wsInfo, setWsInfo] = useState<WorkspaceInfo | null>(null);
  const [copiedPath, setCopiedPath] = useState(false);
  const copyResetTimer = useRef<number | null>(null);

  const [workspaceError, setWorkspaceError] = useState("");
  const load = (alive: () => boolean) => {
    getWorkspaceInfo()
      .then((w) => {
        if (alive()) {
          setWsInfo(w);
          setWorkspaceError(w ? "" : "Workspace details unavailable.");
        }
      })
      .catch(() => {
        if (alive()) setWorkspaceError("Workspace details unavailable.");
      });
  };

  useEffect(
    () => () => {
      if (copyResetTimer.current !== null) clearTimeout(copyResetTimer.current);
    },
    [],
  );

  const copyPath = () => {
    const path = wsInfo?.path;
    if (!path) return;
    const failed = () =>
      setWorkspaceError("Could not copy the path. Select the folder path and copy it manually.");
    if (!navigator.clipboard) return failed();
    navigator.clipboard
      .writeText(path)
      .then(() => {
        setWorkspaceError("");
        if (copyResetTimer.current !== null) clearTimeout(copyResetTimer.current);
        setCopiedPath(true);
        copyResetTimer.current = window.setTimeout(() => setCopiedPath(false), 2000);
      })
      .catch(failed);
  };

  return { wsInfo, workspaceError, copiedPath, copyPath, load };
}
