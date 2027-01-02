// Program scope, Bug Hunting posture, and auth-profile bindings.

import { asArray, callBinding, hasBackend } from "./core";
import type {
  AuthProfile,
  AuthorizedScopeStatus,
  BugHuntingStatus,
  ScopeConfig,
  ScopeEvaluateResult,
} from "./types/scope";

export async function scopeGet(projectId: string): Promise<ScopeConfig> {
  return callBinding<ScopeConfig>("ScopeGet", projectId);
}

/** Simpan scope (guard, meta program, entri manual). */
export async function scopeSave(
  projectId: string,
  cfg: ScopeConfig,
): Promise<ScopeConfig> {
  const lastDelta = cfg.lastDelta && { ...cfg.lastDelta, at: cfg.lastDelta.at ?? 0 };
  return callBinding<ScopeConfig>("ScopeSave", projectId, { ...cfg, lastDelta });
}

/**
 * Tarik structured scopes program dari Hacker One (API resmi) dan
 * gabungkan: entri synced lama diganti, entri manual dipertahankan,
 * guard tidak disentuh. Persisten segera di sisi backend.
 */
export async function scopeSyncHackerOne(
  projectId: string,
  handle: string,
): Promise<ScopeConfig> {
  return callBinding<ScopeConfig>("ScopeSyncHackerOne", projectId, handle);
}

/** Key settings token Hacker One (global, satu akun). */
export const SETTING_H1_TOKEN = "programs.hackerone.token";

export const SETTING_BUG_HUNTING = "bugbounty.enabled";

export const SETTING_COMPUTER_ENABLED = "computer.enabled";

/** Posture efektif dari backend (projectId kosong = percakapan umum). */
export async function bugHuntingStatus(projectId = ""): Promise<BugHuntingStatus> {
  if (!hasBackend()) return { enabled: false, scopeLoaded: false, guardActive: false };
  return callBinding<BugHuntingStatus>("BugHuntingStatus", projectId);
}

/** Backend projection: scope definition separate from enforcement state. */
export async function authorizedScopeStatus(projectId = ""): Promise<AuthorizedScopeStatus> {
  if (!hasBackend()) {
    return {
      projectId,
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    };
  }
  return callBinding<AuthorizedScopeStatus>("AuthorizedScopeStatus", projectId);
}

/** Backend-evaluated target status via programs.Evaluate (never frontend authority). */
export async function scopeEvaluate(
  projectId: string,
  targets: string[],
): Promise<ScopeEvaluateResult> {
  if (!hasBackend()) {
    return {
      projectId,
      scopeLoaded: false,
      targets: targets.map((target) => ({
        target,
        status: "no_scope",
        inScope: false,
        excluded: false,
      })),
    };
  }
  return callBinding<ScopeEvaluateResult>("ScopeEvaluate", projectId, targets);
}

export async function authProfilesGet(projectId: string): Promise<AuthProfile[]> {
  return asArray(await callBinding<AuthProfile[] | null>("AuthProfilesGet", projectId));
}

export async function authProfilesSave(projectId: string, profiles: AuthProfile[]): Promise<void> {
  return callBinding<void>("AuthProfilesSave", projectId, profiles);
}

/** Satu GET verifikasi: status + apakah sesi ter-echo (nilai tidak kembali). */
export async function authProfileVerify(
  projectId: string,
  alias: string,
  verifyUrl: string,
): Promise<{ status: number; echoed: boolean }> {
  return callBinding<{ status: number; echoed: boolean }>(
    "AuthProfileVerify", projectId, alias, verifyUrl,
  );
}
