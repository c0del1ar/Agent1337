# Provider configuration and connection testing

Agent1337 talks to an OpenAI-compatible model provider. Configure it in
**Settings → API & Provider**.

## 1. Built-in Developer API

The built-in provider uses the app's Developer API endpoint.

1. Open **Settings → API & Provider**.
2. Paste your API key and activate it.
3. Activation calls the provider's `GET /v1/models` endpoint to validate the
   key and discover available models, then stores the selected model.
4. Pick or switch the active model from the composer's model flyout.

The **Test connection** action validates the stored key and endpoint
reachability and reports latency/success. It records an audit
`provider.test` event with the endpoint/model, never the key.

### Key handling

- The key is stored **locally in plaintext** in the workspace SQLite settings
  table (this is an explicit current design decision; do not assume
  encryption-at-rest for settings).
- The key is masked in the UI and never returned in full to the frontend.
- The key is sent as a Bearer token to the configured provider endpoint only;
  it is never logged and never written to the audit trail.
- `AGENT1337_API_KEY` provides an environment override for the built-in
  provider when no custom provider is active and is not persisted to settings.
- `AGENT1337_API_BASE_URL` is a development/test endpoint override; treat it
  as an advanced/testing control.

## 2. Custom OpenAI-compatible providers

Custom providers let you point at your own OpenAI-compatible endpoint
(Ollama, LM Studio, OpenRouter, vLLM, hosted gateways, and similar).

In **Settings → API & Provider** you can:

- Add a provider from a preset catalog (one click fills a provider form; you
  supply your own key) or configure a custom endpoint manually.
- Set a display name, base URL (`http(s)://host[:port]/...`, without
  `/chat/completions`), optional API key, and model.
- Activate the provider. Activation calls `<baseUrl>/models`; if that list is
  unavailable, activation is allowed only when you explicitly provide a model
  name, and the unverified-model path is recorded in audit.
- Switch, edit, or deactivate the active provider. Editing a stored key never
  pre-fills the real value; saving an empty/masked value preserves the stored
  key, while entering a new value replaces it.

Base URLs containing embedded userinfo (`user:pass@host`) are rejected — put
credentials in the API key field instead. A custom provider can have an empty
key for local servers without authentication.

Custom provider keys are stored in the same local settings storage
(plaintext), masked in UI responses, and excluded from the audit trail.

## 3. Testing and troubleshooting

- Use **Test connection** after activating a provider. If the endpoint is
  unreachable or rejects the key, the UI shows the error with secrets
  redacted.
- If model discovery fails but you know the model name, enter the model
  explicitly for a custom provider.
- The composer model picker reflects the active provider's models; switching
  providers/keys may require refreshing or re-activating.
- Request/response behavior is OpenAI-compatible streaming; the payload sent
  to the provider is described in
  [DATA_PRIVACY_TROUBLESHOOTING.md](DATA_PRIVACY_TROUBLESHOOTING.md).

For the security boundary, see
[../../DESIGN/SECURITY.md](../../DESIGN/SECURITY.md) §5 and §7.
