import { useState } from "react";
import {
  getSettings,
  parseSetting,
  saveSettings,
  SETTING_BUG_HUNTING,
  SETTING_COMPUTER_ENABLED,
} from "../../../lib/wails";
import { notifyBugHuntingChanged } from "../../../lib/bugHuntingStatus";
import type { SettingsMessage } from "../types";

export function usePolicyToggles() {
  const [bugHuntingMode, setBugHuntingMode] = useState(false);
  const [bugHuntingMsg, setBugHuntingMsg] = useState<SettingsMessage | null>(null);
  const [computerEnabled, setComputerEnabled] = useState(false);
  const [computerMsg, setComputerMsg] = useState<SettingsMessage | null>(null);

  const load = (alive: () => boolean) => {
    getSettings().then((settings) => {
      if (!alive()) return;
      setBugHuntingMode(parseSetting(settings[SETTING_BUG_HUNTING]) === "true");
      setComputerEnabled(parseSetting(settings[SETTING_COMPUTER_ENABLED]) === "true");
    });
  };

  const toggleBugHuntingMode = async () => {
    const next = !bugHuntingMode;
    setBugHuntingMode(next);
    setBugHuntingMsg(null);
    try {
      await saveSettings({ [SETTING_BUG_HUNTING]: next ? "true" : "false" });
      notifyBugHuntingChanged();
      setBugHuntingMsg({
        kind: "ok",
        msg: next ? "Bug Hunting Platform mode enabled globally." : "Bug Hunting Platform mode disabled — neutral toolkit.",
      });
    } catch (err) {
      setBugHuntingMode(!next);
      const detail = String(err).replace(/^Error:\s*/, "");
      setBugHuntingMsg({
        kind: "error",
        msg: `Could not save Bug Hunting mode. Check workspace storage and retry (${detail}).`,
      });
    }
  };

  const toggleComputerControl = async () => {
    const next = !computerEnabled;
    if (next) {
      const ok = window.confirm(
        "Enable computer control? The agent will be able to see your screen and control the mouse and keyboard on this computer. Actions are high risk and ask for approval unless the conversation runs in Full Access mode. All actions are audited.",
      );
      if (!ok) return;
    }
    setComputerEnabled(next);
    setComputerMsg(null);
    try {
      await saveSettings({ [SETTING_COMPUTER_ENABLED]: next ? "true" : "false" });
      notifyBugHuntingChanged();
      setComputerMsg({
        kind: "ok",
        msg: next
          ? "Computer control enabled — computer-control tools are callable (approval-gated in Standard/Cautious; skipped in Full Access; audited)."
          : "Computer control disabled.",
      });
    } catch (err) {
      setComputerEnabled(!next);
      const detail = String(err).replace(/^Error:\s*/, "");
      setComputerMsg({
        kind: "error",
        msg: `Could not save computer control. Check workspace storage and retry (${detail}).`,
      });
    }
  };

  return {
    bugHuntingMode,
    bugHuntingMsg,
    toggleBugHuntingMode,
    computerEnabled,
    computerMsg,
    toggleComputerControl,
    load,
  };
}
