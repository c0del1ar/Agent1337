import test from "node:test";
import assert from "node:assert/strict";

import {
  buildCleanupPlan,
  filterByRunSafety,
  GitHubClient,
  parseEnv,
  renderSummary,
  runCleanup,
  formatBytes,
  DAY_MS,
} from "./cleanup-artifacts.mjs";

const NOW = Date.parse("2026-12-23T12:00:00Z");

function art(id, name, createdAt, size, extra = {}) {
  return {
    id,
    name,
    created_at: createdAt,
    size_in_bytes: size,
    expired: false,
    workflow_run: { id: 1000 + id },
    ...extra,
  };
}

function fakeResponse(status, body) {
  return {
    ok: status >= 200 && status < 300,
    status,
    async text() {
      if (body === undefined || body === null) return "";
      return typeof body === "string" ? body : JSON.stringify(body);
    },
  };
}

function makeRecordingClient(responses) {
  const calls = [];
  const client = {
    async listArtifacts() {
      calls.push({ method: "GET", path: "listArtifacts" });
      return responses.artifacts ?? [];
    },
    async getRunStatus(runId) {
      calls.push({ method: "GET", path: `run/${runId}` });
      return responses.runs instanceof Map
        ? responses.runs.get(runId) ?? null
        : responses.runs?.[String(runId)] ?? null;
    },
    async deleteArtifact(id) {
      calls.push({ method: "DELETE", path: `artifact/${id}` });
      const behavior = responses.deletes?.[String(id)];
      if (behavior instanceof Error) throw behavior;
      if (behavior === "fail") throw new Error(`HTTP 500 for artifact ${id}`);
      return null;
    },
  };
  return { client, calls };
}

test("groups by name, sorts newest first, retains newest per name", () => {
  const artifacts = [
    art(1, "agent1337-Windows", "2026-11-12T06:00:00Z", 50 * 1024 * 1024),
    art(2, "agent1337-Windows", "2026-12-02T16:00:00Z", 55 * 1024 * 1024),
    art(3, "agent1337-Windows", "2026-12-03T08:00:00Z", 54 * 1024 * 1024),
    art(4, "agent1337-Linux", "2026-11-12T06:00:00Z", 230 * 1024 * 1024),
    art(5, "agent1337-Linux", "2026-12-03T08:00:00Z", 77 * 1024 * 1024),
    art(6, "agent1337-macOS", "2026-11-12T06:00:00Z", 125 * 1024 * 1024),
    art(7, "agent1337-macOS", "2026-12-03T08:00:00Z", 40 * 1024 * 1024),
  ];

  const plan = buildCleanupPlan(artifacts, {
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
  });

  assert.deepEqual(
    plan.retained.map((a) => a.id).sort((a, b) => a - b),
    [3, 5, 7],
  );
  assert.deepEqual(
    plan.candidates.map((a) => a.id).sort((a, b) => a - b),
    [1, 2, 4, 6],
  );
  assert.equal(plan.skipped.length, 0);
});

test("keeps configured number of newest artifacts per name", () => {
  const artifacts = [
    art(1, "build", "2026-12-01T00:00:00Z", 10),
    art(2, "build", "2026-12-02T00:00:00Z", 10),
    art(3, "build", "2026-12-03T00:00:00Z", 10),
  ];

  const plan = buildCleanupPlan(artifacts, {
    keepLatestPerName: 2,
    minAgeDays: 1,
    now: NOW,
  });

  assert.deepEqual(plan.retained.map((a) => a.id).sort(), [2, 3]);
  assert.deepEqual(plan.candidates.map((a) => a.id), [1]);
});

test("never deletes artifacts younger than min_age_days", () => {
  const artifacts = [
    art(1, "build", new Date(NOW - 2 * DAY_MS).toISOString(), 10),
    art(2, "build", new Date(NOW - 6 * DAY_MS).toISOString(), 10),
    art(3, "build", new Date(NOW - 10 * DAY_MS).toISOString(), 10),
  ];

  const plan = buildCleanupPlan(artifacts, {
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
  });

  assert.deepEqual(plan.retained.map((a) => a.id), [1]);
  assert.deepEqual(plan.candidates.map((a) => a.id), [3]);
  assert.deepEqual(plan.skipped.map((s) => s.reason), ["younger_than_min_age"]);
});

