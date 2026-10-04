package providerapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListModelsValidatesKeyAndPicksModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer good-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gateway-model-1","owned_by":"dev"},{"id":"gateway-model-2"}]}`))
	}))
	defer srv.Close()
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL)

	models, err := ListModels(context.Background(), "good-key")
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 2 || models[0].ID != "gateway-model-1" {
		t.Fatalf("models = %+v", models)
	}
	model, err := PickModel(models)
	if err != nil || model != "gateway-model-1" {
		t.Fatalf("PickModel = %s, %v", model, err)
	}

	// Key salah → ErrAuth (bukan error generik).
	var authErr *ErrAuth
	if _, err := ListModels(context.Background(), "wrong-key"); !errors.As(err, &authErr) {
		t.Fatalf("key salah: err = %v, ingin *ErrAuth", err)
	}

	// Key kosong ditolak di sisi klien.
	if _, err := ListModels(context.Background(), ""); err == nil {
		t.Fatal("key kosong harusnya ditolak")
	}
}

func TestGetAccountBalanceAndUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// base URL fixture berakhiran /v1 → /api/me harus di luar /v1.
		if r.URL.Path != "/api/me" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer k-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"acct-9","credit_balance":12.5,"usage":{"requests":7,"credits_used":2.5,"tokens_in":1000,"tokens_out":200}}`))
	}))
	defer srv.Close()
	t.Setenv("AGENT1337_API_BASE_URL", srv.URL)

	acct, err := GetAccount(context.Background(), "k-1")
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acct.ID != "acct-9" {
		t.Errorf("id = %s", acct.ID)
	}
	if acct.CreditBalance == nil || *acct.CreditBalance != 12.5 {
		t.Errorf("credit_balance = %v", acct.CreditBalance)
	}
	if acct.Usage == nil || acct.Usage.Requests != 7 || acct.Usage.CreditsUsed == nil || *acct.Usage.CreditsUsed != 2.5 {
		t.Errorf("usage = %+v", acct.Usage)
	}
}

func TestGatewayErrorMapping(t *testing.T) {
	cases := []struct {
		status int
		check  func(error) bool
	}{
		{http.StatusPaymentRequired, func(err error) bool {
			var e *ErrPayment
			return errors.As(err, &e)
		}},
		{http.StatusTooManyRequests, func(err error) bool {
			var e *ErrRateLimited
			return errors.As(err, &e)
		}},
		{http.StatusForbidden, func(err error) bool {
			var e *ErrAuth
			return errors.As(err, &e)
		}},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(c.status)
		}))
		t.Setenv("AGENT1337_API_BASE_URL", srv.URL)
		_, err := ListModels(context.Background(), "k")
		srv.Close()
		if !c.check(err) {
			t.Errorf("status %d: err = %v (%T), tidak cocok dengan tipe error yang diharapkan", c.status, err, err)
		}
	}
}

func TestEffectiveBaseURLDefault(t *testing.T) {
	t.Setenv("AGENT1337_API_BASE_URL", "")
	if EffectiveBaseURL() != BaseURL {
		t.Errorf("EffectiveBaseURL = %s, ingin konstanta %s", EffectiveBaseURL(), BaseURL)
	}
}
