import { DynamicListField } from "../../DynamicFieldList";
import type { SettingsMessage } from "../types";

export interface ShellSecurityTabProps {
  nativeBypass: boolean;
  onToggleNativeBypass: () => void;
  computerEnabled: boolean;
  computerMsg: SettingsMessage | null;
  toggleComputerControl: () => Promise<void>;
}

export function ShellSecurityTab({
  nativeBypass,
  onToggleNativeBypass,
  computerEnabled,
  computerMsg,
  toggleComputerControl,
}: ShellSecurityTabProps) {
  return (
              <section className="settings-section" id="settings-shell">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span>Shell Execution &amp; Native-First Guard</span>
                  </div>
                </div>

                <div className="settings-row">
                  <div className="settings-row-text">
                    <div className="settings-row-title">Native-first guard</div>
                    <div className="settings-row-desc">
                      Inspects shell commands and redirects them to specialized native tools (e.g.{" "}
                      <span className="mono">nmap</span> → <span className="mono">port_scan</span>)
                      so their evidence is captured in reports and ATT&amp;CK matrices. Pipeline and
                      compound shell commands are always allowed.
                    </div>
                  </div>
                  <div className="settings-switch-group">
                    <span
                      className={`settings-switch-state ${nativeBypass ? "is-off" : "is-on"}`}
                    >
                      {nativeBypass ? "Off" : "On"}
                    </span>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={!nativeBypass}
                      className="settings-switch"
                      onClick={onToggleNativeBypass}
                      aria-label="Native-first guard"
                    >
                      <span className="settings-switch-track">
                        <span className="settings-switch-thumb" />
                      </span>
                    </button>
                  </div>
                </div>
                <p className="text-muted settings-note">
                  Disabling native-first is logged in the audit trail.
                </p>

                <div className="settings-sublabel">Computer Control (opt-in)</div>
                <div className="settings-row">
                  <div className="settings-row-text">
                    <div className="settings-row-title">Allow computer control</div>
                    <div className="settings-row-desc">
                      Enables computer-control tools (screen capture, mouse, keyboard, window list)
                      so the agent can drive this computer when asked. Disabled by default. Actions
                      are high risk and require approval unless the conversation runs in{" "}
                      <strong>Full Access</strong> mode; every action is audited.
                    </div>
                  </div>
                  <div className="settings-switch-group">
                    <span className={`settings-switch-state ${computerEnabled ? "is-on" : "is-off"}`}>
                      {computerEnabled ? "On" : "Off"}
                    </span>
                    <button
                      type="button"
                      role="switch"
                      aria-checked={computerEnabled}
                      className="settings-switch"
                      aria-label="Allow computer control"
                      onClick={() => void toggleComputerControl()}
                    >
                      <span className="settings-switch-track">
                        <span className="settings-switch-thumb" />
                      </span>
                    </button>
                  </div>
                </div>
                {computerMsg && (
                  <p
                    className={computerMsg.kind === "ok" ? "text-ok" : "text-error"}
                    role={computerMsg.kind === "ok" ? "status" : "alert"}
                    aria-live="polite"
                  >
                    {computerMsg.msg}
                  </p>
                )}
                <details className="settings-help">
                  <summary>Requirements &amp; safety details</summary>
                  <p>
                    Linux needs xdotool + wtype (plus grim/import/scrot for screenshots and
                    wmctrl/ydotool for windows/pointer depending on session type). Windows uses
                    PowerShell and built-in keyboard/mouse APIs. Full Access mode skips approval
                    prompts — enable computer control only when you intend unattended control. Every
                    call is recorded in the local audit log.
                  </p>
                </details>

              </section>
  );
}

interface AccessPoliciesProps {
  denyList: string[];
  setDenyList: (next: string[]) => void;
  denyMsg: SettingsMessage | null;
  savingDeny: boolean;
  saveDenyList: () => Promise<void>;
  pathDenyList: string[];
  setPathDenyList: (next: string[]) => void;
  pathDenyMsg: SettingsMessage | null;
  savingPathDeny: boolean;
  savePathDenyList: () => Promise<void>;
}

export function AccessPolicies({
  denyList,
  setDenyList,
  denyMsg,
  savingDeny,
  saveDenyList,
  pathDenyList,
  setPathDenyList,
  pathDenyMsg,
  savingPathDeny,
  savePathDenyList,
}: AccessPoliciesProps) {
  return (
              <section className="settings-section">
                <h2 className="settings-card-title">Access policies</h2>
                <div className="settings-sublabel">Tool Deny List</div>
                <p className="text-muted settings-note">
                  One regex pattern per row. Tools matching these patterns are never offered to the
                  agent and are rejected even if called directly (audited as{" "}
                  <span className="mono">policy.deny</span>). MCP tools are formatted as{" "}
                  <span className="mono">mcp_&lt;server&gt;__&lt;tool&gt;</span>.
                </p>
                <DynamicListField
                  value={denyList}
                  onChange={setDenyList}
                  placeholder="http_.* / mcp_untrusted__.*"
                  mono
                  addLabel="Add pattern"
                  ariaLabel="Tool deny list patterns"
                />
                <div className="settings-actions">
                  <button
                    type="button"
                    className="btn btn--primary"
                    onClick={saveDenyList}
                    disabled={savingDeny}
                  >
                    {savingDeny ? "Saving…" : "Save deny list"}
                  </button>
                  {denyMsg && (
                    <span className={denyMsg.kind === "ok" ? "text-ok" : "text-error"}>
                      {denyMsg.msg}
                    </span>
                  )}
                </div>

                <div className="settings-sublabel">Protected Paths (file-tool deny list)</div>
                <p className="text-muted settings-note">
                  One path prefix per row (<span className="mono">~</span> = home). File tools — read,
                  write, edit, grep, and shell working-directory — can never resolve a path under
                  these prefixes, in every autonomy mode including Full Access (audited as{" "}
                  <span className="mono">rejected</span>). Note: a shell command's own text is not
                  constrained by this list.
                </p>
                <DynamicListField
                  value={pathDenyList}
                  onChange={setPathDenyList}
                  placeholder="~/.ssh"
                  mono
                  addLabel="Add protected path"
                  ariaLabel="Protected path prefixes"
                />
                <div className="settings-actions">
                  <button
                    type="button"
                    className="btn btn--primary"
                    onClick={savePathDenyList}
                    disabled={savingPathDeny}
                  >
                    {savingPathDeny ? "Saving…" : "Save protected paths"}
                  </button>
                  {pathDenyMsg && (
                    <span className={pathDenyMsg.kind === "ok" ? "text-ok" : "text-error"}>
                      {pathDenyMsg.msg}
                    </span>
                  )}
                </div>
              </section>
  );
}
