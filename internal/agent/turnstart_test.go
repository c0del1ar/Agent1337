package agent

// Pengujian chat:turn_start: giliran yang dipicu di luar composer
// (Continue) harus mengumumkan dirinya SEBELUM pekerjaan konteks, supaya
// UI menampilkan indikator kerja alih-alih diam sampai token pertama.

import (
	"context"
	"testing"
	"time"
)

func TestContinueEmitsTurnStartBeforeDelta(t *testing.T) {
	rt, db, emit := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conv, err := db.CreateConversation(ctx, "turn start", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	// Pesan user sudah ada (percakapan yang berhenti karena cap).
	if _, err := rt.persistUserMessage(ctx, conv.ID, "scan everything", nil); err != nil {
		t.Fatalf("persistUserMessage: %v", err)
	}

	if err := rt.Continue(ctx, conv.ID); err != nil {
		t.Fatalf("Continue: %v", err)
	}

	if n := emit.count("chat:turn_start"); n != 1 {
		t.Fatalf("chat:turn_start = %d events, want 1", n)
	}
	if n := emit.count("chat:delta"); n == 0 {
		t.Fatal("chat:delta kosong — giliran tidak benar-benar berjalan")
	}
	// Urutan: UI mengosongkan buffer giliran sebelumnya saat turn_start,
	// jadi delta pertama tidak boleh mendahuluinya.
	start := emit.indexOf("chat:turn_start")
	firstDelta := emit.indexOf("chat:delta")
	if start < 0 || firstDelta < 0 || start > firstDelta {
		t.Fatalf("turn_start (idx %d) harus mendahului delta pertama (idx %d)", start, firstDelta)
	}
}

func TestTurnStartCarriesTheConversation(t *testing.T) {
	rt, db, emit := newTestRuntimeWithLLM(t, mockCapLLM(t, 0).URL)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conv, err := db.CreateConversation(ctx, "turn start conv", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	if _, err := rt.persistUserMessage(ctx, conv.ID, "scan everything", nil); err != nil {
		t.Fatalf("persistUserMessage: %v", err)
	}
	if err := rt.Continue(ctx, conv.ID); err != nil {
		t.Fatalf("Continue: %v", err)
	}

	emit.mu.Lock()
	defer emit.mu.Unlock()
	for _, raw := range emit.events["chat:turn_start"] {
		p, ok := raw.(turnStartPayload)
		if !ok {
			t.Fatalf("payload chat:turn_start bertipe %T", raw)
		}
		if p.ConvID != conv.ID {
			t.Fatalf("convId = %q, want %q", p.ConvID, conv.ID)
		}
	}
}
