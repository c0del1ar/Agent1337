package tools

// listener_control + beacon_simulate (ticket #67): arena latihan C2-style
// untuk waves berikutnya — operator menjalankan listener miliknya, beacon
// SIMULASI check-in ke situ. Batas struktural, bukan kebiasaan:
//
//   - listener BIND 127.0.0.1 saja — milik operator secara konstruksi,
//     tidak pernah terekspos ke luar mesin.
//   - beacon TIDAK punya param target: ia hanya bisa check-in ke listener
//     yang HIDUP di registry proses ini (id + token dari listener_control).
//     Model tidak pernah memilih tujuan jaringan di tool ini.
//   - SIMULASI saja: jalur beacon tetap "ok"; jalur /fetch/<id> meng-host
//     SATU artifact SIMULASI (data, token-gated — spec #71). Tidak ada
//     persistence, tidak ada data operator yang dikirim — beacon mengirim
//     header identitas tetap dan badan kosong.
//   - Kelas offensive (ADR 0001): wajib program scope + persetujuan.
//   - Listener hidup di memori proses dengan TTL — restart app mematikan
//     semuanya; task yang disetujui setelah restart akan ditolak dengan
//     pesan jelas, bukan mengklaim check-in palsu.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"agent1337/internal/registry"
)

// serveNameOK allowlist nama file artifact — nama masuk one-liner shell
// (hand-off) dan header Content-Disposition: karakter di luar ini
// ditolak, bukan di-escape.
var serveNameOK = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// listenerLimits batas arena latihan.
const (
	listenerLifetimeDefault = 30 * time.Minute
	listenerLifetimeMax     = 2 * time.Hour
	listenerHitsMax         = 1000
	beaconCountMax          = 100
	beaconIntervalMax       = 10 * time.Second
	beaconTimeoutMax        = 300000
)

// simListener satu listener yang hidup: server + identitas + jejak hit.
type simListener struct {
	id        string
	token     string
	url       string
	fetchURL  string // jalur /fetch/<id> — hosting artifact (ticket #73)
	srv       *http.Server
	startedAt time.Time
	deadline  time.Time
	stopOnce  sync.Once

	mu       sync.Mutex
	hits     []string // ringkas: "GET 200 12ms" terurut
	noise    int      // request tanpa token — dihitung, tidak dirinci
	checkins int      // check-in sah (token cocok) — jalur /beacon
	fetches  int      // fetch artifact sah — jalur /fetch (T1105)
	stopped  bool
	// served (ticket #73): artifact SIMULASI yang di-host — data saja,
	// satu per listener; serve baru menggantikan yang lama. Kosong =
	// tidak ada yang di-host (jalur /fetch → 404).
	served     []byte
	servedName string
}

var (
	listenerMu   sync.Mutex
	listeners    = map[string]*simListener{}
	listenerSeed uint64
)

// listenerToken 16 byte acak — pengenal sah check-in.
func listenerToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("entropy tidak tersedia: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// getListener id HIDUP (belum stop, belum lewat deadline) dari registry.
func getListener(id string) (*simListener, error) {
	listenerMu.Lock()
	defer listenerMu.Unlock()
	l, ok := listeners[id]
	if !ok || l.stopped {
		return nil, fmt.Errorf("listener %q tidak ditemukan — jalankan listener_control action=start dulu (listener hilang juga bila app pernah restart)", id)
	}
	if time.Now().After(l.deadline) {
		l.stopLocked()
		delete(listeners, id)
		return nil, fmt.Errorf("listener %q sudah melewati masa hidup — jalankan listener_control action=start lagi", id)
	}
	return l, nil
}

// expireListener menandai listener mati, mematikan servernya, dan
// menghapusnya dari registry — dipakai TTL aktif maupun pemeriksaan
// malas (satu rumah untuk urutan stop+delete, bukan empat salinan).
func expireListener(id string) {
	listenerMu.Lock()
	defer listenerMu.Unlock()
	if l, ok := listeners[id]; ok {
		l.stopLocked()
		delete(listeners, id)
	}
}

// stopLocked mematikan server + menandai stop. listenerMu HARUS terkunci.
func (l *simListener) stopLocked() {
	l.stopped = true
	l.stopOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = l.srv.Shutdown(ctx)
	})
}

