package tools

// delivery_fetch (spec #71, ticket #74): simulasi sisi TARGET — mengambil
// artifact yang di-host listener_operator persis seperti authorized
// target akan melakukannya (ATT&CK T1105 Ingress Tool Transfer, sim).
//
// Batas struktural:
//   - TIDAK ADA param target: URL diambil dari registry listener by id —
//     sama dengan beacon; model tidak pernah memilih tujuan jaringan.
//   - Body yang ter-fetch adalah DATA: dihitung, di-hash, disimpan ke
//     workdir task — TIDAK PERNAH dieksekusi (ADR 0002), tidak pernah
//     ditulis di luar workdir.
//   - Kelas offensive (ADR 0001): wajib program scope + persetujuan.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"agent1337/internal/registry"
)

// fetchLimits batas simulasi fetch.
const (
	fetchCountMax    = 100
	fetchIntervalMax = 10 * time.Second
	fetchTimeoutMax  = 300000
	fetchBodyMax     = 1 << 20 // 1 MB — served ≤8 KB; cap pembacaan defensif
)

// DeliveryFetch mengembalikan definisi tool `delivery_fetch`.
func DeliveryFetch() *registry.Tool {
	return &registry.Tool{
		Name:      "delivery_fetch",
		Version:   "0.1.0",
		Category:  "analysis",
		Kind:      registry.KindScanner,
		RiskLevel: registry.RiskHigh,
		Offensive: true, // kelas offensive (ADR 0001)
		InputKind: registry.InputNone,
		// Baris fetch rantai-able; teknik T1105 untuk matriks ATT&CK.
		ChainStates: []string{"fetched_ok"},
		MitreID:     "T1105",
		MitreName:   "Ingress Tool Transfer",
		Description: "Fetch the hosted simulation artifact from the operator's listener, exactly as an authorized target would (ATT&CK T1105 simulation): token-gated GET, one row per fetch with byte count, sha256, and latency. The fetched body is DATA — counted, hashed, and written only into the task workdir; nothing is ever executed (ADR 0002). There is NO target parameter by design: the URL comes from the running listener id. Offensive-class: requires the project's loaded program scope and approval.",
		Params: []registry.Param{
			{Name: "listener_id", Type: registry.ParamString, Required: true,
				Description: "Listener id from listener_control — its /fetch URL is the ONLY reachable destination"},
			{Name: "count", Type: registry.ParamInt, Min: i64(1), Max: i64(fetchCountMax), Default: int64(1),
				Description: "How many fetches to perform (rehearsal repetitions)"},
			{Name: "interval_ms", Type: registry.ParamInt, Min: i64(0), Max: i64(10000), Default: int64(0),
				Description: "Sleep between fetches"},
			{Name: "timeout_ms", Type: registry.ParamInt, Min: i64(5000), Max: i64(fetchTimeoutMax), Default: int64(120000),
				Description: "Kill the whole run after this many milliseconds"},
		},
		Run: runDeliveryFetch,
	}
}

