package tools

// listener_control + beacon_simulate (ticket #67): arena latihan C2-style.
// Semua jaringan di sini 127.0.0.1 — tidak ada panggilan keluar mesin.

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"agent1337/internal/registry"
)

func listenerStartForTest(t *testing.T, params map[string]any) registry.SummarySpec {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	if _, ok := params["lifetime_min"]; !ok {
		params["lifetime_min"] = int64(5)
	}
	params["action"] = "start"
	out, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: params,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("listener start: %v", err)
	}
	return out.Summary
}

func TestListenerStartStopLifecycle(t *testing.T) {
	s := listenerStartForTest(t, map[string]any{"port": int64(0)})
	id, _ := s.Fields["listener_id"].(string)
	url, _ := s.Fields["url"].(string)
	if id == "" || !strings.Contains(url, "127.0.0.1") {
		t.Fatalf("start harus memberi id + URL loopback: %v", s.Fields)
	}
	if !strings.Contains(url, "/beacon/"+id) {
		t.Errorf("URL harus berisi path beacon + id: %s", url)
	}

	// Stop: hit summary; id mati.
	out, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if out.Summary.Counters["checkins"] != 0 {
		t.Errorf("belum ada check-in: %v", out.Summary.Counters)
	}
	// Beacon ke listener mati: ditolak jelas.
	if _, err := BeaconSimulate().Run(context.Background(), registry.Input{
		TaskID:  "t_beacon_dead",
		Workdir: t.TempDir(),
		Params:  map[string]any{"listener_id": id, "count": int64(1), "timeout_ms": int64(10000)},
	}, &wrapCollector{}); err == nil || !strings.Contains(err.Error(), "tidak ditemukan") {
		t.Errorf("beacon ke listener mati harus ditolak jelas: %v", err)
	}
}

func TestBeaconSimulateCheckinsBecomeRows(t *testing.T) {
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	defer ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})

	ev := &wrapCollector{}
	out, err := BeaconSimulate().Run(context.Background(), registry.Input{
		TaskID:  "t_beacon",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"listener_id": id, "count": int64(3), "interval_ms": int64(0),
			"timeout_ms": int64(30000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("beacon: %v", err)
	}
	if out.Summary.Counters["beacon_ok"] != 3 {
		t.Fatalf("beacon_ok = %d, ingin 3: %v", out.Summary.Counters["beacon_ok"], out.Summary.Counters)
	}
	if len(ev.rows) != 3 {
		t.Fatalf("rows = %d, ingin 3", len(ev.rows))
	}
	for i, r := range ev.rows {
		if r.State != "beacon_ok" || !strings.Contains(r.Detail, "200") {
			t.Errorf("row %d salah: %+v", i, r)
		}
	}
	// Sisi server mencatat check-in sah.
	stop, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if stop.Summary.Counters["checkins"] != 3 {
		t.Errorf("server-side checkins = %d, ingin 3", stop.Summary.Counters["checkins"])
	}
}

func TestListenerTokenEnforced(t *testing.T) {
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	url, _ := s.Fields["url"].(string)
	defer ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})

	// Request TANPA token: tidak dihitung check-in (noise).
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET tanpa token: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("tanpa token harus 404, dapat %d", resp.StatusCode)
	}

	stop, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if stop.Summary.Counters["noise"] != 1 || stop.Summary.Counters["checkins"] != 0 {
		t.Errorf("noise/checkins salah: %v", stop.Summary.Counters)
	}
}

func TestBeaconClampsCountToBudget(t *testing.T) {
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	defer ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})

	// count 50 × interval 10s = 500s > budget 30s → dipatok agar muat.
	ev := &wrapCollector{}
	out, err := BeaconSimulate().Run(context.Background(), registry.Input{
		TaskID:  "t_beacon_clamp",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"listener_id": id, "count": int64(50), "interval_ms": int64(10000),
			"timeout_ms": int64(30000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("beacon: %v", err)
	}
	if out.Summary.Counters["checkins"] > 4 {
		t.Errorf("check-in melewati anggaran: %v", out.Summary.Counters)
	}
}

func TestBeaconUnknownListenerRejected(t *testing.T) {
	if _, err := BeaconSimulate().Run(context.Background(), registry.Input{
		TaskID:  "t_beacon_ghost",
		Workdir: t.TempDir(),
		Params:  map[string]any{"listener_id": "lst_ghost_xxxx", "count": int64(1), "timeout_ms": int64(10000)},
	}, &wrapCollector{}); err == nil {
		t.Error("listener hantu harus ditolak — inilah batas strukturalnya")
	}
}

func TestListenerStopUnknownAndDoubleStop(t *testing.T) {
	if _, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": "lst_ghost_yyyy"},
	}, nopEmitter{}); err == nil {
		t.Error("stop listener hantu harus error")
	}
	// Stop dobel: error jelas (id sudah dihapus dari registry).
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	if _, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{}); err != nil {
		t.Fatalf("stop pertama: %v", err)
	}
	if _, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{}); err == nil {
		t.Error("stop kedua harus error")
	}
}

