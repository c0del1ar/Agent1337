import { useState } from "react";
import { pathDenyGet, pathDenySet, toolDenyGet, toolDenySet } from "../../../lib/wails";
import type { SettingsMessage } from "../types";

export function useSecuritySettings() {
  const [denyList, setDenyList] = useState<string[]>([]);
  const [denyMsg, setDenyMsg] = useState<SettingsMessage | null>(null);
  const [savingDeny, setSavingDeny] = useState(false);
  const [pathDenyList, setPathDenyList] = useState<string[]>([]);
  const [pathDenyMsg, setPathDenyMsg] = useState<SettingsMessage | null>(null);
  const [savingPathDeny, setSavingPathDeny] = useState(false);

  const load = (alive: () => boolean) => {
    setDenyMsg(null);
    toolDenyGet().then((patterns) => {
      if (alive()) setDenyList(patterns);
    });
    pathDenyGet().then((patterns) => {
      if (alive()) setPathDenyList(patterns);
    });
  };

  const saveDenyList = async () => {
    setSavingDeny(true);
    setDenyMsg(null);
    try {
      const patterns = denyList
        .map((p) => p.trim())
        .filter((p) => p && !p.startsWith("#"));
      const saved = await toolDenySet(patterns);
      setDenyList(saved);
      setDenyMsg({
        kind: "ok",
        msg: saved.length
          ? `Saved — ${saved.length} pattern${saved.length > 1 ? "s" : ""} active.`
          : "Saved — deny list is empty.",
      });
    } catch (err) {
      setDenyMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setSavingDeny(false);
    }
  };

  const savePathDenyList = async () => {
    setSavingPathDeny(true);
    setPathDenyMsg(null);
    try {
      const patterns = pathDenyList
        .map((p) => p.trim())
        .filter((p) => p && !p.startsWith("#"));
      const saved = await pathDenySet(patterns);
      setPathDenyList(saved);
      setPathDenyMsg({
        kind: "ok",
        msg: saved.length
          ? `Saved — ${saved.length} protected path${saved.length > 1 ? "s" : ""} active.`
          : "Saved — protected paths list is empty.",
      });
    } catch (err) {
      setPathDenyMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setSavingPathDeny(false);
    }
  };

  return {
    denyList,
    setDenyList,
    denyMsg,
    savingDeny,
    saveDenyList,
    pathDenyList,
    setPathDenyList,
    pathDenyMsg,
    savingPathDeny,
    savePathDenyList,
    load,
  };
}
