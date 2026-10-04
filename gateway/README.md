# Agent1337 Developer API Gateway

Implementasi `GATEWAY-PLAN.md` (repo root di atas): auth + metering +
proxy tipis di depan upstream OpenAI-compatible (9router / one-api /
OpenAI / vLLM — apa pun). Tidak melayani model sendiri.

## Run

```sh
export LISTEN_ADDR=127.0.0.1:8080
export GATEWAY_DB_PATH=gateway.db
export UPSTREAM_BASE_URL=https://9router.example/v1   # upstream mana pun
export UPSTREAM_API_KEY=sk-upstream-key
export ADMIN_TOKEN=$(openssl rand -hex 24)
export MODELS_FILE=models.json

go run ./cmd/gateway
```

## models.json

```jsonc
[
  // Entri PERTAMA = model default yang dipilih klien desktop saat aktivasi.
  { "id": "gpt-4o-mini",  "upstream_id": "gpt-4o-mini",  "credits_per_1k_in": 0.005, "credits_per_1k_out": 0.015, "max_tokens": 16000 },
  { "id": "deepseek-v3",  "upstream_id": "deepseek-chat", "credits_per_1k_in": 0.001, "credits_per_1k_out": 0.002 }
]
```

`id` = yang dilihat klien; `upstream_id` = yang dikirim ke upstream
(gateway menulis-ulang `model`). Harga dalam **kredit** per 1k token.

## Admin (raw key dikembalikan SEKALI saat issue)

```sh
H="Authorization: Bearer $ADMIN_TOKEN"
curl -s -H "$H" -d '{"label":"beta-1","credits":50}' localhost:8080/admin/keys
curl -s -H "$H" localhost:8080/admin/keys
curl -s -X POST -H "$H" localhost:8080/admin/keys/<id>/topup -d '{"credits":100}'
curl -s -X POST -H "$H" localhost:8080/admin/keys/<id>/revoke
curl -s -H "$H" "localhost:8080/admin/usage?limit=20"
```

## Kontrak klien (yang sudah diimplementasi aplikasi desktop)

- `GET /v1/models` → `{"data":[{"id":…}, …]}` — entri pertama = default.
- `POST /v1/chat/completions` → proxy SSE utuh + metering.
- `GET /api/me` → `{"id":label,"credit_balance":N,"usage":{…}}`.
- `401` key salah · `403` revoked · `402` kredit habis · `429` rate limit.

## Uji dengan klien desktop sendiri

```sh
AGENT1337_API_BASE_URL=http://127.0.0.1:8080/v1 ./agent1337
```
(kemudian Settings → Developer API → paste raw key hasil `/admin/keys`)

## Keamanan

- Raw key disimpan HANYA sebagai argon2id hash; prefix 6 char untuk tampilan.
- Body cap 1 MB; `max_tokens` cap per model; rate limit fixed-window per key.
- Metering post-response, saldo floor-clamp 0, 402 pada call berikutnya (D3).
- Upstream key hanya di env gateway (S6 — tidak ada rahasia di binari klien).
