package providerapi

// Provider safety primitives shared by the managed Developer API client,
// custom provider endpoints, and their bindings: structured failure
// classification, redirect blocking, redaction-before-truncation, and safe
// URL metadata helpers. No function here logs or returns raw credentials.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// FailureKind is the stable error taxonomy exposed to the UI.
type FailureKind string

const (
	FailureAuth                    FailureKind = "auth_failed"
	FailureConnection              FailureKind = "connection_failed"
	FailureModelUnavailable        FailureKind = "model_unavailable"
	FailureNotConfigured           FailureKind = "not_configured"
	FailureVerificationUnavailable FailureKind = "verification_unavailable"
	FailureTimeout                 FailureKind = "timeout"
	FailureSaveFailed              FailureKind = "save_failed"
	FailureRedirectBlocked         FailureKind = "redirect_blocked"
	FailureProvider                FailureKind = "provider_error"
)

// Verification values for the active provider route. Verification is
// session-only evidence from real endpoint checks; it is never persisted.
const (
	VerificationEndpointVerified        = "endpoint_verified"
	VerificationActiveUnverified        = "active_unverified"
	VerificationNotChecked              = "not_checked"
	VerificationAuthFailed              = "auth_failed"
	VerificationConnectionFailed        = "connection_failed"
	VerificationModelUnavailable        = "model_unavailable"
	VerificationNotConfigured           = "not_configured"
	VerificationRedirectBlocked         = "redirect_blocked"
	VerificationTimeout                 = "timeout"
	VerificationVerificationUnavailable = "verification_unavailable"
)

// FailureError carries a stable kind/status plus a safe user-facing
// message. Cause is retained for errors.Is/As but never rendered directly.
type FailureError struct {
	Kind    FailureKind
	Status  int
	Message string
	Cause   error
}

func (e *FailureError) Error() string { return e.Message }

func (e *FailureError) Unwrap() error { return e.Cause }

// ErrRedirectBlocked is returned by the provider CheckRedirect hook. HTTP
// redirects are never followed for provider requests because Go's standard
// redirect policy preserves Authorization on same-host and scheme/port
// changes.
var ErrRedirectBlocked = errors.New("provider request redirect blocked")

var providerHTTPClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return ErrRedirectBlocked
	},
}

// HTTPClient returns the provider API HTTP client. It blocks redirects
// without mutating http.DefaultClient.
func HTTPClient() *http.Client { return providerHTTPClient }

// ClassifyFailure extracts the stable failure kind and optional HTTP status
// from an error chain.
func ClassifyFailure(err error) (FailureKind, int) {
	if err == nil {
		return "", 0
	}
	var fe *FailureError
	if errors.As(err, &fe) {
		return fe.Kind, fe.Status
	}
	var auth *ErrAuth
	if errors.As(err, &auth) {
		return FailureAuth, auth.Status
	}
	var payment *ErrPayment
	if errors.As(err, &payment) {
		return FailureProvider, 402
	}
	var limited *ErrRateLimited
	if errors.As(err, &limited) {
		return FailureProvider, 429
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return FailureTimeout, 0
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return FailureTimeout, 0
	}
	if errors.Is(err, ErrRedirectBlocked) {
		return FailureRedirectBlocked, 0
	}
	return FailureConnection, 0
}

// IsDiscoveryUnsupported reports whether /models discovery itself is not
// implemented by the endpoint (HTTP 404/405/501), as opposed to an auth,
// transport, or server failure. Only this narrow case may offer manual model
// confirmation.
func IsDiscoveryUnsupported(err error) bool {
	var fe *FailureError
	if !errors.As(err, &fe) || fe.Kind != FailureVerificationUnavailable {
		return false
	}
	switch fe.Status {
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return true
	}
	return false
}

// safeTransportError converts an HTTP client transport error into a
// classified error with credentials redacted. Redirect failures become a
// clear redirect-blocked error without the destination URL.
func safeTransportError(prefix string, err error, secrets ...string) error {
	if errors.Is(err, ErrRedirectBlocked) {
		return &FailureError{
			Kind:    FailureRedirectBlocked,
			Message: "redirect blocked: the provider returned an HTTP redirect; redirects are disabled to protect credentials",
			Cause:   err,
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &FailureError{Kind: FailureTimeout, Message: "provider request timed out", Cause: err}
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return &FailureError{Kind: FailureTimeout, Message: "provider request timed out", Cause: err}
	}
	detail := RedactAndTruncate(err.Error(), 300, secrets...)
	msg := prefix
	if detail != "" {
		msg += ": " + detail
	}
	return &FailureError{Kind: FailureConnection, Message: msg, Cause: err}
}

var bearerTokenPattern = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{4,}`)

// MaskSecret returns the display mask for a credential. Empty stays empty.
func MaskSecret(secret string) string {
	if secret == "" {
		return ""
	}
	if len(secret) <= 8 {
		return "••••"
	}
	return secret[:4] + "…" + secret[len(secret)-4:]
}

// RedactText redacts known secrets and bearer-token-shaped substrings.
// Short secrets are handled with a generic message to avoid disclosure.
func RedactText(text string, secrets ...string) string {
	out := bearerTokenPattern.ReplaceAllString(text, "Bearer [redacted]")
	for _, raw := range secrets {
		secret := strings.TrimSpace(raw)
		if secret == "" {
			continue
		}
		candidates := []string{secret}
		if len(secret) > 7 && strings.EqualFold(secret[:7], "bearer ") {
			if token := strings.TrimSpace(secret[7:]); token != "" {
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
			out = strings.ReplaceAll(out, candidate, MaskSecret(candidate))
		}
	}
	return out
}

// RedactAndTruncate redacts the full text BEFORE truncating so a secret
// crossing the truncation boundary cannot leak a partial credential.
func RedactAndTruncate(text string, max int, secrets ...string) string {
	redacted := RedactText(text, secrets...)
	return truncate(redacted, max)
}

// SecretFingerprint returns a one-way SHA-256 digest suitable for binding a
// verification/confirmation record to a credential without retaining it.
func SecretFingerprint(secret string) string {
	sum := sha256.Sum256([]byte("agent1337-provider-credential:" + secret))
	return hex.EncodeToString(sum[:])
}

// SanitizedURL removes URL userinfo, query, and fragment from metadata
// shown in UI/audit/errors. Provider base URLs reject those components on
// save; this is defense-in-depth for legacy configs and display.
func SanitizedURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

// safeDisplayURL wraps SanitizedURL for callers that need a non-empty label.
func safeDisplayURL(raw string) string {
	if clean := SanitizedURL(raw); clean != "" {
		return clean
	}
	return "(invalid URL)"
}

// ErrorMessage returns a safe, readable message for an error.
func ErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%s", err)
}
