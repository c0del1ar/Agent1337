import { useState } from "react";
import {
  skillsList,
  skillsOpenFolder as skillsOpenFolderBinding,
  skillsToggle,
  type SkillInfo,
} from "../../../lib/wails";
import type { SettingsMessage } from "../types";

export function useSkillsSettings() {
  const [skillsItems, setSkillsItems] = useState<SkillInfo[]>([]);
  const [skillsBusy, setSkillsBusy] = useState("");
  const [skillsMsg, setSkillsMsg] = useState<SettingsMessage | null>(null);

  const load = (alive: () => boolean) => {
    skillsList()
      .then((items) => {
        if (!alive()) return;
        setSkillsItems(items);
        setSkillsMsg(null);
      })
      .catch((err) => {
        if (!alive()) return;
        setSkillsMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
      });
  };

  const toggleSkill = async (name: string, enabled: boolean) => {
    setSkillsBusy(name);
    try {
      setSkillsItems(await skillsToggle(name, enabled));
      setSkillsMsg(null);
    } catch (err) {
      setSkillsMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setSkillsBusy("");
    }
  };

  const skillsOpenFolder = (path = "") => {
    void skillsOpenFolderBinding(path).catch((err) => {
      setSkillsMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    });
  };

  return { skillsItems, skillsBusy, skillsMsg, toggleSkill, skillsOpenFolder, load };
}