test("excludes expired artifacts", () => {
  const artifacts = [
    art(1, "build", "2026-11-01T00:00:00Z", 10, { expired: true }),
    art(2, "build", "2026-12-01T00:00:00Z", 10),
  ];

  const plan = buildCleanupPlan(artifacts, {
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
  });

  assert.deepEqual(plan.retained.map((a) => a.id), [2]);
  assert.equal(plan.candidates.length, 0);
  assert.deepEqual(plan.skipped.map((s) => s.reason), ["expired"]);
});

test("handles empty artifact list", () => {
  const plan = buildCleanupPlan([], {
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
  });
  assert.deepEqual(plan, { retained: [], candidates: [], skipped: [] });

  const text = renderSummary({
    repo: "o/r",
    dryRun: true,
    discovered: 0,
    retained: [],
    candidates: [],
    skipped: [],
    attemptedDeletes: 0,
    deleted: [],
    failedDeletes: 0,
    reclaimedBytes: 0,
  });
  assert.match(text, /Artifacts discovered: 0/);
  assert.match(text, /Retained:\n  \(none\)/);
});

test("slowly handles malformed and missing metadata", () => {
  const artifacts = [
    null,
    {},
    { id: -1, name: "bad", created_at: "2026-10-01T00:00:00Z" },
    { id: 10, created_at: "2026-10-01T00:00:00Z" },
    { id: 11, name: "build", created_at: "not-a-date" },
    art(12, "build", "2026-10-01T00:00:00Z", 10),
  ];

  const plan = buildCleanupPlan(artifacts, {
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
  });

  assert.deepEqual(plan.retained.map((a) => a.id), [12]);
  assert.equal(plan.candidates.length, 0);
  assert.deepEqual(
    plan.skipped.map((s) => s.reason).sort(),
    [
      "invalid_artifact_id",
      "invalid_artifact_id",
      "invalid_created_at",
      "malformed_metadata",
      "missing_name",
    ].sort(),
  );
});

test("deduplicates artifact ids across pages", () => {
  const artifacts = [
    art(1, "build", "2026-10-01T00:00:00Z", 10),
    art(1, "build", "2026-10-01T00:00:00Z", 10),
    art(2, "build", "2026-12-01T00:00:00Z", 10),
  ];
  const plan = buildCleanupPlan(artifacts, {
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
  });
  assert.deepEqual(plan.retained.map((a) => a.id), [2]);
  assert.deepEqual(plan.candidates.map((a) => a.id), [1]);
});

test("skips candidates with in-progress, queued, or missing run metadata", () => {
  const candidates = [
    art(1, "build", "2026-10-01T00:00:00Z", 10, { workflow_run: { id: 101 } }),
    art(2, "build", "2026-10-01T00:00:00Z", 10, { workflow_run: { id: 102 } }),
    art(3, "build", "2026-10-01T00:00:00Z", 10, { workflow_run: { id: 103 } }),
    art(4, "build", "2026-10-01T00:00:00Z", 10, { workflow_run: null }),
    art(5, "build", "2026-10-01T00:00:00Z", 10, { workflow_run: { id: 105 } }),
    art(6, "build", "2026-10-01T00:00:00Z", 10, { workflow_run: { id: 106 } }),
  ];
  const statuses = new Map([
    [101, "completed"],
    [102, "in_progress"],
    [103, "queued"],
    [105, null],
    [106, "completed"],
  ]);

  const { safe, skipped } = filterByRunSafety(candidates, statuses);

  assert.deepEqual(safe.map((a) => a.id), [1, 6]);
  assert.deepEqual(
    skipped.map((s) => [s.artifact.id, s.reason]),
    [
      [2, "workflow_run_in_progress"],
      [3, "workflow_run_queued"],
      [4, "missing_workflow_run"],
      [5, "missing_workflow_run_status"],
    ],
  );
});

