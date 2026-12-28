import { DynamicListField } from "../../DynamicFieldList";
import { PreferenceRow } from "../PreferenceRow";
import type { PolicyList } from "../hooks/useSecuritySettings";
import type { SettingsMessage } from "../types";

interface ShellSecurityTabProps {
  nativeBypass: boolean;
  onToggleNativeBypass: () => void;
  computerEnabled: boolean;
  computerMsg: SettingsMessage | null;
  toggleComputerControl: () => Promise<void>;
  disabled: boolean;
}

export function ShellSecurityTab({
  nativeBypass,
  onToggleNativeBypass,
  computerEnabled,
  computerMsg,
  toggleComputerControl,
  disabled,
}: ShellSecurityTabProps) {
  return (
    <>
      <section className="settings-section" id="settings-shell">
        <h2>Shell execution</h2>
        <PreferenceRow title="Native-first guard" checked={!nativeBypass} onToggle={onToggleNativeBypass}>
          Prefer dedicated tools for supported shell commands to capture structured evidence. Disabling this
          guard is audited.
        </PreferenceRow>
      </section>
      <section className="settings-section">
        <h2>Computer control</h2>
        <PreferenceRow
          title="Allow computer control"
          checked={computerEnabled}
          onToggle={toggleComputerControl}
          disabled={disabled}
        >
          Allow screen capture, window inspection, mouse and keyboard control. These high-risk actions are
          audited and require approval except in Full Access mode.
        </PreferenceRow>
        {computerMsg && (
          <p
            className={computerMsg.kind === "ok" ? "text-ok" : "text-error"}
            role={computerMsg.kind === "ok" ? "status" : "alert"}
          >
            {computerMsg.msg}
          </p>
        )}
        <details className="settings-help">
          <summary>Requirements and safety</summary>
          <p>
            Linux support depends on the desktop session and installed tools such as xdotool and wtype.
            Windows uses PowerShell and native input APIs. Full Access skips approval prompts. Enable it only
            if you intend unattended control.
          </p>
        </details>
      </section>
    </>
  );
}

export function PolicyEditor({ policy, paths = false }: { policy: PolicyList; paths?: boolean }) {
  const title = paths ? "Protected paths" : "Tool deny list";
  const { state, message } = policy;
  return (
    <section className="settings-section">
      <h2>{title}</h2>
      <p className="settings-note">
        {paths
          ? "File tools and shell working directories cannot access these path prefixes, even in Full Access. Use ~ for home. This policy does not inspect paths in shell command text."
          : "Enter one Go regular expression per row. Matching tools are hidden from the agent and blocked on direct calls. MCP names use mcp_<server>__<tool>."}
      </p>
      {state === "loading" ? (
        <p role="status">Loading {title.toLowerCase()}…</p>
      ) : state === "failed" ? (
        <p role="alert">
          Could not load {title.toLowerCase()}.{" "}
          <button className="btn btn--ghost" onClick={() => policy.load()}>
            Retry
          </button>
        </p>
      ) : (
        <fieldset className="policy-fields" disabled={state === "saving"} aria-label={title}>
          <DynamicListField
            value={policy.items}
            onChange={policy.change}
            placeholder={paths ? "~/.ssh" : "http_.*"}
            mono
            addLabel={paths ? "Add protected path" : "Add pattern"}
            ariaLabel={paths ? "Protected path prefixes" : "Tool deny list patterns"}
          />
          <div className="settings-actions">
            <button className="btn btn--primary" onClick={policy.save}>
              {state === "saving" ? "Saving…" : paths ? "Save protected paths" : "Save deny list"}
            </button>
            {message && (
              <span
                role={message.kind === "error" ? "alert" : "status"}
                className={message.kind === "error" ? "text-error" : "text-ok"}
              >
                {message.msg}
              </span>
            )}
          </div>
        </fieldset>
      )}
    </section>
  );
}
