import { useEffect, useMemo, useRef, useState } from "react";
import { customProviderModels, type ProviderActivationResult } from "../../../lib/wails";
import { discoveryFailure, providerErrorText } from "../../../lib/providerErrors";
import { useProviderStore } from "../../../stores/providerStore";
import type { SettingsMessage } from "../types";

export type ProviderView = { kind: "builtin" } | { kind: "custom"; id: string } | { kind: "add" };

export interface ProviderDraft {
  name: string;
  baseUrl: string;
  apiKey: string;
  model: string;
}

interface PendingConfirmation {
  id: string;
  name: string;
  model: string;
  token: string;
  error?: string;
  origin: "custom" | "preset";
}

function errText(err: unknown): string {
  return String(err instanceof Error ? err.message : err).replace(/^Error:\s*/, "");
}

export function normalizeEndpointForUi(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return "";
  try {
    const u = new URL(trimmed);
    const protocol = u.protocol.toLowerCase();
    const scheme = protocol === "https:" || protocol === "http:" ? protocol : `${protocol}`;
    const port = u.port;
    const pathname = u.pathname.replace(/\/+$/, "");
    return `${scheme}//${u.hostname.toLowerCase()}${port ? `:${port}` : ""}${pathname}`;
  } catch {
    return trimmed.replace(/\/+$/, "");
  }
}

function activationMessage(res: ProviderActivationResult): string {
  const base = `Active — ${res.provider.name} (model: ${res.model || "?"})`;
  return res.verification === "active_unverified" ? `${base} · endpoint not verified` : base;
}

