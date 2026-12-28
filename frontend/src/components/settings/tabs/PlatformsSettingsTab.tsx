import { PlatformSessionsPanel } from "../../PlatformSessionsPanel";
import type { SettingsMessage } from "../types";
import { PreferenceRow } from "../PreferenceRow";

interface Props {
  bugHuntingMode: boolean;
  bugHuntingMsg: SettingsMessage | null;
  toggleBugHuntingMode: () => Promise<void>;
  disabled: boolean;
}

export function PlatformsSettingsTab({
  bugHuntingMode,
  bugHuntingMsg,
  toggleBugHuntingMode,
  disabled,
}: Props) {
  return (
    <>
      <section className="settings-section" id="settings-platforms">
        <h2>Bug Hunting mode</h2>
        <PreferenceRow
          title="Global default"
          label="Toggle Bug Hunting Platform mode globally"
          checked={bugHuntingMode}
          onToggle={toggleBugHuntingMode}
          disabled={disabled}
        >
          Apply scope-aware prompts and checks. Restricted tools require loaded scope. Projects can override
          this default in Scope.
        </PreferenceRow>
        {bugHuntingMsg && (
          <p
            role={bugHuntingMsg.kind === "ok" ? "status" : "alert"}
            className={bugHuntingMsg.kind === "ok" ? "text-ok" : "text-error"}
          >
            {bugHuntingMsg.msg}
          </p>
        )}
      </section>
      <section className="settings-section">
        <h2>Platform sessions</h2>
        <p className="settings-note">
          Sign in directly in the login window. Sessions are stored in the chosen browser profile. Changing
          the browser or headless mode closes open sessions.
        </p>
        <PlatformSessionsPanel />
      </section>
    </>
  );
}
