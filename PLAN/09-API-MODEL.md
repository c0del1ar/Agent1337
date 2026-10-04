# 09 — Production Model: Developer API & Credit System

> Draft v1.1 · 2026-10-02 · Implemented 2026-10-04 (client side; see §6)

The plan for transitioning from the interim BYO-key model to a
**developer API with a credit system** — per decision S11 (`07-SECURITY.md` §4).

## 1. Architecture overview

```
Agent1337 (desktop client)
   │  1. activation: developer API key (the credential itself — no
   │     login/session-token exchange; decided at implementation, §6)
   │  2. every request: Authorization: Bearer <key>
   ▼
Developer API Gateway (OpenAI-compatible)  ──── credit metering ────► billing DB
   │  3. proxies /v1/chat/completions
   │  4. GET /api/me → identity + remaining credits + usage
   ▼
LLM Provider (developer-owned key, never reaches the client)
```

Principle: **credits are metered server-side** — the client is never trusted
for billing. A leaked key has limited impact (it is revoked server-side),
unlike a user's own LLM key.

**Product shape (confirmed by owner, 2026-10-04):** the user inputs ONLY
the API key. The endpoint is a constant baked into the binary, and the
model is chosen by the API developer — the client takes the gateway's
first `/v1/models` entry at activation. Credit balance and usage come
from the API (`GET /api/me`).

## 2. Minimal gateway endpoints

| Endpoint | Purpose |
|---|---|
| `POST /api/auth/login` | account/license key → session token (+expiry) |
| `POST /api/auth/logout` | revoke token |
| `GET  /api/me` | identity + remaining credits |
| `POST /v1/chat/completions` | OpenAI-compatible proxy (metering happens here) |
| `GET  /v1/models` | models the gateway offers |

## 3. Client changes

| Area | Now (production, shipped) |
|---|---|
| Endpoint | constant `providerapi.BaseURL` (`https://9roooter.aryakun.id/v1`); env `AGENT1337_API_BASE_URL` overrides for dev/test only |
| Auth | developer API key sent as `Authorization: Bearer <key>` on every request |
| Activation | `ProviderActivate(key)`: key validated via `GET /v1/models`; the gateway's first model is stored — the user never picks a model |
| Token storage | settings DB (S11: local plaintext, owner's machine); masked in UI; never in logs/audit (keyleak test enforces) |
| Provider UI | Settings → Developer API: one key field + Activate + Test + credits/usage display (`ProviderBalance` → `GET /api/me`) |
| Model | from the gateway's `/v1/models` at activation; empty until activated |

`llm.Client` does not change — the gateway is simply OpenAI-compatible.

## 4. Security

- **S6 still holds:** no master key in the binary — garble is not protection.
- Key revocation is server-side; the client surfaces 401/403 as
  "periksa/aktifkan ulang key di Settings" (friendly error mapping).
- Rate limiting + per-user quota at the gateway (server side).
- HTTPS mandatory; certificate pinning optional post-MVP.

## 5. Error mapping (shipped)

Gateway status → chat bubble (agent turns and workers):
- `402` → "Kredit Developer API habis — isi ulang di panel developer, lalu lanjutkan."
- `429` → "Developer API sedang membatasi laju — tunggu sebentar lalu coba lagi."
- `401/403` → "API key ditolak gateway — periksa atau aktifkan ulang key di Settings."
- Other errors pass through verbatim.

## 6. Implementation status (2026-10-04) & decisions

Shipped client-side: `internal/providerapi` (gateway client: models, /api/me,
typed errors), `ProviderActivate`/`ProviderBalance`/`ProviderTest` bindings,
Settings UI rewrite (key-only, credits display), constant-endpoint client
factory, friendly 402/429 mapping in agent turns and workers. BYO provider UI
is removed; the legacy `provider.base_url` setting is no longer read.

Decision taken at implementation: **no login→session-token exchange** — the
developer API key itself is the Bearer credential, matching the owner's
product intent ("user hanya input apikey"). If key-in-settings proves too
risky later, the session-token step can be added without UI changes (the
client would exchange the key once and store the token instead).

Server side (the gateway itself: auth, metering, billing DB, developer
panel) is NOT part of this repo and remains to be deployed. The client
is ready and tested against gateway fixtures. **Build plan for the
gateway lives in the gateway repo (`../agent1337gateway/GATEWAY-PLAN.md`)** — it is a thin
auth + metering + proxy in front of an upstream OpenAI-compatible API
(9router or similar), and its §1 contract is taken verbatim from the
shipped client code.
