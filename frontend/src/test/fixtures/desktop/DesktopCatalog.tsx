import { useState } from "react";
import { ProviderState } from "../../../components/ProviderState";
import { ModelFlyout } from "../../../components/composer/ModelFlyout";
import { CreateProjectModal } from "../../../components/CreateProjectModal";
import { useProviderStore } from "../../../stores/providerStore";

const scenarios = ["Ready", "Pending", "Empty", "Error", "Disabled"] as const;
type Scenario = typeof scenarios[number];
const sample = {
  baseUrl: "https://example.test/v1", model: "atlas", hasKey: true,
  models: ["atlas", "example/long-model-identifier-for-wrapping/experimental-release-2027-01"],
  reasoningEfforts: ["low", "medium", "high"],
};

export function selectFixture(scenario: Scenario) {
  useProviderStore.setState({
    identityStatus: "ready",
    info: scenario === "Empty" ? { ...sample, model: "", hasKey: false, models: [] } : sample,
    modelsLoading: scenario === "Pending",
    identityError: scenario === "Error" ? "Offline" : null,
    loadModels: async () => sample.models,
    setModel: async model => {
      const info = { ...sample, model };
      useProviderStore.setState({ info });
      return info;
    },
  });
}

export function DesktopCatalog() {
  const [scenario, setScenario] = useState<Scenario>("Ready");
  const [width, setWidth] = useState("640px");
  const [open, setOpen] = useState(false);
  return (
    <main className="catalog">
      <h1>Desktop component catalog</h1>
      <header>
        <label>Theme <select onChange={e => document.documentElement.dataset.theme = e.target.value}>
          <option value="dark">Phantom Void</option>
          <option value="light">Moonlit Lilac</option>
        </select></label>
        <label>Text <select onChange={e => document.documentElement.style.setProperty("--font-scale", e.target.value)}>
          <option value="1">100%</option><option value="1.25">125%</option>
        </select></label>
        <label>Tile <select value={width} onChange={e => setWidth(e.target.value)}>
          <option>640px</option><option>360px</option>
        </select></label>
        <label>Picker <select value={scenario} onChange={e => {
          const next = e.target.value as Scenario;
          selectFixture(next);
          setScenario(next);
        }}>{scenarios.map(label => <option key={label}>{label}</option>)}</select></label>
      </header>
      <section aria-label="Connection states">
        <ProviderState />
        {["endpoint_verified", "active_unverified", "connection_failed"].map(verification =>
          <ProviderState key={verification} info={{ ...sample, verification }} />)}
      </section>
      <div>
        <button className="btn btn--secondary" onClick={() => setOpen(true)}>Open project dialog</button>
        <CreateProjectModal open={open} onClose={() => setOpen(false)} onCreated={() => setOpen(false)} />
      </div>
      <div className="sample" style={{ width }}>
        <div className="composer"><div className="composer-bar"><div className="composer-controls">
          <div className="composer-controls-right">
            <ModelFlyout key={scenario} disabled={scenario === "Disabled"} />
          </div>
        </div></div></div>
      </div>
    </main>
  );
}
