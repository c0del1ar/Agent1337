import { useState } from "react";

export interface OnboardingModalProps {
  open: boolean;
  onAccept: () => Promise<void>;
}

/**
 * Onboarding gate (PLAN/07 §9): acknowledgment legal sebelum aplikasi
 * dipakai. Scope tetap deny-by-default terpisah — ini lapisan legal.
 */
export function OnboardingModal({ open, onAccept }: OnboardingModalProps) {
  const [busy, setBusy] = useState(false);
  const [checked, setChecked] = useState(false);

  if (!open) return null;

  const accept = async () => {
    setBusy(true);
    try {
      await onAccept();
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="drawer-overlay" style={{ alignItems: "center" }}>
      <div className="settings-modal" role="dialog" aria-label="Before you start">
        <div className="drawer-head">
          <span className="drawer-name">Before you start</span>
        </div>
        <div className="drawer-body">
          <div className="drawer-section">
            <p>
              Agent1337 runs network scanning tools <strong>locally</strong> on this
              machine. Nothing is scanned until you define a scope, and the scope is
              enforced in code — but you remain responsible for how you use it.
            </p>
            <ul className="onboard-list">
              <li>
                Use this software <strong>only on networks and systems you own or have
                explicit written authorization to test.</strong>
              </li>
              <li>
                Scanning systems without authorization may be illegal in your
                jurisdiction.
              </li>
              <li>
                Chat text and tool summaries are sent to the AI provider you configure;
                raw scan output, attachment contents and API keys are not.
              </li>
              <li>No telemetry is collected. Audit logs stay on this machine.</li>
            </ul>
            <label className="check">
              <input
                type="checkbox"
                checked={checked}
                onChange={(e) => setChecked(e.target.checked)}
              />
              I understand and I am authorized to test the networks I will scan
            </label>
            <div className="settings-actions" style={{ marginTop: 12 }}>
              <button className="btn btn--primary" onClick={accept} disabled={!checked || busy}>
                {busy ? "Saving…" : "Agree and continue"}
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
