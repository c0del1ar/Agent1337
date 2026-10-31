package tools

// delivery_fetch (ticket #74): simulasi sisi target. Semua jaringan
// 127.0.0.1 via listener registry.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// servedListenerFixture start listener + serve artifact, kembalikan id.
func servedListenerFixture(t *testing.T, content string) string {
	t.Helper()
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	t.Cleanup(func() {
		ListenerControl().Run(context.Background(), registry.Input{
			TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
		}, nopEmitter{})
	})
	if _, err := ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst",
		Params: map[string]any{"action": "serve", "listener_id": id, "name": "sim.sh", "content": content},
	}, nopEmitter{}); err != nil {
		t.Fatalf("serve: %v", err)
	}
	return id
}

func TestDeliveryFetchRowsAndWorkdirCopy(t *testing.T) {
	content := "#!/bin/sh\necho sim\n"
	id := servedListenerFixture(t, content)
	workdir := t.TempDir()

	ev := &wrapCollector{}
	out, err := DeliveryFetch().Run(context.Background(), registry.Input{
		TaskID:  "t_fetch",
		Workdir: workdir,
		Params: map[string]any{
			"listener_id": id, "count": int64(2), "interval_ms": int64(0),
			"timeout_ms": int64(30000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Dua baris fetched_ok dengan sha256 + bytes.
	if out.Summary.Counters["fetched_ok"] != 2 {
		t.Fatalf("fetched_ok = %d, ingin 2: %v", out.Summary.Counters["fetched_ok"], out.Summary.Counters)
	}
	if len(ev.rows) != 2 {
		t.Fatalf("rows = %d, ingin 2", len(ev.rows))
	}
	sum := sha256.Sum256([]byte(content))
	wantSHA := hex.EncodeToString(sum[:])
	for i, r := range ev.rows {
		if r.State != "fetched_ok" {
			t.Errorf("row %d state = %s", i, r.State)
		}
		var extra map[string]any
		_ = json.Unmarshal([]byte(r.Extra), &extra)
		if extra["sha256"] != wantSHA {
			t.Errorf("row %d sha256 = %v, ingin %v", i, extra["sha256"], wantSHA)
		}
		if extra["bytes"].(float64) != float64(len(content)) {
			t.Errorf("row %d bytes = %v", i, extra["bytes"])
		}
	}
	// Salinan body di workdir — TIDAK di luar, TIDAK dieksekusi.
	copyRaw, err := os.ReadFile(filepath.Join(workdir, "fetched-sim.sh"))
	if err != nil {
		t.Fatalf("salinan fetch tidak ada di workdir: %v", err)
	}
	if string(copyRaw) != content {
		t.Errorf("salinan body salah: %q", string(copyRaw))
	}
}

func TestDeliveryFetchFailsCleanWithoutArtifact(t *testing.T) {
	// Listener hidup tapi belum serve → ditolak langsung dengan arahan
	// jelas (bukan run yang pasti gagal, bukan hang).
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	defer ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})

	_, err := DeliveryFetch().Run(context.Background(), registry.Input{
		TaskID:  "t_fetch_none",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"listener_id": id, "count": int64(1), "timeout_ms": int64(15000),
		},
	}, &wrapCollector{})
	if err == nil || !strings.Contains(err.Error(), "belum meng-host") {
		t.Errorf("fetch tanpa artifact harus ditolak jelas: %v", err)
	}
}

func TestDeliveryFetchUnknownAndStoppedListener(t *testing.T) {
	if _, err := DeliveryFetch().Run(context.Background(), registry.Input{
		TaskID:  "t_fetch_ghost",
		Workdir: t.TempDir(),
		Params:  map[string]any{"listener_id": "lst_ghost_qqqq", "timeout_ms": int64(10000)},
	}, &wrapCollector{}); err == nil || !strings.Contains(err.Error(), "tidak ditemukan") {
		t.Errorf("listener hantu harus ditolak jelas: %v", err)
	}

	// Stopped: ditolak jelas, bukan hang.
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})
	if _, err := DeliveryFetch().Run(context.Background(), registry.Input{
		TaskID:  "t_fetch_stopped",
		Workdir: t.TempDir(),
		Params:  map[string]any{"listener_id": id, "timeout_ms": int64(10000)},
	}, &wrapCollector{}); err == nil || !strings.Contains(err.Error(), "tidak ditemukan") {
		t.Errorf("listener stop harus ditolak jelas: %v", err)
	}
}

func TestDeliveryFetchNon200AndFailRows(t *testing.T) {
	// Server dimatikan di bawah registry (entry tetap, socket mati):
	// getListener lolos, fetch gagal per-baris → fetched_fail rows
	// dengan latency, tanpa hang.
	content := "y\n"
	id := servedListenerFixture(t, content)
	l, lerr := getListener(id)
	if lerr != nil {
		t.Fatalf("getListener: %v", lerr)
	}
	if err := l.srv.Close(); err != nil {
		t.Fatalf("srv.Close: %v", err)
	}

	ev := &wrapCollector{}
	out, err := DeliveryFetch().Run(context.Background(), registry.Input{
		TaskID:  "t_fetch_fail",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"listener_id": id, "count": int64(2), "interval_ms": int64(0),
			"timeout_ms": int64(15000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["fetched_fail"] != 2 {
		t.Fatalf("fetched_fail = %d, ingin 2: %v", out.Summary.Counters["fetched_fail"], out.Summary.Counters)
	}
	for i, r := range ev.rows {
		if r.State != "fetched_fail" {
			t.Errorf("row %d state = %s, ingin fetched_fail", i, r.State)
		}
		var extra map[string]any
		_ = json.Unmarshal([]byte(r.Extra), &extra)
		if _, ok := extra["latency_ms"]; !ok {
			t.Errorf("row %d tanpa latency_ms: %v", i, extra)
		}
	}
}

func TestDeliveryFetchClampsBudget(t *testing.T) {
	content := "x\n"
	id := servedListenerFixture(t, content)
	// count 50 × interval 10s = 500s > budget 30s → dipatok.
	ev := &wrapCollector{}
	out, err := DeliveryFetch().Run(context.Background(), registry.Input{
		TaskID:  "t_fetch_clamp",
		Workdir: t.TempDir(),
		Params: map[string]any{
			"listener_id": id, "count": int64(50), "interval_ms": int64(10000),
			"timeout_ms": int64(30000),
		},
	}, ev)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["fetches"] > 4 {
		t.Errorf("fetch melewati anggaran: %v", out.Summary.Counters)
	}
}
