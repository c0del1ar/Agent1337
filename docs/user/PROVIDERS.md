# Provider configuration and connection testing

Agent1337 supports OpenAI-compatible and Anthropic Messages endpoints. Configure them in
**Settings → AI Runtime**. Saved Playbooks are edited in the Library's
**Playbooks** tab; the old Settings → Playbooks link redirects there.

## 1. Built-in Developer API

The built-in provider uses the app's Developer API endpoint.

1. Open **Settings → AI Runtime**.
2. Paste your API key and choose **Validate & activate**.
3. Activation calls the provider's `GET /v1/models` endpoint to validate the
   key and discover available models, then stores the selected model.
4. Use **Discover models** and select a model. Changes apply to subsequent turns across conversations.

The **Test endpoint** action verifies endpoint discovery with `GET /models`
and reports latency/success. It does not test a chat completion or billing;
**Credits & usage** is fetched separately from `GET /api/me` by the Refresh
control. Each check records an audit `provider.test` event with
the sanitized endpoint/model and failure classification, never the key.

### Key handling

- **Provider API keys are encrypted in local settings. The encryption key is
  stored in your operating system's keyring when available, with a local
  key-file fallback** (`<workspace>/.agent1337.key`, mode `0600`). Stored
  values use AES-256-GCM; legacy plaintext secret settings are sealed on
  workspace open.
- This is not a claim that the entire SQLite database is encrypted. Non-secret
  settings and conversation/task data remain normal local files; protect the
  workspace directory, key file, and backups with OS permissions.
- The key is masked in the UI and never returned in full to the frontend.
- The key is sent only to the configured provider endpoint, in the header its
  protocol expects (`Authorization: Bearer` for the managed Developer API and
  OpenAI-compatible Chat Completions; `x-api-key` for native Anthropic
  Messages). It is never logged and never written to the error text, UI, or
  audit trail.
- Provider HTTP requests reject redirects (including same-host and
  scheme/port downgrade redirects) rather than forwarding credentials.
- `AGENT1337_API_KEY` provides an environment override for the built-in
  provider when no custom provider is active and is not persisted to settings.
- `AGENT1337_API_BASE_URL` is a development/test endpoint override; treat it
  as an advanced/testing control.

## 2. Custom providers

