# GATEWAY-PLAN — Developer API for Agent1337

> Status: **Draft v1.0** · Created: 2026-10-04
> Companion to `PLAN/09-API-MODEL.md` (client side, already shipped).
> The gateway does not exist yet — this is the build plan for it.
>
> **Status update 2026-10-04:** implemented as its own Go module at
> `gateway/` in this workspace (decision D2 adapted: separate module =
> separate deploy unit; move to its own git repo at push time if
> preferred). Slices 1, 2, 3, 4 and 6 are done and race-tested; slice 5
> (deploy behind Caddy) is operational work. Run instructions:
> `gateway/README.md`.

## 0. What this service IS and IS NOT

The Developer API gateway is a **thin auth + metering + proxy** in front
of upstream LLM APIs. It serves no models of its own.

```
Agent1337 desktop app (shipped)
   │  Authorization: Bearer <developer API key>
   ▼
Gateway  (this plan — deploy at https://9roooter.aryakun.id/v1)
   │  1. verify key        → 401/403 when bad/revoked
   │  2. check credits     → 402 when balance is insufficient
   │  3. rate limit        → 429 when over quota
   │  4. REPLACE auth with the upstream key, proxy the request
   │  5. meter usage from the upstream's report, decrement balance
   ▼
Upstream LLM API — ANY OpenAI-compatible router
   (9router, one-api/new-api, OpenAI, OpenRouter, a local vLLM, …)
```

**IS NOT:** a model host, a full billing product, an account system with
passwords. Keys are issued by the developer (you) — by CLI or admin
endpoint — and that is the entire identity model. This matches what the
client already implements (no login flow, key-as-Bearer; decision
recorded in PLAN/09 §6).

The upstream is **configuration, not code**: `UPSTREAM_BASE_URL` +
`UPSTREAM_API_KEY` point at 9router or any other OpenAI-compatible
endpoint. Switching upstreams is an env change.

## 1. Non-negotiable client contract

The desktop client (`internal/providerapi`, shipped 2026-10-04) already
speaks this contract. The gateway MUST match it exactly — these shapes
are taken from the client code and its tests:

| Endpoint | Auth | Client expectation |
|---|---|---|
| `GET /v1/models` | Bearer key | `200 {"data":[{"id":"model-name"}, …]}` — **the FIRST entry is what the app auto-selects at activation** (put the default model first). `401/403` = key rejected, `402` = no credits, `429` = throttled |
| `POST /v1/chat/completions` | Bearer key | OpenAI-compatible **streaming SSE** exactly as upstreams emit it (deltas, `finish_reason`, tool calls, `data: [DONE]`) — the gateway relays bytes, it must not rewrite the stream |
| `GET /api/me` | Bearer key | `200 {"id":"<key/account label>","credit_balance":<number>,"usage":{"requests":N,"credits_used":X,"tokens_in":N,"tokens_out":N}}` — all of `usage` is OPTIONAL; `credit_balance` may be an integer or decimal |

Status-code semantics the client maps to friendly chat messages
(`internal/agent/friendlyerr_test.go` pins these):

- `401` / `403` — key invalid or revoked → "check your key in Settings"
- `402` — insufficient credits → "top up at the developer panel"
- `429` — rate limited → "wait and retry"
- everything else passes through as a generic error

`credit_balance` is a plain number (float ok — the UI formats decimals).

## 2. Endpoints

### 2.1 Public (used by the app)

| Method | Path | Purpose |
|---|---|---|
| GET | `/v1/models` | the gateway's curated model list (see §4) |
| POST | `/v1/chat/completions` | proxied, metered chat (streaming) |
| GET | `/api/me` | key identity + credit balance + usage |

### 2.2 Admin (used only by you; protected by a separate ADMIN_TOKEN)

| Method | Path | Purpose |
|---|---|---|
| POST | `/admin/keys` | issue a key: `{label, initial_credits, max_requests_per_min?}` → returns the raw key ONCE |
| GET | `/admin/keys` | list keys: label, masked prefix, balance, totals, revoked flag |
| POST | `/admin/keys/:id/revoke` | revoke (client gets 403 immediately) |
| POST | `/admin/keys/:id/topup` | `{credits}` add balance |
| GET | `/admin/usage?key_id=` | usage log tail (transparency) |

No password login, no user self-service in v1. A web panel can wrap
these later; they are enough to run the business from a terminal.

## 3. Data model (SQLite, WAL — same philosophy as the app)

