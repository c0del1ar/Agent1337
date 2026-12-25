import { useEffect, useRef, useState } from "react";
import { getWorkspaceInfo, type WorkspaceInfo } from "../../../lib/wails";

export interface WorkspaceSettingsController {
  wsInfo: WorkspaceInfo | null;
  copiedPath: boolean;
  copyPath: () => void;
  load: (alive: () => boolean) => void;
}

export function useWorkspaceSettings(): WorkspaceSettingsController {
  const [wsInfo, setWsInfo] = useState<WorkspaceInfo | null>(null);
  const [copiedPath, setCopiedPath] = useState(false);
  const copyResetTimer = useRef<number | null>(null);

  const load = (alive: () => boolean) => {
    getWorkspaceInfo().then((w) => {
      if (alive() && w) setWsInfo(w);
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
    navigator.clipboard?.writeText(path).then(() => {
      if (copyResetTimer.current !== null) clearTimeout(copyResetTimer.current);
      setCopiedPath(true);
      copyResetTimer.current = window.setTimeout(() => setCopiedPath(false), 2000);
    });
  };

  return { wsInfo, copiedPath, copyPath, load };
}
