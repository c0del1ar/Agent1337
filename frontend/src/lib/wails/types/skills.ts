// Domain types for skills — re-exported by lib/wails.ts.

/** Skill (playbook .skills/SKILL.md) + status opt-in/out-nya. */
export interface SkillInfo {
  name: string;
  description: string;
  /** "workspace" atau nama proyek pemilik root skill. */
  source: string;
  path: string;
  enabled: boolean;
  loadCount: number;
}
