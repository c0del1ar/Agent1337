package tools

// peeringdb_asn — profil jaringan sebuah ASN via PeeringDB: organisasi,
// website, IRR as-set, jumlah prefix IPv4/IPv6, dan kebijakan routing.
// READ-ONLY + PASIF: query ke layanan pihak ketiga (peeringdb.com),
// TIDAK ada koneksi ke target. ASN yang dicek terlihat oleh PeeringDB.
//
// PeeringDB adalah basis data interkoneksi yang diisi operator jaringan
// sendiri — data bisa kosong/ketinggalan untuk jaringan kecil.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// peeringDBBase URL dasar PeeringDB API; test mengganti var ini.
var peeringDBBase = "https://www.peeringdb.com"

// peeringDBReadCap batas byte respons JSON per ASN.
const peeringDBReadCap = 1 << 20

// PeeringDBASN mengembalikan definisi tool `peeringdb_asn`.
func PeeringDBASN() *registry.Tool {
	return &registry.Tool{
		Name:        "peeringdb_asn",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1590.004",
		MitreName:   "Gather Victim Network Information: Network Topology",
		MaxTargets:  32,
		Description: "Network profile of an ASN from PeeringDB: organization, website, IRR as-set, announced prefix counts (IPv4/IPv6) and routing policy. No packets to the target; the queried ASN is disclosed to peeringdb.com.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "ASNs (AS13335 or 13335) to look up; may reference a previous task with task:<task_id>"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per ASN in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel lookups"},
		},
		Run: runPeeringDB,
	}
}

type peeringDBSocial struct {
	Service    string `json:"service"`
	Identifier string `json:"identifier"`
}

type peeringDBResult struct {
	Target       string            `json:"target"`
	ASN          string            `json:"asn,omitempty"`
	Name         string            `json:"name,omitempty"`
	AKA          string            `json:"aka,omitempty"`
	Website      string            `json:"website,omitempty"`
	IRRASSet     string            `json:"irr_as_set,omitempty"`
	Prefixes4    int               `json:"info_prefixes4,omitempty"`
	Prefixes6    int               `json:"info_prefixes6,omitempty"`
	Policy       string            `json:"policy_general,omitempty"`
	LookingGlass string            `json:"looking_glass,omitempty"`
	RouteServer  string            `json:"route_server,omitempty"`
	SocialMedia  []peeringDBSocial `json:"social_media,omitempty"`
	OrgID        int               `json:"org_id,omitempty"`
	Created      string            `json:"created,omitempty"`
	Updated      string            `json:"updated,omitempty"`
	State        string            `json:"state"` // net | not_found | invalid | error
	Detail       string            `json:"detail,omitempty"`
	RateLimited  bool              `json:"rate_limited,omitempty"`
}

// peeringDBResponse skema respons /api/net (subset yang dipakai).
type peeringDBResponse struct {
	Data []struct {
		ID           int               `json:"id"`
		OrgID        int               `json:"org_id"`
		Name         string            `json:"name"`
		AKA          string            `json:"aka"`
		Website      string            `json:"website"`
		IRRASSet     string            `json:"irr_as_set"`
		Prefixes4    int               `json:"info_prefixes4"`
		Prefixes6    int               `json:"info_prefixes6"`
		Policy       string            `json:"policy_general"`
		LookingGlass string            `json:"looking_glass"`
		RouteServer  string            `json:"route_server"`
		SocialMedia  []peeringDBSocial `json:"social_media"`
		Created      string            `json:"created"`
		Updated      string            `json:"updated"`
	} `json:"data"`
	Meta struct {
		Error string `json:"error"`
	} `json:"meta"`
}

