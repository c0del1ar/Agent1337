package gateway

// Admin endpoints (GATEWAY-PLAN §2.2): issue/list/revoke/topup + usage
// tail. Dilindungi ADMIN_TOKEN (Bearer) — mati total bila env kosong.
// Raw key dikembalikan SEKALI saat issue.

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) adminGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.AdminToken == "" {
			writeErr(w, http.StatusNotFound, "admin disabled")
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if got == "" || subtleNotEqual(got, s.cfg.AdminToken) {
			writeErr(w, http.StatusUnauthorized, "admin token salah")
			return
		}
		next(w, r)
	}
}

// subtleNotEqual membandingkan token tanpa early-exit.
func subtleNotEqual(a, b string) bool {
	if len(a) != len(b) {
		return true
	}
	d := 0
	for i := range a {
		d |= int(a[i] ^ b[i])
	}
	return d != 0
}

type keyJSON struct {
	ID       string  `json:"id"`
	Label    string  `json:"label"`
	Prefix   string  `json:"prefix"`
	Credits  float64 `json:"credits"`
	Revoked  bool    `json:"revoked"`
	RPMLimit *int    `json:"rpmLimit,omitempty"`
	Created  int64   `json:"createdAt"`
}

func fromRow(r KeyRow) keyJSON {
	// keyJSON field-for-field identik dengan KeyRow — konversi langsung.
	return keyJSON(r)
}

// handleKeyIssue POST /admin/keys {label, credits, rpm_limit?} → raw.
func (s *Server) handleKeyIssue(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label   string  `json:"label"`
		Credits float64 `json:"credits"`
		RPMLim  *int    `json:"rpm_limit,omitempty"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	if strings.TrimSpace(body.Label) == "" {
		writeErr(w, http.StatusBadRequest, "label wajib")
		return
	}
	if body.Credits < 0 {
		writeErr(w, http.StatusBadRequest, "credits tidak boleh negatif")
		return
	}
	row, raw, err := s.store.IssueKey(r.Context(), strings.TrimSpace(body.Label), body.Credits, body.RPMLim)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "issue key gagal")
		return
	}
	resp := map[string]any{"key": fromRow(row), "raw": raw}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

// handleKeyList GET /admin/keys — tanpa raw, tanpa hash.
func (s *Server) handleKeyList(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.ListKeys(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list gagal")
		return
	}
	out := make([]keyJSON, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRow(row))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": out})
}

// handleKeyRevoke POST /admin/keys/{id}/revoke.
func (s *Server) handleKeyRevoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.Revoke(r.Context(), id); err != nil {
		if errors.Is(err, ErrKeyNotFound) {
			writeErr(w, http.StatusNotFound, "key tidak ada")
			return
		}
		writeErr(w, http.StatusInternalServerError, "revoke gagal")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleKeyTopup POST /admin/keys/{id}/topup {credits}.
func (s *Server) handleKeyTopup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Credits float64 `json:"credits"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "body JSON tidak valid")
		return
	}
	if body.Credits <= 0 {
		writeErr(w, http.StatusBadRequest, "credits harus positif")
		return
	}
	if err := s.store.AddCredits(r.Context(), id, body.Credits); err != nil {
		if errors.Is(err, ErrKeyNotFound) {
			writeErr(w, http.StatusNotFound, "key tidak ada")
			return
		}
		writeErr(w, http.StatusInternalServerError, "topup gagal")
		return
	}
	row, err := s.store.GetKey(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "read back gagal")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"key": fromRow(row)})
}

// handleUsage GET /admin/usage?limit=N — tail usage_log terbaru.
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 || n > 1000 {
			writeErr(w, http.StatusBadRequest, "limit tidak valid (1..1000)")
			return
		}
		limit = n
	}
	type usageJSON struct {
		KeyID     string  `json:"keyId"`
		Model     string  `json:"model"`
		TokensIn  int64   `json:"tokensIn"`
		TokensOut int64   `json:"tokensOut"`
		Credits   float64 `json:"credits"`
		Estimated bool    `json:"estimated"`
		Status    int     `json:"status"`
		TS        int64   `json:"ts"`
	}
	rows := []usageJSON{}
	stored, err := s.store.RecentUsage(r.Context(), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "usage query gagal")
		return
	}
	for _, u := range stored {
		rows = append(rows, usageJSON(u))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"usage": rows, "count": len(rows), "now": time.Now().Unix()})
}
