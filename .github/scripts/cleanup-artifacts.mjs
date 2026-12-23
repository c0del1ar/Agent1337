#!/usr/bin/env node
// GitHub Actions artifact cleanup.
//
// Lists repository Actions artifacts (paginated), keeps the newest N artifacts
// per artifact name, and deletes only older artifacts that are past the
// min-age threshold and belong to completed workflow runs. It never touches
// Releases, tags, Release Assets, contents, Packages, or caches.

import { pathToFileURL } from "node:url";

export const MIB = 1024 * 1024;
export const GIB = 1024 * MIB;
export const DAY_MS = 24 * 60 * 60 * 1000;
export const ARTIFACTS_PER_PAGE = 100;

const TRANSIENT_STATUS = new Set([408, 425, 429, 500, 502, 503, 504]);

export function formatBytes(bytes) {
  const mib = bytes / MIB;
  if (mib >= 1024) {
    return `${(bytes / GIB).toFixed(2)} GiB`;
  }
  return `${mib.toFixed(2)} MiB`;
}

export function parseTimestamp(value) {
  if (typeof value !== "string" || value.trim() === "") {
    return null;
  }
  const ms = Date.parse(value);
  return Number.isFinite(ms) ? ms : null;
}

function artifactSize(artifact) {
  const size = Number(artifact?.size_in_bytes);
  return Number.isFinite(size) && size > 0 ? size : 0;
}

export function validateOptions({ keepLatestPerName = 1, minAgeDays = 7 } = {}) {
  if (!Number.isInteger(keepLatestPerName) || keepLatestPerName < 0) {
    throw new Error("keep_latest_per_name must be a non-negative integer");
  }
  if (typeof minAgeDays !== "number" || !Number.isFinite(minAgeDays) || minAgeDays < 0) {
    throw new Error("min_age_days must be a non-negative number");
  }
  return { keepLatestPerName, minAgeDays };
}

/**
 * Build a deterministic cleanup plan from the full artifact list.
 *
 * Rules:
 * - Malformed entries and already-expired artifacts are skipped, never deleted.
 * - Artifacts are grouped by name and sorted by created_at descending (newest first).
 * - The newest `keepLatestPerName` artifacts per name are always retained.
 * - Remaining artifacts become deletion candidates only if they are at least
 *   `minAgeDays` old; younger ones are skipped.
 */
export function buildCleanupPlan(
  artifacts,
  { keepLatestPerName = 1, minAgeDays = 7, now = Date.now() } = {},
) {
  validateOptions({ keepLatestPerName, minAgeDays });

  const retained = [];
  const candidates = [];
  const skipped = [];
  const seenIds = new Set();
  const groups = new Map();

  for (const artifact of Array.isArray(artifacts) ? artifacts : []) {
    if (!artifact || typeof artifact !== "object") {
      skipped.push({ artifact, reason: "malformed_metadata" });
      continue;
    }
    const id = artifact.id;
    if (!Number.isInteger(id) || id <= 0) {
      skipped.push({ artifact, reason: "invalid_artifact_id" });
      continue;
    }
    if (seenIds.has(id)) {
      continue;
    }
    seenIds.add(id);

    if (typeof artifact.name !== "string" || artifact.name.trim() === "") {
      skipped.push({ artifact, reason: "missing_name" });
      continue;
    }
    if (artifact.expired === true) {
      skipped.push({ artifact, reason: "expired" });
      continue;
    }
    if (parseTimestamp(artifact.created_at) === null) {
      skipped.push({ artifact, reason: "invalid_created_at" });
      continue;
    }

    if (!groups.has(artifact.name)) {
      groups.set(artifact.name, []);
    }
    groups.get(artifact.name).push(artifact);
  }

  for (const list of groups.values()) {
    list.sort((a, b) => {
      const diff = parseTimestamp(b.created_at) - parseTimestamp(a.created_at);
      if (diff !== 0) return diff;
      return b.id - a.id;
    });

    retained.push(...list.slice(0, keepLatestPerName));

    for (const artifact of list.slice(keepLatestPerName)) {
      const ageMs = now - parseTimestamp(artifact.created_at);
      if (ageMs < minAgeDays * DAY_MS) {
        skipped.push({ artifact, reason: "younger_than_min_age" });
      } else {
        candidates.push(artifact);
      }
    }
  }

  retained.sort(
    (a, b) => artifactSize(b) - artifactSize(a) || a.name.localeCompare(b.name),
  );
  candidates.sort((a, b) => {
    const diff = parseTimestamp(a.created_at) - parseTimestamp(b.created_at);
    if (diff !== 0) return diff;
    return a.id - b.id;
  });

  return { retained, candidates, skipped };
}

