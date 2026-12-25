import { useCallback, useEffect, useRef, type Dispatch, type SetStateAction } from "react";
import type { WorkbenchOrigin, WorkbenchRequest } from "../../components/WorkbenchPanel";
import type { Conversation, ConversationDetail } from "../../lib/wails/types/chat";
import type { AgentRun } from "../../lib/wails/types/runs";
import type { TaskDTO } from "../../lib/wails/types/tasks";
import type { WorkspaceEntry } from "../../lib/wails/types/workspace";

export interface WorkbenchProjectRequest {
  section: "files" | "output" | "artifacts";
  origin: WorkbenchOrigin;
}

export interface UseWorkbenchNavigationDeps {
  projectsRef: { current: WorkspaceEntry[] };
  projectReloadSeq: { current: number };
  projectWriteSeq: { current: number };
  workbenchReturnTask: { current: string | null };
  commitProjects: (list: WorkspaceEntry[]) => void;
  setWorkbench: Dispatch<SetStateAction<WorkbenchRequest | null>>;
  setDrawerTaskId: Dispatch<SetStateAction<string | null>>;
  setFocusedTile: Dispatch<SetStateAction<"chat" | "tasks">>;
  getStoredTask: (taskId: string) => TaskDTO | null;
  findConversation: (id: string) => Conversation | undefined;
  taskGet: (id: string) => Promise<TaskDTO | null>;
  conversationGet: (id: string) => Promise<ConversationDetail | null>;
  runGet: (id: string) => Promise<AgentRun | null>;
  workspaceList: () => Promise<WorkspaceEntry[]>;
  notifyError: (message: string, detail?: string) => void;
}

export interface UseWorkbenchNavigationResult {
  openWorkbenchProject: (
    projectId: string,
    projectName: string,
    req: WorkbenchProjectRequest,
    returnDrawerTaskId?: string,
  ) => void;
  openWorkbenchForTask: (taskId: string, artifactId?: string) => Promise<void>;
  invalidatePendingTaskWorkbench: () => void;
}

export function useWorkbenchNavigation({
  projectsRef,
  projectReloadSeq,
  projectWriteSeq,
  workbenchReturnTask,
  commitProjects,
  setWorkbench,
  setDrawerTaskId,
  setFocusedTile,
  getStoredTask,
  findConversation,
  taskGet,
  conversationGet,
  runGet,
  workspaceList,
  notifyError,
}: UseWorkbenchNavigationDeps): UseWorkbenchNavigationResult {
  const workbenchSeq = useRef(0);
  const taskWorkbenchReq = useRef(0);

  // Lookup Workbench yang masih pending tidak boleh menyelesaikan state/toast
  // setelah App unmount. Effect ini hanya cleanup (aman untuk StrictMode).
  useEffect(
    () => () => {
      taskWorkbenchReq.current += 1;
    },
    [],
  );

  const invalidatePendingTaskWorkbench = useCallback(() => {
    taskWorkbenchReq.current += 1;
  }, []);

  const openWorkbenchProject = useCallback(
    (
      projectId: string,
      projectName: string,
      req: WorkbenchProjectRequest,
      returnDrawerTaskId?: string,
    ) => {
      taskWorkbenchReq.current += 1;
      workbenchSeq.current += 1;
      workbenchReturnTask.current = returnDrawerTaskId ?? null;
      setWorkbench({
        projectId,
        projectName,
        section: req.section,
        origin: req.origin,
        nonce: workbenchSeq.current,
      });
      setFocusedTile("chat");
    },
    [setFocusedTile, setWorkbench, workbenchReturnTask],
  );

  const openWorkbenchForTask = useCallback(
    async (taskId: string, artifactId?: string) => {
      const req = ++taskWorkbenchReq.current;
      let task: TaskDTO | null = getStoredTask(taskId);
      if (!task) task = await taskGet(taskId).catch(() => null);
      if (req !== taskWorkbenchReq.current) return;
      if (!task) {
        notifyError("Workbench unavailable", "Task not found.");
        return;
      }
      let projectId = task.projectId ?? "";
      if (!projectId && task.conversationId) {
        const conv = findConversation(task.conversationId);
        if (conv?.workspaceId) projectId = conv.workspaceId;
        if (!projectId) {
          const fresh = await conversationGet(task.conversationId).catch(() => null);
          if (req !== taskWorkbenchReq.current) return;
          if (fresh?.workspaceId) projectId = fresh.workspaceId;
        }
      }
      if (!projectId && task.runId) {
        const run = await runGet(task.runId).catch(() => null);
        if (req !== taskWorkbenchReq.current) return;
        if (run?.projectId) projectId = run.projectId;
      }
      if (!projectId) {
        notifyError("Workbench unavailable", "This task is not linked to a registered project.");
        return;
      }
      let project = projectsRef.current.find((p) => p.id === projectId) ?? null;
      if (!project) {
        const reloadSeq = projectReloadSeq.current;
        const writeSeq = projectWriteSeq.current;
        const list = await workspaceList().catch(() => [] as WorkspaceEntry[]);
        if (req !== taskWorkbenchReq.current) return;
        // Fallback hanya boleh menulis/menentukan proyek bila tidak ada
        // request registry lain yang mulai atau commit selama lookup ini.
        if (reloadSeq === projectReloadSeq.current && writeSeq === projectWriteSeq.current) {
          commitProjects(list);
          project = list.find((p) => p.id === projectId) ?? null;
        } else {
          project = projectsRef.current.find((p) => p.id === projectId) ?? null;
        }
      }
      if (!project) {
        notifyError("Workbench unavailable", "Project is no longer registered.");
        return;
      }
      setDrawerTaskId(null);
      openWorkbenchProject(
        project.id,
        project.name,
        {
          section: artifactId ? "artifacts" : "output",
          origin: {
            kind: artifactId ? "artifact" : "task",
            label: artifactId
              ? `Artifact ${artifactId} · Task ${taskId}`
              : `Task ${taskId} · ${task.tool}`,
            taskId,
            artifactId,
            runId: task.runId,
          },
        },
        taskId,
      );
    },
    [
      commitProjects,
      conversationGet,
      findConversation,
      getStoredTask,
      notifyError,
      openWorkbenchProject,
      projectReloadSeq,
      projectWriteSeq,
      projectsRef,
      runGet,
      setDrawerTaskId,
      taskGet,
      workspaceList,
    ],
  );

  return {
    openWorkbenchProject,
    openWorkbenchForTask,
    invalidatePendingTaskWorkbench,
  };
}
