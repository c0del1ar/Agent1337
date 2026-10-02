# 09 — Production Model: Developer API & Credit System

> Draft v1.1 · 2026-10-02

The plan for transitioning from the interim BYO-key model to a
**developer API with a credit system** — per decision S11 (`07-SECURITY.md` §4).

## 1. Architecture overview

```
Agent1337 (desktop client)
   │  1. login/activation (account or license key)
   │  2. receive a session token (revocable)
   ▼
Developer API Gateway (OpenAI-compatible)  ──── credit metering ────► billing DB
   │  3. proxies /v1/chat/completions
   ▼
LLM Provider (developer-owned key, never reaches the client)
```

Principle: **credits are metered server-side** — the client is never trusted
for billing. A leaked token has limited impact (it is revoked server-side),
unlike a user's own LLM key.

## 2. Minimal gateway endpoints

| Endpoint | Purpose |
|---|---|
| `POST /api/auth/login` | account/license key → session token (+expiry) |
| `POST /api/auth/logout` | revoke token |
| `GET  /api/me` | identity + remaining credits |
| `POST /v1/chat/completions` | OpenAI-compatible proxy (metering happens here) |
| `GET  /v1/models` | models the gateway offers |

## 3. Client changes

| Area | Now (interim) | Production |
|---|---|---|
| Endpoint | user-supplied (Settings) | constant, built into the binary |
| Auth | user API key | login → session token |
| Token storage | — | settings DB (or keychain if warranted; decided at implementation) |
| Provider UI | base URL/model/key | login screen + remaining-credit indicator |
| Model | user-chosen | from the gateway's `/v1/models` |

`llm.Client` does not change — the gateway is simply OpenAI-compatible.

## 4. Security

- **S6 still holds:** no master key in the binary — garble is not protection.
- Tokens: short expiry + refresh; per-user revocation from the developer panel.
- Rate limiting + per-user quota at the gateway.
- HTTPS mandatory; certificate pinning optional post-MVP.

## 5. Implementation order (once the backend is built)

1. Gateway: auth + proxy + metering (server side).
2. Client: login/activation screen + token storage + credit indicator.
3. Client: move the endpoint to a constant; hide the BYO-key provider UI
   (mark deprecated, remove in a later version).
4. Error mapping: 402/429 from the gateway → a friendly out-of-credit /
   rate-limited message in the chat bubble.