/**
 * Remove candidates whose workflow run is not demonstrably completed.
 * Missing workflow metadata or an unreadable run status is skipped safely.
 *
 * @param {Array} candidates
 * @param {Map<number, string|null>|Record<string, string|null>} runStatuses
 */
export function filterByRunSafety(candidates, runStatuses) {
  const safe = [];
  const skipped = [];

  for (const artifact of candidates) {
    const run = artifact?.workflow_run;
    const runId = run && Number.isInteger(run.id) && run.id > 0 ? run.id : null;
    if (runId === null) {
      skipped.push({ artifact, reason: "missing_workflow_run" });
      continue;
    }

    const status =
      runStatuses instanceof Map
        ? runStatuses.get(runId)
        : runStatuses?.[String(runId)];

    if (typeof status !== "string" || status.trim() === "") {
      skipped.push({ artifact, reason: "missing_workflow_run_status" });
      continue;
    }
    if (status !== "completed") {
      skipped.push({ artifact, reason: `workflow_run_${status}` });
      continue;
    }
    safe.push(artifact);
  }

  return { safe, skipped };
}

export class HttpError extends Error {
  constructor(status, message, body) {
    super(message);
    this.name = "HttpError";
    this.status = status;
    this.body = body;
  }
}

function defaultSleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export class GitHubClient {
  constructor({
    token,
    repo,
    baseUrl = "https://api.github.com",
    fetchImpl = globalThis.fetch,
    sleepImpl = defaultSleep,
    maxAttempts = 3,
    retryBaseMs = 1000,
  }) {
    if (!token) throw new Error("GitHub token is required");
    if (!repo || !repo.includes("/")) throw new Error("GITHUB_REPOSITORY must be owner/repo");
    this.token = token;
    this.repo = repo;
    this.baseUrl = baseUrl.replace(/\/+$/, "");
    this.fetchImpl = fetchImpl;
    this.sleepImpl = sleepImpl;
    this.maxAttempts = Math.max(1, maxAttempts);
    this.retryBaseMs = retryBaseMs;
  }

  async request(method, path, { maxAttempts = this.maxAttempts } = {}) {
    const url = `${this.baseUrl}${path}`;
    let lastError = null;

    for (let attempt = 1; attempt <= maxAttempts; attempt += 1) {
      let response;
      try {
        response = await this.fetchImpl(url, {
          method,
          headers: {
            Accept: "application/vnd.github+json",
            Authorization: `Bearer ${this.token}`,
            "X-GitHub-Api-Version": "2022-11-28",
            "User-Agent": "agent1337-artifact-cleanup",
          },
        });
      } catch (error) {
        lastError = new Error(`${method} ${path} failed: ${error.message}`);
        if (attempt < maxAttempts) {
          await this.sleepImpl(this.retryBaseMs * 2 ** (attempt - 1));
          continue;
        }
        throw lastError;
      }

      if (response.ok) {
        if (response.status === 204 || response.status === 205) {
          return null;
        }
        const text = await response.text();
        if (text.trim() === "") return null;
        try {
          return JSON.parse(text);
        } catch {
          return null;
        }
      }

      let body = "";
      try {
        body = await response.text();
      } catch {
        body = "";
      }
      lastError = new HttpError(
        response.status,
        `${method} ${path} failed with HTTP ${response.status}`,
        body,
      );

      if (TRANSIENT_STATUS.has(response.status) && attempt < maxAttempts) {
        await this.sleepImpl(this.retryBaseMs * 2 ** (attempt - 1));
        continue;
      }
      throw lastError;
    }

    throw lastError ?? new Error(`${method} ${path} failed`);
  }

  async listArtifacts() {
    const all = [];
    const seen = new Set();

    for (let page = 1; page <= 1000; page += 1) {
      const data = await this.request(
        "GET",
        `/repos/${this.repo}/actions/artifacts?per_page=${ARTIFACTS_PER_PAGE}&page=${page}`,
      );
      const pageItems = Array.isArray(data?.artifacts) ? data.artifacts : [];
      const total =
        Number.isInteger(data?.total_count) && data.total_count >= 0
          ? data.total_count
          : null;

      for (const artifact of pageItems) {
        const id = artifact?.id;
        if (Number.isInteger(id)) {
          if (seen.has(id)) continue;
          seen.add(id);
        }
        all.push(artifact);
      }

      if (pageItems.length === 0) break;
      if (pageItems.length < ARTIFACTS_PER_PAGE) break;
      if (total !== null && all.length >= total) break;
    }

    return all;
  }

  async getRunStatus(runId) {
    try {
      const data = await this.request(
        "GET",
        `/repos/${this.repo}/actions/runs/${runId}`,
      );
      return typeof data?.status === "string" && data.status !== ""
        ? data.status
        : null;
    } catch (error) {
      if (error instanceof HttpError && error.status === 404) {
        return null;
      }
      return null;
    }
  }

  async deleteArtifact(artifactId) {
    await this.request(
      "DELETE",
      `/repos/${this.repo}/actions/artifacts/${artifactId}`,
    );
  }
}

