import { PreferenceRow } from "../PreferenceRow";
interface Props {
  smartAgent: boolean;
  onToggleSmartAgent: () => void;
}
export function PerformanceSettingsTab({ smartAgent, onToggleSmartAgent }: Props) {
  return (
    <section className="settings-section" id="settings-performance">
      <h2>Resource budget</h2>
      <PreferenceRow
        title="Smart Agent"
        label="Smart Agent resource saving"
        checked={smartAgent}
        onToggle={onToggleSmartAgent}
      >
        Limit parallel work and reduce UI updates from the next turn. Running tasks keep their current
        workers.
      </PreferenceRow>
      <details className="settings-help">
        <summary>Current resource limits</summary>
        <div className="settings-kv-list">
          {[
            ["Active conversations", smartAgent ? "1" : "2"],
            ["Per-tool concurrency", smartAgent ? "2" : "Tool default"],
            ["Parallel tool calls", smartAgent ? "2" : "4"],
            ["Live agents", smartAgent ? "3" : "10"],
            ["Stream update rate", smartAgent ? "~8 / s" : "~20 / s"],
            ["Task event flush", smartAgent ? "500 ms" : "200 ms"],
          ].map(([key, value]) => (
            <div className="settings-kv" key={key}>
              <span className="settings-kv-key">{key}</span>
              <span className="settings-kv-val mono">{value}</span>
            </div>
          ))}
        </div>
      </details>
    </section>
  );
}
