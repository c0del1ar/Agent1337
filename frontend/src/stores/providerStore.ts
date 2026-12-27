/**
 * providerStore — single shared source of truth for the active provider
 * route, custom provider catalog, presets, balance, and session verification
 * evidence. Backend remains authoritative; components read from this store
 * and send mutations through its actions so Settings, ModelFlyout, Library
 * Integrations, and status surfaces stay synchronized without reload.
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
  type CustomProvidersView,
  type ProviderAccount,
  type ProviderActivationOptions,
  type ProviderActivationResult,
  type ProviderInfo,
  type ProviderPreset,
  type ProviderTestResult,
} from "../lib/wails";
import { useChatStore } from "./chatStore";

function errText(err: unknown): string {
  return String(err instanceof Error ? err.message : err).replace(/^Error:\s*/, "");
}

function configuredFromInfo(info: ProviderInfo | null): boolean | null {
  if (!info) return null;
  return Boolean(info.custom || info.hasKey);
}

interface ProviderStoreState {
  info: ProviderInfo | null;
  account: ProviderAccount | null;
  balanceMsg: string | null;
  customs: CustomProvider[];
  customActive: string;
  presets: ProviderPreset[];

  identityLoaded: boolean;
  catalogLoaded: boolean;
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
    options?: { refresh?: boolean },
  ) => Promise<CustomProvidersView>;
  removeCustom: (id: string) => Promise<void>;
  testProvider: () => Promise<ProviderTestResult>;
  reset: () => void;
}

let identitySeq = 0;
let balanceSeq = 0;
let catalogSeq = 0;
let mutationSeq = 0;
let modelsSeq = 0;

