package tools

// hash_identify — identifikasi file hash via CIRCL hashlookup (NSRL +
// basis pihak ketiga): hash → nama file, ukuran, mimetype, dan lineage
// paket (parents). READ-ONLY + PASIF: query ke hashlookup.circl.lu,
// TIDAK ada koneksi ke target. Hash yang bukan hex md5/sha1 valid
// diklasifikasi offline dan tidak pernah dikirim.
//
// PENTING: hashlookup hanya melayani endpoint md5/sha1 (sha256/sha512
// selalu 404 meski file dikenal) — hash sha256/sha512 dilaporkan
// "unsupported" tanpa dikirim. Hash ada di NSRL BUKAN berarti file aman:
// NSRL adalah katalog file perangkat lunak, bukan whitelist malware.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"agent1337/internal/registry"
)

// hashIdentifyBase URL dasar CIRCL hashlookup; test mengganti var ini.
var hashIdentifyBase = "https://hashlookup.circl.lu"

// hashIdentifyReadCap batas byte respons per hash.
const hashIdentifyReadCap = 256 << 10

// HashIdentify mengembalikan definisi tool `hash_identify`.
func HashIdentify() *registry.Tool {
	return &registry.Tool{
		Name:        "hash_identify",
		Version:     "1.0.0",
		Category:    "analysis",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNetwork,
		Description: "Identify MD5/SHA-1 file hashes against CIRCL hashlookup (NSRL + third-party): file name, size, mimetype and package lineage (parents). Pass hashes as text, e.g. from hash_lookup output. Only md5 (32 hex) and sha1 (40 hex) are queried — sha256/sha512 are reported unsupported locally (the source has no endpoint for them) and never sent. Known-file is not 'safe': NSRL is a software catalogue, not a malware whitelist. Queried hashes are disclosed to hashlookup.circl.lu.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "File hashes (md5 or sha1, hex) to identify, comma/newline separated (max 32); copy from hash_lookup or ioc_extract output"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000), Min: i64(1000), Max: i64(30000),
				Description: "HTTP timeout per hash in milliseconds"},
			{Name: "concurrency", Type: registry.ParamInt, Default: int64(2), Min: i64(1), Max: i64(4),
				Description: "Parallel lookups"},
		},
		Run: runHashIdentify,
	}
}

type hashIdentifyResult struct {
	Target      string   `json:"target"`
	State       string   `json:"state"` // known|unknown|unsupported|invalid|error
	Algo        string   `json:"algo,omitempty"`
	FileName    string   `json:"file_name,omitempty"`
	FileSize    string   `json:"file_size,omitempty"`
	Mimetype    string   `json:"mimetype,omitempty"`
	DB          string   `json:"db,omitempty"`
	Source      string   `json:"source,omitempty"`
	ProductName string   `json:"product_name,omitempty"`
	KnownBad    string   `json:"known_malicious,omitempty"`
	Parents     []string `json:"parents,omitempty"`
	ParentTotal int      `json:"parent_total,omitempty"`
	Detail      string   `json:"detail,omitempty"`
	RateLimited bool     `json:"rate_limited,omitempty"`
}

// hashIdentifyRecord subset record hashlookup (field huruf besar).
type hashIdentifyRecord struct {
	FileName    string               `json:"FileName"`
	FileSize    string               `json:"FileSize"`
	MD5         string               `json:"MD5"`
	SHA1        string               `json:"SHA-1"`
	Mimetype    string               `json:"mimetype"`
	DB          string               `json:"db"`
	Source      string               `json:"source"`
	KnownBad    string               `json:"KnownMalicious"`
	ParentTotal int                  `json:"hashlookup:parent-total"`
	Parents     []hashIdentifyParent `json:"parents"`
	ProductCode struct {
		ProductName string `json:"ProductName"`
	} `json:"ProductCode"`
}

type hashIdentifyParent struct {
	PackageName        string `json:"PackageName"`
	PackageVersion     string `json:"PackageVersion"`
	PackageDescription string `json:"PackageDescription"`
	FileName           string `json:"FileName"`
}