func runPeeringDB(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	targets, _ := in.Params["targets"].([]string)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 2))
	if concurrency < 1 {
		concurrency = 1
	}

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]peeringDBResult, len(targets))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	var done atomic.Int64
	for i, raw := range targets {
		i, raw := i, raw
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryPeeringDB(gctx, client, strings.TrimSpace(raw))
			ev.Progress(done.Add(1), total)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return registry.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return registry.Output{}, fmt.Errorf("dibatalkan")
	}

	// Emisi SETELAH semua selesai: urutan deterministik (target).
	sort.Slice(results, func(i, j int) bool { return results[i].Target < results[j].Target })

	counts := map[string]int64{}
	for _, res := range results {
		counts[res.State]++
		if res.RateLimited {
			counts["rate_limited"]++
		}
		detail := res.Detail
		switch res.State {
		case "net":
			parts := make([]string, 0, 3)
			parts = append(parts, res.Name)
			if res.IRRASSet != "" {
				parts = append(parts, "IRR "+res.IRRASSet)
			}
			if res.Prefixes4 > 0 || res.Prefixes6 > 0 {
				parts = append(parts, fmt.Sprintf("%d IPv4 / %d IPv6 prefix", res.Prefixes4, res.Prefixes6))
			}
			detail = strings.Join(parts, " — ")
		case "not_found":
			detail = "ASN tidak terdaftar di PeeringDB"
		}
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"asns", int64(len(targets))},
		{"nets", counts["net"]},
		{"not_found", counts["not_found"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writePeeringDBArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "net":
			s := fmt.Sprintf("%s → %s", res.Target, truncateFor(res.Name, 70))
			if res.Website != "" {
				s += " — " + truncateFor(res.Website, 60)
			}
			samples = append(samples, s)
		case "error":
			samples = append(samples, res.Target+" error: "+truncateFor(res.Detail, 80))
		default:
			samples = append(samples, res.Target+" → "+res.State)
		}
	}
	ev.Log("info", fmt.Sprintf("peeringdb finished: %d nets, %d not_found, %d errors",
		counts["net"], counts["not_found"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "peeringdb_asn",
			Counters: map[string]int64{
				"asns": int64(len(targets)), "nets": counts["net"],
				"not_found": counts["not_found"], "invalid": counts["invalid"],
				"errors": counts["error"], "rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only + pasif: query ke PeeringDB (peeringdb.com) — ASN yang dicek terlihat oleh layanan itu",
				"data diisi operator jaringan sendiri; jaringan kecil bisa kosong atau ketinggalan",
				"as-set/prefix count adalah deklarasi registri, bukan jaminan routing aktual — verifikasi dengan ripe_stat",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "peeringdb_nets.json", Kind: "json"}},
	}, nil
}

// queryPeeringDB mengambil profil satu ASN.
func queryPeeringDB(ctx context.Context, client *http.Client, target string) peeringDBResult {
	res := peeringDBResult{Target: target}
	asn, ok := parseASN(target)
	if !ok {
		res.State = "invalid"
		res.Detail = "bukan ASN (AS13335/13335)"
		return res
	}
	res.ASN = "AS" + itoa(int(asn))

	endpoint := peeringDBBase + "/api/net?asn=" + url.QueryEscape(itoa(int(asn)))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.State = "error"
		res.Detail = "request: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-peeringdb_asn/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = "http: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, peeringDBReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = "baca respons: " + err.Error()
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		data, err := parsePeeringDBResponse(body)
		if err != nil {
			res.State = "error"
			res.Detail = "respons bukan JSON valid: " + err.Error()
			return res
		}
		if len(data.Data) == 0 {
			res.State = "not_found"
			res.Detail = "ASN tidak terdaftar di PeeringDB"
			return res
		}
		n := data.Data[0]
		res.Name = n.Name
		res.AKA = n.AKA
		res.Website = n.Website
		res.IRRASSet = n.IRRASSet
		res.Prefixes4 = n.Prefixes4
		res.Prefixes6 = n.Prefixes6
		res.Policy = n.Policy
		res.LookingGlass = n.LookingGlass
		res.RouteServer = n.RouteServer
		res.SocialMedia = n.SocialMedia
		res.OrgID = n.OrgID
		res.Created = n.Created
		res.Updated = n.Updated
		res.State = "net"
		return res
	case http.StatusNotFound:
		res.State = "not_found"
		res.Detail = "ASN tidak terdaftar di PeeringDB"
		return res
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "rate limited oleh PeeringDB (HTTP 429) — coba lagi nanti"
		return res
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari layanan", resp.StatusCode)
		return res
	}
}

// parsePeeringDBResponse mengekstrak skema respons /api/net. Murni supaya
// bisa di-fuzz.
func parsePeeringDBResponse(body []byte) (peeringDBResponse, error) {
	var data peeringDBResponse
	if err := json.Unmarshal(body, &data); err != nil {
		return peeringDBResponse{}, err
	}
	return data, nil
}

func writePeeringDBArtifact(workdir string, results []peeringDBResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/peeringdb_nets.json", append(b, '\n'), 0o644)
}