const INITIAL = {
  info: null as ProviderInfo | null,
  account: null as ProviderAccount | null,
  balanceMsg: null as string | null,
  customs: [] as CustomProvider[],
  customActive: "",
  presets: [] as ProviderPreset[],
  identityLoaded: false,
  catalogLoaded: false,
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
    set({ info });
    // One-way derived state for chat status surfaces. Runtime provider:status
    // events continue to live in chatStore; this flag is only configuration.
    useChatStore.getState().setProviderConfigured(configuredFromInfo(info));
  };

  const clearBalance = () => {
    balanceSeq += 1;
    set({ account: null, balanceMsg: null, balanceLoading: false });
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
          balanceMsg: errText(err),
        });
      });
  };

  const beginMutation = (name: string): number => {
    const seq = ++mutationSeq;
    // Invalidate every in-flight read so an older response cannot overwrite
    // a newer mutation or pending state.
    identitySeq += 1;
    balanceSeq += 1;
    catalogSeq += 1;
    modelsSeq += 1;
    set({
      mutating: name,
      identityLoading: false,
      catalogLoading: false,
      balanceLoading: false,
      modelsLoading: false,
    });
    return seq;
  };

  const finishMutation = (seq: number) => {
    if (seq === mutationSeq) set({ mutating: null });
  };

  // Fetch backend truth after a mutation: catalog -> identity -> balance.
  // All stages are guarded by the mutation generation.
  const syncAfterMutation = async (seq: number): Promise<void> => {
    const reqIdentity = ++identitySeq;
    const reqCatalog = ++catalogSeq;
    set({
      identityLoading: true,
      catalogLoading: true,
      identityError: null,
      catalogError: null,
    });
    try {
      const view = await customProvidersList();
      if (seq !== mutationSeq) return;
      if (reqCatalog === catalogSeq) {
        set({
          customs: view.list ?? [],
          customActive: view.active ?? "",
          catalogLoading: false,
          catalogError: null,
        });
      }
    } catch (err) {
      if (seq !== mutationSeq) return;
      set({
        catalogLoading: false,
        identityLoading: false,
        catalogError: errText(err),
        identityError: errText(err),
        catalogLoaded: true,
        identityLoaded: true,
        mutating: null,
      });
      return;
    }
    try {
      const info = await providerGet();
      if (seq !== mutationSeq || reqIdentity !== identitySeq) return;
      applyInfo(info);
      set({ identityLoading: false, identityError: null, identityLoaded: true });
      await loadBalanceFor(info);
    } catch (err) {
      if (seq !== mutationSeq) return;
      set({
        identityLoading: false,
        identityError: errText(err),
        identityLoaded: true,
        mutating: null,
      });
      return;
    }
    finishMutation(seq);
  };

  return {
    ...INITIAL,

    applyInfo,

    loadIdentity: () => {
      const req = ++identitySeq;
      set({ identityLoading: true, identityError: null });
      return providerGet()
        .then((info) => {
          if (req !== identitySeq) return;
          applyInfo(info);
          set({ identityLoading: false, identityError: null, identityLoaded: true });
          return loadBalanceFor(info);
        })
        .catch((err) => {
          if (req !== identitySeq) return;
          applyInfo(null);
          balanceSeq += 1;
          set({
            identityLoading: false,
            identityLoaded: true,
            identityError: errText(err),
            account: null,
            balanceMsg: null,
            balanceLoading: false,
          });
        });
    },

    loadCatalog: () => {
      const req = ++catalogSeq;
      set({ catalogLoading: true, catalogError: null });
      const listPromise = customProvidersList();
      const presetsPromise = providerPresets();
      return Promise.all([listPromise, presetsPromise])
        .then(([view, presets]) => {
          if (req !== catalogSeq) return;
          set({
            customs: view.list ?? [],
            customActive: view.active ?? "",
            presets: presets ?? [],
            catalogLoaded: true,
            catalogLoading: false,
            catalogError: null,
          });
        })
        .catch((err) => {
          if (req !== catalogSeq) return;
          set({
            customs: [],
            customActive: "",
            presets: [],
            catalogLoaded: true,
            catalogLoading: false,
            catalogError: errText(err),
          });
        });
    },

    refreshBalance: () => {
      const reqIdentity = identitySeq;
      return providerGet()
        .then((info) => {
          if (reqIdentity !== identitySeq) return;
          applyInfo(info);
          set({ identityError: null, identityLoading: false, identityLoaded: true });
          return loadBalanceFor(info);
        })
        .catch((err) => {
          if (reqIdentity !== identitySeq) return;
          set({
            account: null,
            balanceMsg: errText(err),
            balanceLoading: false,
          });
        });
    },

    loadModels: () => {
      const info = get().info;
      if (!info || (!info.custom && !info.hasKey)) {
        return Promise.resolve(info?.models ?? []);
      }
      const req = ++modelsSeq;
      set({ modelsLoading: true });
      return providerModels()
        .then((ids) => {
          if (req !== modelsSeq) return ids;
          const current = get().info;
          if (current) {
            const verification =
              current.model && ids.length > 0
                ? ids.includes(current.model)
                  ? "endpoint_verified"
                  : "model_unavailable"
                : current.verification;
            applyInfo({ ...current, models: ids, verification });
          }
          set({ modelsLoading: false });
          return ids;
        })
        .catch((err) => {
          if (req === modelsSeq) {
            set({ modelsLoading: false });
            // The backend updates session verification on discovery failure;
            // refresh identity so status surfaces reflect the failure honestly.
            void get().loadIdentity();
          }
          throw err;
        });
    },

    activateManaged: async (key: string) => {
      const seq = beginMutation("activate-managed");
      try {
        const info = await providerActivate(key.trim());
        if (seq === mutationSeq) {
          applyInfo(info);
          set({
            customActive: "",
            identityLoading: false,
            identityError: null,
            identityLoaded: true,
            catalogLoading: false,
            catalogError: null,
          });
          void loadBalanceFor(info);
          finishMutation(seq);
        }
        return info;
      } catch (err) {
        finishMutation(seq);
        throw err;
      }
    },

    setModel: async (model: string) => {
      const seq = beginMutation("set-model");
      try {
        const info = await providerSetModel(model);
        if (seq === mutationSeq) {
          applyInfo(info);
          set({ identityLoading: false, identityError: null, identityLoaded: true });
          finishMutation(seq);
        }
        return info;
      } catch (err) {
        finishMutation(seq);
        throw err;
      }
    },

    activateCustom: async (id: string, options: ProviderActivationOptions = {}) => {
      const seq = beginMutation("activate-custom");
      try {
        const res = await customProviderActivate(id, options);
        if (seq === mutationSeq) {
          if (res.outcome === "activated") {
            await syncAfterMutation(seq);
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
        finishMutation(seq);
        throw err;
      }
    },

    deactivateCustom: async () => {
      const seq = beginMutation("deactivate-custom");
      try {
        await customProviderDeactivate();
        if (seq === mutationSeq) {
          await syncAfterMutation(seq);
        }
      } catch (err) {
        finishMutation(seq);
        throw err;
      }
    },

    saveCustomProviders: async (
      list: CustomProvider[],
      options: { refresh?: boolean } = {},
    ) => {
      const seq = beginMutation("save-custom-provider");
      const refresh = options.refresh !== false;
      try {
        const view = await customProvidersSave(list);
        if (seq === mutationSeq) {
          if (refresh) {
            await syncAfterMutation(seq);
          } else {
            set({
              customs: view.list ?? [],
              customActive: view.active ?? "",
              catalogLoaded: true,
              catalogLoading: false,
              catalogError: null,
            });
            finishMutation(seq);
          }
        }
        return view;
      } catch (err) {
        finishMutation(seq);
        throw err;
      }
    },

    removeCustom: async (id: string) => {
      const seq = beginMutation("remove-custom-provider");
      try {
        const remaining = get().customs.filter((c) => c.id !== id);
        const view = await customProvidersSave(remaining);
        if (seq === mutationSeq) {
          // Use the authoritative saved view immediately, then refresh
          // identity/catalog/balance via the same guarded path.
          set({
            customs: view.list ?? [],
            customActive: view.active ?? "",
          });
          await syncAfterMutation(seq);
        }
      } catch (err) {
        finishMutation(seq);
        throw err;
      }
    },

    testProvider: async () => {
      const seq = beginMutation("test-provider");
      try {
        const res = await providerTest();
        if (seq === mutationSeq) {
          const current = get().info;
          if (current && res.verification) {
            applyInfo({ ...current, verification: res.verification });
          }
          finishMutation(seq);
        }
        return res;
      } catch (err) {
        finishMutation(seq);
        throw err;
      }
    },

    reset: () => {
      identitySeq += 1;
      balanceSeq += 1;
      catalogSeq += 1;
      mutationSeq += 1;
      modelsSeq += 1;
      set({ ...INITIAL });
      useChatStore.getState().setProviderConfigured(null);
    },
  };
});