func runHashIdentify(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	raw, _ := in.Params["targets"].(string)
	targets := splitCommaList(raw)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(targets) > 32 {
		targets = targets[:32]
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	concurrency := int(intParam(in.Params, "concurrency", 2))
	if concurrency < 1 {
		concurrency = 1
	}

	client := &http.Client{Timeout: timeout}

	total := int64(len(targets))
	ev.Progress(0, total)

	// Dedup lowercase dulu (hex case-insensitive).
	seen := map[string]bool{}
	unique := make([]string, 0, len(targets))
	for _, t := range targets {
		h := strings.ToLower(strings.TrimSpace(t))
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		unique = append(unique, h)
	}

	results := make([]hashIdentifyResult, len(unique))
	validIdx := make([]int, 0, len(unique))
	for i, h := range unique {
		algo := classifyHashHex(h)
		switch algo {
		case "md5", "sha1":
			results[i] = hashIdentifyResult{Target: h, Algo: algo}
			validIdx = append(validIdx, i)
		case "sha256", "sha512":
			results[i] = hashIdentifyResult{Target: h, Algo: algo, State: "unsupported",
				Detail: "hashlookup tidak melayani " + algo + " — hitung md5/sha1 file dengan hash_lookup lalu cek di sini"}
		default:
			results[i] = hashIdentifyResult{Target: h, State: "invalid",
				Detail: "bukan hex md5 (32) / sha1 (40) / sha256 (64) / sha512 (128)"}
		}
	}

	done := atomic.Int64{}
	done.Store(int64(len(unique) - len(validIdx)))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	for _, i := range validIdx {
		i := i
		g.Go(func() error {
			if err := gctx.Err(); err != nil {
				return nil
			}
			results[i] = queryHashIdentify(gctx, client, results[i])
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
		ev.Row(registry.Row{Target: res.Target, State: res.State, Detail: sanitizeDetail(res.Detail), Extra: marshalAny(res)})
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"hashes", int64(len(unique))},
		{"known", counts["known"]},
		{"unknown", counts["unknown"]},
		{"unsupported", counts["unsupported"]},
		{"invalid", counts["invalid"]},
		{"errors", counts["error"]},
		{"rate_limited", counts["rate_limited"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writeHashIdentifyArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		switch res.State {
		case "known":
			samples = append(samples, fmt.Sprintf("%s → %s (%s, %s)", res.Target, truncateFor(res.FileName, 60), res.FileSize, res.Mimetype))
		case "unknown":
			samples = append(samples, res.Target+" → tidak ada di hashlookup")
		default:
			samples = append(samples, res.Target+" → "+res.State+": "+truncateFor(res.Detail, 100))
		}
	}
	ev.Log("info", fmt.Sprintf("hash_identify finished: %d known, %d unknown, %d unsupported, %d errors",
		counts["known"], counts["unknown"], counts["unsupported"], counts["error"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "hash_identify",
			Counters: map[string]int64{
				"hashes": int64(len(unique)), "known": counts["known"],
				"unknown": counts["unknown"], "unsupported": counts["unsupported"],
				"invalid": counts["invalid"], "errors": counts["error"],
				"rate_limited": counts["rate_limited"],
			},
			Samples: samples,
			Notes: []string{
				"read-only + pasif: query ke hashlookup.circl.lu — hash md5/sha1 yang dicek terlihat oleh layanan itu (sha256/sha512 tidak pernah dikirim)",
				"hash ada di NSRL BUKAN berarti file aman: NSRL adalah katalog file perangkat lunak, bukan whitelist malware",
				"hanya endpoint md5/sha1 yang tersedia di sumber; hash sha256/sha512 dari hash_lookup dilaporkan unsupported",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "hash_identify.json", Kind: "json"}},
	}, nil
}

// classifyHashHex mengklasifikasi hash dari panjang + kehexaan. Murni
// supaya bisa di-fuzz.
func classifyHashHex(h string) string {
	n := len(h)
	switch n {
	case 32, 40, 64, 128:
	default:
		return "invalid"
	}
	for _, r := range h {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return "invalid"
		}
	}
	switch n {
	case 32:
		return "md5"
	case 40:
		return "sha1"
	case 64:
		return "sha256"
	default:
		return "sha512"
	}
}

// queryHashIdentify satu hash: GET /lookup/<algo>/<hash>.
func queryHashIdentify(ctx context.Context, client *http.Client, res hashIdentifyResult) hashIdentifyResult {
	endpoint := hashIdentifyBase + "/lookup/" + res.Algo + "/" + res.Target
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.State = "error"
		res.Detail = "request: " + err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Agent1337-hash_identify/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.State = "error"
		res.Detail = "http: " + err.Error()
		return res
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, hashIdentifyReadCap))
	if err != nil {
		res.State = "error"
		res.Detail = "baca respons: " + err.Error()
		return res
	}

	switch resp.StatusCode {
	case http.StatusOK:
		rec, err := parseHashIdentifyRecord(body)
		if err != nil {
			res.State = "error"
			res.Detail = "respons bukan JSON valid: " + err.Error()
			return res
		}
		res.State = "known"
		res.FileName = rec.FileName
		res.FileSize = rec.FileSize
		res.Mimetype = rec.Mimetype
		res.DB = rec.DB
		res.Source = rec.Source
		res.ProductName = rec.ProductCode.ProductName
		res.KnownBad = rec.KnownBad
		res.ParentTotal = rec.ParentTotal
		res.Parents = hashIdentifyParentNames(rec.Parents)
		res.Detail = hashIdentifyDetail(res)
		return res
	case http.StatusNotFound:
		res.State = "unknown"
		res.Detail = "tidak ada di hashlookup (bukan berarti berbahaya)"
		return res
	case http.StatusTooManyRequests:
		res.State = "error"
		res.RateLimited = true
		res.Detail = "rate limited oleh hashlookup (HTTP 429) — coba lagi nanti"
		return res
	default:
		res.State = "error"
		res.Detail = fmt.Sprintf("HTTP %d dari hashlookup", resp.StatusCode)
		return res
	}
}

// parseHashIdentifyRecord parse record hashlookup. Murni supaya bisa
// di-fuzz.
func parseHashIdentifyRecord(body []byte) (hashIdentifyRecord, error) {
	var rec hashIdentifyRecord
	if err := json.Unmarshal(body, &rec); err != nil {
		return hashIdentifyRecord{}, err
	}
	return rec, nil
}

// hashIdentifyParentNames meringkas parents: PackageName+Version bila
// ada, fallback FileName. Maks 5, deterministik. Murni.
func hashIdentifyParentNames(parents []hashIdentifyParent) []string {
	out := make([]string, 0, 5)
	for _, p := range parents {
		if len(out) >= 5 {
			break
		}
		switch {
		case p.PackageName != "" && p.PackageVersion != "":
			out = append(out, p.PackageName+" "+p.PackageVersion)
		case p.PackageName != "":
			out = append(out, p.PackageName)
		case p.FileName != "":
			out = append(out, truncateFor(p.FileName, 80))
		}
	}
	return out
}

// hashIdentifyDetail merangkai detail baris. Murni.
func hashIdentifyDetail(res hashIdentifyResult) string {
	var parts []string
	if res.FileName != "" {
		s := res.FileName
		if res.FileSize != "" && res.FileSize != "0" {
			s += " (" + res.FileSize + " B"
			if res.Mimetype != "" {
				s += ", " + res.Mimetype
			}
			s += ")"
		} else if res.Mimetype != "" {
			s += " (" + res.Mimetype + ")"
		}
		parts = append(parts, s)
	}
	if res.ProductName != "" {
		parts = append(parts, "product: "+truncateFor(res.ProductName, 60))
	}
	if res.KnownBad != "" {
		parts = append(parts, "dilaporkan malicious oleh: "+res.KnownBad)
	}
	if len(res.Parents) > 0 {
		parts = append(parts, "parent: "+strings.Join(res.Parents, "; "))
	}
	if res.DB != "" {
		parts = append(parts, "db: "+res.DB)
	}
	if len(parts) == 0 {
		return "terdaftar di hashlookup"
	}
	return strings.Join(parts, " — ")
}

func writeHashIdentifyArtifact(workdir string, results []hashIdentifyResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/hash_identify.json", append(b, '\n'), 0o644)
}