```sql
CREATE TABLE keys (
    id            TEXT PRIMARY KEY,
    label         TEXT NOT NULL,         -- "beta-tester-1"
    key_hash      TEXT NOT NULL UNIQUE,  -- argon2id(raw key); raw never stored
    key_prefix    TEXT NOT NULL,         -- first 6 chars, for display
    credits       REAL NOT NULL,         -- remaining balance
    revoked       INTEGER NOT NULL DEFAULT 0,
    rpm_limit     INTEGER,               -- NULL = global default
    created_at    INTEGER NOT NULL
);

CREATE TABLE usage_log (
    id          INTEGER PRIMARY KEY,
    key_id      TEXT NOT NULL REFERENCES keys(id),
    model       TEXT NOT NULL,
    requests    INTEGER NOT NULL DEFAULT 1,
    tokens_in   INTEGER NOT NULL,
    tokens_out  INTEGER NOT NULL,
    credits     REAL NOT NULL,           -- what this call cost
    status_code INTEGER NOT NULL,        -- upstream outcome
    ts          INTEGER NOT NULL
);
CREATE INDEX idx_usage_key_ts ON usage_log(key_id, ts);
```

`/api/me` is computed: `credits` from the keys row; `usage` aggregated
from `usage_log` (all-time in v1; windowed later).

**Key storage:** the gateway stores only `argon2id(raw)`. Looking a key
up is a hash of the incoming Bearer → lookup by `key_hash`. Display and
logs use `key_prefix` only. (The desktop client already never leaks its
stored key — its own test suite enforces that; the gateway holds the
same line.)

## 4. Model list & pricing

`/v1/models` is a **gateway-defined list**, not a blind passthrough of
the upstream's — the app takes entry #0 as its default, and you decide
what users may run. Configuration table (JSON file or `models` table):

```jsonc
[
  { "id": "gpt-4o-mini",          "upstream_id": "gpt-4o-mini",        "credits_per_1k_in": 0.005, "credits_per_1k_out": 0.015 },
  { "id": "deepseek-v3",          "upstream_id": "deepseek-chat",      "credits_per_1k_in": 0.001, "credits_per_1k_out": 0.002 }
]
```

- `id` is what the app sees; `upstream_id` is what goes to the upstream
  (the gateway rewrites `model` in the request body). This lets you
  rename/re-point models without touching clients.
- Pricing is per-1k-tokens in/out, in **credits** — a pure internal
  unit. 1 credit ≈ whatever you charge for it; the gateway never needs
  to know money.
- First row = default model (the app picks it at activation).

## 5. Request flow (chat completion)

```
1. Parse Bearer → hash → keys lookup. Missing/unknown/revoked → 401/403.
2. Cheap pre-check: credits > 0 (else 402), rate window (else 429).
   A minimum-balance threshold (e.g. cost of 1k out tokens) can gate
   long streams early — otherwise let it run and clamp at zero.
3. Rewrite body: model → upstream_id; inject
   "stream_options": {"include_usage": true}.
4. Proxy to UPSTREAM with UPSTREAM_API_KEY; relay SSE bytes to the
   client untouched as they arrive (no buffering — first-token latency
   stays the upstream's).
5. From the final usage chunk: tokens_in/out → cost via the model's
   price row → INSERT usage_log, UPDATE keys SET credits = credits - cost.
   If the upstream reports no usage (some don't with streaming): fall
   back to estimating tokens = ceil(bytes/4) per side, and LOG that the
   entry is estimated (a flag column can be added later if it matters).
6. Upstream failure → pass the status/body through to the client
   (it renders 5xx generically), and meter nothing.
```

Metering happens **after** the response — the pre-check in step 2 is a
guardrail, not the bill. A user can go slightly negative on their final
request; accept it (simplest correct model) and 402 the next one.

## 6. Rate limiting

Fixed-window per key in memory (authoritative) + the `rpm_limit` column:

- Default: 60 req/min per key (chat calls are long; this is generous).
- 429 body: `{"error":{"message":"rate limit","retry_after_s":N}}` —
  the client shows a friendly message without parsing the body, so the
  body shape is advisory.

## 7. Security

- HTTPS only (terminate at Caddy/nginx in front of the gateway; the
  domain `9roooter.aryakun.id` already implies a cert workflow).
- Admin endpoints: `Authorization: Bearer $ADMIN_TOKEN` (env), and
  bound/filtered so they are not what a leaked URL exposes publicly.
