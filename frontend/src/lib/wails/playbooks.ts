// Playbook inspection and execution bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type { Playbook, PlaybookInspection, PlaybookRunView } from "./types/playbooks";

export async function playbookInspect(id: string): Promise<PlaybookInspection> {
  return callBinding<PlaybookInspection>("PlaybookInspect", id);
}

export async function playbookValidate(pb: Playbook): Promise<PlaybookInspection> {
  return callBinding<PlaybookInspection>("PlaybookValidate", pb);
}

export async function playbookList(): Promise<Playbook[]> {
  if (!hasBackend()) return [];
  try {
    return asArray(await callBinding<Playbook[]>("PlaybookList"));
  } catch {
    return [];
  }
}

export async function playbookSave(pb: Playbook): Promise<Playbook> {
  return callBinding<Playbook>("PlaybookSave", pb);
}

export async function playbookDelete(id: string): Promise<void> {
  return callBinding<void>("PlaybookDelete", id);
}

export async function playbookRun(
  id: string,
  projectId: string,
  convId = "",
): Promise<PlaybookRunView> {
  return callBinding<PlaybookRunView>("PlaybookRun", id, projectId, convId);
}
