package programs

// Tes klien sinkron Hacker One: parsing halaman, paginasi, pemetaan
// eligibility/asset_type, dan auth — semuanya terhadap httptest server
// (tidak ada trafik ke api.hackerone.com dari test).

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const h1Page1 = `{"data":{"team":{"name":"Acme","handle":"acme","policy_url":"https://hackerone.com/acme",
 "structured_scopes":{"pageInfo":{"hasNextPage":true,"endCursor":"c1"},
 "edges":[
  {"node":{"asset_identifier":"acme.com","asset_type":"DOMAIN","eligibility":"eligible","eligibility_for_bounty":true,"instruction":"","max_severity":"crit"}},
  {"node":{"asset_identifier":"*.acme.com","asset_type":"WILDCARD","eligibility":"eligible","eligibility_for_bounty":true,"instruction":"No automated testing","max_severity":"high"}},
  {"node":{"asset_identifier":"staging.acme.com","asset_type":"DOMAIN","eligibility":"ineligible","eligibility_for_bounty":false,"instruction":"","max_severity":"none"}}
 ]}}}}`

const h1Page2 = `{"data":{"team":{"name":"Acme","handle":"acme",
 "structured_scopes":{"pageInfo":{"hasNextPage":false},
 "edges":[
  {"node":{"asset_identifier":"https://docs.acme.com/api","asset_type":"URL","eligibility":"bne","eligibility_for_bounty":false,"instruction":"","max_severity":"high"}},
  {"node":{"asset_identifier":"com.acme.app","asset_type":"MOBILE_APP_ID","eligibility":"eligible","eligibility_for_bounty":true,"instruction":"","max_severity":"crit"}},
  {"node":{"asset_identifier":"weird","asset_type":"SOMETHING_NEW","eligibility":"eligible","eligibility_for_bounty":false,"instruction":"","max_severity":"none"}}
 ]}}}}`

func TestSyncHackerOnePaginatesAndMaps(t *testing.T) {
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:secret"))
		if auth != want {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Variables["handle"] != "acme" {
			t.Errorf("handle = %v, want acme", body.Variables["handle"])
		}
		pages++
		if after, _ := body.Variables["after"].(string); after == "" {
			_, _ = w.Write([]byte(h1Page1))
			return
		}
		_, _ = w.Write([]byte(h1Page2))
	}))
	defer srv.Close()
	hackerOneEndpoint = srv.URL
	t.Cleanup(func() { hackerOneEndpoint = "https://api.hackerone.com/graphql" })

	cfg, err := SyncHackerOne(context.Background(), srv.Client(), "user:secret", " acme ")
	if err != nil {
		t.Fatalf("SyncHackerOne: %v", err)
	}
	if pages != 2 {
		t.Fatalf("halaman = %d, ingin 2 (paginasi cursor)", pages)
	}
	if cfg.Name != "Acme" || cfg.Handle != "acme" || cfg.PolicyURL == "" {
		t.Errorf("meta program salah: %+v", cfg)
	}
	if len(cfg.Entries) != 6 {
		t.Fatalf("entri = %d, ingin 6, dapat %+v", len(cfg.Entries), cfg.Entries)
	}
	byValue := map[string]ScopeEntry{}
	for _, e := range cfg.Entries {
		byValue[e.Value] = e
	}
	if e := byValue["acme.com"]; !e.Bounty || e.Excluded || e.Kind != KindDomain || e.MaxSeverity != "crit" {
		t.Errorf("entry eligible salah: %+v", e)
	}
	if e := byValue["staging.acme.com"]; !e.Excluded {
		t.Errorf("eligibility ineligible harus jadi exclusion: %+v", e)
	}
	if e := byValue["https://docs.acme.com/api"]; e.Bounty || e.Excluded || e.Kind != KindURL {
		t.Errorf("eligibility bne = di scope tanpa bounty: %+v", e)
	}
	if e := byValue["com.acme.app"]; e.Kind != KindMobileApp {
		t.Errorf("MOBILE_APP_ID harus mobile_app: %+v", e)
	}
	if e := byValue["weird"]; e.Kind != KindOther {
		t.Errorf("tipe tak dikenal jatuh ke other: %+v", e)
	}
	if cfg.SyncedAt == 0 {
		t.Error("SyncedAt harus terisi")
	}
}

func TestSyncHackerOneUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	hackerOneEndpoint = srv.URL
	t.Cleanup(func() { hackerOneEndpoint = "https://api.hackerone.com/graphql" })
	_, err := SyncHackerOne(context.Background(), srv.Client(), "bad", "acme")
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("token ditolak harus error 401 yang jelas: %v", err)
	}
}

func TestSyncHackerOneRequiresTokenAndHandle(t *testing.T) {
	if _, err := SyncHackerOne(context.Background(), nil, "", "acme"); err == nil {
		t.Fatal("token kosong harus ditolak")
	}
	if _, err := SyncHackerOne(context.Background(), nil, "t", " "); err == nil {
		t.Fatal("handle kosong harus ditolak")
	}
}
