import { GaugeIcon, SlidersIcon } from "../../icons";

export interface PerformanceSettingsTabProps {
  smartAgent: boolean;
  onToggleSmartAgent: () => void;
}

export function PerformanceSettingsTab({
  smartAgent,
  onToggleSmartAgent,
}: PerformanceSettingsTabProps) {
  return (
    <>
                <section className="settings-card" id="settings-performance">
                  <div className="settings-card-head">
                    <div className="settings-card-title" role="heading" aria-level={2}>
                      <span className="settings-card-icon">
                        <GaugeIcon size={16} />
                      </span>
                      <span>Resource Usage</span>
                    </div>
                    {smartAgent && (
                      <span className="pill pill--ok mono settings-card-pill">Active</span>
                    )}
                  </div>
                  <p className="settings-card-desc">
                    Scanning is network-bound, so most of the load this app creates is
                    concurrency: parallel tool calls, parallel workers, and a stream of
                    UI updates. Smart Agent lowers all three so the rest of your machine
                    stays responsive. Results are identical — they just arrive a little
                    more gradually.
                  </p>

                  <div className="settings-row">
                    <div className="settings-row-text">
                      <div className="settings-row-title">Smart Agent</div>
                      <div className="settings-row-desc">
                        Caps per-tool concurrency at 2 (instead of up to 50 for{" "}
                        <span className="mono">web_fuzz</span>), runs at most 2 tool calls at
                        once, limits multi-agent to 3 live workers, and throttles UI stream
                        updates to about 8 per second. Turn it on when you are working
                        alongside a scan, on battery, or on a low-core machine.
                      </div>
                    </div>
                    <div className="settings-switch-group">
                      <span className={`settings-switch-state ${smartAgent ? "is-on" : "is-off"}`}>
                        {smartAgent ? "On" : "Off"}
                      </span>
                      <button
                        type="button"
                        role="switch"
                        aria-checked={smartAgent}
                        className="settings-switch"
                        onClick={onToggleSmartAgent}
                        aria-label="Smart Agent resource saving"
                      >
                        <span className="settings-switch-track">
                          <span className="settings-switch-thumb" />
                        </span>
                      </button>
                    </div>
                  </div>
                </section>

                <section className="settings-card" id="settings-performance-detail">
                  <div className="settings-card-head">
                    <div className="settings-card-title" role="heading" aria-level={2}>
                      <span className="settings-card-icon">
                        <SlidersIcon size={16} />
                      </span>
                      <span>What changes</span>
                    </div>
                  </div>
                  <div className="settings-sublabel">Active budget</div>
                  <div className="settings-kv-list">
                    <div className="settings-kv">
                      <span className="settings-kv-key">Per-tool concurrency</span>
                      <span className="settings-kv-val mono">
                        {smartAgent ? "2" : "tool default (up to 50)"}
                      </span>
                    </div>
                    <div className="settings-kv">
                      <span className="settings-kv-key">Parallel tool calls</span>
                      <span className="settings-kv-val mono">{smartAgent ? "2" : "4"}</span>
                    </div>
                    <div className="settings-kv">
                      <span className="settings-kv-key">Live agents</span>
                      <span className="settings-kv-val mono">{smartAgent ? "3" : "10"}</span>
                    </div>
                    <div className="settings-kv">
                      <span className="settings-kv-key">Stream update rate</span>
                      <span className="settings-kv-val mono">
                        {smartAgent ? "~8 / s" : "~20 / s"}
                      </span>
                    </div>
                    <div className="settings-kv">
                      <span className="settings-kv-key">Task event flush</span>
                      <span className="settings-kv-val mono">
                        {smartAgent ? "500 ms" : "200 ms"}
                      </span>
                    </div>
                  </div>
                  <p className="settings-card-desc settings-card-desc--tight">
                    Changes apply to the next turn; a scan already running keeps its current
                    workers. Tool calls you ask for directly from the tool panel use the same
                    limit.
                  </p>
                </section>
    </>
  );
}