func TestListenerServeFetchLifecycle(t *testing.T) {
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	defer ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})

	// Serve: fetch URL + hand-off one-liner di ringkasan.
	out, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst",
		Params: map[string]any{
			"action": "serve", "listener_id": id, "name": "sim.sh",
			"content": "#!/bin/sh\necho sim\n",
		},
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("serve: %v", err)
	}
	fetchURL, _ := out.Summary.Fields["fetch_url"].(string)
	handoff, _ := out.Summary.Fields["handoff"].(string)
	if !strings.Contains(fetchURL, "/fetch/"+id) {
		t.Errorf("fetch URL harus jalur /fetch terpisah: %s", fetchURL)
	}
	if !strings.Contains(handoff, "X-Sim-Token") || !strings.Contains(handoff, "-o sim.sh") {
		t.Errorf("hand-off one-liner salah: %s", handoff)
	}

	// Fetch dengan token: 200 + body persis artifact.
	client := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, fetchURL, nil)
	req.Header.Set("X-Sim-Token", tokenOf(t, id))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	body := make([]byte, 1024)
	n, _ := resp.Body.Read(body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body[:n]) != "#!/bin/sh\necho sim\n" {
		t.Errorf("fetch salah: status %d body %q", resp.StatusCode, string(body[:n]))
	}

	// Serve kedua menggantikan artifact.
	if _, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst",
		Params: map[string]any{
			"action": "serve", "listener_id": id, "name": "sim2.bin", "content": "v2",
		},
	}, nopEmitter{}); err != nil {
		t.Fatalf("serve kedua: %v", err)
	}
	req2, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, fetchURL, nil)
	req2.Header.Set("X-Sim-Token", tokenOf(t, id))
	resp2, err := client.Do(req2)
	if err != nil {
		t.Fatalf("fetch kedua: %v", err)
	}
	b2 := make([]byte, 64)
	n2, _ := resp2.Body.Read(b2)
	resp2.Body.Close()
	if string(b2[:n2]) != "v2" {
		t.Errorf("serve kedua harus menggantikan: %q", string(b2[:n2]))
	}

	// Stop: serving berakhir.
	ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})
	if _, err := client.Do(req); err == nil {
		t.Error("fetch setelah stop harus gagal (server mati)")
	}
}

func TestListenerServeBoundAndTokenless(t *testing.T) {
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	defer ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})

	// Content > 8 KB ditolak.
	big := strings.Repeat("x", 9<<10)
	if _, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst",
		Params: map[string]any{"action": "serve", "listener_id": id, "content": big},
	}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "melebihi batas") {
		t.Errorf("oversize harus ditolak: %v", err)
	}
	// Name dengan path traversal ditolak.
	if _, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst",
		Params: map[string]any{"action": "serve", "listener_id": id, "content": "x", "name": "../evil"},
	}, nopEmitter{}); err == nil {
		t.Error("name traversal harus ditolak")
	}
	// Fetch TANPA token: 404 + noise (AC verbatim).
	bURL, _ := s.Fields["url"].(string)
	fetchURL := strings.Replace(bURL, "/beacon/", "/fetch/", 1)
	client2 := &http.Client{Timeout: 5 * time.Second}
	reqNoTok, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, fetchURL, nil)
	respNoTok, err := client2.Do(reqNoTok)
	if err != nil {
		t.Fatalf("fetch tanpa token: %v", err)
	}
	respNoTok.Body.Close()
	if respNoTok.StatusCode != http.StatusNotFound {
		t.Errorf("fetch tanpa token harus 404, dapat %d", respNoTok.StatusCode)
	}

	// Name di luar allowlist ditolak (disiplin payload_generate).
	for _, bad := range []string{"a'; rm -rf #", "a b", "`x`", "a\nb"} {
		if _, err := ListenerControl().Run(context.Background(), registry.Input{
			TaskID: "u_lst",
			Params: map[string]any{"action": "serve", "listener_id": id, "content": "x", "name": bad},
		}, nopEmitter{}); err == nil {
			t.Errorf("name %q harus ditolak allowlist", bad)
		}
	}

	// Beacon tidak terganggu oleh serving (jalur terpisah).
	if _, err := BeaconSimulate().Run(context.Background(), registry.Input{
		TaskID:  "t_beacon_serve",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"listener_id": id, "count": int64(1), "interval_ms": int64(0),
			"timeout_ms": int64(15000),
		},
	}, &wrapCollector{}); err != nil {
		t.Fatalf("beacon saat serving: %v", err)
	}

	// Serve ke listener EXPIRED: TTL error (deadline dimutasi langsung —
	// test package yang sama). Terakhir, karena menghapus listener.
	l, lerr := getListener(id)
	if lerr != nil {
		t.Fatalf("getListener: %v", lerr)
	}
	l.deadline = time.Now().Add(-time.Second)
	if _, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst",
		Params: map[string]any{"action": "serve", "listener_id": id, "content": "x"},
	}, nopEmitter{}); err == nil || !strings.Contains(err.Error(), "masa hidup") {
		t.Errorf("serve ke expired harus ditolak TTL: %v", err)
	}
}

// tokenOf ambil token listener dari registry-nya sendiri — dipakai test
// untuk fetch sah (token tidak pernah masuk konteks model di produksi,
// tapi arena ini milik operator: fetch hand-off membawanya).
func tokenOf(t *testing.T, id string) string {
	t.Helper()
	l, err := getListener(id)
	if err != nil {
		t.Fatalf("listener %s: %v", id, err)
	}
	return l.token
}
