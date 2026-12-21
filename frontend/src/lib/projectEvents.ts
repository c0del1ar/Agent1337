/**
 * Cross-surface project list sync. The Sidebar, Home, and App each keep
 * project lists for their own rendering; mutations notify through this
 * event so all surfaces refresh from the backend instead of sharing a
 * second client-side project store.
 */
export const PROJECTS_CHANGED_EVENT = "agent1337:projects-changed";

export function notifyProjectsChanged(): void {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new Event(PROJECTS_CHANGED_EVENT));
  }
}

export const PROJECT_REPORTS_CHANGED_EVENT = "agent1337:project-reports-changed";

export function notifyProjectReportsChanged(projectId: string): void {
  if (typeof window !== "undefined") {
    window.dispatchEvent(
      new CustomEvent(PROJECT_REPORTS_CHANGED_EVENT, { detail: { projectId } }),
    );
  }
}
