package agent

// Pemetaan error gateway → pesan ramah (PLAN/09 §5.4: 402/429 → pesan
// yang bisa dibaca user di bubble chat).

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"agent1337/internal/llm"
)

func TestFriendlyTurnError(t *testing.T) {
	cases := []struct {
		err      error
		contains string
	}{
		{&llm.ErrStatus{Status: 402, Body: "insufficient credits"}, "Kredit"},
		{&llm.ErrStatus{Status: 429, Body: "slow down"}, "rate limiting"},
		{&llm.ErrStatus{Status: 500, Body: "transient provider failure"}, "Provider unavailable (HTTP 500)"},
		{&llm.ErrAuth{Status: 401, Body: "bad key"}, "Settings"},
		// Error non-auth/non-4xx tergolong sementara setelah lapisan
		// retry luar — pesannya ramah dan menawarkan jalan lanjut.
		{errors.New("llm: gagal setelah retry: connection reset"), "interrupted"},
	}
	for _, c := range cases {
		got := friendlyTurnError(c.err)
		if !strings.Contains(strings.ToLower(got), strings.ToLower(c.contains)) {
			t.Errorf("friendlyTurnError(%v) = %q, ingin mengandung %q", c.err, got, c.contains)
		}
	}
}

// TestFriendlyTurnErrorTimeout: timeout baca body stream (http.Client
// Timeout) tiba sebagai context deadline exceeded, BUKAN pembatalan
// giliran. Sebelumnya pesan mentahnya bocor ke UI:
// "llm: gagal setelah retry: llm: stream read: context deadline exceeded".
func TestFriendlyTurnErrorTimeout(t *testing.T) {
	timeout := fmt.Errorf("llm: gagal setelah retry: %w",
		fmt.Errorf("llm: stream read: %w", context.DeadlineExceeded))
	got := friendlyTurnError(timeout)
	if strings.Contains(got, "context deadline exceeded") {
		t.Errorf("pesan mentah bocor ke user: %q", got)
	}
	if want := "The provider did not respond in time."; got != want {
		t.Errorf("friendlyTurnError(timeout) = %q, want %q", got, want)
	}
}

// TestErrorKind memastikan klasifikasi stabil — nilainya dipakai frontend
// sebagai kunci judul kartu, jadi perubahan di sini memutus pemetaan UI.
func TestErrorKind(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"auth", &llm.ErrAuth{Status: 401}, "auth"},
		{"quota", &llm.ErrStatus{Status: 402}, "quota"},
		{"rate limit", &llm.ErrStatus{Status: 429}, "rate_limit"},
		{"other 4xx", &llm.ErrStatus{Status: 422}, "provider"},
		{"canceled", context.Canceled, "interrupted"},
		{"deadline", context.DeadlineExceeded, "timeout"},
		{"wrapped deadline", fmt.Errorf("llm: stream read: %w", context.DeadlineExceeded), "timeout"},
		{"5xx", &llm.ErrStatus{Status: 503}, "provider"},
	}
	for _, c := range cases {
		if got := errorKind(c.err); got != c.want {
			t.Errorf("%s: errorKind(%v) = %q, ingin %q", c.name, c.err, got, c.want)
		}
	}
	// ErrStatus adalah status eksplisit dari provider: selain 402/429 ia
	// dilaporkan sebagai "provider", bukan ditebak sebagai gangguan
	// jaringan. Error 5xx mentah (client mengembalikannya sebagai error
	// biasa, bukan ErrStatus) tetap masuk "network" karena di-retry.
	if got := errorKind(fmt.Errorf("llm: server error HTTP 503")); got != "network" {
		t.Errorf("5xx mentah: errorKind = %q, ingin network", got)
	}
}

// TestTransientLLMErrDeadline: deadline exceeded dari timeout baca harus
// dianggap sesaat (layak retry); pembatalan giliran tetap ditolak.
func TestTransientLLMErrDeadline(t *testing.T) {
	if !transientLLMErr(context.DeadlineExceeded) {
		t.Error("deadline exceeded harus transient (timeout baca stream)")
	}
	if transientLLMErr(context.Canceled) {
		t.Error("context.Canceled bukan transient — itu Stop dari user")
	}
}
