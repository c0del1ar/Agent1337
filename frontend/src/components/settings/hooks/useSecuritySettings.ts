import { useState } from "react";
import { pathDenyGet, pathDenySet, toolDenyGet, toolDenySet } from "../../../lib/wails";
import type { SettingsMessage } from "../types";

function usePolicyList(
  read: () => Promise<string[]>,
  write: (entries: string[]) => Promise<string[]>,
  unit: string,
) {
  const [savedItems, setSavedItems] = useState<string[]>([]);
  const [items, setItems] = useState<string[]>([]);
  const [state, setState] = useState<"loading" | "failed" | "ready" | "saving">("loading");
  const [message, setMessage] = useState<SettingsMessage | null>(null);
  async function load(alive = () => true) {
    setState("loading");
    setMessage(null);
    try {
      const result = await read();
      if (!alive()) return;
      setSavedItems(result);
      setItems(result);
      setState("ready");
    } catch {
      if (alive()) setState("failed");
    }
  }
  function change(next: string[]) {
    setMessage(null);
    setItems(next);
  }
  async function save() {
    if (state !== "ready") return;
    const entries = items.map((p) => p.trim()).filter((p) => p && !p.startsWith("#"));
    if (entries.some((p) => /[\r\n\0]/.test(p))) {
      setMessage({ kind: "error", msg: "Enter one value per row without control characters." });
      return;
    }
    setState("saving");
    setMessage(null);
    try {
      const saved = await write(entries);
      setSavedItems(saved);
      setItems(saved);
      setMessage({
        kind: "ok",
        msg: saved.length
          ? `Saved — ${saved.length} ${unit}${saved.length === 1 ? "" : "s"} active.`
          : "Saved — no entries active.",
      });
    } catch (error) {
      setMessage({
        kind: "error",
        msg: /deny list tidak sah|regexp|regular expression/i.test(String(error))
          ? "Invalid tool pattern. Use a Go regular expression in each row and save again."
          : "Could not save this policy. Check workspace storage and retry.",
      });
    } finally {
      setState("ready");
    }
  }
  return {
    items,
    state,
    message,
    change,
    load,
    save,
    dirty: JSON.stringify(items) !== JSON.stringify(savedItems),
  };
}

export type PolicyList = ReturnType<typeof usePolicyList>;

export function useSecuritySettings() {
  const tools = usePolicyList(toolDenyGet, toolDenySet, "pattern");
  const paths = usePolicyList(pathDenyGet, pathDenySet, "protected path");
  return {
    tools,
    paths,
    load(alive: () => boolean) {
      void tools.load(alive);
      void paths.load(alive);
    },
  };
}