function describeSkipped(skipped) {
  const counts = new Map();
  for (const entry of skipped) {
    const reason = entry.reason || "unknown";
    counts.set(reason, (counts.get(reason) ?? 0) + 1);
  }
  return [...counts.entries()].sort(([a], [b]) => a.localeCompare(b));
}

export function renderSummary(summary) {
  const lines = [];
  const {
    repo,
    dryRun,
    discovered,
    retained,
    candidates,
    skipped,
    attemptedDeletes,
    deleted,
    failedDeletes,
    reclaimedBytes,
    failureDetails = [],
  } = summary;

  lines.push("GitHub Actions Artifact Cleanup");
  lines.push("================================");
  lines.push("");
  lines.push(`Repository: ${repo}`);
  lines.push(`Mode: ${dryRun ? "DRY RUN" : "DELETE"}`);
  lines.push("");
  lines.push(`Artifacts discovered: ${discovered}`);
  lines.push(`Artifacts retained: ${retained.length}`);
  lines.push(`Artifacts eligible for deletion: ${candidates.length}`);
  lines.push(`Artifacts skipped: ${skipped.length}`);
  lines.push("");

  if (dryRun) {
    const reclaimable = candidates.reduce((sum, a) => sum + artifactSize(a), 0);
    lines.push(`Estimated storage to reclaim: ${formatBytes(reclaimable)}`);
  } else {
    lines.push(`Artifacts deleted successfully: ${deleted.length}`);
    lines.push(`Failed deletions: ${failedDeletes}`);
    lines.push(`Storage reclaimed: ${formatBytes(reclaimedBytes)}`);
    lines.push(`Deletion attempts: ${attemptedDeletes}`);
  }
  lines.push("");

  lines.push("Retained:");
  if (retained.length === 0) {
    lines.push("  (none)");
  } else {
    const width = Math.max(...retained.map((a) => a.name.length));
    for (const artifact of retained) {
      lines.push(`  ${artifact.name.padEnd(width)}  ${formatBytes(artifactSize(artifact))}`);
    }
  }
  lines.push("");

  if (dryRun) {
    lines.push("Deletion candidates:");
    if (candidates.length === 0) {
      lines.push("  (none)");
    } else {
      lines.push(`  ${candidates.length} outdated artifacts`);
      for (const artifact of candidates) {
        lines.push(
          `  - ${artifact.id} ${artifact.name} ${formatBytes(artifactSize(artifact))} created ${artifact.created_at}`,
        );
      }
    }
    lines.push("");
    lines.push("No artifacts were deleted (dry-run mode).");
  } else {
    lines.push("Deleted artifacts:");
    if (deleted.length === 0) {
      lines.push("  (none)");
    } else {
      for (const artifact of deleted) {
        lines.push(
          `  - ${artifact.id} ${artifact.name} ${formatBytes(artifactSize(artifact))}`,
        );
      }
    }
    lines.push("");
    if (failureDetails.length > 0) {
      lines.push("Failed deletions:");
      for (const failure of failureDetails) {
        lines.push(`  - ${failure.id} ${failure.name}: ${failure.error}`);
      }
      lines.push("");
    }
  }

  if (skipped.length > 0) {
    lines.push("Skipped artifacts:");
    for (const [reason, count] of describeSkipped(skipped)) {
      lines.push(`  - ${reason}: ${count}`);
    }
    lines.push("");
  }

  return lines.join("\n");
}