- Keys are long random (32 bytes base62 ≈ 50 chars), shown once at
  issuance, stored hashed.
- Request caps: max body 1 MB, max `max_tokens` per model row (a
  runaway agent must not drain a key in one call).
- No PII anywhere: labels are yours, usage rows are counters. Nothing
  to delete for GDPR beyond the key itself.
- Upstream key lives ONLY in gateway env (S6 holds: nothing secret in
  any client binary).

## 8. Stack & deployment

- **Go, single binary, stdlib `net/http`** — same no-CGO choice as the
  app; SSE proxying is `io.Copy` both ways with flushes.
- **SQLite via modernc.org/sqlite** (pure Go) — one file, WAL, backup
  by file copy. Enough for thousands of keys and millions of usage
  rows; a Postgres migration is a later config change, not a rewrite.
- Config via env: `LISTEN_ADDR`, `UPSTREAM_BASE_URL`, `UPSTREAM_API_KEY`,
  `ADMIN_TOKEN`, `GATEWAY_DB_PATH`, `MODELS_FILE`.
- Deploy: one systemd unit on the box behind Caddy
  (`9roooter.aryakun.id` → `127.0.0.1:8080`). Caddy does TLS.
- Repo layout proposal (separate repo or `gateway/` here — decision D2):
  `cmd/gateway/`, `internal/auth/`, `internal/proxy/`, `internal/store/`,
  `internal/admin/`.

## 9. Implementation order

| # | Slice | Done when |
|---|---|---|
| 1 | store + key issuance (admin CLI or endpoint) | a key can be created, listed, revoked, topped up |
| 2 | `/v1/models` + `/api/me` | the **client's own tests** (`internal/providerapi`) pass against a locally running gateway via `AGENT1337_API_BASE_URL=http://127.0.0.1:8080/v1` |
| 3 | chat proxy, streaming relay, no metering yet | the app completes a real chat turn through the gateway |
| 4 | metering + 402 pre-check + rate limit | balance decrements per turn; a zeroed key gets 402 |
| 5 | deploy behind Caddy with TLS | the shipped client activates against production with zero changes |
| 6 | hardening: caps, hashed keys, usage estimation fallback | ✅ done — 1 MB body cap, argon2id-hashed keys, per-model max_tokens cap, bytes/4 estimation fallback |

Slices 1–4 + 6: **implemented** (`gateway/` module: store/auth/models/
limiter/handlers/admin, 10 test functions incl. contract shapes, metering
math, SSE relay identity, 401/403/402/429 semantics — all under `-race`).

Slice 2 is deliberately before proxying: it makes the shipped client
fully activatable early, with chat still pointed at a dev upstream.

## 10. Testing strategy (mirror the client)

- The client's fixtures in `internal/providerapi/providerapi_test.go`
  and `provider_activation_test.go` ARE the contract tests — port them
  into the gateway's own suite (same JSON shapes, same status codes).
- SSE proxy test: fake upstream emits a scripted stream; assert the
  client receives byte-identical chunks and the usage row was written.
- Metering test: fixed price model, known token counts → exact balance.
- Race test the decrement path (`-race`), since balance updates are
  concurrent per key.

## 11. Decisions

| # | Decision | Reason |
|---|---|---|
| D1 | Key-as-Bearer, no session tokens | Matches shipped client; simplest thing that can bill; upgrade path documented in PLAN/09 §6 |
| D2 | Gateway lives in its own repo (linked from this one) | Different deploy cadence and secrets; the app repo stays closed-source product code |
| D3 | Credits metered post-response, floor-clamped at 0, 402 on next call | Pre-reserving streaming credits is complexity without honest gain |
| D4 | Model list is gateway-curated with per-model pricing | Entry #0 is the client's default — that choice should be deliberate, not upstream accident |
| D5 | SQLite first, Postgres later | Zero-ops start; schema is boring enough to migrate |
| D6 | Usage estimation fallback (bytes/4) when upstream omits stream usage | Keeps billing working across any OpenAI-compatible upstream |

## 12. Open questions (answer before slice 1)

1. Credit pricing in real terms — what does 1 credit cost the end user?
   (Only affects how you set `credits_per_1k_*`; code is agnostic.)
2. Does 9router report `usage` in streaming responses with
   `stream_options.include_usage`? (If unknown: build the estimation
   fallback first and verify with a live call during slice 3.)
3. Refund policy on upstream 5xx mid-stream (v1: no refund, metered by
   what was streamed; acceptable while you operate both ends).
