package programs

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// hackerOneEndpoint endpoint resmi Hacker API. Var (bukan const) agar
// test mengarahkannya ke httptest server — tidak ada trafik ke
// api.hackerone.com dari suite test. Hanya API publik yang dipakai,
// tidak ada scraping antarmuka web.
var hackerOneEndpoint = "https://api.hackerone.com/graphql"

// Batas sinkron: paginasi structured_scopes dibatasi halaman dan waktu,
// sesuai rate limit endpoint (50 req/menit) — sinkron jalan jarang
// (tombol di UI), bukan polling.
const (
	syncMaxPages  = 5
	syncPageLimit = 100
	syncTimeout   = 30 * time.Second
)

// hackerOneQuery membaca satu program by handle beserta structured
// scopes-nya (paginasi cursor).
const hackerOneQuery = `query($handle: String!, $after: String) {
  team(handle: $handle) {
    name
    handle
    policy_url
    structured_scopes(first: ` + pageLimitLiteral + `, after: $after) {
      pageInfo { hasNextPage endCursor }
      edges { node {
        asset_identifier
        asset_type
        eligibility
        eligibility_for_bounty
        instruction
        max_severity
      } }
    }
  }
}`

// pageLimitLiteral string konstanta untuk interpolasi di atas (Go tidak
// mendukung konstanta string + int pada const expression).
const pageLimitLiteral = "100"

// SyncHackerOne menarik scope program dari Hacker One dan
// mengembalikannya sebagai ScopeConfig (Guard TIDAK disentuh — itu
// keputusan user). Token dipakai HTTP Basic; bentuk "id:secret" dipecah
// di titik dua pertama, token polos dipakai sebagai username.
func SyncHackerOne(ctx context.Context, client *http.Client, token, handle string) (ScopeConfig, error) {
	handle = strings.TrimSpace(handle)
	token = strings.TrimSpace(token)
	if handle == "" {
		return ScopeConfig{}, fmt.Errorf("sync: handle program kosong")
	}
	if token == "" {
		return ScopeConfig{}, fmt.Errorf("sync: token Hacker One belum diatur (Settings → scope panel)")
	}
	if client == nil {
		client = &http.Client{Timeout: syncTimeout}
	}
	cfg := ScopeConfig{Platform: "hackerone", Handle: handle}
	after := ""
	for page := 0; page < syncMaxPages; page++ {
		vars := map[string]any{"handle": handle}
		if after != "" {
			vars["after"] = after
		}
		body, err := json.Marshal(map[string]any{"query": hackerOneQuery, "variables": vars})
		if err != nil {
			return ScopeConfig{}, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, hackerOneEndpoint, bytes.NewReader(body))
		if err != nil {
			return ScopeConfig{}, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Basic "+basicToken(token))
		resp, err := client.Do(req)
		if err != nil {
			return ScopeConfig{}, fmt.Errorf("sync: %w", err)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized {
			return ScopeConfig{}, fmt.Errorf("sync: token Hacker One ditolak (401) — periksa token di scope panel")
		}
		if resp.StatusCode != http.StatusOK {
			return ScopeConfig{}, fmt.Errorf("sync: Hacker One menjawab %s", resp.Status)
		}
		done, err := parseHackerOnePage(raw, &cfg)
		if err != nil {
			return ScopeConfig{}, err
		}
		if done {
			break
		}
		after = nextCursor(raw)
		if after == "" {
			break
		}
	}
	if cfg.Name == "" && len(cfg.Entries) == 0 {
		return ScopeConfig{}, fmt.Errorf("sync: program %q tidak ditemukan", handle)
	}
	cfg.SyncedAt = time.Now().Unix()
	return cfg, nil
}

// basicToken menyusun Basic auth: token "user:secret" dipakai apa
// adanya sebagai userinfo, token polos menjadi username dengan password
// kosong.
func basicToken(token string) string {
	if !strings.Contains(token, ":") {
		token += ":"
	}
	return base64.StdEncoding.EncodeToString([]byte(token))
}

// h1Response bentuk respons yang dipakai (subset skema).
type h1Response struct {
	Data struct {
		Team struct {
			Name      string `json:"name"`
			Handle    string `json:"handle"`
			PolicyURL string `json:"policy_url"`
			Scopes    struct {
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Edges []struct {
					Node struct {
						AssetIdentifier string `json:"asset_identifier"`
						AssetType       string `json:"asset_type"`
						Eligibility     string `json:"eligibility"`
						Bounty          bool   `json:"eligibility_for_bounty"`
						Instruction     string `json:"instruction"`
						MaxSeverity     string `json:"max_severity"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"structured_scopes"`
		} `json:"team"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// parseHackerOnePage memindai satu halaman ke cfg. done=true bila tidak
// ada halaman lanjutan.
func parseHackerOnePage(raw []byte, cfg *ScopeConfig) (bool, error) {
	var resp h1Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return false, fmt.Errorf("sync: respons tidak bisa dibaca: %w", err)
	}
	if len(resp.Errors) > 0 {
		return false, fmt.Errorf("sync: Hacker One: %s", resp.Errors[0].Message)
	}
	if resp.Data.Team.Handle == "" && resp.Data.Team.Name == "" && len(resp.Data.Team.Scopes.Edges) == 0 {
		return false, fmt.Errorf("sync: program tidak ditemukan (team null)")
	}
	if cfg.Name == "" {
		cfg.Name = resp.Data.Team.Name
		cfg.PolicyURL = resp.Data.Team.PolicyURL
	}
	for _, e := range resp.Data.Team.Scopes.Edges {
		entry := ScopeEntry{
			ID:          "se_" + ulid.Make().String(),
			Kind:        mapH1AssetType(e.Node.AssetType),
			Value:       strings.TrimSpace(e.Node.AssetIdentifier),
			Bounty:      e.Node.Bounty,
			Excluded:    e.Node.Eligibility == "ineligible",
			MaxSeverity: e.Node.MaxSeverity,
			Instruction: e.Node.Instruction,
			Source:      "synced",
		}
		if entry.Value == "" {
			continue
		}
		cfg.Entries = append(cfg.Entries, entry)
	}
	return !resp.Data.Team.Scopes.PageInfo.HasNextPage, nil
}

func nextCursor(raw []byte) string {
	var resp h1Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ""
	}
	return resp.Data.Team.Scopes.PageInfo.EndCursor
}

// mapH1AssetType memetakan asset_type H1 ke kind scope. Tipe tak
// dikenal jatuh ke other (terlihat di UI, tidak pernah cocok).
func mapH1AssetType(t string) string {
	switch t {
	case "DOMAIN":
		return KindDomain
	case "WILDCARD":
		return KindWildcardDomain
	case "URL":
		return KindURL
	case "CIDR":
		return KindCIDR
	case "MOBILE_APP_ID":
		return KindMobileApp
	default:
		return KindOther
	}
}
