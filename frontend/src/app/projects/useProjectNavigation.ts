import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ProjectWorkspaceTab } from "../../components/ProjectWorkspace";
import type { Conversation } from "../../lib/wails";
import { workspaceList, type WorkspaceEntry } from "../../lib/wails";
import { PROJECTS_CHANGED_EVENT } from "../../lib/projectEvents";

export interface ProjectDestination {
  tab: ProjectWorkspaceTab;
  findingId?: string;
  assetId?: string;
  assetValue?: string;
}

export interface UseProjectNavigationDeps {
  triggerCanvasSwitch: () => void;
  ensureChatSurface: () => void;
  activeConvId: string | null;
  conversations: Conversation[];
  pendingWorkspaceId: string | null;
  onRequestCreateProject: () => void;
  onProjectRegistryCommitted?: (list: WorkspaceEntry[]) => void;
}

export interface UseProjectNavigationResult {
  projects: WorkspaceEntry[];
  projectsRef: { current: WorkspaceEntry[] };
  projectReloadSeq: { current: number };
  projectWriteSeq: { current: number };
  commitProjects: (list: WorkspaceEntry[]) => void;
  reloadProjects: () => Promise<void>;
  projectWorkspaceId: string | null;
  projectDestination: ProjectDestination | null;
  projectWorkspace: WorkspaceEntry | null;
  openProjectWorkspace: (project: WorkspaceEntry) => void;
  openProjectDestination: (
    projectId: string,
    tab: ProjectWorkspaceTab,
    findingId?: string,
  ) => void;
  openProjectsDestination: () => void;
  handleProjectCreated: (entry: WorkspaceEntry) => void;
  resetProjectSurface: () => void;
}

export function useProjectNavigation({
  triggerCanvasSwitch,
  ensureChatSurface,
  activeConvId,
  conversations,
  pendingWorkspaceId,
  onRequestCreateProject,
  onProjectRegistryCommitted,
}: UseProjectNavigationDeps): UseProjectNavigationResult {
  const [projects, setProjectsState] = useState<WorkspaceEntry[]>([]);
  const projectsRef = useRef<WorkspaceEntry[]>([]);
  const [projectWorkspaceId, setProjectWorkspaceId] = useState<string | null>(null);
  const [projectDestination, setProjectDestination] = useState<ProjectDestination | null>(null);
  const projectReloadSeq = useRef(0);
  const projectWriteSeq = useRef(0);

  const commitProjects = useCallback((list: WorkspaceEntry[]) => {
    projectWriteSeq.current += 1;
    projectsRef.current = list;
    setProjectsState(list);
  }, []);

  const reloadProjects = useCallback(() => {
    const seq = ++projectReloadSeq.current;
    const writeSeq = projectWriteSeq.current;
    return workspaceList()
      .then((list) => {
        if (seq !== projectReloadSeq.current || writeSeq !== projectWriteSeq.current) return;
        commitProjects(list);
        setProjectWorkspaceId((cur) => (cur && list.some((p) => p.id === cur) ? cur : null));
        onProjectRegistryCommitted?.(list);
      })
      .catch(() => undefined);
  }, [commitProjects, onProjectRegistryCommitted]);

  useEffect(() => {
    void reloadProjects();
    const onChange = () => {
      void reloadProjects();
    };
    window.addEventListener(PROJECTS_CHANGED_EVENT, onChange);
    return () => {
      projectReloadSeq.current++;
      window.removeEventListener(PROJECTS_CHANGED_EVENT, onChange);
    };
  }, [reloadProjects]);

  const openProjectWorkspace = useCallback(
    (project: WorkspaceEntry) => {
      triggerCanvasSwitch();
      ensureChatSurface();
      setProjectWorkspaceId(project.id);
      setProjectDestination({ tab: "overview" });
    },
    [ensureChatSurface, triggerCanvasSwitch],
  );

  const openProjectDestination = useCallback(
    (projectId: string, tab: ProjectWorkspaceTab, findingId?: string) => {
      const project = projects.find((p) => p.id === projectId);
      if (!project) return;
      triggerCanvasSwitch();
      ensureChatSurface();
      setProjectWorkspaceId(project.id);
      setProjectDestination({ tab, findingId });
    },
    [ensureChatSurface, projects, triggerCanvasSwitch],
  );

  const openProjectsDestination = useCallback(() => {
    if (projects.length === 0) {
      onRequestCreateProject();
      return;
    }
    const currentWsId = activeConvId
      ? conversations.find((c) => c.id === activeConvId)?.workspaceId
      : pendingWorkspaceId;
    const preferred =
      (currentWsId && projects.find((p) => p.id === currentWsId)) || projects[0];
    openProjectWorkspace(preferred);
  }, [
    activeConvId,
    conversations,
    onRequestCreateProject,
    openProjectWorkspace,
    pendingWorkspaceId,
    projects,
  ]);

  const handleProjectCreated = useCallback(
    (entry: WorkspaceEntry) => {
      const prev = projectsRef.current;
      const next = prev.some((p) => p.id === entry.id) ? prev : [...prev, entry];
      commitProjects(next);
      void reloadProjects();
      openProjectWorkspace(entry);
    },
    [commitProjects, openProjectWorkspace, reloadProjects],
  );

  const resetProjectSurface = useCallback(() => {
    setProjectWorkspaceId(null);
    setProjectDestination(null);
  }, []);

  const projectWorkspace = useMemo(
    () => (projectWorkspaceId ? projects.find((p) => p.id === projectWorkspaceId) ?? null : null),
    [projects, projectWorkspaceId],
  );

  return {
    projects,
    projectsRef,
    projectReloadSeq,
    projectWriteSeq,
    commitProjects,
    reloadProjects,
    projectWorkspaceId,
    projectDestination,
    projectWorkspace,
    openProjectWorkspace,
    openProjectDestination,
    openProjectsDestination,
    handleProjectCreated,
    resetProjectSurface,
  };
}