export function useProviderSettings() {
  // Shared authoritative provider state (P0.4). Raw keys never live here.
  const info = useProviderStore((s) => s.info);
  const account = useProviderStore((s) => s.account);
  const balanceMsg = useProviderStore((s) => s.balanceMsg);
  const customs = useProviderStore((s) => s.customs);
  const customActive = useProviderStore((s) => s.customActive);
  const presets = useProviderStore((s) => s.presets);
  const identityStatus = useProviderStore((s) => s.identityStatus);
  const identityLoading = useProviderStore((s) => s.identityLoading);
  const identityError = useProviderStore((s) => s.identityError);
  const catalogStatus = useProviderStore((s) => s.catalogStatus);
  const catalogLoaded = useProviderStore((s) => s.catalogLoaded);
  const catalogLoading = useProviderStore((s) => s.catalogLoading);
  const catalogError = useProviderStore((s) => s.catalogError);
  const catalogRevision = useProviderStore((s) => s.catalogRevision);
  const catalogIssues = useProviderStore((s) => s.catalogIssues);
  const catalogActiveError = useProviderStore((s) => s.catalogActiveError);
  const presetsLoading = useProviderStore((s) => s.presetsLoading);
  const presetsError = useProviderStore((s) => s.presetsError);
  const balanceLoading = useProviderStore((s) => s.balanceLoading);
  const storeMutating = useProviderStore((s) => s.mutating);

  // Local form drafts and per-action UI feedback.
  const [editing, setEditing] = useState(false);
  const [discovery, setDiscovery] = useState<{
    loading?: boolean;
    models?: string[];
    error?: string;
    ms?: number;
  } | null>(null);
  const [apiKey, setApiKey] = useState("");
  const [activating, setActivating] = useState(false);
  const [saved, setSaved] = useState<SettingsMessage | null>(null);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<string | null>(null);
  const [draftRevision, setDraftRevision] = useState("");
  const [providerView, setProviderViewState] = useState<ProviderView>({ kind: "builtin" });
  const [providerDraft, setProviderDraft] = useState<ProviderDraft>({
    name: "",
    baseUrl: "",
    apiKey: "",
    model: "",
  });
  const [showProviderKey, setShowProviderKey] = useState(false);
  const [savingProvider, setSavingProvider] = useState(false);
  const [clearProviderKey, setClearProviderKey] = useState(false);
  const currentDraft = useRef(providerDraft);
  useEffect(() => {
    currentDraft.current = providerDraft;
  }, [providerDraft]);
  const [cpName, setCpName] = useState("");
  const [cpUrl, setCpUrl] = useState("");
  const [cpKey, setCpKey] = useState("");
  const [cpMsg, setCpMsg] = useState<SettingsMessage | null>(null);
  const [cpModel, setCpModel] = useState("");
  const [pickedPreset, setPickedPreset] = useState<(typeof presets)[number] | null>(null);
  const [presetKey, setPresetKey] = useState("");
  const [presetModel, setPresetModel] = useState("");
  const [presetBusy, setPresetBusy] = useState(false);
  const [cpBusy, setCpBusy] = useState("");
  const [pendingConfirmation, setPendingConfirmation] = useState<PendingConfirmation | null>(null);
  const [pendingViewChange, setPendingViewChange] = useState<ProviderView | null>(null);
  const actionRef = useRef(false);

  const selectedCustom = useMemo(
    () => (providerView.kind === "custom" ? customs.find((c) => c.id === providerView.id) : undefined),
    [providerView, customs],
  );

  const endpointChanged = Boolean(
    selectedCustom &&
      normalizeEndpointForUi(selectedCustom.baseUrl) !== normalizeEndpointForUi(providerDraft.baseUrl),
  );
  const hasStoredCustomKey = Boolean(selectedCustom?.apiKey);
  const activeCustomSelected = Boolean(
    selectedCustom && customActive !== "" && customActive === selectedCustom.id,
  );
  const activeModelError =
    activeCustomSelected && !providerDraft.model.trim()
      ? "Model is required for the active custom provider — enter a model name, or deactivate/remove it."
      : null;
  const needsEndpointKeyDecision =
    endpointChanged && hasStoredCustomKey && !providerDraft.apiKey.trim() && !clearProviderKey;

  const draftStale = providerView.kind === "custom" && (!selectedCustom || draftRevision !== catalogRevision);

  const isDirty = useMemo(() => {
    if (providerView.kind === "builtin") return apiKey.trim().length > 0;
    if (providerView.kind === "custom") {
      if (!selectedCustom) return true;
      return (
        providerDraft.name.trim() !== (selectedCustom.name ?? "") ||
        normalizeEndpointForUi(providerDraft.baseUrl) !==
          normalizeEndpointForUi(selectedCustom.baseUrl ?? "") ||
        providerDraft.model.trim() !== (selectedCustom.model ?? "") ||
        providerDraft.apiKey.trim().length > 0 ||
        clearProviderKey
      );
    }
    return Boolean(
      cpName.trim() ||
        cpUrl.trim() ||
        cpKey.trim() ||
        cpModel.trim() ||
        pickedPreset ||
        presetKey.trim() ||
        presetModel.trim(),
    );
  }, [
    providerView,
    apiKey,
    selectedCustom,
    providerDraft,
    clearProviderKey,
    cpName,
    cpUrl,
    cpKey,
    cpModel,
    pickedPreset,
    presetKey,
    presetModel,
  ]);

  const clearCustomForm = () => {
    setCpName("");
    setCpUrl("");
    setCpKey("");
    setCpModel("");
    setPickedPreset(null);
    setPresetKey("");
    setPresetModel("");
    setPendingConfirmation(null);
  };

  const resetCustomDraft = () => {
    setProviderDraft({ name: "", baseUrl: "", apiKey: "", model: "" });
    setShowProviderKey(false);
    setClearProviderKey(false);
  };

  const discardDraft = () => {
    if (providerView.kind === "builtin") {
      setApiKey("");
    } else if (providerView.kind === "custom") {
      resetCustomDraft();
      setCpMsg(null);
    } else {
      clearCustomForm();
      setCpMsg(null);
    }
    setSaved(null);
    setTestResult(null);
  };

  const applyProviderView = (next: ProviderView) => {
    setEditing(false);
    setDiscovery(null);
    setProviderViewState(next);
    setPendingViewChange(null);
    setPendingConfirmation(null);
    // Clear feedback from the previous pane so a message never appears in
    // the wrong provider detail.
    setSaved(null);
    setCpMsg(null);
    setTestResult(null);
    if (next.kind === "builtin") {
      resetCustomDraft();
    } else if (next.kind === "custom") {
      setDraftRevision(catalogRevision);
      const c = customs.find((x) => x.id === next.id);
      setProviderDraft({
        name: c?.name ?? "",
        baseUrl: c?.baseUrl ?? "",
        // Never prefill stored credential: blank preserves same-endpoint key,
        // or accepts a replacement. Masked values are never sent back as keys.
        apiKey: "",
        model: c?.model ?? "",
      });
      setShowProviderKey(false);
      setClearProviderKey(false);
    }
  };

  const requestViewChange = (next: ProviderView) => {
    const same =
      providerView.kind === next.kind &&
      (next.kind !== "custom" || (providerView.kind === "custom" && providerView.id === next.id));
    if (same) return;
    if (isDirty) {
      setPendingViewChange(next);
      return;
    }
    applyProviderView(next);
  };

  const confirmViewChange = () => {
    if (!pendingViewChange) return;
    if (pendingViewChange.kind === "add") {
      discardDraft();
      beginAddProvider();
      return;
    }
    discardDraft();
    applyProviderView(pendingViewChange);
  };

  const cancelViewChange = () => setPendingViewChange(null);

  // Existing SettingsPage calls these lifecycle hooks on open; store sequence
  // guards make unmounted/stale responses harmless.
  const loadIdentity = (_alive?: () => boolean) => {
    void useProviderStore.getState().loadIdentity();
  };

  const loadCatalog = (_alive?: () => boolean) => {
    void useProviderStore.getState().loadCatalog();
  };

  const refreshBalance = async () => {
    setSaved(null);
    await useProviderStore.getState().refreshBalance();
  };

  const beginAddProvider = () => {
    setDiscovery(null);
    setPendingConfirmation(null);
    // Reset every add-provider field, including quick-add preset state.
    clearCustomForm();
    setCpMsg(null);
    setSaved(null);
    setTestResult(null);
    setPendingViewChange(null);
    setProviderViewState({ kind: "add" });
  };

  const startAddProvider = () => {
    if (providerView.kind === "add" && isDirty) {
      setPendingViewChange({ kind: "add" });
      return;
    }
    if (providerView.kind !== "add" && isDirty) {
      setPendingViewChange({ kind: "add" });
      return;
    }
    beginAddProvider();
  };

  // A route switch changes the catalog revision. Advance a pristine form
  // only when it still represents the saved fields. Never rebase typed keys.
  const refreshCleanDraft = () => {
    if (providerView.kind !== "custom" || isDirty || draftStale || currentDraft.current !== providerDraft)
      return;
    const latest = useProviderStore.getState();
    const saved = latest.customs.find((c) => c.id === providerView.id);
    if (
      latest.catalogStatus !== "ready" ||
      !saved ||
      saved.name !== providerDraft.name ||
      saved.baseUrl !== providerDraft.baseUrl
    )
      return;
    setProviderDraft({ ...providerDraft, model: saved.model ?? "" });
    setDraftRevision(latest.catalogRevision);
  };

  const handleActivationOutcome = (res: ProviderActivationResult, origin: "custom" | "preset") => {
    if (res.outcome === "activated") {
      setPendingConfirmation(null);
      if (origin === "preset") {
        clearCustomForm();
        setCpName("");
        setCpUrl("");
        setCpKey("");
        setCpModel("");
      }
      setCpMsg({ kind: "ok", msg: activationMessage(res) });
      refreshCleanDraft();
      return;
    }
    if (res.outcome === "confirmation_required") {
      setPendingConfirmation({
        id: res.provider.id,
        name: res.provider.name,
        model: res.model,
        token: res.confirmationToken ?? "",
        error: res.error,
        origin,
      });
      setCpMsg({
        kind: "warn",
        msg: `${res.provider.name} needs manual confirmation: ${
          res.error || "endpoint does not support /models discovery"
        }`,
      });
      return;
    }
    setPendingConfirmation(null);
    setCpMsg({
      kind: "error",
      msg: providerErrorText(res.failureKind, res.error),
    });
  };

  const runAction = async (fn: () => Promise<void>) => {
    if (actionRef.current) return;
    actionRef.current = true;
    try {
      await fn();
    } finally {
      actionRef.current = false;
    }
  };

  const busy = Boolean(
    storeMutating || activating || testing || savingProvider || cpBusy || presetBusy || discovery?.loading,
  );
  const discover = async () => {
    if (busy || draftStale || pendingConfirmation) return;
    const start = performance.now();
    const before = useProviderStore.getState();
    setDiscovery({ loading: true });
    try {
      const ids =
        selectedCustom && !activeCustomSelected
          ? await customProviderModels(selectedCustom.id)
          : await before.loadModels();
      const latest = useProviderStore.getState();
      if (
        before.catalogRevision !== latest.catalogRevision ||
        before.customActive !== latest.customActive ||
        before.info?.baseUrl !== latest.info?.baseUrl ||
        before.info?.model !== latest.info?.model ||
        latest.mutating
      ) {
        setDiscovery({ error: "Connection changed. Retry discovery." });
        return;
      }
      const models = [...new Set(ids.filter((id) => id.trim()))];
      setDiscovery(
        models.length
          ? { models, ms: Math.round(performance.now() - start) }
          : { error: "No usable models returned. Check the endpoint and retry discovery." },
      );
    } catch (err) {
      setDiscovery({ error: discoveryFailure(err) });
    }
  };

  const selectManagedModel = async (model: string) => {
    if (busy || info?.custom || !discovery?.models?.includes(model)) return;
    await runAction(async () => {
      setSaved(null);
      try {
        await useProviderStore.getState().setModel(model);
        setSaved({ kind: "ok", msg: "Model saved for new turns." });
        setTestResult(null);
      } catch (err) {
        setSaved({ kind: "error", msg: discoveryFailure(err) });
      }
    });
  };

  const canActivateManaged =
    !busy &&
    apiKey.trim().length > 0 &&
    !activating &&
    !testing &&
    !savingProvider &&
    !presetBusy &&
    cpBusy === "" &&
    !storeMutating;

  const activateManagedFromForm = async () => {
    if (!canActivateManaged || actionRef.current) return;
    await activate();
  };

  const activateCustom = async (id: string) => {
    if (actionRef.current) return;
    await runAction(async () => {
      setCpMsg(null);
      setCpBusy(id);
      try {
        const res = await useProviderStore.getState().activateCustom(id, {});
        handleActivationOutcome(res, "custom");
      } catch (err) {
        setCpMsg({ kind: "error", msg: errText(err) });
      } finally {
        setCpBusy("");
      }
    });
  };

  const confirmManualActivation = async () => {
    if (!pendingConfirmation || actionRef.current) return;
    const pending = pendingConfirmation;
    await runAction(async () => {
      setCpBusy(pending.id);
      setCpMsg(null);
      try {
        const res = await useProviderStore
          .getState()
          .activateCustom(pending.id, { confirmationToken: pending.token });
        handleActivationOutcome(res, pending.origin);
      } catch (err) {
        setCpMsg({ kind: "error", msg: errText(err) });
      } finally {
        setCpBusy("");
      }
    });
  };

  const cancelManualConfirmation = () => {
    setPendingConfirmation(null);
    setCpMsg({ kind: "warn", msg: "Manual activation cancelled — active provider unchanged." });
  };

  const addPresetAndActivate = async () => {
    if (!pickedPreset || presetBusy || actionRef.current) return;
    await runAction(async () => {
      setPresetBusy(true);
      setCpMsg(null);
      setSaved(null);
      try {
        const existing = customs.find(
          (c) =>
            normalizeEndpointForUi(c.baseUrl) === normalizeEndpointForUi(pickedPreset.baseUrl) &&
            c.name === pickedPreset.name,
        );
        let id = existing?.id ?? "";
        if (!id) {
          const view = await useProviderStore.getState().saveCustomProviders(
            [
              ...customs,
              {
                id: "",
                name: pickedPreset.name,
                baseUrl: pickedPreset.baseUrl,
                apiKey: presetKey,
                model: (presetModel.trim() || pickedPreset.defaultModel || "").trim(),
              },
            ],
            { refresh: false, expectedRevision: catalogRevision },
          );
          const added = (view.list ?? []).find(
            (c) =>
              normalizeEndpointForUi(c.baseUrl) === normalizeEndpointForUi(pickedPreset.baseUrl) &&
              c.name === pickedPreset.name,
          );
          id = added?.id ?? "";
        }
        if (!id) throw new Error("provider not saved");
        const res = await useProviderStore.getState().activateCustom(id, {});
        handleActivationOutcome(res, "preset");
      } catch (err) {
        setPendingConfirmation(null);
        setCpMsg({ kind: "error", msg: errText(err) });
      } finally {
        setPresetBusy(false);
      }
    });
  };

  const addCustom = async () => {
    if (actionRef.current) return;
    await runAction(async () => {
      setCpMsg(null);
      setCpBusy("add");
      try {
        await useProviderStore.getState().saveCustomProviders(
          [
            ...customs,
            {
              id: "",
              name: cpName.trim(),
              baseUrl: cpUrl.trim(),
              apiKey: cpKey.trim(),
              model: cpModel.trim(),
            },
          ],
          { expectedRevision: catalogRevision },
        );
        setCpName("");
        setCpUrl("");
        setCpKey("");
        setCpModel("");
        setClearProviderKey(false);
        setCpMsg({ kind: "ok", msg: "Provider saved — activate it below." });
      } catch (err) {
        setCpMsg({ kind: "error", msg: errText(err) });
      } finally {
        setCpBusy("");
      }
    });
  };

  const repairInvalidCatalog = async () => {
    if (actionRef.current) return;
    await runAction(async () => {
      setCpMsg(null);
      setCpBusy("repair");
      try {
        await useProviderStore
          .getState()
          .saveCustomProviders(customs, { dropInvalid: true, expectedRevision: catalogRevision });
        setCpMsg({ kind: "ok", msg: "Provider catalog repaired — invalid entries were removed." });
      } catch (err) {
        setCpMsg({ kind: "error", msg: errText(err) });
      } finally {
        setCpBusy("");
      }
    });
  };

  const openCustom = (id: string) => {
    requestViewChange({ kind: "custom", id });
  };

  const saveProviderDraft = async () => {
    if (providerView.kind !== "custom" || actionRef.current) return;
    if (draftStale) return;
    const id = providerView.id;
    if (needsEndpointKeyDecision) {
      setCpMsg({
        kind: "error",
        msg: "Endpoint changed: the saved API key belongs to the previous endpoint. Enter a new key or explicitly choose to continue without a key.",
      });
      return;
    }
    if (activeModelError) {
      setCpMsg({ kind: "error", msg: activeModelError });
      return;
    }
    await runAction(async () => {
      setSavingProvider(true);
      setCpMsg(null);
      try {
        const explicitClear = clearProviderKey && !providerDraft.apiKey.trim();
        const next = customs.map((c) =>
          c.id === id
            ? {
                ...c,
                name: providerDraft.name.trim(),
                baseUrl: providerDraft.baseUrl.trim(),
                apiKey: explicitClear ? "" : providerDraft.apiKey,
                model: providerDraft.model.trim(),
                clearApiKey: explicitClear || undefined,
              }
            : c,
        );
        const view = await useProviderStore.getState().saveCustomProviders(next, {
          expectedRevision: draftRevision,
        });
        if (currentDraft.current !== providerDraft) return;
        setDraftRevision(view.revision ?? "");
        setDiscovery(null);
        setEditing(false);
        setProviderDraft((d) => ({ ...d, apiKey: "" }));
        setClearProviderKey(false);
        setShowProviderKey(false);
        setCpMsg({ kind: "ok", msg: "Provider saved." });
        const latest = useProviderStore.getState();
        if (
          activeCustomSelected &&
          latest.customActive === id &&
          latest.info?.custom &&
          latest.identityStatus === "ready"
        ) {
          const result = await latest.testProvider().catch(() => null);
          if (!result?.ok)
            setCpMsg({
              kind: "warn",
              msg: "Provider saved. Verification failed. Check the endpoint and model.",
            });
        }
      } catch (err) {
        // Preserve the draft and detail pane on failure; show inline error.
        setCpMsg({ kind: "error", msg: errText(err) });
      } finally {
        setSavingProvider(false);
      }
    });
  };

  const removeCustom = async (id: string) => {
    if (actionRef.current) return;
    await runAction(async () => {
      setCpMsg(null);
      setCpBusy("remove");
      try {
        if (draftStale || draftRevision !== useProviderStore.getState().catalogRevision) {
          throw new Error("Provider catalog changed — review the latest entry before removing it.");
        }
        await useProviderStore.getState().removeCustom(id);
        applyProviderView({ kind: "builtin" });
        setSaved({ kind: "ok", msg: "Provider removed." });
      } catch (err) {
        // Keep the detail view + draft intact so the user can retry.
        setCpMsg({ kind: "error", msg: errText(err) });
      } finally {
        setCpBusy("");
      }
    });
  };

  const deactivateCustom = async () => {
    if (actionRef.current) return;
    await runAction(async () => {
      setCpMsg(null);
      setCpBusy("off");
      try {
        await useProviderStore.getState().deactivateCustom();
        refreshCleanDraft();
        setPendingConfirmation(null);
        setCpMsg({ kind: "ok", msg: "Back to the Agent1337 API." });
      } catch (err) {
        setCpMsg({ kind: "error", msg: errText(err) });
      } finally {
        setCpBusy("");
      }
    });
  };

  const activate = async () => {
    if (actionRef.current || activating) return;
    const trimmed = apiKey.trim();
    if (!trimmed) return;
    await runAction(async () => {
      setActivating(true);
      setSaved(null);
      try {
        const next = await useProviderStore.getState().activateManaged(trimmed);
        setApiKey("");
        setDiscovery(null);
        setTestResult(null);
        setPendingConfirmation(null);
        setSaved({ kind: "ok", msg: `Activated — model: ${next.model || "?"}` });
      } catch (err) {
        // Failed activation leaves the previous route/model untouched.
        setSaved({ kind: "error", msg: errText(err) });
      } finally {
        setActivating(false);
      }
    });
  };

  const test = async () => {
    if (actionRef.current) return;
    await runAction(async () => {
      setTesting(true);
      setTestResult(null);
      try {
        const res = await useProviderStore.getState().testProvider();
        if (!res) return;
        setTestResult(
          res.ok
            ? `Endpoint reachable · ${res.latencyMs} ms`
            : `Failed: ${providerErrorText(res.failureKind, res.error ?? "unknown")}`,
        );
      } catch (err) {
        setTestResult(`Failed: ${errText(err)}`);
      } finally {
        setTesting(false);
      }
    });
  };

  return {
    busy,
    editing,
    setEditing,
    discovery,
    discover,
    selectManagedModel,
    info,
    account,
    balanceMsg,
    balanceLoading,
    identityStatus,
    identityLoading,
    identityError,
    catalogStatus,
    catalogLoaded,
    catalogLoading,
    catalogError,
    catalogRevision,
    catalogIssues,
    catalogActiveError,
    presetsLoading,
    presetsError,
    apiKey,
    setApiKey,
    activating,
    saved,
    testing,
    testResult,
    customs,
    customActive,
    providerView,
    setProviderView: applyProviderView,
    draftStale,
    discardAndReloadDraft: () => applyProviderView(selectedCustom ? providerView : { kind: "builtin" }),
    requestViewChange,
    pendingViewChange,
    confirmViewChange,
    cancelViewChange,
    discardDraft,
    isDirty,
    providerDraft,
    setProviderDraft,
    showProviderKey,
    setShowProviderKey,
    clearProviderKey,
    setClearProviderKey,
    endpointChanged,
    hasStoredCustomKey,
    needsEndpointKeyDecision,
    savingProvider,
    activeCustomSelected,
    activeModelError,
    canActivateManaged,
    activateManagedFromForm,
    repairInvalidCatalog,
    cpName,
    setCpName,
    cpUrl,
    setCpUrl,
    cpKey,
    setCpKey,
    cpMsg,
    presets,
    cpModel,
    setCpModel,
    pickedPreset,
    setPickedPreset,
    presetKey,
    setPresetKey,
    presetModel,
    setPresetModel,
    presetBusy,
    cpBusy,
    pendingConfirmation,
    confirmManualActivation,
    cancelManualConfirmation,
    storeMutating,
    refreshBalance,
    startAddProvider,
    addPresetAndActivate,
    addCustom,
    openCustom,
    saveProviderDraft,
    removeCustom,
    activateCustom,
    deactivateCustom,
    activate,
    test,
    loadIdentity,
    loadCatalog,
  };
}

export type ProviderSettingsController = ReturnType<typeof useProviderSettings>;
