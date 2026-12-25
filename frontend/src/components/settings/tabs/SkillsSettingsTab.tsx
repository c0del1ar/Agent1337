import { FileTextIcon } from "../../icons";
import type { SkillInfo } from "../../../lib/wails";
import type { SettingsMessage } from "../types";

export interface SkillsSettingsTabProps {
  skillsItems: SkillInfo[];
  skillsBusy: string;
  skillsMsg: SettingsMessage | null;
  toggleSkill: (name: string, enabled: boolean) => Promise<void>;
  skillsOpenFolder: (path?: string) => void;
}

export function SkillsSettingsTab({
  skillsItems,
  skillsBusy,
  skillsMsg,
  toggleSkill,
  skillsOpenFolder,
}: SkillsSettingsTabProps) {
  return (
              <section className="settings-card" id="settings-skills">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <FileTextIcon size={16} />
                    </span>
                    <span>Skills — project playbooks</span>
                  </div>
                  <button
                    type="button"
                    className="btn btn--ghost btn--sm"
                    title="Open the workspace .skills folder"
                    onClick={() => void skillsOpenFolder()}
                  >
                    Open .skills folder
                  </button>
                </div>
                <p className="settings-card-desc">
                  Skills are markdown playbooks the agent can load on demand
                  (<span className="mono">.skills/&lt;name&gt;/SKILL.md</span> with{" "}
                  <span className="mono">name</span> /{" "}
                  <span className="mono">description</span> frontmatter). Disabled skills
                  leave the model's index and cannot be loaded; usage counts come from the
                  audit trail.
                </p>
                {skillsMsg && (
                  <p
                    className={skillsMsg.kind === "ok" ? "text-ok settings-feedback" : "text-error settings-feedback"}
                    role={skillsMsg.kind === "ok" ? "status" : "alert"}
                  >
                    {skillsMsg.msg}
                  </p>
                )}
                {skillsItems.length === 0 ? (
                  <p className="settings-note text-muted">
                    No skills discovered yet — create{" "}
                    <span className="mono">.skills/&lt;name&gt;/SKILL.md</span> in this
                    workspace or any project folder, then reopen Settings.
                  </p>
                ) : (
                  <div className="settings-rows">
                    {skillsItems.map((sk) => (
                      <div className="settings-row" key={sk.name + sk.source}>
                        <div className="settings-row-text">
                          <div className="settings-row-title">
                            {sk.name}{" "}
                            <span className="pill">{sk.source}</span>
                            {sk.loadCount > 0 && (
                              <span className="pill mono">loaded ×{sk.loadCount}</span>
                            )}
                          </div>
                          <div className="settings-row-desc">
                            {sk.description || "No description."}
                          </div>
                        </div>
                        <div className="settings-row-control">
                          <button
                            type="button"
                            className="btn btn--ghost btn--sm"
                            title="Reveal this skill's folder"
                            onClick={() => void skillsOpenFolder(sk.path)}
                          >
                            Reveal
                          </button>
                          <div className="settings-switch-group">
                            <span
                              className={`settings-switch-state ${sk.enabled ? "is-on" : "is-off"}`}
                            >
                              {sk.enabled ? "On" : "Off"}
                            </span>
                            <button
                              type="button"
                              role="switch"
                              aria-checked={sk.enabled}
                              className="settings-switch"
                              aria-label={`Toggle skill ${sk.name}`}
                              disabled={skillsBusy === sk.name}
                              onClick={() => void toggleSkill(sk.name, !sk.enabled)}
                            >
                              <span className="settings-switch-track">
                                <span className="settings-switch-thumb" />
                              </span>
                            </button>
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </section>
  );
}
