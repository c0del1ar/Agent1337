/**
 * providerStore — single shared source of truth for the active provider
 * route, custom provider catalog, presets, balance, and session verification
 * evidence. Backend remains authoritative; components read from this store
 * and send mutations through revision-aware actions so Settings, ModelFlyout,
 * Library Integrations, and status surfaces stay synchronized without reload.
 *
 * Raw API keys are never stored here: forms keep drafts locally, mutations
 * forward typed replacement keys, and catalog entries contain only masks.
 */

import { create } from "zustand";
import {
  customProviderActivate,
  customProviderDeactivate,
  customProvidersList,
  customProvidersSave,
  providerActivate,
  providerBalance,
  providerGet,
  providerModels,
  providerPresets,
  providerSetModel,
  providerTest,
  type CustomProvider,
  type CustomProviderIssue,
  type CustomProvidersView,
  type ProviderAccount,
  type ProviderActivationOptions,
  type ProviderActivationResult,
  type ProviderInfo,
  type ProviderPreset,
  type ProviderTestResult,
} from "../lib/wails";
import { useChatStore } from "./chatStore";

import { discoveryFailure, providerReadError, ProviderGuardError } from "../lib/providerErrors";

function configuredFromInfo(info: ProviderInfo | null): boolean | null {
  if (!info) return null;
  return Boolean(info.custom || info.hasKey);
}

type LoadStatus = "uninitialized" | "loading" | "ready" | "error";

interface ProviderStoreState {
  info: ProviderInfo | null;
  account: ProviderAccount | null;
  balanceMsg: string | null;
  customs: CustomProvider[];
  customActive: string;
  catalogRevision: string;
  catalogIssues: CustomProviderIssue[];
  catalogActiveError: string;
  presets: ProviderPreset[];

  identityStatus: LoadStatus;
  identityLoaded: boolean;
  catalogStatus: LoadStatus;
  catalogLoaded: boolean;
  presetsStatus: LoadStatus;
  presetsLoading: boolean;
  presetsError: string | null;
  identityLoading: boolean;
  identityError: string | null;
  catalogLoading: boolean;
  catalogError: string | null;
  balanceLoading: boolean;
  modelsLoading: boolean;
  mutating: string | null;

  loadIdentity: () => Promise<void>;
  loadCatalog: () => Promise<void>;
  refreshBalance: () => Promise<void>;
  loadModels: () => Promise<string[]>;
  applyInfo: (info: ProviderInfo | null) => void;

  activateManaged: (key: string) => Promise<ProviderInfo>;
  setModel: (model: string) => Promise<ProviderInfo>;
  activateCustom: (
    id: string,
    options?: ProviderActivationOptions,
  ) => Promise<ProviderActivationResult>;
  deactivateCustom: () => Promise<void>;
  saveCustomProviders: (
    list: CustomProvider[],
    options?: { refresh?: boolean; dropInvalid?: boolean; expectedRevision?: string },
  ) => Promise<CustomProvidersView>;
  removeCustom: (id: string) => Promise<void>;
  testProvider: () => Promise<ProviderTestResult | null>;
  reset: () => void;
}

let identitySeq = 0;
let balanceSeq = 0;
let catalogSeq = 0;
let presetsSeq = 0;
let mutationSeq = 0;
let probeSeq = 0;

const INITIAL = {
  info: null as ProviderInfo | null,
  account: null as ProviderAccount | null,
  balanceMsg: null as string | null,
  customs: [] as CustomProvider[],
  customActive: "",
  catalogRevision: "",
  catalogIssues: [] as CustomProviderIssue[],
  catalogActiveError: "",
  presets: [] as ProviderPreset[],
  identityStatus: "uninitialized" as LoadStatus,
  identityLoaded: false,
  catalogStatus: "uninitialized" as LoadStatus,
  catalogLoaded: false,
  presetsStatus: "uninitialized" as LoadStatus,
  presetsLoading: false,
  presetsError: null as string | null,
  identityLoading: false,
  identityError: null as string | null,
  catalogLoading: false,
  catalogError: null as string | null,
  balanceLoading: false,
  modelsLoading: false,
  mutating: null as string | null,
};

