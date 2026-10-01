//go:build !production

package main

import "net/http"

// assetMiddleware (build dev, `wails dev`): tanpa CSP.
//
// Alasan: Vite dev server menyuntikkan inline <script type="module">
// (React refresh preamble) dan memakai WebSocket HMR. CSP 'script-src self'
// memblokir inline script itu sehingga React tidak pernah bootstrap →
// UI blank. CSP ketat hanya relevan untuk rilis (lihat csp_production.go).
func assetMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