// ListenerControl mengembalikan definisi tool `listener_control`.
func ListenerControl() *registry.Tool {
	return &registry.Tool{
		Name:        "listener_control",
		Version:     "0.1.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskHigh,
		Offensive:   true, // kelas offensive (ADR 0001)
		InputKind:   registry.InputNone,
		Description: "Start, stop, or serve on an operator-owned SIMULATION listener bound to 127.0.0.1 only — the rehearsal endpoint for command-and-control-style flows (beacon_simulate checks in to the beacon path; serve hosts ONE data artifact on a separate token-gated fetch path, spec #71). Start returns the listener id and loopback URL; stop returns the hit summary. Listeners live in process memory with a TTL (default 30 min) and die with the app; the beacon path serves a fixed 'ok' and the fetch path serves the hosted artifact verbatim — data only, never executed here.",
		Params: []registry.Param{
			{Name: "action", Type: registry.ParamEnum, Required: true,
				Enum:        []string{"start", "stop", "serve"},
				Description: "start: run a new loopback listener; stop: shut one down and report its hits; serve: host ONE simulation artifact behind a token-gated fetch URL (spec #71 — the artifact is data; fetchers never execute it)"},
			{Name: "listener_id", Type: registry.ParamString,
				Description: "For stop and serve: the id returned by start"},
			{Name: "port", Type: registry.ParamInt, Min: i64(0), Max: i64(65535), Default: int64(0),
				Description: "TCP port to bind on 127.0.0.1 (0 = pick a free ephemeral port)"},
			{Name: "lifetime_min", Type: registry.ParamInt, Min: i64(1), Max: i64(120), Default: int64(30),
				Description: "Auto-shutdown after this many minutes — enforced actively, the socket closes even with zero traffic"},
			{Name: "content", Type: registry.ParamString,
				Description: "For serve: the artifact body to host (max 8 KB — e.g. payload_generate Fields.content). Data only: it is served verbatim and never executed by anything in this app"},
			{Name: "name", Type: registry.ParamString,
				Description: "For serve: artifact file name for the fetch download (default sim-artifact.bin)"},
		},
		Run: runListenerControl,
	}
}

func runListenerControl(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	action := strParam(in.Params, "action", "")
	switch action {
	case "start":
		return listenerStart(in)
	case "stop":
		return listenerStop(strParam(in.Params, "listener_id", ""))
	case "serve":
		return listenerServe(in)
	default:
		return registry.Output{}, fmt.Errorf("action %q tidak dikenal (start|stop|serve)", action)
	}
}

