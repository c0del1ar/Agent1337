import { PlatformSessionsPanel } from "../../PlatformSessionsPanel";
import { GlobeIcon } from "../../icons";
import type { SettingsMessage } from "../types";

export interface PlatformsSettingsTabProps {
  bugHuntingMode: boolean;
  bugHuntingMsg: SettingsMessage | null;
  toggleBugHuntingMode: () => Promise<void>;
}

export function PlatformsSettingsTab({
  bugHuntingMode,
  bugHuntingMsg,
  toggleBugHuntingMode,
}: PlatformsSettingsTabProps) {
  return (
              <section className="settings-card" id="settings-platforms">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <GlobeIcon size={16} />
                    </span>
                    <span>Bug Hunting Platform</span>
                  </div>
                </div>
                <p className="settings-card-desc">
                  An opt-in layer on top of the neutral toolkit. Projects can override the global
                  default in their Scope panel.
                </p>
                <div className="settings-sublabel">Mode</div>
                <div className="settings-row">
                  <div className="settings-row-text">
                    <div className="settings-row-title">Bug Hunting Platform mode (global default)</div>
                    <div className="settings-row-desc">
                      ON: scope-first prompting, automatic scope enforcement when scope is loaded,
                      and restricted exploit tools require loaded scope. OFF (default): neutral
                      toolkit. Projects can override this default.
                    </div>
                  </div>
                  <div className="settings-switch-group">
                    <span className={`settings-switch-state ${bugHuntingMode ? "is-on" : "is-off"}`}>
                      {bugHuntingMode ? "On" : "Off"}
                    </span>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={bugHuntingMode}
                      className="settings-switch"
                      aria-label="Toggle Bug Hunting Platform mode globally"
                      onClick={() => void toggleBugHuntingMode()}
                    >
                      <span className="settings-switch-track">
                        <span className="settings-switch-thumb" />
                      </span>
                    </button>
                  </div>
                </div>
                {bugHuntingMsg && (
                  <p
                    className={bugHuntingMsg.kind === "ok" ? "text-ok" : "text-error"}
                    role={bugHuntingMsg.kind === "ok" ? "status" : "alert"}
                    aria-live="polite"
                  >
                    {bugHuntingMsg.msg}
                  </p>
                )}

                <div className="settings-sublabel">Platform sessions</div>
                <p className="settings-card-desc">
                  Log in once to Bugcrowd / HackerOne; the agent&apos;s browser reuses that session
                  to read engagements and draft reports. Credentials are typed by you in the login
                  window — never by the agent, model, or audit log.
                </p>
                <details className="settings-help">
                  <summary>Browser behavior &amp; approval details</summary>
                  <p>
                    The agent browser is detected from what&apos;s installed (Chromium-family via CDP,
                    Firefox-family via BiDi) and follows your OS default unless you pin one. Clicks
                    and typing by the agent always require your approval unless the conversation
                    runs in Full Access mode. Switching browser or headless mode closes open sessions.
                  </p>
                </details>
                <PlatformSessionsPanel />
              </section>
  );
}