export async function runCleanup({
  client,
  repo,
  dryRun = true,
  keepLatestPerName = 1,
  minAgeDays = 7,
  now = Date.now(),
  log = console.log,
}) {
  validateOptions({ keepLatestPerName, minAgeDays });

  const artifacts = await client.listArtifacts();
  const plan = buildCleanupPlan(artifacts, { keepLatestPerName, minAgeDays, now });

  const runStatuses = new Map();
  const runIds = new Set();
  for (const artifact of plan.candidates) {
    const runId = artifact?.workflow_run?.id;
    if (Number.isInteger(runId) && runId > 0) {
      runIds.add(runId);
    }
  }
  for (const runId of runIds) {
    runStatuses.set(runId, await client.getRunStatus(runId));
  }

  const safety = filterByRunSafety(plan.candidates, runStatuses);
  const skipped = [...plan.skipped, ...safety.skipped];
  const eligible = safety.safe;

  const deleted = [];
  const failureDetails = [];
  let reclaimedBytes = 0;
  let attemptedDeletes = 0;

  if (!dryRun) {
    for (const artifact of eligible) {
      attemptedDeletes += 1;
      try {
        await client.deleteArtifact(artifact.id);
        deleted.push(artifact);
        reclaimedBytes += artifactSize(artifact);
        log(
          `Deleted artifact ${artifact.id} (${artifact.name}, ${formatBytes(artifactSize(artifact))})`,
        );
      } catch (error) {
        failureDetails.push({
          id: artifact.id,
          name: artifact.name,
          error: error?.message ?? String(error),
        });
        log(`Failed to delete artifact ${artifact.id} (${artifact.name}): ${error?.message ?? error}`);
      }
    }
  }

  const summary = {
    repo,
    dryRun,
    discovered: artifacts.length,
    retained: plan.retained,
    candidates: eligible,
    skipped,
    attemptedDeletes,
    deleted,
    failedDeletes: failureDetails.length,
    reclaimedBytes,
    failureDetails,
  };

  const text = renderSummary(summary);
  log("");
  log(text);

  return summary;
}

export function parseEnv(env) {
  const dryRunRaw = (env.DRY_RUN ?? "true").trim().toLowerCase();
  if (dryRunRaw !== "true" && dryRunRaw !== "false") {
    throw new Error(`DRY_RUN must be "true" or "false", got: ${env.DRY_RUN}`);
  }
  const keepLatestPerName = Number(env.KEEP_LATEST_PER_NAME ?? "1");
  const minAgeDays = Number(env.MIN_AGE_DAYS ?? "7");
  validateOptions({ keepLatestPerName, minAgeDays });
  return {
    dryRun: dryRunRaw === "true",
    keepLatestPerName,
    minAgeDays,
  };
}

async function main() {
  const repo = process.env.GITHUB_REPOSITORY;
  const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN;
  const options = parseEnv(process.env);

  const client = new GitHubClient({ token, repo });
  const summary = await runCleanup({
    client,
    repo,
    ...options,
  });

  if (!options.dryRun && summary.failedDeletes > 0) {
    console.error(
      `Completed with ${summary.failedDeletes} failed deletion(s); see log above.`,
    );
    process.exitCode = 1;
  }

  console.log(
    "Note: GitHub storage accounting can take several hours to refresh after deletion.",
  );
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((error) => {
    console.error(error?.stack ?? String(error));
    process.exitCode = 1;
  });
}
