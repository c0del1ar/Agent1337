package tools

// Replay terautentikasi (issue #28): header sesi datang dari
// Input.Extra["auth_header"] (registry.AuthHeader) — di-inject gateway
// dari profil settings proyek; model hanya pernah melihat ALIAS lewat
// param auth_profile. Kontrak tool:
//   - applyAuthHeader: pasang header di request;
//   - maskAuth: topengi nilai di teks yang akan disimpan (row/artifact)
//     — respons yang meng-echo balik sesi tidak boleh bocor;
//   - requireAuthResolved: param auth_profile terisi tapi header tidak
//     ada (task recovery setelah restart) = TOLAK, bukan jalan
//     setengah-otentik.

import (
	"fmt"
	"net/http"
	"strings"

	"agent1337/internal/registry"
)

const authMask = "…auth-redacted…"

// authHeaderFromExtra mengambil header sesi bila ada.
func authHeaderFromExtra(extra map[string]any) (registry.AuthHeader, bool) {
	h, ok := extra["auth_header"].(registry.AuthHeader)
	if !ok || h.Name == "" || h.Value == "" {
		return registry.AuthHeader{}, false
	}
	return h, true
}

// applyAuthHeader memasang header sesi di request (no-op tanpa header).
func applyAuthHeader(req *http.Request, extra map[string]any) {
	if h, ok := authHeaderFromExtra(extra); ok {
		req.Header.Set(h.Name, h.Value)
	}
}

// maskAuth men-topengi nilai sesi dalam teks tersimpan (no-op tanpa
// header).
func maskAuth(s string, extra map[string]any) string {
	if h, ok := authHeaderFromExtra(extra); ok {
		s = strings.ReplaceAll(s, h.Value, authMask)
	}
	return s
}

// requireAuthResolved menolak task yang membawa param auth_profile
// tanpa header ter-inject — terjadi pada task yang di-recovery dari DB
// setelah restart (extra tidak dipersist). Jalan tanpa header = scan
// anonim yang MENGAKUI diri terautentikasi — lebih berbahaya daripada
// error jujur.
func requireAuthResolved(in registry.Input) error {
	alias, _ := in.Params["auth_profile"].(string)
	if strings.TrimSpace(alias) == "" {
		return nil
	}
	if _, ok := authHeaderFromExtra(in.Extra); ok {
		return nil
	}
	return fmt.Errorf("auth profile %q tidak tersedia (task dimulai ulang setelah restart) — jalankan ulang panggilan ini", alias)
}

// authProfileParam deklarasi param auth_profile yang seragam untuk
// tool yang mendukung replay sesi.
func authProfileParam() registry.Param {
	return registry.Param{Name: "auth_profile", Type: registry.ParamString,
		Description: "Auth profile alias from this project's Scope panel — replays the session header (the call then requires user approval)"}
}

// authClient membungkus transport client supaya SETIAP request-nya
// membawa header sesi (issue #28). Diterapkan sekali di konstruksi
// client — helper internal tool tidak perlu tahu soal sesi.
func authClient(c *http.Client, extra map[string]any) *http.Client {
	h, ok := authHeaderFromExtra(extra)
	if !ok {
		return c
	}
	base := c.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	c.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		req = req.Clone(req.Context())
		req.Header.Set(h.Name, h.Value)
		return base.RoundTrip(req)
	})
	return c
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
