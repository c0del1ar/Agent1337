import { useState } from "react";
import type { ProviderSettingsController } from "./hooks/useProviderSettings";

export function ModelChoices({ provider: p }: { provider: ProviderSettingsController }) {
  const [filter, setFilter] = useState("");
  const { discovery, discover, providerDraft, setProviderDraft, info } = p;
  const custom = p.providerView.kind === "custom";
  const selected = custom ? providerDraft.model : info?.model;
  const offered = discovery?.models ?? [];
  const visible = offered.filter((id) => id.toLowerCase().includes(filter.trim().toLowerCase()));
  return (
    <section className="runtime-models" id="runtime-models" tabIndex={-1}>
      <div className="runtime-actions">
        <strong>Model</strong>
        <code>{selected || "No model selected"}</code>
        <button
          className="btn btn--ghost"
          disabled={p.busy || p.draftStale || (!custom && !!p.apiKey)}
          onClick={discover}
        >
          {discovery?.loading ? "Discovering…" : discovery ? "Retry discovery" : "Discover models"}
        </button>
      </div>
      {discovery?.loading && <p role="status">Checking the endpoint for models…</p>}
      {discovery?.error && (
        <p role="alert" className="text-error">
          {discovery.error}
        </p>
      )}
      {offered.length > 0 && (
        <>
          <p role="status">
            Endpoint reachable · {offered.length} models · {discovery?.ms} ms
          </p>
          {selected && !offered.includes(selected) && (
            <p role="alert" className="text-warn">
              Model unavailable. Choose a model offered by this endpoint.
            </p>
          )}
          <input
            type="search"
            className="input"
            aria-label="Search models"
            placeholder="Search models"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
          <div className="model-options" role="radiogroup" aria-label="Available models">
            {visible.map((id) => (
              <label key={id}>
                <input
                  type="radio"
                  name="runtime-model"
                  value={id}
                  disabled={p.busy || p.draftStale || (!custom && !!p.apiKey)}
                  checked={selected === id}
                  onChange={() =>
                    custom ? setProviderDraft({ ...providerDraft, model: id }) : void p.selectManagedModel(id)
                  }
                />
                <code>{id}</code>
              </label>
            ))}
          </div>
          {!visible.length && <p role="status">No matching models. Clear the search to see all models.</p>}
          {!custom && (
            <p className="settings-note">Selecting a model saves it for new turns across conversations.</p>
          )}
        </>
      )}
    </section>
  );
}