func runDeliveryFetch(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	id := strParam(in.Params, "listener_id", "")
	l, err := getListener(id)
	if err != nil {
		return registry.Output{}, err
	}
	l.mu.Lock()
	fetchURL, token, servedName := l.fetchURL, l.token, l.servedName
	l.mu.Unlock()
	if servedName == "" {
		return registry.Output{}, fmt.Errorf("listener %s belum meng-host artifact — jalankan listener_control action=serve dulu", id)
	}

	count, _ := in.Params["count"].(int64)
	if count <= 0 {
		count = 1
	}
	interval, _ := in.Params["interval_ms"].(int64)
	intervalDur := time.Duration(interval) * time.Millisecond
	if intervalDur > fetchIntervalMax {
		return registry.Output{}, fmt.Errorf("interval %d ms melebihi batas %d", interval, int(fetchIntervalMax.Milliseconds()))
	}
	timeoutMS := int64(120000)
	if t, ok := in.Params["timeout_ms"].(int64); ok {
		timeoutMS = t
	}
	count = clampCountToBudget(ev, count, intervalDur, timeoutMS)
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	client := &http.Client{Timeout: 5 * time.Second}
	ok, fail := 0, 0
	var lastBody []byte
	for i := 1; i <= int(count); i++ {
		if runCtx.Err() != nil {
			break
		}
		started := time.Now()
		req, reqErr := http.NewRequestWithContext(runCtx, http.MethodGet, fetchURL, nil)
		if reqErr != nil {
			return registry.Output{}, reqErr
		}
		req.Header.Set("X-Sim-Token", token)
		req.Header.Set("User-Agent", "agent1337-sim/0.1")
		resp, reqErr := client.Do(req)
		state, detail := "fetched_fail", ""
		if reqErr != nil {
			fail++
			detail = sanitizeDetail(fmt.Sprintf("fetch #%d gagal: %v", i, reqErr))
			ev.Row(registry.Row{
				Target: fetchURL, State: state, Detail: detail,
				Extra: extraJSON(map[string]any{
					"listener_id": id, "seq": i,
					"latency_ms": time.Since(started).Milliseconds(),
				}),
			})
			ev.Counter("fetches", 1)
			ev.Counter("fetched_fail", 1)
		} else {
			// Body dibaca TERBATAS, di-hash, dan disalin ke workdir task —
			// data saja; tidak ada jalur eksekusi di tool ini (ADR 0002).
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, fetchBodyMax+1))
			resp.Body.Close()
			// Non-2xx adalah fetched_fail — body tetap dihitung/di-hash,
			// tapi TIDAK chainable (hanya transfer sukses yang rantai-able).
			if resp.StatusCode != http.StatusOK {
				fail++
				detail = sanitizeDetail(fmt.Sprintf("fetch #%d → %d (bukan 200) — fetched_fail", i, resp.StatusCode))
				ev.Row(registry.Row{
					Target: fetchURL, State: state, Detail: detail,
					Extra: extraJSON(map[string]any{
						"listener_id": id, "seq": i, "status": resp.StatusCode,
						"latency_ms": time.Since(started).Milliseconds(),
					}),
				})
				ev.Counter("fetches", 1)
				ev.Counter("fetched_fail", 1)
			} else if readErr != nil {
				fail++
				detail = sanitizeDetail(fmt.Sprintf("fetch #%d baca body: %v", i, readErr))
				ev.Row(registry.Row{
					Target: fetchURL, State: state, Detail: detail,
					Extra: extraJSON(map[string]any{"listener_id": id, "seq": i}),
				})
				ev.Counter("fetches", 1)
				ev.Counter("fetched_fail", 1)
			} else {
				truncated := len(body) > fetchBodyMax
				if truncated {
					body = body[:fetchBodyMax]
					ev.Log("warn", fmt.Sprintf("body fetch #%d dipotong di batas %d byte", i, fetchBodyMax))
				}
				sum := sha256.Sum256(body)
				ok++
				state = "fetched_ok"
				latency := time.Since(started).Milliseconds()
				detail = sanitizeDetail(fmt.Sprintf("fetch #%d → %d (%d byte, %s, %s)", i, resp.StatusCode, len(body), hex.EncodeToString(sum[:6]), time.Since(started).Round(time.Millisecond)))
				ev.Row(registry.Row{
					Target: fetchURL, State: state, Detail: detail,
					Extra: extraJSON(map[string]any{
						"listener_id": id, "seq": i, "status": resp.StatusCode,
						"bytes": len(body), "sha256": hex.EncodeToString(sum[:]),
						"latency_ms": latency, "truncated": truncated,
					}),
				})
				ev.Counter("fetches", 1)
				ev.Counter("fetched_ok", 1)
				// Salinan SUKSES TERAKHIR — ditulis setelah loop, sehingga
				// kegagalan di iterasi akhir tidak menghapus bukti.
				lastBody = body
			}
		}
		if i < int(count) && intervalDur > 0 {
			select {
			case <-runCtx.Done():
			case <-time.After(intervalDur):
			}
		}
	}
	// Salinan body sukses terakhir ke workdir task — bukti apa yang
	// ter-fetch, tidak pernah keluar dari workdir, tidak pernah dieksekusi.
	if len(lastBody) > 0 {
		copyPath := filepath.Join(in.Workdir, "fetched-"+servedName)
		if werr := os.WriteFile(copyPath, lastBody, 0o600); werr != nil {
			ev.Log("warn", "simpan salinan fetch: "+werr.Error())
		}
	}

	// Sisi server: berapa fetch sah yang tercatat listener.
	l.mu.Lock()
	servedFetches := l.fetches
	l.mu.Unlock()

	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "delivery_fetch",
		Status: "ok",
		Counters: map[string]int64{
			"fetches": int64(ok + fail), "fetched_ok": int64(ok), "fetched_fail": int64(fail),
		},
		Notes: []string{
			fmt.Sprintf("fetch SIMULASI (T1105): %d ok / %d gagal dari %s (sisi server mencatat %d fetch sah)", ok, fail, id, servedFetches),
			"body hanya data — di-hash dan disalin ke workdir; eksekusi adalah keputusan manusia (ADR 0002)",
		},
	}}, nil
}
