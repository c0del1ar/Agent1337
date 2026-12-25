import { ShieldIcon } from "../../icons";

export interface PrivacySettingsTabProps {
  exportMsg: string | null;
  onExportAudit: () => Promise<void>;
}

export function PrivacySettingsTab({
  exportMsg,
  onExportAudit,
}: PrivacySettingsTabProps) {
  return (
              <section className="settings-card" id="settings-privacy">
                <div className="settings-card-head">
                  <div className="settings-card-title" role="heading" aria-level={2}>
                    <span className="settings-card-icon">
                      <ShieldIcon size={16} />
                    </span>
                    <span>Privacy, Local Storage &amp; Database Health</span>
                  </div>
                </div>

                <div className="settings-sublabel">Audit Trail Export</div>
                <p className="text-muted settings-note">
                  Full local audit log is persisted in <span className="mono">workspace/audit/</span>. You can export the audit trail as a single JSONL file for compliance reviews.
                </p>
                <div className="settings-actions">
                  <button
                    type="button"
                    className="btn btn--ghost"
                    onClick={() => void onExportAudit()}
                  >
                    Export audit log (JSONL)
                  </button>
                  {exportMsg && <span className="text-ok settings-note">{exportMsg}</span>}
                </div>

                <div className="settings-sublabel">Security &amp; Privacy Guarantees</div>
                <div className="privacy-guarantees-list">
                  <div className="privacy-item">
                    <span className="privacy-bullet">✓</span>
                    <div>
                      <strong>Zero Cloud Telemetry:</strong> No telemetry, analytics, or behavioral data is tracked or sent to third-party endpoints.
                    </div>
                  </div>
                  <div className="privacy-item">
                    <span className="privacy-bullet">✓</span>
                    <div>
                      <strong>Strict Scope Containment:</strong> Security tools execute locally within allowed IP/host boundaries. Absolute paths and environment variables are filtered from tool summaries.
                    </div>
                  </div>
                  <div className="privacy-item">
                    <span className="privacy-bullet">✓</span>
                    <div>
                      <strong>Automated History Compaction:</strong> Large conversation transcripts are automatically compacted into structured SQLite summaries to preserve your LLM token budget.
                    </div>
                  </div>
                </div>
              </section>
  );
}
