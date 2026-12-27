package main

// Best-effort redaction for provider and MCP error text that may be
// returned to the UI or written to audit/logs. Credentials should never be
// echoed by well-behaved endpoints, but a misconfigured or hostile endpoint
// can reflect request headers/bodies. Redaction happens BEFORE truncation so
// a credential crossing the truncation boundary cannot leak partially.

import (
	"agent1337/internal/providerapi"
)

func redactSecretText(text string, secrets ...string) string {
	return providerapi.RedactText(text, secrets...)
}
