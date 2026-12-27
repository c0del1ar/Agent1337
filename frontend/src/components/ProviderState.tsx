import type { ProviderInfo } from "../lib/wails";
import { connectionStatus } from "../lib/providerStatus";
import "./providerState.css";

export function ProviderState({ info, active }: { info?: ProviderInfo | null; active?: boolean }) {
  const state = connectionStatus(info, active);
  return (
    <span className="route-state" data-tone={state.tone} title={state.detail}>
      {state.label}
    </span>
  );
}
