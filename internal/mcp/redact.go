package mcp

// Redaction helpers for MCP diagnostics/errors/logs. Server stderr and HTTP
// error bodies are untrusted text and may echo environment variables or
// Authorization headers; strip known configured secrets and bearer-shaped
// tokens before text leaves the manager (UI, audit, app log, model error).

import (
	"net/url"
	"regexp"
	"strings"
)

var mcpBearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{4,}`)

func configSecretValues(cfg ServerConfig) []string {
	var out []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		out = append(out, v)
		if len(v) > 7 && strings.EqualFold(v[:7], "bearer ") {
			if token := strings.TrimSpace(v[7:]); token != "" {
				out = append(out, token)
			}
		}
	}
	for _, v := range cfg.Env {
		add(v)
	}
	for _, v := range cfg.Headers {
		add(v)
	}
	if u, err := url.Parse(cfg.URL); err == nil && u.User != nil {
		add(u.User.Username())
		if pw, ok := u.User.Password(); ok {
			add(pw)
		}
	}
	return out
}

// RedactConfigText removes configured credentials and bearer-shaped tokens
// from diagnostic text for one server config.
func RedactConfigText(text string, cfg ServerConfig) string {
	out := mcpBearerPattern.ReplaceAllString(text, "Bearer [redacted]")
	for _, secret := range configSecretValues(cfg) {
		if len(secret) < 4 {
			if strings.Contains(out, secret) {
				return "request failed (sensitive details redacted)"
			}
			continue
		}
		out = strings.ReplaceAll(out, secret, "[redacted]")
	}
	return out
}

// SanitizedURL removes URL userinfo and redacts common credential-bearing
// query parameters for display/audit. Configuration validation rejects new
// URLs with userinfo, so this is defense-in-depth for legacy configs.
func SanitizedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	q := u.Query()
	changed := false
	for key, values := range q {
		lk := strings.ToLower(key)
		if lk == "token" || lk == "access_token" || lk == "api_key" || lk == "apikey" ||
			lk == "key" || lk == "secret" || lk == "password" || strings.HasSuffix(lk, "_token") || strings.HasSuffix(lk, "_key") {
			for i := range values {
				if values[i] != "" {
					values[i] = "[redacted]"
					changed = true
				}
			}
			q[key] = values
		}
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	return u.String()
}