export const useProviderStore = create<ProviderStoreState>((set, get) => {
  const applyInfo = (info: ProviderInfo | null) => {
    const previous = get().info;
    if (previous?.protocol !== info?.protocol || previous?.baseUrl !== info?.baseUrl || previous?.model !== info?.model ||
        previous?.customName !== info?.customName || previous?.keyMask !== info?.keyMask) {
      useChatStore.setState({ providerStatus: null });
    }
    set({ info });
    // One-way derived state for chat status surfaces. Runtime provider:status
    // events continue to live in chatStore; this flag is only configuration.
    useChatStore.getState().setProviderConfigured(configuredFromInfo(info));
  };

  const applyCatalogView = (view: CustomProvidersView) => {
    set({
      customs: view.list ?? [],
      customActive: view.active ?? "",
      catalogRevision: view.revision ?? "",
      catalogIssues: view.issues ?? [],
      catalogActiveError: view.activeError ?? "",
      catalogStatus: "ready",
      catalogLoaded: true,
      catalogLoading: false,
      catalogError: null,
    });
  };

  const loadBalanceFor = (info: ProviderInfo | null): Promise<void> => {
    const req = ++balanceSeq;
    if (!info || info.custom || !info.hasKey) {
      set({ account: null, balanceMsg: null, balanceLoading: false });
      return Promise.resolve();
    }
    set({ balanceLoading: true, balanceMsg: null });
    return providerBalance()
      .then((account) => {
        if (req !== balanceSeq) return;
        set({ account: account ?? null, balanceLoading: false, balanceMsg: null });
      })
      .catch((err) => {
        if (req !== balanceSeq) return;
        set({
          account: null,
          balanceLoading: false,
          balanceMsg: discoveryFailure(err),
        });
      });
  };

  const beginMutation = (name: string): number => {
    if (get().mutating) throw new Error("Another provider change is in progress — retry when it finishes.");
    const seq = ++mutationSeq;
    // Supersede reads when their replacement starts. Failed writes and
    // managed model changes may never start another catalog or preset read.
    probeSeq += 1;
    set({ mutating: name, modelsLoading: false });
    return seq;
  };

  const finishMutation = (seq: number) => {
    // Never clear a newer operation's busy indicator.
    if (seq === mutationSeq) set({ mutating: null });
  };

  const requireTrustworthyCatalog = (repair = false): string | null => {
    const st = get();
    if (!repair && st.catalogIssues.some((issue) => issue.index < 0)) {
      return "The saved provider catalog is malformed — repair it before saving.";
    }
    if (st.catalogStatus === "ready" && st.catalogLoaded) return null;
    if (st.catalogStatus === "loading" || st.catalogLoading) {
      return "provider catalog is still loading — wait for it to finish before changing providers";
    }
    if (st.catalogStatus === "error" || st.catalogError) {
      return "provider catalog could not be loaded — reload it before changing providers";
    }
    return "provider catalog is not loaded yet — reload it before changing providers";
  };

  const refreshIdentityAfterMutation = async (
    seq: number,
    providedInfo?: ProviderInfo | null,
    refreshAccount = true,
  ): Promise<void> => {
    const req = ++identitySeq;
    if (providedInfo !== undefined) {
      if (seq !== mutationSeq || req !== identitySeq) return;
      applyInfo(providedInfo);
      set({
        identityStatus: "ready",
        identityLoaded: true,
        identityLoading: false,
        identityError: null,
      });
      await loadBalanceFor(providedInfo);
      return;
    }
    set({
      identityStatus: "loading",
      identityLoading: true,
      identityError: null,
    });
    try {
      const info = await providerGet();
      if (seq !== mutationSeq || req !== identitySeq) return;
      applyInfo(info);
      set({
        identityStatus: "ready",
        identityLoaded: true,
        identityLoading: false,
        identityError: null,
      });
      if (refreshAccount || info?.custom || !info?.hasKey) await loadBalanceFor(info);
    } catch (err) {
      if (seq !== mutationSeq || req !== identitySeq) return;
      // Preserve last-known-good info; expose a recoverable refresh error.
      set({
        identityStatus: "error",
        identityLoaded: true,
        identityLoading: false,
        identityError: providerReadError(err),
        account: get().info ? get().account : null,
        balanceMsg: null,
        balanceLoading: false,
      });
    }
  };

  const refreshCatalogAfterMutation = async (seq: number): Promise<void> => {
    const req = ++catalogSeq;
    set({ catalogStatus: "loading", catalogLoading: true, catalogError: null });
    try {
      const view = await customProvidersList();
      if (seq !== mutationSeq || req !== catalogSeq) return;
      applyCatalogView(view);
    } catch (err) {
      if (seq !== mutationSeq || req !== catalogSeq) return;
      // Preserve last-known-good catalog data and revision; mark it
      // untrustworthy so catalog-dependent mutations require a reload.
      set({
        catalogStatus: "error",
        catalogLoading: false,
        catalogError: providerReadError(err),
      });
    }
  };

  return {
    ...INITIAL,

    applyInfo,

    loadIdentity: () => {
      const req = ++identitySeq;
      set({
        identityStatus: "loading",
        identityLoading: true,
        identityError: null,
      });
      return providerGet()
        .then((info) => {
          if (req !== identitySeq) return;
          applyInfo(info);
          set({
            identityStatus: "ready",
            identityLoaded: true,
            identityLoading: false,
            identityError: null,
          });
          return loadBalanceFor(info);
        })
        .catch((err) => {
          if (req !== identitySeq) return;
          // Do not turn an unknown/failed identity into a false empty state.
          const hadInfo = get().info !== null;
          set({
            identityStatus: "error",
            identityLoaded: true,
            identityLoading: false,
            identityError: providerReadError(err),
            account: hadInfo ? get().account : null,
            balanceMsg: null,
            balanceLoading: false,
          });
        });
    },

    loadCatalog: () => {
      const reqCatalog = ++catalogSeq;
      const reqPresets = ++presetsSeq;
      set({
        catalogStatus: "loading",
        catalogLoading: true,
        catalogError: null,
        presetsStatus: "loading",
        presetsLoading: true,
        presetsError: null,
      });
      const listPromise = customProvidersList()
        .then((view) => {
          if (reqCatalog !== catalogSeq) return;
          applyCatalogView(view);
        })
        .catch((err) => {
          if (reqCatalog !== catalogSeq) return;
          // Preserve last-known-good catalog; never treat failure as a
          // successfully loaded empty list.
          set({
            catalogStatus: "error",
            catalogLoading: false,
            catalogError: providerReadError(err),
          });
        });
      const presetsPromise = providerPresets()
        .then((presets) => {
          if (reqPresets !== presetsSeq) return;
          set({
            presets: presets ?? [],
            presetsStatus: "ready",
            presetsLoading: false,
            presetsError: null,
          });
        })
        .catch((err) => {
          if (reqPresets !== presetsSeq) return;
          // Preset failure is isolated from the custom-provider catalog and
          // preserves the last-known-good presets list.
          set({
            presetsStatus: "error",
            presetsLoading: false,
            presetsError: providerReadError(err),
          });
        });
      return Promise.all([listPromise, presetsPromise]).then(() => undefined);
    },

    refreshBalance: () => {
      const reqIdentity = identitySeq;
      return providerGet()
        .then((info) => {
          if (reqIdentity !== identitySeq) return;
          applyInfo(info);
          set({
            identityStatus: "ready",
            identityLoaded: true,
            identityError: null,
            identityLoading: false,
          });
          return loadBalanceFor(info);
        })
        .catch((err) => {
          if (reqIdentity !== identitySeq) return;
          set({
            balanceMsg: discoveryFailure(err),
            balanceLoading: false,
          });
        });
    },

    loadModels: () => {
      const infoBefore = get().info;
      if (!infoBefore || (!infoBefore.custom && !infoBefore.hasKey)) {
        return Promise.resolve(infoBefore?.models ?? []);
      }
      const startIdentity = identitySeq;
      const req = ++probeSeq;
      set({ modelsLoading: true });
      return providerModels()
        .then((ids) => {
          if (req !== probeSeq) return ids;
          const current = get().info;
          if (
            startIdentity !== identitySeq ||
            !current ||
            current.custom !== infoBefore.custom ||
            current.protocol !== infoBefore.protocol ||
            current.baseUrl !== infoBefore.baseUrl ||
            current.customName !== infoBefore.customName ||
            current.keyMask !== infoBefore.keyMask ||
            current.model !== infoBefore.model
          ) {
            set({ modelsLoading: false });
            return ids;
          }
          const selected = (current.model ?? "").trim();
          const verification =
            selected && ids.includes(selected)
              ? "endpoint_verified"
              : "model_unavailable";
          applyInfo({ ...current, models: ids, verification, reasoningEfforts: null });
          set({ modelsLoading: false });
          void providerGet().then((reported) => {
            if (req !== probeSeq || startIdentity !== identitySeq || !reported) return;
            const latest = get().info;
            if (latest && latest.custom === reported.custom && latest.protocol === reported.protocol &&
                latest.baseUrl === reported.baseUrl && latest.model === reported.model &&
                latest.customName === reported.customName && latest.keyMask === reported.keyMask) {
              applyInfo({ ...latest, imageInput: reported.imageInput, reasoningEfforts: reported.reasoningEfforts });
            }
          }).catch(() => undefined);
          return ids;
        })
        .catch(async (err) => {
          if (req !== probeSeq) throw err;
          set({ modelsLoading: false });
          if (startIdentity === identitySeq) {
            // Backend discovery failure updates session verification; fetch
            // identity directly with the same probe guard (never clobber a
            // newer route/mutation).
            try {
              const info = await providerGet();
              if (req === probeSeq && startIdentity === identitySeq) {
                const current = get().info;
                if (
                  current &&
                  current.custom === infoBefore.custom &&
                  current.protocol === infoBefore.protocol &&
                  current.baseUrl === infoBefore.baseUrl &&
                  current.model === infoBefore.model
                ) {
                  applyInfo(info);
                  set({
                    identityStatus: "ready",
                    identityLoaded: true,
                    identityError: null,
                    identityLoading: false,
                  });
                }
              }
            } catch {
              // Keep the original discovery error for the caller.
            }
          }
          throw err;
        });
    },

    activateManaged: async (key: string) => {
      const seq = beginMutation("activate-managed");
      try {
        const info = await providerActivate(key.trim());
        if (seq === mutationSeq) {
          // Backend clears custom_active atomically; keep catalog truthful
          // and refresh revision even if the follow-up catalog read fails.
          set({ customActive: "" });
          await Promise.all([
            refreshIdentityAfterMutation(seq, info),
            refreshCatalogAfterMutation(seq),
          ]);
        }
        return info;
      } catch (err) {
        throw err;
      } finally {
        finishMutation(seq);
      }
    },

    setModel: async (model: string) => {
      const seq = beginMutation("set-model");
      const wasCustom = Boolean(get().info?.custom);
      try {
        const info = await providerSetModel(model);
        if (seq === mutationSeq) {
          await Promise.all([
            refreshIdentityAfterMutation(seq, info),
            wasCustom ? refreshCatalogAfterMutation(seq) : Promise.resolve(),
          ]);
        }
        return info;
      } catch (err) {
        throw err;
      } finally {
        finishMutation(seq);
      }
    },

    activateCustom: async (id: string, options: ProviderActivationOptions = {}) => {
      const seq = beginMutation("activate-custom");
      try {
        const res = await customProviderActivate(id, options);
        if (seq === mutationSeq) {
          if (res.outcome === "activated") {
            await Promise.all([
              refreshCatalogAfterMutation(seq),
              refreshIdentityAfterMutation(seq),
            ]);
          } else {
            const wasActive = get().customActive === id;
            finishMutation(seq);
            if (wasActive) {
              // Rechecking the active provider may have updated session
              // verification failure evidence on the backend.
              void get().loadIdentity();
            }
          }
        }
        return res;
      } catch (err) {
        throw err;
      } finally {
        finishMutation(seq);
      }
    },

    deactivateCustom: async () => {
      const seq = beginMutation("deactivate-custom");
      try {
        await customProviderDeactivate();
        if (seq === mutationSeq) {
          await Promise.all([
            refreshCatalogAfterMutation(seq),
            refreshIdentityAfterMutation(seq),
          ]);
        }
      } catch (err) {
        throw err;
      } finally {
        finishMutation(seq);
      }
    },

    saveCustomProviders: async (
      list: CustomProvider[],
      options: { refresh?: boolean; dropInvalid?: boolean; expectedRevision?: string } = {},
    ) => {
      const guard = requireTrustworthyCatalog(options.dropInvalid);
      if (guard) throw new ProviderGuardError(guard);
      const expectedRevision = options.expectedRevision ?? get().catalogRevision;
      if (expectedRevision !== get().catalogRevision) {
        throw new Error("Provider catalog changed — reload and review your changes before saving.");
      }
      const seq = beginMutation("save-custom-provider");
      const refresh = options.refresh !== false;
      try {
        const view = await customProvidersSave(list, expectedRevision, {
          dropInvalid: options.dropInvalid,
        });
        if (seq === mutationSeq) {
          catalogSeq += 1;
          applyCatalogView(view);
          // Even an inactive save invalidates backend session evidence.
          // Refresh the route without an unrelated managed billing request.
          await refreshIdentityAfterMutation(seq, undefined, refresh);
        }
        return view;
      } catch (err) {
        throw err;
      } finally {
        finishMutation(seq);
      }
    },

    removeCustom: async (id: string) => {
      const guard = requireTrustworthyCatalog();
      if (guard) throw new ProviderGuardError(guard);
      const current = get();
      if (!current.customs.some((c) => c.id === id)) {
        throw new Error("provider is no longer in the loaded catalog — reload provider settings first");
      }
      const seq = beginMutation("remove-custom-provider");
      try {
        const remaining = get().customs.filter((c) => c.id !== id);
        const view = await customProvidersSave(remaining, current.catalogRevision);
        if (seq === mutationSeq) {
          catalogSeq += 1;
          applyCatalogView(view);
          await refreshIdentityAfterMutation(seq);
        }
      } catch (err) {
        throw err;
      } finally {
        finishMutation(seq);
      }
    },

    testProvider: async () => {
      // Endpoint test is a read-only probe: it must not invalidate or
      // suppress an in-flight persistent configuration reconciliation.
      const startIdentity = identitySeq;
      const req = ++probeSeq;
      set({ modelsLoading: false });
      const stale = () => req !== probeSeq || startIdentity !== identitySeq;
      try {
        const res = await providerTest();
        if (stale()) return null;
        const current = get().info;
        if (current && res.verification) {
          applyInfo({ ...current, verification: res.verification });
        }
        return res;
      } catch (err) {
        if (stale()) return null;
        throw err;
      }
    },

    reset: () => {
      identitySeq += 1;
      balanceSeq += 1;
      catalogSeq += 1;
      presetsSeq += 1;
      mutationSeq += 1;
      probeSeq += 1;
      set({ ...INITIAL });
      useChatStore.getState().setProviderConfigured(null);
    },
  };
});