test("dry_run never issues DELETE requests", async () => {
  const artifacts = [
    art(1, "build", "2026-10-01T00:00:00Z", 100),
    art(2, "build", "2026-12-01T00:00:00Z", 100),
  ];
  const runs = new Map([[1001, "completed"], [1002, "completed"]]);
  const { client, calls } = makeRecordingClient({ artifacts, runs });
  const logs = [];

  const summary = await runCleanup({
    client,
    repo: "c0del1ar/Agent1337",
    dryRun: true,
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
    log: (line) => logs.push(line),
  });

  assert.equal(calls.some((c) => c.method === "DELETE"), false);
  assert.equal(summary.deleted.length, 0);
  assert.equal(summary.candidates.length, 1);
  assert.match(logs.join("\n"), /No artifacts were deleted \(dry-run mode\)/);
});

test("delete mode deletes only eligible artifacts, continues after failure", async () => {
  const artifacts = [
    art(1, "alpha", "2026-10-01T00:00:00Z", 100),
    art(2, "alpha", "2026-10-02T00:00:00Z", 200),
    art(3, "alpha", "2026-12-01T00:00:00Z", 300),
    art(4, "beta", "2026-09-01T00:00:00Z", 400),
    art(5, "beta", "2026-12-02T00:00:00Z", 500),
  ];
  const runs = new Map([
    [1001, "completed"],
    [1002, "completed"],
    [1003, "completed"],
    [1004, "completed"],
    [1005, "completed"],
  ]);
  const { client, calls } = makeRecordingClient({
    artifacts,
    runs,
    deletes: { "2": "fail" },
  });

  const summary = await runCleanup({
    client,
    repo: "c0del1ar/Agent1337",
    dryRun: false,
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
    log: () => {},
  });

  assert.deepEqual(
    calls.filter((c) => c.method === "DELETE").map((c) => c.path),
    ["artifact/4", "artifact/1", "artifact/2"],
  );
  assert.deepEqual(summary.deleted.map((a) => a.id), [4, 1]);
  assert.equal(summary.failedDeletes, 1);
  assert.equal(summary.reclaimedBytes, 500);
  assert.equal(summary.retained.length, 2);
  assert.deepEqual(summary.retained.map((a) => a.id).sort(), [3, 5]);
});

test("API delete failures propagate from client", async () => {
  const methods = [];
  const fetchImpl = async (url, init) => {
    methods.push(`${init.method} ${url}`);
    if (init.method === "DELETE") {
      return fakeResponse(422, { message: "Cannot delete" });
    }
    return fakeResponse(200, { total_count: 1, artifacts: [] });
  };

  const client = new GitHubClient({
    token: "t",
    repo: "o/r",
    fetchImpl,
    sleepImpl: async () => {},
  });

  await assert.rejects(
    client.deleteArtifact(123),
    (error) => error.status === 422,
  );
  assert.equal(methods.length, 1);
});

test("transient DELETE failure is retried", async () => {
  let deleteCalls = 0;
  const fetchImpl = async (url, init) => {
    if (init.method === "DELETE") {
      deleteCalls += 1;
      if (deleteCalls === 1) return fakeResponse(503, "unavailable");
      return fakeResponse(204, null);
    }
    return fakeResponse(200, {});
  };

  const client = new GitHubClient({
    token: "t",
    repo: "o/r",
    fetchImpl,
    sleepImpl: async () => {},
  });

  await client.deleteArtifact(123);
  assert.equal(deleteCalls, 2);
});

