package main

// Best-effort redaction for provider and MCP error text that may be
// returned to the UI or written to audit/logs. Credentials should never be
// echoed by well-behaved endpoints, but a misconfigured or hostile endpoint
// can reflect request headers/bodies; redact known secret values and
// bearer-token-shaped substrings before surfacing any diagnostic text.

import (
	"regexp"
	"strings"
)

var bearerTokenPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{4,}`)

// redactSecretText replaces known secret values with their mask and
// redacts bearer-token-shaped substrings. For very short secrets it falls
// back to a generic message when the secret appears, to avoid noisy
// character corruption while still preventing disclosure.
func redactSecretText(text string, secrets ...string) string {
	out := bearerTokenPattern.ReplaceAllString(text, "Bearer [redacted]")
	for _, raw := range secrets {
		secret := strings.TrimSpace(raw)
		if secret == "" {
			continue
		}
		candidates := []string{secret}
		if len(secret) > 7 && strings.EqualFold(secret[:7], "bearer ") {
			token := strings.TrimSpace(secret[7:])
			if token != "" {
				candidates = append(candidates, token)
			}
		}
		for _, candidate := range candidates {
			if candidate == "" {
				continue
			}
			if len(candidate) < 4 {
				if strings.Contains(out, candidate) {
					return "request failed (sensitive details redacted)"
				}
				continue
			}
			out = strings.ReplaceAll(out, candidate, maskKey(candidate))
		}
	}
	return out
}
