import { useRef, useState } from "react";
import {
  customProviderActivate,
  customProviderDeactivate,
  customProvidersList,
  customProvidersSave,
  providerActivate,
  providerBalance,
  providerGet,
  providerPresets,
  providerTest,
  requireActivatedProvider,
  type CustomProvider,
  type ProviderAccount,
  type ProviderInfo,
  type ProviderPreset,
} from "../../../lib/wails";
import type { SettingsMessage } from "../types";

export type ProviderView =
  | { kind: "builtin" }
  | { kind: "custom"; id: string }
  | { kind: "add" };

export interface ProviderDraft {
  name: string;
  baseUrl: string;
  apiKey: string;
  model: string;
}

export function useProviderSettings() {
  const [info, setInfo] = useState<ProviderInfo | null>(null);
  const [account, setAccount] = useState<ProviderAccount | null>(null);
  const [balanceMsg, setBalanceMsg] = useState<string | null>(null);
  const [apiKey, setApiKey] = useState("");
  const [activating, setActivating] = useState(false);
  const [saved, setSaved] = useState<SettingsMessage | null>(null);
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<string | null>(null);
  /** Custom providers (BYO endpoint). */
  const [customs, setCustoms] = useState<CustomProvider[]>([]);
  const [customActive, setCustomActive] = useState("");
  /** Master-detail provider views (ZCode-style). */
  const [providerView, setProviderView] = useState<ProviderView>({ kind: "builtin" });
  const [providerDraft, setProviderDraft] = useState<ProviderDraft>({
    name: "",
    baseUrl: "",
    apiKey: "",
    model: "",
  });
  const [showProviderKey, setShowProviderKey] = useState(false);
  const [savingProvider, setSavingProvider] = useState(false);
  const [cpName, setCpName] = useState("");
  const [cpUrl, setCpUrl] = useState("");
  const [cpKey, setCpKey] = useState("");
  const [cpMsg, setCpMsg] = useState<SettingsMessage | null>(null);
  const [presets, setPresets] = useState<ProviderPreset[]>([]);
  const [cpModel, setCpModel] = useState("");
  /** Opt-in: preset terpilih + form inline-nya. */
  const [pickedPreset, setPickedPreset] = useState<ProviderPreset | null>(null);
  const [presetKey, setPresetKey] = useState("");
  const [presetModel, setPresetModel] = useState("");
  const [presetBusy, setPresetBusy] = useState(false);
  const [cpBusy, setCpBusy] = useState("");

  // Generation guards: provider switches bump identityVersion so older
  // in-flight identity/balance reads cannot overwrite newer route state;
  // balanceRequest invalidates older balance responses independently.
  const identityVersion = useRef(0);
  const balanceRequest = useRef(0);

  const reloadCustoms = async (version?: number) => {
    const r = await customProvidersList();
    if (version !== undefined && version !== identityVersion.current) return;
    setCustoms(r.list ?? []);
    setCustomActive(r.active);
  };

  const clearBalanceState = () => {
    balanceRequest.current += 1;
    setAccount(null);
    setBalanceMsg(null);
  };

  const loadBalance = (alive: () => boolean) => {
    const req = ++balanceRequest.current;
    setBalanceMsg(null);
    providerBalance()
      .then((a) => {
        if (!alive() || req !== balanceRequest.current) return;
        if (a) {
          setAccount(a);
        } else {
          setAccount(null);
        }
      })
      .catch((err) => {
        if (!alive() || req !== balanceRequest.current) return;
        setAccount(null);
        setBalanceMsg(String(err).replace(/^Error:\s*/, ""));
      });
  };

  // Managed balance hanya milik route Developer API yang aktif dan punya
  // key. Custom aktif atau key kosong tidak boleh memicu request managed.
  const loadBalanceFor = (p: ProviderInfo | null, alive: () => boolean) => {
    if (p && !p.custom && p.hasKey) {
      loadBalance(alive);
    } else {
      clearBalanceState();
    }
  };

  const refreshBalance = async () => {
    const version = identityVersion.current;
    try {
      const p = await providerGet();
      if (version !== identityVersion.current) return;
      if (p) setInfo(p);
      loadBalanceFor(p, () => true);
    } catch (err) {
      if (version !== identityVersion.current) return;
      clearBalanceState();
      setBalanceMsg(String(err).replace(/^Error:\s*/, ""));
    }
  };

  const loadIdentity = (alive: () => boolean) => {
    const version = identityVersion.current;
    providerGet()
      .then((p) => {
        if (!alive() || version !== identityVersion.current) return;
        if (p) setInfo(p);
        loadBalanceFor(p, alive);
      })
      .catch((err) => {
        if (!alive() || version !== identityVersion.current) return;
        setInfo(null);
        clearBalanceState();
        setBalanceMsg(String(err).replace(/^Error:\s*/, ""));
      });
  };

  const loadCatalog = (alive: () => boolean) => {
    customProvidersList().then((r) => {
      if (!alive()) return;
      setCustoms(r.list ?? []);
      setCustomActive(r.active);
    });
    providerPresets().then((p) => {
      if (alive()) setPresets(p);
    });
  };

  const startAddProvider = () => {
    setProviderView({ kind: "add" });
    setCpName("");
    setCpUrl("");
    setCpKey("");
    setCpModel("");
  };

  // Opt-in satu langkah: tambah provider dari preset lalu aktifkan.
  // Sudah pernah ditambahkan → langsung aktifkan.
  const addPresetAndActivate = async () => {
    if (!pickedPreset || presetBusy) return;
    const version = ++identityVersion.current;
    setPresetBusy(true);
    setCpMsg(null);
    try {
      const existing = customs.find(
        (c) => c.baseUrl === pickedPreset.baseUrl && c.name === pickedPreset.name,
      );
      let id = existing?.id ?? "";
      if (id) {
        // Sudah ada: aktifkan apa adanya — key/model tersimpan menang,
        // jangan ditimpa field form yang kosong.
        const cp = requireActivatedProvider(await customProviderActivate(id));
        await reloadCustoms(version);
        const next = await providerGet();
        if (version !== identityVersion.current) return;
        if (next) setInfo(next);
        loadBalanceFor(next, () => true);
        setPickedPreset(null);
        setPresetKey("");
        setPresetModel("");
        setCpMsg({ kind: "ok", msg: "Active — " + cp.name + " (model: " + (cp.model || "?") + ")" });
        return;
      }
      if (!id) {
        const saved = await customProvidersSave([
          ...customs,
          {
            id: "",
            name: pickedPreset.name,
            baseUrl: pickedPreset.baseUrl,
            apiKey: presetKey.trim(),
            model: (presetModel.trim() || pickedPreset.defaultModel || "").trim(),
          },
        ]);
        const added = (saved.list ?? []).find(
          (c) => c.baseUrl === pickedPreset.baseUrl && c.name === pickedPreset.name,
        );
        id = added?.id ?? "";
      }
      if (!id) throw new Error("provider not saved");
      const cp = requireActivatedProvider(await customProviderActivate(id));
      await reloadCustoms(version);
      const next = await providerGet();
      if (version !== identityVersion.current) return;
      if (next) setInfo(next);
      loadBalanceFor(next, () => true);
      setPickedPreset(null);
      setPresetKey("");
      setPresetModel("");
      setCpMsg({ kind: "ok", msg: `Active — ${cp.name} (model: ${cp.model || "?"})` });
    } catch (err) {
      if (version === identityVersion.current) {
        setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
      }
    } finally {
      setPresetBusy(false);
    }
  };

  const addCustom = async () => {
    setCpMsg(null);
    setCpBusy("add");
    try {
      await customProvidersSave([
        ...customs,
        {
          id: "",
          name: cpName.trim(),
          baseUrl: cpUrl.trim(),
          apiKey: cpKey.trim(),
          model: cpModel.trim(),
        },
      ]);
      setCpName("");
      setCpUrl("");
      setCpKey("");
      setCpModel("");
      await reloadCustoms();
      setCpMsg({ kind: "ok", msg: "Provider saved — activate it below." });
    } catch (err) {
      setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
    } finally {
      setCpBusy("");
    }
  };

  /** Buka detail provider custom: view + draft dari data tersimpan. */
  const openCustom = (id: string) => {
    const c = customs.find((x) => x.id === id);
    setProviderView({ kind: "custom", id });
    setProviderDraft({
      name: c?.name ?? "",
      baseUrl: c?.baseUrl ?? "",
      // Never prefill a stored credential: leave blank to keep the existing
      // key, or type a replacement. The backend preserves empty/masked values.
      apiKey: "",
      model: c?.model ?? "",
    });
    setShowProviderKey(false);
  };

  /** Simpan hasil edit detail ke list custom (id tetap — status aktif
      ikut terjaga), lalu refresh daftar + info provider aktif. */
  const saveProviderDraft = async () => {
    if (providerView.kind !== "custom") return;
    const id = providerView.id;
    const version = ++identityVersion.current;
    setSavingProvider(true);
    try {
      const next = customs.map((c) =>
        c.id === id
          ? {
              ...c,
              name: providerDraft.name.trim(),
              baseUrl: providerDraft.baseUrl.trim(),
              apiKey: providerDraft.apiKey,
              model: providerDraft.model.trim() || undefined,
            }
          : c,
      );
      await customProvidersSave(next);
      const r = await customProvidersList();
      if (version !== identityVersion.current) return;
      setCustoms(r.list ?? []);
      setCustomActive(r.active);
      const p = await providerGet();
      if (version !== identityVersion.current) return;
      if (p) setInfo(p);
      setSaved({ kind: "ok", msg: "Provider saved." });
    } catch (err) {
      if (version === identityVersion.current) {
        setSaved({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
      }
    } finally {
      setSavingProvider(false);
    }
  };

  const removeCustom = async (id: string) => {
    const version = ++identityVersion.current;
    setCpMsg(null);
    try {
      await customProvidersSave(customs.filter((c) => c.id !== id));
      const r = await customProvidersList();
      if (version !== identityVersion.current) return;
      setCustoms(r.list ?? []);
      setCustomActive(r.active === id ? "" : r.active);
      const next = await providerGet();
      if (version !== identityVersion.current) return;
      setInfo(next);
      loadBalanceFor(next, () => true);
    } catch (err) {
      if (version === identityVersion.current) {
        setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
      }
    }
  };

  const activateCustom = async (id: string) => {
    const version = ++identityVersion.current;
    setCpMsg(null);
    setCpBusy(id);
    try {
      const cp = requireActivatedProvider(await customProviderActivate(id));
      await reloadCustoms(version);
      const next = await providerGet();
      if (version !== identityVersion.current) return;
      if (next) setInfo(next);
      loadBalanceFor(next, () => true);
      setCpMsg({ kind: "ok", msg: `Active — ${cp.name} (model: ${cp.model || "?"})` });
    } catch (err) {
      if (version === identityVersion.current) {
        setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
      }
    } finally {
      setCpBusy("");
    }
  };

  const deactivateCustom = async () => {
    const version = ++identityVersion.current;
    setCpMsg(null);
    setCpBusy("off");
    try {
      await customProviderDeactivate();
      await reloadCustoms(version);
      const next = await providerGet();
      if (version !== identityVersion.current) return;
      if (next) setInfo(next);
      loadBalanceFor(next, () => true);
      setCpMsg({ kind: "ok", msg: "Back to the Agent1337 API." });
    } catch (err) {
      if (version === identityVersion.current) {
        setCpMsg({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
      }
    } finally {
      setCpBusy("");
    }
  };

  const activate = async () => {
    const version = ++identityVersion.current;
    setActivating(true);
    setSaved(null);
    try {
      const next = await providerActivate(apiKey.trim());
      if (version !== identityVersion.current) return;
      setInfo(next);
      setApiKey("");
      setSaved({ kind: "ok", msg: `Activated — model: ${next.model || "?"}` });
      loadBalanceFor(next, () => true);
    } catch (err) {
      if (version === identityVersion.current) {
        setSaved({ kind: "error", msg: String(err).replace(/^Error:\s*/, "") });
      }
    } finally {
      setActivating(false);
    }
  };

  const test = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await providerTest();
      setTestResult(
        res.ok
          ? `OK — ${res.latencyMs} ms`
          : `Failed: ${res.error ?? "unknown"}`,
      );
    } finally {
      setTesting(false);
    }
  };

  return {
    info,
    account,
    balanceMsg,
    apiKey,
    setApiKey,
    activating,
    saved,
    testing,
    testResult,
    customs,
    customActive,
    providerView,
    setProviderView,
    providerDraft,
    setProviderDraft,
    showProviderKey,
    setShowProviderKey,
    savingProvider,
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