Choose **Custom Anthropic-compatible endpoint** for servers that implement
the [Messages API](https://platform.claude.com/docs/en/api/messages/create).
For example, enter `https://api.anthropic.com/v1` for Anthropic or your
server’s equivalent API prefix. Omit the final `/messages` and `/models`.
The app sends `anthropic-version: 2023-06-01` and, when supplied, `x-api-key`
for both model discovery and chat. Use HTTPS for remote credentials.

The existing **Anthropic** hosted preset and **Custom OpenAI-compatible
endpoint** use Chat Completions and Bearer authentication. Select the format
your server expects. To change protocols, create a separate connection with
a unique name and enter its own key. The app never retries using another protocol.

Native Messages streams text and tool calls, accepts image inputs, and sends
tool results on follow-up turns. It requests up to 4,096 output tokens per
response. The OpenAI thinking effort preference does not apply to Messages.

For Chat Completions, model discovery can report the accepted values in
`capabilities.reasoning_effort.levels` on each model. Agent1337 applies the
saved preference when the active model advertises that level in the current
session. Use **Refresh model capabilities** in the Composer to check again.
When levels are unavailable, Auto uses the provider’s default.

Model discovery can also report a total context window (`context_length`)
or an input-only limit (`max_input_tokens`). Agent1337 uses those limits to
tighten the input budget for the selected model during the current session.
It reserves space for generation when the provider reports a total window.
Use **Discover models** or **Test endpoint** to refresh the metadata. If the
provider leaves limits out, Agent1337 uses its default estimate.
[OpenRouter model metadata](https://openrouter.ai/docs/api/api-reference/models/list-all-models-and-their-properties) · [Claude model metadata](https://platform.claude.com/docs/en/api/models/list)

The input budget shown in **Context adjusted for this turn** is an estimate
derived from these limits, not a token count reported by the provider. When
a request would exceed the budget, older history is summarized and earlier
tool exchanges from the current turn are shortened so the turn can continue.
Summary requests use the route the turn captured when it started, including
its model and credential; the summarizer never resolves the active provider
again, so switching providers mid-turn cannot redirect a summary request.
The new provider applies from the next turn. Existing history, including a
summary saved under a previous provider, is sent to the new provider as
context on that next turn. After a failed summary request, further summary
requests for that conversation pause for one minute.

Model discovery can report image input support. The Composer blocks **Send
image** only when the active model reports that it cannot accept images, and
shows the capability as unknown when the provider does not report it.

In **Settings → AI Runtime**, choose **Add provider**.

1. Choose a hosted service, local preset or one of the two custom formats.
2. Enter the name and base URL including the API version prefix. Hosted presets
   require a key. Choose **Save & continue** to store the inactive connection
   and request its model list. Leaving setup now keeps the saved entry.
3. Select an offered model. **Save only** leaves this connection inactive.
   **Save & use for new turns** saves the model and checks the endpoint before
   switching. If discovery fails, you can save a manual ID and retry activation.
   A failed switch leaves the previous route in place.

Activation calls `<baseUrl>/models` with the saved endpoint's credential.

  - a successful discovery must include the selected model (or selects the
    first offered model) before activation is `Endpoint verified`;
  - `401`/`403` always blocks as `Auth failed`;
  - transport, timeout, TLS, `5xx`, malformed responses, and redirects block
    without changing the active provider;
  - only genuinely unsupported discovery (`404`/`405`/`501`) with a manual
    model offers a short-lived, one-time confirmation. Confirming activates
    the route as **Active · not verified**; no endpoint verification is
    implied.
- Switch, edit, or deactivate the active provider. Editing a stored key never
  pre-fills the real value.
- Credential preservation is bound to provider identity **and** canonical
  endpoint equivalence (scheme/host case, default port, trailing slash/dot
  path normalization). Saving an empty/masked value preserves the stored key
  only for the same equivalent endpoint; entering a new value replaces it.
- Changing the endpoint requires an explicit decision: enter a replacement
  key, or choose to clear the saved key and continue without one. The UI and
  backend both enforce this; masked placeholders are never stored.
- A custom provider cannot target the managed Agent1337 Developer API
  endpoint, and base URLs containing userinfo (`user:pass@host`), query
  strings, or fragments are rejected.

Custom provider configuration (including keys) is stored in the same
encrypted local settings path, masked in UI responses, and excluded from
audit and error text. A custom provider can have an empty key for local
servers without authentication.

## 3. Verification states and testing

Verification is **session-only evidence**; it is never persisted to SQLite.
After restart the active route is **Active · not checked** until a real check
succeeds. States are separate from configuration/active state:

- **Not configured** — no usable managed API key and no active custom provider
- **Active · not checked** — configured route with no session evidence yet
- **Endpoint verified** — `/models` succeeded and the selected model is offered
- **Active · not verified** — manual-model activation after explicit confirmation
- **Authentication failed / Connection failed / Model unavailable / Redirect blocked /
  Request timed out / Verification unavailable** — classified failures that block
  activation and preserve the previously active provider where applicable

Use **Test endpoint** after activating a provider. The composer model picker
changes the saved model for the active connection across conversations on subsequent turns.
**Manage providers** opens AI Runtime. Library → Integrations shows read-only status,
masked facts and links to Settings. All three share route and verification updates. Errors in UI copy use
consistent English recovery guidance and never include raw credentials or
uncontrolled upstream bodies.

For the security boundary, see
[../../DESIGN/SECURITY.md](../../DESIGN/SECURITY.md) §5 and §7.