test("pagination retrieves every page of artifacts", async () => {
  const pageOne = Array.from({ length: 100 }, (_, index) => ({
    id: index + 1,
    name: "build",
    created_at: "2026-10-01T00:00:00Z",
    size_in_bytes: 1,
    expired: false,
    workflow_run: { id: 1 },
  }));
  const pageTwo = Array.from({ length: 3 }, (_, index) => ({
    id: 101 + index,
    name: "build",
    created_at: "2026-10-01T00:00:00Z",
    size_in_bytes: 1,
    expired: false,
    workflow_run: { id: 1 },
  }));

  const requestedUrls = [];
  const fetchImpl = async (url) => {
    requestedUrls.push(url);
    const page = new URL(url).searchParams.get("page");
    if (page === "1") {
      return fakeResponse(200, { total_count: 103, artifacts: pageOne });
    }
    if (page === "2") {
      return fakeResponse(200, { total_count: 103, artifacts: pageTwo });
    }
    return fakeResponse(200, { total_count: 103, artifacts: [] });
  };

  const client = new GitHubClient({
    token: "t",
    repo: "o/r",
    fetchImpl,
    sleepImpl: async () => {},
  });

  const artifacts = await client.listArtifacts();
  assert.equal(artifacts.length, 103);
  assert.equal(requestedUrls.length, 2);
  assert.match(requestedUrls[0], /per_page=100&page=1/);
  assert.match(requestedUrls[1], /per_page=100&page=2/);
});

test("uses only actions artifact and run endpoints", async () => {
  const urls = [];
  const fetchImpl = async (url, init) => {
    urls.push(`${init.method} ${url}`);
    if (init.method === "DELETE") return fakeResponse(204, null);
    const parsed = new URL(url);
    if (parsed.pathname.endsWith("/actions/artifacts")) {
      return fakeResponse(200, {
        total_count: 2,
        artifacts: [
          art(1, "build", "2026-10-01T00:00:00Z", 100),
          art(2, "build", "2026-12-01T00:00:00Z", 100),
        ],
      });
    }
    if (parsed.pathname.includes("/actions/runs/")) {
      return fakeResponse(200, { status: "completed" });
    }
    return fakeResponse(404, {});
  };

  const client = new GitHubClient({
    token: "t",
    repo: "c0del1ar/Agent1337",
    fetchImpl,
    sleepImpl: async () => {},
  });

  await runCleanup({
    client,
    repo: "c0del1ar/Agent1337",
    dryRun: false,
    keepLatestPerName: 1,
    minAgeDays: 7,
    now: NOW,
    log: () => {},
  });

  assert.ok(urls.length >= 3);
  for (const call of urls) {
    const path = new URL(call.split(" ")[1]).pathname;
    assert.match(
      path,
      /^\/repos\/c0del1ar\/Agent1337\/actions\/(artifacts|runs)(\/|$)/,
    );
    assert.doesNotMatch(path, /\/releases|\/contents|\/packages|\/caches/);
  }
});

test("parseEnv validates workflow_dispatch inputs", () => {
  assert.deepEqual(
    parseEnv({
      DRY_RUN: "true",
      KEEP_LATEST_PER_NAME: "1",
      MIN_AGE_DAYS: "7",
    }),
    { dryRun: true, keepLatestPerName: 1, minAgeDays: 7 },
  );
  assert.deepEqual(
    parseEnv({
      DRY_RUN: "false",
      KEEP_LATEST_PER_NAME: "2",
      MIN_AGE_DAYS: "14",
    }),
    { dryRun: false, keepLatestPerName: 2, minAgeDays: 14 },
  );
  assert.throws(() => parseEnv({ DRY_RUN: "yes" }), /DRY_RUN/);
  assert.throws(
    () => parseEnv({ KEEP_LATEST_PER_NAME: "-1" }),
    /keep_latest_per_name/,
  );
  assert.throws(() => parseEnv({ MIN_AGE_DAYS: "abc" }), /min_age_days/);
});

test("formatBytes uses MiB and GiB consistently", () => {
  assert.equal(formatBytes(77.03 * 1024 * 1024), "77.03 MiB");
  assert.equal(formatBytes(2 * 1024 * 1024 * 1024), "2.00 GiB");
});
