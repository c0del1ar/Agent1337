package tools

// Regression (laporan user 2026-10-04): web_crawl crash FATAL
// "concurrent map read and map write" — map `seen` dibaca/ditulis semua
// worker gelombang tanpa mutex. Jendela konfliknya mikro-detik (loop
// link berjalan setelah navigasi ~ratusan ms), jadi race detector butuh
// BANTUAN untuk menembaknya: fixture memakai barrier — 8 worker
// berbaris menunggu di handler, dilepas serentak, sehingga loop `seen`
// delapan worker berjalan di waktu yang sama persis.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
)

const (
	raceBarrierSize  = 8 // sama dengan concurrency
	raceBarrierWait  = 3 * time.Second
	raceBarrierPages = 10 // halaman /p1../p10 = gelombang ketiga
)

func TestWebCrawlSeenMapNoRace(t *testing.T) {
	requireChromium(t)

	// Barrier: satu test butuh pelepasan serentak berkali-kali, jadi
	// channel-nya dibuat ulang setiap kali penuh. Dilindungi mutex.
	var (
		bmu    sync.Mutex
		bcount int
	)
	release := make(chan struct{})
	wait := func() {
		bmu.Lock()
		bcount++
		if bcount < raceBarrierSize {
			ch := release
			bmu.Unlock()
			select {
			case <-ch:
			case <-time.After(raceBarrierWait): // jangan pernah menggantung test
			}
			return
		}
		bcount = 0
		close(release)
		release = make(chan struct{})
		bmu.Unlock()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>Home</title></head><body><a href="/p0">start</a></body></html>`)
	})
	for i := 0; i < 40; i++ {
		i := i
		mux.HandleFunc(fmt.Sprintf("/p%d", i), func(w http.ResponseWriter, r *http.Request) {
			if i >= 1 && i <= raceBarrierPages {
				// Hanya halaman gelombang ketiga yang berbaris: wave-1
				// (home) dan wave-2 (p0) berjalan sendirian, jadi tanpa
				// penyaring ini barrier malah menahan wave tunggal.
				wait()
			}
			fmt.Fprintf(w, "<html><head><title>P%d</title></head><body>", i)
			for j := 1; j <= 10; j++ {
				fmt.Fprintf(w, `<a href="/p%d">next</a>`, (i+j)%40)
			}
			fmt.Fprint(w, "</body></html>")
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	em := &collectEmitter{}
	out, err := WebCrawl().Run(context.Background(), registry.Input{
		TaskID: "t_crawl_race",
		Params: map[string]any{
			"targets":     []string{srv.URL + "/"},
			"max_depth":   int64(3),
			"max_pages":   int64(41),
			"same_host":   true,
			"screenshot":  false,
			"timeout_ms":  int64(30000),
			"concurrency": int64(raceBarrierSize),
		},
		Workdir: t.TempDir(),
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// URL yang sama tidak boleh dicrawl dua kali: tanpa cek+set atomik,
	// dua worker bisa memasukkan URL yang sama ke nextWave.
	em.mu.Lock()
	seenRow := map[string]bool{}
	dupes := 0
	for _, r := range em.rows {
		if r.State != "crawled" {
			continue
		}
		if seenRow[r.Target] {
			dupes++
		}
		seenRow[r.Target] = true
	}
	em.mu.Unlock()
	if dupes > 0 {
		t.Errorf("ada %d URL yang dicrawl dua kali — dedup `seen` tidak atomik", dupes)
	}
	if out.Summary.Counters["pages"] < 10 {
		t.Fatalf("pages = %d, crawl tidak sampai gelombang paralel", out.Summary.Counters["pages"])
	}
}
