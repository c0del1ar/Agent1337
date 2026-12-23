package tools

// urls.go — one shared reader/validator for registry.ParamURL params.
//
// The gateway finalizes every ParamURL after validation into []string
// (gateway.finalizeURLs): comma/newline strings are split, task:<id>
// references are expanded, and http(s) scheme + host are checked. Direct
// unit/dev calls may still pass a single string, so both forms are
// accepted here. A single-target operation must never silently pick one
// entry out of several — that masks a gateway contract violation.

import (
	"fmt"
	"net/url"
	"strings"
)

// urlParams returns the validated URLs in a ParamURL parameter. Missing,
// nil, empty-string and empty-slice values yield an empty slice and nil
// error so callers keep their existing "targets kosong" / required
// diagnostics. Multiple URLs are allowed for list-valued parameters.
func urlParams(params map[string]any, key string) ([]string, error) {
	raw, ok := params[key]
	if !ok || raw == nil {
		return nil, nil
	}
	var entries []string
	switch v := raw.(type) {
	case []string:
		entries = v
	case string:
		entries = splitURLParamString(v)
	default:
		return nil, fmt.Errorf("parameter %q harus string atau []string URL", key)
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if err := validateToolURL(entry); err != nil {
			return nil, fmt.Errorf("parameter %q: %w", key, err)
		}
		out = append(out, entry)
	}
	return out, nil
}

// singleURLParam returns exactly one validated URL for a single-target
// ParamURL parameter. It accepts the gateway-shaped []string and the
// legacy direct-call string form, rejects multiple values instead of
// choosing one, and rejects missing/empty/invalid values.
func singleURLParam(params map[string]any, key string) (string, error) {
	urls, err := urlParams(params, key)
	if err != nil {
		return "", err
	}
	switch len(urls) {
	case 0:
		return "", fmt.Errorf("%s kosong", key)
	case 1:
		return urls[0], nil
	default:
		return "", fmt.Errorf("parameter %q hanya menerima satu URL (dapat %d)", key, len(urls))
	}
}

func splitURLParamString(raw string) []string {
	var out []string
	for _, entry := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	}) {
		entry = strings.TrimSpace(entry)
		if i := strings.Index(entry, "#"); i >= 0 {
			entry = strings.TrimSpace(entry[:i])
		}
		if entry != "" {
			out = append(out, entry)
		}
	}
	return out
}

func validateToolURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("URL %q tidak valid", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("URL %q: scheme %q tidak diizinkan (hanya http/https)", raw, u.Scheme)
	}
	if u.Host == "" || u.Hostname() == "" {
		return fmt.Errorf("URL %q tidak punya host", raw)
	}
	return nil
}