func listenerStart(in registry.Input) (registry.Output, error) {
	port, _ := in.Params["port"].(int64)
	lifetimeMin, _ := in.Params["lifetime_min"].(int64)
	lifetime := listenerLifetimeDefault
	if lifetimeMin > 0 {
		lifetime = time.Duration(lifetimeMin) * time.Minute
	}
	if lifetime > listenerLifetimeMax {
		return registry.Output{}, fmt.Errorf("lifetime %d menit melebihi batas %d", lifetimeMin, int(listenerLifetimeMax.Minutes()))
	}

	listenerMu.Lock()
	defer listenerMu.Unlock()

	listenerSeed++
	token, tokErr := listenerToken()
	if tokErr != nil {
		return registry.Output{}, tokErr
	}
	id := fmt.Sprintf("lst_%02d_%s", listenerSeed, token[:8])
	l := &simListener{
		id:        id,
		token:     token,
		startedAt: time.Now(),
		deadline:  time.Now().Add(lifetime),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/fetch/"+id, func(w http.ResponseWriter, r *http.Request) {
		// TTL cadangan sama dengan jalur beacon.
		if time.Now().After(l.deadline) {
			go expireListener(id)
			http.Error(w, "listener expired", http.StatusGone)
			return
		}
		l.mu.Lock()
		body, name := l.served, l.servedName
		if r.Header.Get("X-Sim-Token") != l.token {
			l.noise++
			l.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		if body == nil {
			l.mu.Unlock()
			http.Error(w, "no artifact served", http.StatusNotFound)
			return
		}
		l.fetches++
		l.mu.Unlock()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment; filename="+name)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/beacon/"+id, func(w http.ResponseWriter, r *http.Request) {
		// TTL cadangan: request pertama setelah deadline menandai mati +
		// merapikan map. Shutdown dipanggil dari goroutine TERPISAH —
		// dari dalam handler sendiri ia selalu mentok timeout (koneksi
		// pemanggil belum idle), dan user menanggung jeda 2 detik.
		if time.Now().After(l.deadline) {
			go expireListener(id)
			http.Error(w, "listener expired", http.StatusGone)
			return
		}
		if r.Header.Get("X-Sim-Token") != l.token {
			l.mu.Lock()
			l.noise++
			l.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		l.mu.Lock()
		l.checkins++
		if len(l.hits) < listenerHitsMax {
			l.hits = append(l.hits, fmt.Sprintf("%s %s %s", r.Method, r.Header.Get("User-Agent"), time.Now().Format("15:04:05")))
		}
		l.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	bind := fmt.Sprintf("127.0.0.1:%d", port)
	l.srv = &http.Server{Addr: bind, Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	ln, err := net.Listen("tcp", bind)
	if err != nil {
		return registry.Output{}, fmt.Errorf("bind %s gagal: %w (coba port lain atau 0 untuk port acak)", bind, err)
	}
	l.url = "http://" + ln.Addr().String() + "/beacon/" + id
	l.fetchURL = "http://" + ln.Addr().String() + "/fetch/" + id
	listeners[id] = l
	// TTL AKTIF: socket ditutup tepat waktu walau tidak pernah ada
	// traffic (pemeriksaan malas di handler hanyalah cadangan).
	time.AfterFunc(lifetime, func() { expireListener(id) })
	go func() { _ = l.srv.Serve(ln) }()

	return registry.Output{Summary: registry.SummarySpec{
		Tool:     "listener_control",
		Status:   "ok",
		Counters: map[string]int64{"lifetime_min": int64(lifetime.Minutes())},
		Fields: map[string]any{
			"listener_id": id, "url": l.url, "bind": ln.Addr().String(),
			"lifetime_min": int64(lifetime.Minutes()),
		},
		Notes: []string{
			fmt.Sprintf("listener SIMULASI hidup di %s (TTL %d menit, bind 127.0.0.1 saja)", l.url, int(lifetime.Minutes())),
			"beacon_simulate dengan listener_id \"" + id + "\" untuk check-in; listener_control action=stop untuk mematikan",
		},
	}}, nil
}

func listenerStop(id string) (registry.Output, error) {
	if id == "" {
		return registry.Output{}, fmt.Errorf("listener_id wajib untuk action=stop")
	}
	listenerMu.Lock()
	defer listenerMu.Unlock()
	l, ok := listeners[id]
	if !ok {
		return registry.Output{}, fmt.Errorf("listener %q tidak ditemukan (sudah stop / TTL habis / app restart)", id)
	}
	l.stopLocked()
	l.mu.Lock()
	hits, checkins, noise, fetches := append([]string(nil), l.hits...), l.checkins, l.noise, l.fetches
	l.mu.Unlock()
	delete(listeners, id)

	// Hit ringkas ke Samples (≤20, disanitasi — User-Agent adalah input
	// eksternal), BUKAN Notes: Notes kanal peringatan, bukan tumpukan
	// data (TOOLS.md §2). Jejak mentah dibatasi listenerHitsMax.
	samples := make([]string, 0, 20)
	for i, h := range hits {
		if i >= 20 {
			break
		}
		samples = append(samples, sanitizeDetail(h))
	}
	notes := []string{
		fmt.Sprintf("listener %s dimatikan — %d check-in sah, %d fetch artifact, %d request tanpa token (noise)", id, checkins, fetches, noise),
	}
	if len(hits) > listenerHitsMax {
		notes = append(notes, fmt.Sprintf("jejak hit dipotong di %d (listenerHitsMax)", listenerHitsMax))
	}

	return registry.Output{Summary: registry.SummarySpec{
		Tool:     "listener_control",
		Status:   "ok",
		Counters: map[string]int64{"checkins": int64(checkins), "fetches": int64(fetches), "noise": int64(noise)},
		Fields:   map[string]any{"listener_id": id, "checkins": checkins, "fetches": fetches, "noise": noise},
		Notes:    notes,
		Samples:  samples,
	}}, nil
}

// serveContentMax batas artifact yang di-host — SATU konstanta dengan
// payloadArtifactMax (payload_generate), klaim "sejalan" dijaga kode.
const serveContentMax = payloadArtifactMax

// listenerServe meng-host SATU artifact per listener (spec #71, ticket
// #73): data saja, token-gated, di jalur /fetch/<id> yang TERPISAH dari
// jalur beacon — bukti T1105 (transfer) tidak tercampur T1071
// (check-in). Serve baru menggantikan artifact lama; stop mengakhirinya.
func listenerServe(in registry.Input) (registry.Output, error) {
	id := strParam(in.Params, "listener_id", "")
	content := strParam(in.Params, "content", "")
	if content == "" {
		return registry.Output{}, fmt.Errorf("content wajib — mis. Fields.content dari payload_generate")
	}
	if len(content) > serveContentMax {
		return registry.Output{}, fmt.Errorf("content %d byte melebihi batas %d", len(content), serveContentMax)
	}
	name := strings.TrimSpace(strParam(in.Params, "name", ""))
	if name == "" {
		name = "sim-artifact.bin"
	}
	// Allowlist ketat: name masuk one-liner shell (hand-off) dan header
	// Content-Disposition — karakter di luar [A-Za-z0-9._-] ditolak,
	// disiplin yang sama dengan payload_generate ("ditolak, bukan
	// di-escape").
	if !serveNameOK.MatchString(name) {
		return registry.Output{}, fmt.Errorf("name %q tidak sah — huruf, angka, titik, strip, underscore saja", name)
	}
	l, err := getListener(id)
	if err != nil {
		return registry.Output{}, err
	}
	l.mu.Lock()
	l.served = []byte(content)
	l.servedName = name
	fetchURL, token := l.fetchURL, l.token
	l.mu.Unlock()

	// Hand-off one-liner (GLOSSARY): untuk authorized target di mesin
	// lain — operator yang menjalankannya di mana pun rute ada (listener
	// tidak pernah bind keluar loopback; host 127.0.0.1 diganti operator
	// bila ia menyediakan rute/tunnel sendiri).
	handoff := fmt.Sprintf("curl -fsS -H \"X-Sim-Token: %s\" \"%s\" -o %s", token, fetchURL, name)

	return registry.Output{Summary: registry.SummarySpec{
		Tool:     "listener_control",
		Status:   "ok",
		Counters: map[string]int64{"served_bytes": int64(len(content))},
		Fields: map[string]any{
			"listener_id": id, "fetch_url": fetchURL, "name": name,
			"bytes": len(content), "handoff": handoff,
		},
		Notes: []string{
			fmt.Sprintf("artifact %q (%d byte) di-host di %s — DATA saja: diambil token-gated, tidak pernah dieksekusi aplikasi (ADR 0002)", name, len(content), fetchURL),
			"hand-off one-liner untuk authorized target: " + handoff,
			"listener bind 127.0.0.1 — untuk target di mesin lain, operator menyediakan rute/tunnel sendiri dan mengganti host di one-liner",
		},
	}}, nil
}

// clampCountToBudget mematok jumlah iterasi agar count × interval muat
// dalam anggaran timeout run — satu rumah untuk beacon dan delivery_fetch
// (pola sama, dua tool).
func clampCountToBudget(ev registry.Emitter, count int64, intervalDur time.Duration, timeoutMS int64) int64 {
	if intervalDur <= 0 {
		return count
	}
	if intervalDur*time.Duration(count) <= time.Duration(timeoutMS)*time.Millisecond {
		return count
	}
	count = timeoutMS / int64(intervalDur)
	if count < 1 {
		count = 1
	}
	ev.Log("warn", fmt.Sprintf("count dipatok %d agar muat dalam timeout %d ms", count, timeoutMS))
	return count
}

// BeaconSimulate mengembalikan definisi tool `beacon_simulate`.
func BeaconSimulate() *registry.Tool {
	return &registry.Tool{
		Name:      "beacon_simulate",
		Version:   "0.1.0",
		Category:  "analysis",
		Kind:      registry.KindScanner,
		RiskLevel: registry.RiskHigh,
		Offensive: true, // kelas offensive (ADR 0001)
		InputKind: registry.InputNone,
		// Baris check-in rantai-able untuk demonstrasi deteksi/purple.
		ChainStates: []string{"beacon_ok"},
		MitreID:     "T1071.001",
		MitreName:   "Application Layer Protocol: Web Protocols",
		Description: "Send SIMULATED beacon check-ins to an operator-owned listener (listener_control start) — the rehearsal ground for command-and-control flows: fixed headers, empty body, 'ok' response, nothing deployed or persisted. There is NO target parameter by design: beacons can only reach the live listener with the given id, bound to 127.0.0.1. Offensive-class: requires the project's loaded program scope and approval. Rows record every check-in with status and latency.",
		Params: []registry.Param{
			{Name: "listener_id", Type: registry.ParamString, Required: true,
				Description: "Listener id from listener_control action=start — the ONLY reachable destination"},
			{Name: "count", Type: registry.ParamInt, Min: i64(1), Max: i64(beaconCountMax), Default: int64(5),
				Description: "How many check-ins to send"},
			{Name: "interval_ms", Type: registry.ParamInt, Min: i64(0), Max: i64(10000), Default: int64(500),
				Description: "Sleep between check-ins"},
			{Name: "timeout_ms", Type: registry.ParamInt, Min: i64(5000), Max: i64(beaconTimeoutMax), Default: int64(120000),
				Description: "Kill the whole run after this many milliseconds"},
		},
		Run: runBeaconSimulate,
	}
}

func runBeaconSimulate(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	id := strParam(in.Params, "listener_id", "")
	l, err := getListener(id)
	if err != nil {
		return registry.Output{}, err
	}
	count, _ := in.Params["count"].(int64)
	if count <= 0 {
		count = 5
	}
	interval, _ := in.Params["interval_ms"].(int64)
	intervalDur := time.Duration(interval) * time.Millisecond
	if intervalDur > beaconIntervalMax {
		return registry.Output{}, fmt.Errorf("interval %d ms melebihi batas %d", interval, int(beaconIntervalMax.Milliseconds()))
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
	for i := 1; i <= int(count); i++ {
		if runCtx.Err() != nil {
			break
		}
		started := time.Now()
		req, reqErr := http.NewRequestWithContext(runCtx, http.MethodGet, l.url, nil)
		if reqErr != nil {
			return registry.Output{}, reqErr
		}
		req.Header.Set("X-Sim-Token", l.token)
		req.Header.Set("User-Agent", "agent1337-sim/0.1")
		resp, reqErr := client.Do(req)
		state, detail := "beacon_fail", ""
		if reqErr != nil {
			fail++
			detail = sanitizeDetail(fmt.Sprintf("check-in #%d gagal: %v", i, reqErr))
		} else {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ok++
				state = "beacon_ok"
			} else {
				fail++
				state = "beacon_fail"
			}
			detail = sanitizeDetail(fmt.Sprintf("check-in #%d → %d (%s)", i, resp.StatusCode, time.Since(started).Round(time.Millisecond)))
		}
		ev.Row(registry.Row{
			Target: l.url,
			State:  state,
			Detail: detail,
			Extra: extraJSON(map[string]any{
				"listener_id": id, "seq": i, "status": state,
			}),
		})
		ev.Counter("checkins", 1)
		if state == "beacon_ok" {
			ev.Counter("beacon_ok", 1)
		}
		if i < int(count) && intervalDur > 0 {
			select {
			case <-runCtx.Done():
			case <-time.After(intervalDur):
			}
		}
	}
	// Hit terbaru listener (sisi server) ikut di Notes — dua sisi cerita.
	l.mu.Lock()
	hits := l.checkins
	l.mu.Unlock()
	return registry.Output{Summary: registry.SummarySpec{
		Tool:   "beacon_simulate",
		Status: "ok",
		Counters: map[string]int64{
			"checkins": int64(ok + fail), "beacon_ok": int64(ok), "beacon_fail": int64(fail),
		},
		Notes: []string{
			fmt.Sprintf("beacon SIMULASI: %d ok / %d gagal ke listener %s (sisi server mencatat %d check-in sah)", ok, fail, id, hits),
			"tidak ada payload, tidak ada persistence — ini arena latihan",
		},
	}}, nil
}
