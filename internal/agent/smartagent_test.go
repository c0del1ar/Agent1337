package agent

import (
	"context"
	"testing"

	"agent1337/internal/perf"
)

// Smart Agent harus menurunkan gelombang tool call nyata, bukan hanya
// angka di settings: probe mengukur konkurensi di dalam Run.
func TestSmartAgentLowersToolCallWave(t *testing.T) {
	const n = 5
	registerParProbe()
	parInst.reset()

	srv, _ := mockParLLM(t, n)
	rt, db, _ := newTestRuntimeWithLLM(t, srv.URL)

	ctx := context.Background()
	if err := db.SetSetting(ctx, perf.SettingSmartAgent, `"true"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	conv, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(ctx, conv.ID, "banyak sekaligus", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	peak, ran := parInst.stats()
	if len(ran) != n {
		t.Errorf("tool jalan %d kali, want %d — call melebihi batas tidak boleh dibuang", len(ran), n)
	}
	if peak > perf.ParallelToolCalls {
		t.Errorf("peak concurrency = %d, want <= %d", peak, perf.ParallelToolCalls)
	}
	if peak < 2 {
		t.Errorf("peak concurrency = %d, want >= 2 — masih harus ada paralelisme", peak)
	}
}

// Tanpa setting, perilaku lama tidak berubah.
func TestSmartAgentOffKeepsFullWave(t *testing.T) {
	const n = 5
	registerParProbe()
	parInst.reset()

	srv, _ := mockParLLM(t, n)
	rt, db, _ := newTestRuntimeWithLLM(t, srv.URL)

	conv, err := db.CreateConversation(context.Background(), "", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if err := rt.Send(context.Background(), conv.ID, "banyak sekaligus", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}

	if peak, _ := parInst.stats(); peak > MaxParallelToolCalls {
		t.Errorf("peak concurrency = %d, want <= %d", peak, MaxParallelToolCalls)
	}
}

func TestPerfStreamIntervalFollowsSetting(t *testing.T) {
	_, db, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()

	if got := perfStreamInterval(ctx, db); got.Milliseconds() != streamFlushInterval.Milliseconds() {
		t.Errorf("interval normal = %v, want %v", got, streamFlushInterval)
	}
	if err := db.SetSetting(ctx, perf.SettingSmartAgent, `"true"`); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if got := perfStreamInterval(ctx, db); got.Milliseconds() != perf.StreamFlushIntervalMS {
		t.Errorf("interval smart agent = %v, want %d ms", got, perf.StreamFlushIntervalMS)
	}
}
